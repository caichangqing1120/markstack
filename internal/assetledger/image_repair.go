package assetledger

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"markstack/internal/imagecodec"
	"markstack/internal/markdownmedia"
	"markstack/internal/workspace"
)

// Change records a proposed rewrite. A manual picker grants access to Picked. Automatic candidates always use
// the confined image reader, including at confirmation.
type Change struct {
	From, Picked, Target string
	Candidate            string
	Thumbnail            imagecodec.Preview
	Excluded             bool
}

type RepairPlan struct {
	Access             markdownmedia.Access
	Changes            []Change
	Verified           map[string][]byte
	unique             map[[32]byte]Change
	totalBytes         int
	Limited            bool
	Ambiguous, Skipped int
}

// PlanRepairs searches once per batch. At confirmation repeat the lookup, including the
// original broken link, to catch restored files, new duplicates and revocations.
func PlanRepairs(ctx context.Context, access markdownmedia.Access, links []Change, confirm bool) (RepairPlan, error) {
	plan := RepairPlan{Access: access, unique: make(map[[32]byte]Change)}
	if confirm {
		plan.Verified = map[string][]byte{}
	}
	names := map[string]bool{}
	missing := map[string]string{}
	var broken, portable []Change
	for _, link := range links {
		if err := ctx.Err(); err != nil {
			return plan, err
		}
		_, _, err := access.ResolveImage(link.From, true)
		if err == nil {
			if workspace.IsFileURI(link.From) {
				portable = append(portable, link)
			}
			continue
		}
		name := MissingImageName(link.From)
		if !errors.Is(err, os.ErrNotExist) || name == "" {
			plan.Skipped++
			continue
		}
		missing[link.From] = name
		names[name] = true
		broken = append(broken, link)
	}
	var matches map[string]string
	if len(names) > 0 {
		var err error
		matches, err = workspace.UniqueImagePaths(ctx, access.Path, access.Saved, access.Roots, names)
		if err != nil {
			return plan, err
		}
	}
	// Restore missing images before offering optional portability conversions.
	for _, link := range append(broken, portable...) {
		if err := ctx.Err(); err != nil {
			return plan, err
		}
		uri := link.From
		if name, ok := missing[link.From]; ok {
			file, found := matches[name]
			if !found {
				plan.Skipped++
				continue
			}
			if file == "" {
				plan.Ambiguous++
				continue
			}
			p := filepath.ToSlash(file)
			if !strings.HasPrefix(p, "/") {
				p = "/" + p
			}
			uri = (&url.URL{Scheme: "file", Path: p}).String()
		}
		data, resolved, err := workspace.ReadFileImage(access.Path, access.Saved, uri, access.Roots)
		if err != nil {
			plan.Skipped++
			continue
		}
		if err := plan.offer(link, resolved, data); err != nil {
			if !confirm && errors.Is(err, workspace.ErrAssetTooLarge) {
				plan.Limited = true
				break
			}
			return plan, err
		}
	}
	if confirm && (len(links) == 0 || len(plan.Changes) != len(links)) {
		return plan, workspace.ErrConflict
	}
	// Check every destination before the first copy. The exclusive writer
	// checks again to handle a competing change after this snapshot.
	for target, data := range plan.Verified {
		if err := ctx.Err(); err != nil {
			return plan, err
		}
		existing, err := workspace.ReadAsset("", access.Path, access.Saved, target)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return plan, err
		}
		if !bytes.Equal(existing, data) {
			return plan, workspace.ErrAssetContentConflict
		}
	}
	return plan, nil
}

func (p *RepairPlan) offer(link Change, resolved string, data []byte) error {
	const maxCandidates = 256
	if len(p.Changes) >= maxCandidates {
		return workspace.ErrAssetTooLarge
	}
	// Keep one thumbnail and count one copy per distinct image. Every
	// reference still has to resolve to its own approved path and content.
	digest := sha256.Sum256(data)
	asset, known := p.unique[digest]
	if !known {
		if p.totalBytes+len(data) > 128<<20 {
			return workspace.ErrAssetTooLarge
		}
		if p.Verified == nil {
			pixels, format, err := imagecodec.DecodePixels(data)
			if err != nil {
				p.Skipped++
				return nil
			}
			asset.Thumbnail = imagecodec.Thumbnail(imagecodec.NewPreview(data, pixels), 148)
			asset.Target = markdownmedia.LocalImageAssetPath(data, "."+format)
		} else {
			asset.Target = markdownmedia.LocalImageAssetPath(data, filepath.Ext(link.Target))
		}
		p.unique[digest] = asset
		p.totalBytes += len(data)
	}
	if p.Verified != nil {
		if link.Candidate != resolved || link.Target != asset.Target {
			return workspace.ErrConflict
		}
		p.Verified[link.Target] = data
	} else {
		link.Candidate, link.Target, link.Thumbnail = resolved, asset.Target, asset.Thumbnail
		if link.From == link.Target {
			p.Skipped++
			return nil
		}
	}
	p.Changes = append(p.Changes, link)
	return nil
}
