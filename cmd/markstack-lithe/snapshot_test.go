package main

import (
	"encoding/json"
	"strings"
	"testing"

	"markstack/internal/editorhost/protocol"
)

func TestSnapshotReplyPrioritizesText(t *testing.T) {
	const limit = 1 << 20
	src := strings.Repeat("&", 256<<10)
	d := snapshot{Document: summary{ID: "d1", Path: "note.md"}, Text: &src}
	for _, op := range []string{"read", "preview"} {
		r, err := (client{}).page(d, protocol.Request{Op: op, Canvas: true})
		if err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(r)
		if err != nil || len(raw) > limit {
			t.Fatalf("%s reply too large, len=%d err=%v", op, len(raw), err)
		}
		var decoded protocol.Reply
		if err := json.Unmarshal(raw, &decoded); err != nil {
			t.Fatal(err)
		}
		if string(decoded.Markdown) != src && decoded.Source != src {
			t.Fatal("incomplete document")
		}
	}
}

func TestSnapshotReplyBudgetWithImages(t *testing.T) {
	const limit = 1 << 20
	src := strings.Repeat("x", 256<<10)
	r := protocol.Reply{Markdown: []byte(src)}
	for range 4 {
		r.Pictures = append(r.Pictures, protocol.Picture{Data: make([]byte, 128<<10), Markup: "![image](image.png)"})
	}
	r, err := fitSnapshotReply(r)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(r)
	if err != nil || len(raw) > limit || len(r.Pictures) != 3 || string(r.Markdown) != src {
		t.Fatalf("len=%d err=%v pictures retained=%d", len(raw), err, len(r.Pictures))
	}
}
