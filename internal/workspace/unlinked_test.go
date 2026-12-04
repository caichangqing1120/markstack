package workspace

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestUnlinkedMentionsAndConvertPreservesCRLFBOM(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "架构设计.md")
	if err := os.WriteFile(target, []byte("# 系统架构设计\n\nBody.\n"), 0644); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(root, "notes")
	if err := os.MkdirAll(sub, 0755); err != nil {
		t.Fatal(err)
	}
	otherPath := filepath.Join(sub, "daily.md")
	// Includes one valid mention, one existing link, and one inline code mention.
	raw := "\xef\xbb\xbf今天阅读了架构设计，对比了[旧版](../架构设计.md)和`架构设计`。\r\n"
	if err := os.WriteFile(otherPath, []byte(raw), 0644); err != nil {
		t.Fatal(err)
	}

	mentions, incomplete, err := UnlinkedMentions(context.Background(), root, target)
	if err != nil || incomplete {
		t.Fatalf("UnlinkedMentions err=%v incomplete=%v", err, incomplete)
	}
	if len(mentions) != 1 || mentions[0].Matched != "架构设计" || mentions[0].Relative != "notes/daily.md" {
		t.Fatalf("unexpected mentions: %+v", mentions)
	}

	if _, err := ConvertMentionToLink(root, target, mentions[0]); err != nil {
		t.Fatal(err)
	}
	updated, err := os.ReadFile(otherPath)
	if err != nil {
		t.Fatal(err)
	}
	want := "\xef\xbb\xbf今天阅读了[架构设计](../架构设计.md)，对比了[旧版](../架构设计.md)和`架构设计`。\r\n"
	if string(updated) != want {
		t.Fatalf("got %q, want %q", string(updated), want)
	}
}
