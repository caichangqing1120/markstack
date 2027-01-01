package main

import (
	"encoding/json"
	"strings"

	"markstack/internal/editorhost"
	"markstack/internal/editorhost/protocol"
)

// Each offset is measured in UTF-8 bytes. The host may end a chunk just
// before a multi-byte character, or exactly between CR and LF.
const snapshotPartBytes = 128 << 10

func (c client) read(id string) (snapshot, error) {
	var s snapshot
	var text strings.Builder
	var size int
	for {
		offset := text.Len()
		args := map[string]any{"documentID": id, "offset": offset}
		if offset > 0 {
			args["expectedVersion"] = s.Document.Version
		}
		var part struct {
			snapshot
			ByteCount  *int
			NextOffset *int
		}
		if err := c.request("documents/getSnapshot", args, &part); err != nil {
			return snapshot{}, err
		}
		if part.Text == nil || !validDocument(part.Document) || part.Document.ID != id || strings.ContainsRune(*part.Text, 0) {
			return snapshot{}, problem("closed")
		}
		if part.ByteCount == nil || *part.ByteCount < 0 {
			return snapshot{}, problem("failed")
		}
		if *part.ByteCount > editorhost.MaxSnapshot || len(*part.Text) > snapshotPartBytes {
			return snapshot{}, editorhost.ErrTooLarge
		}
		if offset == 0 {
			size = *part.ByteCount
			s.Document = part.Document
		} else if size != *part.ByteCount || s.Document.Version != part.Document.Version || s.Document.Path != part.Document.Path {
			return snapshot{}, problem("stale")
		} else {
			// Auto-save may change isDirty without changing the live text.
			s.Document = part.Document
		}
		end := offset + len(*part.Text)
		if end > size {
			return snapshot{}, problem("failed")
		}
		if end == size {
			if part.NextOffset != nil {
				return snapshot{}, problem("failed")
			}
			if offset == 0 {
				s.Text = part.Text
			} else {
				text.WriteString(*part.Text)
				joined := text.String()
				s.Text = &joined
			}
			break
		}
		if part.NextOffset == nil || *part.NextOffset != end || end == offset {
			return snapshot{}, problem("failed")
		}
		if offset == 0 {
			text.Grow(size)
		}
		text.WriteString(*part.Text)
	}
	// A CRLF can straddle two parts. Check for standalone CR only after joining.
	if strings.Count(*s.Text, "\r") != strings.Count(*s.Text, "\r\n") {
		return snapshot{}, problem("lineEnding")
	}
	return s, nil
}

// Native responses have a 1 MiB ceiling. Reserve space for status fields
// added after page construction and never trim text to make an image fit.
func fitSnapshotReply(r protocol.Reply) (protocol.Reply, error) {
	const budget = 1<<20 - 4096
	// Normal edits send just a base64 snapshot. Skip re-encoding it here
	// on every keystroke. The largest possible one is under 342 KiB.
	if len(r.Pictures) == 0 && r.Source == "" {
		return r, nil
	}
	for {
		raw, err := json.Marshal(r)
		if err != nil {
			return protocol.Reply{}, err
		}
		if len(raw) <= budget {
			return r, nil
		}
		if r.Source != "" {
			// Escaped characters such as '&' can expand sixfold in JSON.
			// Send the complete reading projection through the byte field.
			r.Markdown, r.Source = []byte(r.Source), ""
		} else if len(r.Pictures) > 0 {
			r.Pictures = r.Pictures[:len(r.Pictures)-1]
		} else {
			return protocol.Reply{}, editorhost.ErrTooLarge
		}
	}
}
