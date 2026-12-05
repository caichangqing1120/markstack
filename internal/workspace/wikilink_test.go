package workspace

import "testing"

func TestParseWikilinkTriggerCJKUTF8Offsets(t *testing.T) {
	line := "这是一段中文，然后输入 [[设计规范"
	// Rune count up to end of line:
	runeLen := len([]rune(line))
	query, startByte, caretByte, ok := ParseWikilinkTrigger(line, runeLen)
	if !ok {
		t.Fatal("expected [[ trigger after CJK text")
	}
	if query != "设计规范" {
		t.Fatalf("query = %q, want 设计规范", query)
	}
	if caretByte != len(line) || line[startByte:startByte+2] != "[[" {
		t.Fatalf("unexpected byte offsets: start=%d caret=%d len=%d", startByte, caretByte, len(line))
	}
}

func TestMatchWikilinkCandidatesHeadingsAndCreateFallback(t *testing.T) {
	files := []string{"notes/architecture.md", "daily/2026-12.md"}
	read := func(rel string) ([]byte, error) {
		if rel == "notes/architecture.md" {
			return []byte("---\ntitle: Arch\n---\n# 系统总览\n```md\n# Fake\n```\n## 数据同步架构\n"), nil
		}
		return []byte("# Daily\n"), nil
	}

	headingHits := MatchWikilinkCandidates(files, "arch#同步", read, 10)
	if len(headingHits) != 1 || headingHits[0].Heading != "数据同步架构" || headingHits[0].RelPath != "notes/architecture.md" {
		t.Fatalf("unexpected heading hits: %+v", headingHits)
	}

	createHits := MatchWikilinkCandidates(files, "全新草稿", read, 10)
	if len(createHits) != 1 || !createHits[0].CreateNew || createHits[0].RelPath != "全新草稿.md" {
		t.Fatalf("expected create-new candidate, got %+v", createHits)
	}
}
