package assetledger

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"

	"markstack/internal/markdownmedia"
	"markstack/internal/workspace"
)

// Article holds the current asset permissions and references. A prior path
// allows links surviving Save As to resolve while the original is available.
type Article struct {
	Access                   markdownmedia.Access
	Refs                     []markdownmedia.ImageReference
	PriorPath, PriorLocation string
}

func (a Article) load(from, picked string) ([]byte, string, error) {
	access := a.Access
	data, target, err := access.Load(from, picked)
	// A Save As can leave relative references pointing to missing assets.
	// Prefer the same bytes as the current preview, even on a name collision.
	if err == nil || picked != "" || a.PriorPath == "" || !errors.Is(err, os.ErrNotExist) {
		return data, target, err
	}
	access.Path, access.Saved = a.PriorPath, a.PriorLocation
	return access.Load(from, "")
}

// Collect computes the changes to review without writing anything.
func (a Article) Collect(picks map[string]string, all bool) ([]Change, error) {
	seen := map[string]bool{}
	var changes []Change
	for _, r := range a.Refs {
		from := r.Destination
		picked, chosen := picks[from]
		if seen[from] || markdownmedia.IsRemoteImage(from) || !all && !chosen {
			continue
		}
		seen[from] = true
		data, target, err := a.load(from, picked)
		if err != nil {
			return nil, err
		}
		if from == target {
			existing, err := workspace.ReadAsset("", a.Access.Path, a.Access.Saved, target)
			if err == nil && bytes.Equal(existing, data) {
				continue
			}
		}
		changes = append(changes, Change{From: from, Picked: picked, Target: target})
	}
	return changes, nil
}

// Patches validates the full list of edits before the first asset is copied.
func Patches(refs []markdownmedia.ImageReference, sourceLength int, links map[string]string) ([]workspace.TextPatch, error) {
	var result []workspace.TextPatch
	for _, r := range refs {
		if target, ok := links[r.Destination]; ok && target != r.Destination {
			p, err := markdownmedia.AssetReferencePatch(r, target)
			if err != nil {
				return nil, err
			}
			result = append(result, p)
		}
	}
	if err := markdownmedia.OrderAssetPatches(result, sourceLength); err != nil {
		return nil, err
	}
	return result, nil
}

// WriteChanges revalidates manual choices or consumes a confirmed batch.
// The caller still checks the editor revision before applying these patches.
func (a Article) WriteChanges(sourceLength int, changes []Change, verified map[string][]byte) ([]workspace.TextPatch, error) {
	links := map[string]string{}
	for _, c := range changes {
		links[c.From] = c.Target
	}
	edits, err := Patches(a.Refs, sourceLength, links)
	if err != nil {
		return nil, err
	}
	for _, c := range changes {
		data, written := verified[c.Target]
		if written && data == nil {
			continue
		}
		if c.Candidate == "" {
			var target string
			data, target, err = a.load(c.From, c.Picked)
			if err != nil {
				return nil, err
			}
			if target != c.Target {
				return nil, workspace.ErrConflict
			}
		} else if len(data) == 0 {
			return nil, workspace.ErrConflict
		}
		link, err := markdownmedia.WriteLocalImageAsset(a.Access.Path, a.Access.Saved, data, filepath.Ext(c.Target))
		if err != nil {
			return nil, err
		}
		if link != c.Target {
			return nil, workspace.ErrAssetContentConflict
		}
		if written {
			verified[c.Target] = nil
		}
	}

	return edits, nil
}
