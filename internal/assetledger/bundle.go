package assetledger

import (
	"archive/zip"
	"bytes"
	"context"
	"sort"

	"markstack/internal/markdownmedia"
	"markstack/internal/workspace"
)

// Bundle creates a self-contained copy using the captured article, including
// the source encoding and existing newline bytes. Remote images remain links.
func Bundle(ctx context.Context, snapshot workspace.Snapshot, access markdownmedia.Access, refs []markdownmedia.ImageReference) ([]byte, error) {

	files := map[string][]byte{}
	links := map[string]string{}
	total := len(snapshot.Bytes)
	for _, r := range refs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if _, ok := links[r.Destination]; ok || markdownmedia.IsRemoteImage(r.Destination) {
			continue
		}
		data, name, err := access.Load(r.Destination, "")
		if err != nil {
			return nil, err
		}
		if _, ok := files[name]; !ok {
			total += len(data)
			if total > 128<<20 {
				return nil, workspace.ErrAssetTooLarge
			}
			files[name] = data
		}
		links[r.Destination] = name
	}
	edits, err := Patches(refs, len(snapshot.Text), links)
	if err != nil {
		return nil, err
	}
	body, err := snapshot.EncodePatches(edits)
	if err != nil {
		return nil, err
	}
	// Fixed portable entry names avoid volume-specific reserved filenames.
	name := "article.md"
	if workspace.KindOf(access.Path) == workspace.RichHTMLKind {
		name = "article.mh"
	}
	files[name] = body
	keys := make([]string, 0, len(files))
	for k := range files {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var out bytes.Buffer
	writer := zip.NewWriter(&out)
	for _, k := range keys {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		f, err := writer.Create(k)
		if err != nil {
			return nil, err
		}
		if _, err = f.Write(files[k]); err != nil {
			return nil, err
		}
	}
	if err := writer.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), ctx.Err()
}
