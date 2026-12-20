package workspace

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestH44PlanWorkspaceReplaceRegexLiteralZeroWidthAndProtections(t *testing.T) {
	root := t.TempDir()
	dirtyPath := filepath.Join(root, "dirty.md")
	bomCRLFPath := filepath.Join(root, "win.md")
	richPath := filepath.Join(root, "rich.mh")
	plainPath := filepath.Join(root, "notes.txt")
	binPath := filepath.Join(root, "binary.txt")

	if err := os.WriteFile(dirtyPath, []byte("disk old foo0\n"), 0644); err != nil {
		t.Fatal(err)
	}
	bomCRLF := []byte("\xef\xbb\xbf# 标题\r\nfoo99 and foo100\r\n")
	if err := os.WriteFile(bomCRLFPath, bomCRLF, 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(richPath, []byte("<p>foo77</p>\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(plainPath, []byte("plain foo5\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(binPath, []byte{'f', 'o', 'o', '1', 0}, 0644); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "outside.md")
	if err := os.WriteFile(outside, []byte("foo88\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "linked.md")); err != nil {
		t.Fatal(err)
	}

	dirtyBuf := "draft foo12 & foo34\n"
	dirtyFP := sha256.Sum256([]byte(dirtyBuf))

	// 1. Regex capture expansion ($1, $0, $$) + OpenBuffers + BOM/CRLF + .mh skip.
	plan, err := PlanWorkspaceReplace(context.Background(), root, ReplaceOptions{
		Query:       `foo(\d+)`,
		Replacement: `bar_$1`,
		Regex:       true,
		OpenBuffers: map[string]OpenBufferSnapshot{
			dirtyPath: {Text: dirtyBuf, Fingerprint: dirtyFP},
		},
	})
	if err != nil {
		t.Fatalf("PlanWorkspaceReplace regex err=%v", err)
	}
	if plan.SkippedRichHTML != 1 {
		t.Fatalf("SkippedRichHTML=%d want 1", plan.SkippedRichHTML)
	}
	if len(plan.Files) != 3 || plan.TotalMatches != 5 || plan.Truncated {
		t.Fatalf("unexpected plan summary: files=%d total=%d truncated=%v", len(plan.Files), plan.TotalMatches, plan.Truncated)
	}

	byRel := make(map[string]ReplaceFilePlan, len(plan.Files))
	for _, f := range plan.Files {
		byRel[f.RelSlash] = f
	}
	if _, hasRich := byRel["rich.mh"]; hasRich {
		t.Fatal(".mh file must be skipped by PlanWorkspaceReplace")
	}
	if _, hasLink := byRel["linked.md"]; hasLink {
		t.Fatal("symlink file must be skipped by PlanWorkspaceReplace")
	}
	df := byRel["dirty.md"]
	if !df.FromBuffer || df.Fingerprint != dirtyFP || df.Proposed != "draft bar_12 & bar_34\n" || df.Matches != 2 {
		t.Fatalf("dirty file plan mismatch: %+v", df)
	}
	wf := byRel["win.md"]
	if wf.FromBuffer || wf.Fingerprint != sha256.Sum256(bomCRLF) || wf.Proposed != "# 标题\r\nbar_99 and bar_100\r\n" {
		t.Fatalf("win.md plan mismatch: %+v", wf)
	}
	// Verify EncodePatches preserves exact UTF-8 BOM + CRLF bytes on closed file.
	snap, err := LoadWorkspaceDocument(root, "win.md")
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := snap.EncodePatches(wf.Patches)
	if err != nil {
		t.Fatal(err)
	}
	wantEncoded := []byte("\xef\xbb\xbf# 标题\r\nbar_99 and bar_100\r\n")
	if !bytes.Equal(encoded, wantEncoded) {
		t.Fatalf("encoded BOM+CRLF mismatch: got=%x want=%x", encoded, wantEncoded)
	}

	// 2. Named capture group + $$ literal dollar.
	namedPlan, err := PlanWorkspaceReplace(context.Background(), root, ReplaceOptions{
		Query:        `foo(?P<id>\d+)`,
		Replacement:  `$$${id}($0)`,
		Regex:        true,
		MarkdownOnly: true,
		OpenBuffers: map[string]OpenBufferSnapshot{
			dirtyPath: {Text: dirtyBuf, Fingerprint: dirtyFP},
		},
	})
	if err != nil {
		t.Fatalf("named capture err=%v", err)
	}
	if len(namedPlan.Files) != 2 {
		t.Fatalf("MarkdownOnly expected 2 files, got %d", len(namedPlan.Files))
	}
	for _, f := range namedPlan.Files {
		if f.RelSlash == "dirty.md" && f.Proposed != "draft $12(foo12) & $34(foo34)\n" {
			t.Fatalf("named capture proposed=%q", f.Proposed)
		}
	}

	// 3. Literal (non-regex) mode MUST NOT expand $1.
	litPlan, err := PlanWorkspaceReplace(context.Background(), root, ReplaceOptions{
		Query:       "foo12",
		Replacement: "bar_$1",
		Regex:       false,
		OpenBuffers: map[string]OpenBufferSnapshot{
			dirtyPath: {Text: dirtyBuf, Fingerprint: dirtyFP},
		},
	})
	if err != nil {
		t.Fatalf("literal replace err=%v", err)
	}
	if len(litPlan.Files) != 1 || litPlan.Files[0].Proposed != "draft bar_$1 & foo34\n" {
		t.Fatalf("literal $1 expanded unexpectedly: %+v", litPlan.Files)
	}

	// 4. Zero-width regex patterns must advance safely by UTF-8 rune without infinite loops.
	zwRoot := t.TempDir()
	zwPath := filepath.Join(zwRoot, "zw.md")
	if err := os.WriteFile(zwPath, []byte("中文a\n第二行\n"), 0644); err != nil {
		t.Fatal(err)
	}
	zwAnchor, err := PlanWorkspaceReplace(context.Background(), zwRoot, ReplaceOptions{
		Query:       "^",
		Replacement: "> ",
		Regex:       true,
	})
	if err != nil {
		t.Fatalf("zero-width ^ err=%v", err)
	}
	if len(zwAnchor.Files) != 1 || zwAnchor.Files[0].Proposed != "> 中文a\n> 第二行\n" {
		t.Fatalf("zero-width ^ proposed=%+v", zwAnchor.Files)
	}
	zwStar, err := PlanWorkspaceReplace(context.Background(), zwRoot, ReplaceOptions{
		Query:       "z*",
		Replacement: "|",
		Regex:       true,
	})
	if err != nil {
		t.Fatalf("zero-width z* err=%v", err)
	}
	if len(zwStar.Files) != 1 || !strings.Contains(zwStar.Files[0].Proposed, "|中|文|a|") {
		t.Fatalf("zero-width z* proposed=%q", zwStar.Files[0].Proposed)
	}
}

func TestPlanWorkspaceReplaceCapsAndCancellation(t *testing.T) {
	root := t.TempDir()
	for i := range 5 {
		body := strings.Repeat("token ", 4) + "\n"
		if err := os.WriteFile(filepath.Join(root, fmt.Sprintf("f%d.md", i)), []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
	}

	// MaxFiles cap
	byFiles, err := PlanWorkspaceReplace(context.Background(), root, ReplaceOptions{
		Query:       "token",
		Replacement: "next",
		MaxFiles:    2,
	})
	if err != nil {
		t.Fatalf("MaxFiles err=%v", err)
	}
	if len(byFiles.Files) != 2 || !byFiles.Truncated {
		t.Fatalf("MaxFiles cap failed: files=%d truncated=%v", len(byFiles.Files), byFiles.Truncated)
	}

	// MaxMatches cap
	byMatches, err := PlanWorkspaceReplace(context.Background(), root, ReplaceOptions{
		Query:       "token",
		Replacement: "next",
		MaxMatches:  5,
	})
	if err != nil {
		t.Fatalf("MaxMatches err=%v", err)
	}
	if byMatches.TotalMatches != 5 || !byMatches.Truncated {
		t.Fatalf("MaxMatches cap failed: total=%d truncated=%v", byMatches.TotalMatches, byMatches.Truncated)
	}

	// Context cancellation
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := PlanWorkspaceReplace(ctx, root, ReplaceOptions{Query: "token", Replacement: "next"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled replace err=%v want context.Canceled", err)
	}

	// Invalid regex & NUL rejection
	if _, err := PlanWorkspaceReplace(context.Background(), root, ReplaceOptions{Query: "[", Replacement: "x", Regex: true}); err == nil {
		t.Fatal("expected error for invalid regex")
	}
	if _, err := PlanWorkspaceReplace(context.Background(), root, ReplaceOptions{Query: "token", Replacement: "bad\x00val"}); err == nil {
		t.Fatal("expected error for NUL byte replacement")
	}
}

func TestPlanWorkspaceReplaceMultilineRegexCRLFAndZeroWidth(t *testing.T) {
	// 1. Multiline dotall (?s)foo.*bar across LF and CRLF files.
	root := t.TempDir()
	lfPath := filepath.Join(root, "lf.md")
	crlfPath := filepath.Join(root, "crlf.md")
	if err := os.WriteFile(lfPath, []byte("header\nfoo\nbar\ntail\n"), 0644); err != nil {
		t.Fatal(err)
	}
	crlfRaw := []byte("\xef\xbb\xbfheader\r\nfoo\r\n中文中间\r\nbar\r\ntail\r\n")
	if err := os.WriteFile(crlfPath, crlfRaw, 0644); err != nil {
		t.Fatal(err)
	}

	dotallPlan, err := PlanWorkspaceReplace(context.Background(), root, ReplaceOptions{
		Query:       `(?s)foo.*bar`,
		Replacement: "REPLACED",
		Regex:       true,
	})
	if err != nil {
		t.Fatalf("multiline dotall replace err=%v", err)
	}
	if len(dotallPlan.Files) != 2 || dotallPlan.TotalMatches != 2 {
		t.Fatalf("multiline dotall plan mismatch: files=%d total=%d", len(dotallPlan.Files), dotallPlan.TotalMatches)
	}
	byRel := make(map[string]ReplaceFilePlan, len(dotallPlan.Files))
	for _, f := range dotallPlan.Files {
		byRel[f.RelSlash] = f
	}
	if got := byRel["lf.md"].Proposed; got != "header\nREPLACED\ntail\n" {
		t.Fatalf("lf.md dotall proposed=%q", got)
	}
	if got := byRel["crlf.md"].Proposed; got != "header\r\nREPLACED\r\ntail\r\n" {
		t.Fatalf("crlf.md dotall proposed=%q", got)
	}

	// 2. Multiline capture group $1 spanning newlines + CRLF/BOM byte-exact preservation.
	capRoot := t.TempDir()
	capPath := filepath.Join(capRoot, "block.md")
	capRaw := []byte("\xef\xbb\xbfbegin\r\n第一行\r\n第二行\r\nend\r\n")
	if err := os.WriteFile(capPath, capRaw, 0644); err != nil {
		t.Fatal(err)
	}
	capPlan, err := PlanWorkspaceReplace(context.Background(), capRoot, ReplaceOptions{
		Query:       `(?s)begin\n(.*?)\nend`,
		Replacement: "START\n$1\nDONE",
		Regex:       true,
	})
	if err != nil {
		t.Fatalf("multiline capture replace err=%v", err)
	}
	if len(capPlan.Files) != 1 || capPlan.Files[0].Matches != 1 {
		t.Fatalf("multiline capture plan mismatch: %+v", capPlan)
	}
	wantProposed := "START\r\n第一行\r\n第二行\r\nDONE\r\n"
	if capPlan.Files[0].Proposed != wantProposed {
		t.Fatalf("multiline capture proposed=%q want=%q", capPlan.Files[0].Proposed, wantProposed)
	}
	snap, err := LoadWorkspaceDocument(capRoot, "block.md")
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := snap.EncodePatches(capPlan.Files[0].Patches)
	if err != nil {
		t.Fatal(err)
	}
	wantEncoded := append([]byte("\xef\xbb\xbf"), []byte(wantProposed)...)
	if !bytes.Equal(encoded, wantEncoded) {
		t.Fatalf("multiline capture BOM+CRLF mismatch:\ngot:  %x\nwant: %x", encoded, wantEncoded)
	}

	// 3. Zero-width regex patterns on CRLF + multi-byte UTF-8: no infinite loop, no CRLF split, valid UTF-8.
	zwRoot := t.TempDir()
	zwPath := filepath.Join(zwRoot, "win-zw.md")
	zwRaw := []byte("中文a\r\n第二行\r\n")
	if err := os.WriteFile(zwPath, zwRaw, 0644); err != nil {
		t.Fatal(err)
	}
	anchorPlan, err := PlanWorkspaceReplace(context.Background(), zwRoot, ReplaceOptions{
		Query:       "^",
		Replacement: "> ",
		Regex:       true,
	})
	if err != nil {
		t.Fatalf("CRLF ^ err=%v", err)
	}
	if len(anchorPlan.Files) != 1 || anchorPlan.Files[0].Proposed != "> 中文a\r\n> 第二行\r\n" {
		t.Fatalf("CRLF ^ proposed=%q", anchorPlan.Files[0].Proposed)
	}
	endPlan, err := PlanWorkspaceReplace(context.Background(), zwRoot, ReplaceOptions{
		Query:       "$",
		Replacement: "!",
		Regex:       true,
	})
	if err != nil {
		t.Fatalf("CRLF $ err=%v", err)
	}
	if len(endPlan.Files) != 1 || endPlan.Files[0].Proposed != "中文a!\r\n第二行!\r\n" {
		t.Fatalf("CRLF $ proposed=%q", endPlan.Files[0].Proposed)
	}
	starPlan, err := PlanWorkspaceReplace(context.Background(), zwRoot, ReplaceOptions{
		Query:       "z*",
		Replacement: "|",
		Regex:       true,
	})
	if err != nil {
		t.Fatalf("CRLF z* err=%v", err)
	}
	if len(starPlan.Files) != 1 {
		t.Fatalf("CRLF z* expected 1 file, got %d", len(starPlan.Files))
	}
	starOut := starPlan.Files[0].Proposed
	if !utf8.ValidString(starOut) || strings.Contains(starOut, "\r|") || !strings.Contains(starOut, "|中|文|a|\r\n|第|二|行|\r\n") {
		t.Fatalf("CRLF z* produced invalid UTF-8 or split CRLF: %q", starOut)
	}
}
