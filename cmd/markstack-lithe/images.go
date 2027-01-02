package main

import (
	"bytes"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io/fs"
	"net/url"
	"path"
	"strings"

	"markstack/internal/editorhost/protocol"
	"markstack/internal/markdownmedia"
)

// Resolve only relative images actually referenced in the host snapshot.
// Lithe owns the workspace boundary, including traversal and symlink checks.
func imagePath(doc, destination string) string {
	u, err := url.Parse(destination)
	if err != nil || u.Scheme != "" || u.Host != "" || u.Path == "" || u.RawQuery != "" || strings.HasPrefix(u.Path, "/") || strings.ContainsAny(u.Path, "\\:\x00\r\n") {
		return ""
	}
	file := path.Join(path.Dir(doc), u.Path)
	if !fs.ValidPath(file) {
		return ""
	}
	switch strings.ToLower(path.Ext(file)) {
	case ".png", ".jpg", ".jpeg", ".gif":
		return file
	}
	return ""
}

func (c client) pictures(s snapshot) []protocol.Picture {
	if !strings.Contains(*s.Text, "![") && !strings.Contains(*s.Text, "<img") {
		return nil
	}
	refs := markdownmedia.ImageReferences([]byte(*s.Text))
	var root string
	var out []protocol.Picture
	seen := map[string]bool{}
	// Bound host calls and decoded pixel memory. Missing assets retain alt text.
	for _, ref := range refs {
		if len(seen) >= 4 {
			break
		}
		file := imagePath(s.Document.Path, ref.Destination)
		if file == "" || seen[file] || ref.End-ref.Start > 2048 {
			continue
		}
		seen[file] = true
		if root == "" {
			var roots struct{ Folders []struct{ RootID string } }
			if c.request("workspace/getFolders", nil, &roots) != nil || len(roots.Folders) != 1 || roots.Folders[0].RootID == "" {
				return nil
			}
			root = roots.Folders[0].RootID
		}
		var f struct {
			Base64      []byte
			IsTruncated bool
			ByteCount   int
		}
		req := map[string]any{"resource": map[string]string{"rootID": root, "path": file}, "maximumBytes": 128 << 10}
		if c.request("workspace/readFile", req, &f) != nil || f.IsTruncated || len(f.Base64) != f.ByteCount || len(f.Base64) > 128<<10 {
			continue
		}
		cfg, _, err := image.DecodeConfig(bytes.NewReader(f.Base64))
		if err != nil || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 4096 || cfg.Height > 4096 || cfg.Width*cfg.Height > 4<<20 {
			continue
		}
		w, h := cfg.Width, cfg.Height
		if w > 440 {
			h = max(1, h*440/w)
			w = 440
		}
		if h > 260 {
			w = max(1, w*260/h)
			h = 260
		}
		offset := 0
		if !ref.HTML && ref.LabelEnd > ref.Start && ref.LabelEnd < ref.End {
			offset = ref.LabelEnd - ref.Start
		}
		out = append(out, protocol.Picture{TargetOffset: offset, Markup: (*s.Text)[ref.Start:ref.End], Data: f.Base64, Width: w, Height: h})
	}
	return out
}
