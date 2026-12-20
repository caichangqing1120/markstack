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
	"sync/atomic"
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

func TestPlanWorkspaceReplaceDocumentEndEOFAnchors(t *testing.T) {
	cases := []struct {
		name  string
		query string
		input string
		want  string
	}{
		{name: "non-multiline-dollar-crlf-trailing", query: `(?-m)$`, input: "甲\r\n", want: "甲\r\n!"},
		{name: "non-multiline-dollar-lf-trailing", query: `(?-m)$`, input: "甲\n", want: "甲\n!"},
		{name: "non-multiline-dollar-no-trailing", query: `(?-m)$`, input: "甲", want: "甲!"},
		{name: "non-multiline-dollar-multiline-crlf", query: `(?-m)$`, input: "甲\r\n乙\r\n", want: "甲\r\n乙\r\n!"},
		{name: "backslash-z-crlf-trailing", query: `\z`, input: "甲\r\n", want: "甲\r\n!"},
		{name: "backslash-z-lf-trailing", query: `\z`, input: "甲\n", want: "甲\n!"},
		{name: "backslash-z-no-trailing", query: `\z`, input: "甲", want: "甲!"},
		{name: "backslash-z-empty", query: `\z`, input: "", want: "!"},
		{name: "multiline-dollar-crlf-trailing", query: `$`, input: "甲\r\n乙\r\n", want: "甲!\r\n乙!\r\n"},
		{name: "multiline-caret-or-z-crlf", query: `(?m)^|\z`, input: "甲\r\n", want: "!甲\r\n!"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			docPath := filepath.Join(root, "doc.md")
			if err := os.WriteFile(docPath, []byte(tc.input), 0o644); err != nil {
				t.Fatal(err)
			}
			plan, err := PlanWorkspaceReplace(context.Background(), root, ReplaceOptions{
				Query:       tc.query,
				Replacement: "!",
				Regex:       true,
			})
			if err != nil {
				t.Fatalf("PlanWorkspaceReplace(%q) err=%v", tc.query, err)
			}
			if len(plan.Files) != 1 {
				t.Fatalf("PlanWorkspaceReplace(%q) files=%d want 1", tc.query, len(plan.Files))
			}
			if got := plan.Files[0].Proposed; got != tc.want {
				t.Fatalf("PlanWorkspaceReplace(%q) on %q:\ngot:  %q\nwant: %q", tc.query, tc.input, got, tc.want)
			}
		})
	}
}

type countdownCancelContext struct {
	context.Context
	done       chan struct{}
	cancelAt   int32
	errCalls   atomic.Int32
	closedOnce atomic.Bool
}

func newCountdownCancelContext(cancelAt int32) *countdownCancelContext {
	return &countdownCancelContext{
		Context:  context.Background(),
		done:     make(chan struct{}),
		cancelAt: cancelAt,
	}
}

func (c *countdownCancelContext) Done() <-chan struct{} {
	return c.done
}

func (c *countdownCancelContext) Err() error {
	if c.errCalls.Add(1) >= c.cancelAt {
		if c.closedOnce.CompareAndSwap(false, true) {
			close(c.done)
		}
		return context.Canceled
	}
	return nil
}

func TestPlanWorkspaceReplaceBoundedScanAndMidScanCancellation(t *testing.T) {
	// 1. Huge dense zero-width matches with small MaxMatches stays bounded and fast.
	root := t.TempDir()
	largeText := strings.Repeat("ab\n", 400000) // ~1.2 MiB
	if err := os.WriteFile(filepath.Join(root, "large.md"), []byte(largeText), 0o644); err != nil {
		t.Fatal(err)
	}
	bounded, err := PlanWorkspaceReplace(context.Background(), root, ReplaceOptions{
		Query:       "z*",
		Replacement: "|",
		Regex:       true,
		MaxMatches:  5,
	})
	if err != nil {
		t.Fatalf("bounded z* replace err=%v", err)
	}
	if len(bounded.Files) != 1 || bounded.TotalMatches != 5 || !bounded.Truncated {
		t.Fatalf("bounded z* summary mismatch: files=%d total=%d truncated=%v", len(bounded.Files), bounded.TotalMatches, bounded.Truncated)
	}
	if len(bounded.Files[0].Patches) != 5 {
		t.Fatalf("bounded z* patch count = %d, want 5", len(bounded.Files[0].Patches))
	}

	// 2. Literal case-sensitive dense matches with small MaxMatches stays bounded.
	litBounded, err := PlanWorkspaceReplace(context.Background(), root, ReplaceOptions{
		Query:         "ab",
		Replacement:   "cd",
		CaseSensitive: true,
		Regex:         false,
		MaxMatches:    7,
	})
	if err != nil {
		t.Fatalf("bounded literal replace err=%v", err)
	}
	if len(litBounded.Files) != 1 || litBounded.TotalMatches != 7 || !litBounded.Truncated {
		t.Fatalf("bounded literal summary mismatch: files=%d total=%d truncated=%v", len(litBounded.Files), litBounded.TotalMatches, litBounded.Truncated)
	}

	// 3. Mid-match cancellation during regex matching (active when entering, cancels in loop).
	midMatchRoot := t.TempDir()
	if err := os.WriteFile(filepath.Join(midMatchRoot, "dense.md"), []byte(strings.Repeat("x", 4096)), 0o644); err != nil {
		t.Fatal(err)
	}
	midCtx := newCountdownCancelContext(8)
	if _, err := PlanWorkspaceReplace(midCtx, midMatchRoot, ReplaceOptions{
		Query:       "x",
		Replacement: "y",
		Regex:       true,
		MaxMatches:  4000,
	}); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled during mid-match regex scan, got %v (errCalls=%d)", err, midCtx.errCalls.Load())
	}

	// 4. Mid-scan cancellation during 0-match regex scan (ctxRuneReader aborts cleanly).
	zeroRoot := t.TempDir()
	if err := os.WriteFile(filepath.Join(zeroRoot, "nomatch.md"), []byte(strings.Repeat("hello world\n", 15000)), 0o644); err != nil {
		t.Fatal(err)
	}
	zeroRegexCtx := newCountdownCancelContext(12)
	if _, err := PlanWorkspaceReplace(zeroRegexCtx, zeroRoot, ReplaceOptions{
		Query:       "NEVER_MATCHES_ANYTHING",
		Replacement: "y",
		Regex:       true,
	}); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled during 0-match regex scan, got %v (errCalls=%d)", err, zeroRegexCtx.errCalls.Load())
	}

	// 5. Mid-scan cancellation during 0-match case-sensitive literal scan.
	zeroLitCtx := newCountdownCancelContext(6)
	if _, err := PlanWorkspaceReplace(zeroLitCtx, zeroRoot, ReplaceOptions{
		Query:         "NEVER_MATCHES_ANYTHING",
		Replacement:   "y",
		CaseSensitive: true,
		Regex:         false,
	}); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled during 0-match literal scan, got %v (errCalls=%d)", err, zeroLitCtx.errCalls.Load())
	}

	// 6. Early match at byte 0 followed by large trailing body cancels INSIDE regex engine (ctxRuneReader).
	earlyRoot := t.TempDir()
	earlyBody := "EARLY_HIT\n" + strings.Repeat("filler text line without target\n", 20000)
	if err := os.WriteFile(filepath.Join(earlyRoot, "early.md"), []byte(earlyBody), 0o644); err != nil {
		t.Fatal(err)
	}
	earlyCtx := newCountdownCancelContext(15)
	if _, err := PlanWorkspaceReplace(earlyCtx, earlyRoot, ReplaceOptions{
		Query:       "EARLY_HIT",
		Replacement: "REPLACED",
		Regex:       true,
	}); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled mid-engine after early match, got %v (errCalls=%d)", err, earlyCtx.errCalls.Load())
	}
	if calls := earlyCtx.errCalls.Load(); calls < 15 || calls > 25 {
		t.Fatalf("expected prompt cancellation inside ctxRuneReader near threshold 15, got errCalls=%d", calls)
	}

	// 7. Excessive caller MaxMatches (1_000_000) is strictly clamped to fixed MaxAllowedReplaceMatches with Truncated=true.
	capRoot := t.TempDir()
	capBody := strings.Repeat("a ", MaxAllowedReplaceMatches+1000)
	if err := os.WriteFile(filepath.Join(capRoot, "huge-matches.md"), []byte(capBody), 0o644); err != nil {
		t.Fatal(err)
	}
	clampedRegex, err := PlanWorkspaceReplace(context.Background(), capRoot, ReplaceOptions{
		Query:       "a",
		Replacement: "b",
		Regex:       true,
		MaxMatches:  1_000_000,
	})
	if err != nil {
		t.Fatalf("clamped regex replace err=%v", err)
	}
	if clampedRegex.TotalMatches != MaxAllowedReplaceMatches || !clampedRegex.Truncated {
		t.Fatalf("excessive regex MaxMatches not clamped: total=%d truncated=%v want=%d/true", clampedRegex.TotalMatches, clampedRegex.Truncated, MaxAllowedReplaceMatches)
	}
	clampedLit, err := PlanWorkspaceReplace(context.Background(), capRoot, ReplaceOptions{
		Query:         "a",
		Replacement:   "b",
		CaseSensitive: true,
		Regex:         false,
		MaxMatches:    1_000_000,
	})
	if err != nil {
		t.Fatalf("clamped literal replace err=%v", err)
	}
	if clampedLit.TotalMatches != MaxAllowedReplaceMatches || !clampedLit.Truncated {
		t.Fatalf("excessive literal MaxMatches not clamped: total=%d truncated=%v want=%d/true", clampedLit.TotalMatches, clampedLit.Truncated, MaxAllowedReplaceMatches)
	}

	// 8. Anchored regexes (^EARLY_HIT|x+Z and \AEARLY_HIT|x+Z) cancel mid-engine AFTER
	//    matching byte 0 when scanning a large single-line tail of repeated 'x'.
	anchorRoot := t.TempDir()
	anchorBody := "EARLY_HIT " + strings.Repeat("x", 512<<10)
	if err := os.WriteFile(filepath.Join(anchorRoot, "anchored.md"), []byte(anchorBody), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name  string
		query string
	}{
		{name: "line-anchor-mid-engine-cancel", query: `^EARLY_HIT|x+Z`},
		{name: "doc-start-anchor-mid-engine-cancel", query: `\AEARLY_HIT|x+Z`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cctx := newCountdownCancelContext(15)
			if _, err := PlanWorkspaceReplace(cctx, anchorRoot, ReplaceOptions{
				Query:       tc.query,
				Replacement: "DONE",
				Regex:       true,
			}); !errors.Is(err, context.Canceled) {
				t.Fatalf("%s: expected context.Canceled mid-engine, got %v (errCalls=%d)", tc.name, err, cctx.errCalls.Load())
			}
			if calls := cctx.errCalls.Load(); calls < 15 || calls > 25 {
				t.Fatalf("%s: expected prompt cancellation inside ctxRuneReader near threshold 15, got errCalls=%d", tc.name, calls)
			}
		})
	}

	// 9. Exact semantics for \b, \B, ^, $, \A, \z, (?-m)$, and named captures ${name} after pos > 0.
	semCases := []struct {
		name        string
		query       string
		replacement string
		input       string
		want        string
	}{
		{name: "word-boundary", query: `\bfoo\b`, replacement: "BAR", input: "foobar foo _foo foo_ foo\nfoo", want: "foobar BAR _foo foo_ BAR\nBAR"},
		{name: "non-word-boundary", query: `\Bfoo\B`, replacement: "X", input: "afoob foo xfooy", want: "aXb foo xXy"},
		{name: "doc-start-A-only-once", query: `\Afoo`, replacement: "TOP", input: "foo\nfoo\nfoo", want: "TOP\nfoo\nfoo"},
		{name: "doc-start-A-with-alt", query: `\Afoo|bar`, replacement: "[$0]", input: "foo\nfoo bar\nbar", want: "[foo]\nfoo [bar]\n[bar]"},
		{name: "anchored-named-capture", query: `^# (?P<title>.+)$`, replacement: "## ${title}", input: "# 第一章\r\n正文\r\n# 第二章\r\n", want: "## 第一章\r\n正文\r\n## 第二章\r\n"},
		{name: "multiline-anchored-capture", query: `(?s)^BEGIN (?P<id>\d+)\n(?P<body>.*?)\nEND$`, replacement: "[${id}:${body}]", input: "BEGIN 1\r\na\r\nb\r\nEND\r\nBEGIN 2\r\nc\r\nEND\r\n", want: "[1:a\r\nb]\r\n[2:c]\r\n"},
	}
	for _, tc := range semCases {
		t.Run(tc.name, func(t *testing.T) {
			sroot := t.TempDir()
			if err := os.WriteFile(filepath.Join(sroot, "sem.md"), []byte(tc.input), 0o644); err != nil {
				t.Fatal(err)
			}
			plan, err := PlanWorkspaceReplace(context.Background(), sroot, ReplaceOptions{
				Query:       tc.query,
				Replacement: tc.replacement,
				Regex:       true,
			})
			if err != nil {
				t.Fatalf("%s err=%v", tc.name, err)
			}
			if len(plan.Files) != 1 || plan.Files[0].Proposed != tc.want {
				got := ""
				if len(plan.Files) == 1 {
					got = plan.Files[0].Proposed
				}
				t.Fatalf("%s mismatch:\ngot:  %q\nwant: %q", tc.name, got, tc.want)
			}
		})
	}
}
