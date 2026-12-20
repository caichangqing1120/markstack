package workspace

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func collectSearchHits(t *testing.T, root string, opts SearchOptions, forceRegex bool) ([]SearchHit, SearchSummary) {
	t.Helper()
	var hits []SearchHit
	summary, err := searchWorkspace(context.Background(), root, opts, func(hit SearchHit) bool {
		hits = append(hits, hit)
		return true
	}, forceRegex)
	if err != nil {
		t.Fatalf("searchWorkspace(forceRegex=%v, opts=%+v) error: %v", forceRegex, opts, err)
	}
	return hits, summary
}

func TestH62SearchLiteralFastPathMatchesRegexExactly(t *testing.T) {
	root := t.TempDir()

	files := map[string]string{
		"PureASCII.md": strings.Join([]string{
			"Alpha beta GAMMA delta",
			"Regex meta [a-z].*+?$^()\\|{} literal",
			"0123456789 non-letter prefix -needle- suffix",
			strings.Repeat("x", 180) + "TargetWord" + strings.Repeat("y", 180),
			"",
		}, "\n"),
		"crlf-mixed.md": "\xef\xbb\xbfFirst line alpha\r\nbeta line\nThird ALPHA\r\n\r\n",
		"unicode-fold.md": strings.Join([]string{
			"Turkish dotted \u0130 and dotless \u0131 and ASCII I i",
			"Kelvin sign \u212a (U+212A) vs ASCII K k",
			"Long s \u017f (U+017F) vs ASCII S s and German \u00df vs SS ss",
			"Fullwidth \uff21\uff22\uff23 and CJK 中文混合 Alpha 搜索测试",
			strings.Repeat("甲", 110) + "Kelvin\u212aMatch" + strings.Repeat("乙", 110),
		}, "\r\n"),
		"İndex-\u212a-\u017f.md": "Filename has non-ASCII fold traps.\n",
		"笔记-Alpha.md":            "# 笔记\n\n中英混排 alpha beta.\n",
		"rich-br.mh":             "\xef\xbb\xbf<p>alpha<br>beta</p>\r\n<p>Alpha<br>BETA and alpha<br>beta again</p>\r\n<p>中文<br>beta</p>\r\n<p>\u017f<br>\u212a</p>\r\n",
		"dirty.md":               "disk old content\n",
		"dirty-rich.mh":          "<p>old rich disk</p>\n",
	}

	for rel, body := range files {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	dirtyMDPath := filepath.Join(root, "dirty.md")
	dirtyMDText := "Unsaved buffer line with ALPHA and \u212a\r\nsecond line beta\n"
	dirtyRichPath := filepath.Join(root, "dirty-rich.mh")
	dirtyRichText := "<p>bufferAlpha<br>bufferBeta</p>\n"
	openBufs := map[string]OpenBufferSnapshot{
		dirtyMDPath:   {Text: dirtyMDText, Fingerprint: sha256.Sum256([]byte(dirtyMDText))},
		dirtyRichPath: {Text: dirtyRichText},
	}

	queries := []string{
		"k",
		"s",
		"i",
		"ss",
		"alpha",
		"ALPHA",
		"TargetWord",
		"[a-z].*+?$^()\\|{}",
		"-needle-",
		"0123",
		"\u0130",
		"\u00df",
		"\u212a",
		"\u017f",
		"\uff21",
		"中文",
		"Alpha",
		"alpha\nbeta",
		"ALPHA\nBETA",
		"alpha\r\nbeta",
		"中文\nbeta",
		"s\nk",
		"bufferAlpha\nbufferBeta",
	}

	for _, query := range queries {
		for _, caseSensitive := range []bool{false, true} {
			for _, markdownOnly := range []bool{false, true} {
				opts := SearchOptions{
					Query:         query,
					CaseSensitive: caseSensitive,
					MarkdownOnly:  markdownOnly,
					OpenBuffers:   openBufs,
				}
				fastHits, fastSummary := collectSearchHits(t, root, opts, false)
				regexHits, regexSummary := collectSearchHits(t, root, opts, true)
				if fastSummary != regexSummary {
					t.Fatalf("summary mismatch for q=%q cs=%v mdOnly=%v: fast=%+v regex=%+v",
						query, caseSensitive, markdownOnly, fastSummary, regexSummary)
				}
				if !slices.Equal(fastHits, regexHits) {
					t.Fatalf("hits mismatch for q=%q cs=%v mdOnly=%v:\n fast (%d): %+v\nregex (%d): %+v",
						query, caseSensitive, markdownOnly, len(fastHits), fastHits, len(regexHits), regexHits)
				}
			}
		}
	}

	// Explicit H62 assertions:
	// 1. Plain .md returns 0 body hits for multiline literal queries on both paths.
	for _, ml := range []string{"alpha\nbeta", "alpha\r\nbeta"} {
		fastHits, _ := collectSearchHits(t, root, SearchOptions{Query: ml, MarkdownOnly: true, OpenBuffers: openBufs}, false)
		regexHits, _ := collectSearchHits(t, root, SearchOptions{Query: ml, MarkdownOnly: true, OpenBuffers: openBufs}, true)
		if len(fastHits) != 0 || len(regexHits) != 0 {
			t.Fatalf("multiline literal %q on MarkdownOnly unexpectedly matched: fast=%+v regex=%+v", ml, fastHits, regexHits)
		}
	}

	// 2. .mh <p>alpha<br>beta</p> counterexample MUST match "alpha\nbeta" identically on both paths.
	for _, cs := range []bool{false, true} {
		opts := SearchOptions{Query: "alpha\nbeta", CaseSensitive: cs, OpenBuffers: openBufs}
		fastHits, _ := collectSearchHits(t, root, opts, false)
		regexHits, _ := collectSearchHits(t, root, opts, true)
		if len(fastHits) == 0 {
			t.Fatalf("expected .mh <br> counterexample hits for q=%q cs=%v, got 0", opts.Query, cs)
		}
		for _, h := range fastHits {
			if !h.Rich || h.Relative != "rich-br.mh" {
				t.Fatalf("unexpected non-.mh hit for multiline literal: %+v", h)
			}
			if h.Preview[h.PreviewStart:h.PreviewEnd] == "" {
				t.Fatalf("empty preview highlight slice on .mh <br> hit: %+v", h)
			}
		}
		if !slices.Equal(fastHits, regexHits) {
			t.Fatalf(".mh <br> hits diverged cs=%v:\n fast: %+v\nregex: %+v", cs, fastHits, regexHits)
		}
	}

	// 3. Unicode case-fold traps ("k" matches U+212A Kelvin, "s" matches U+017F long s) in case-insensitive mode.
	kHits, _ := collectSearchHits(t, root, SearchOptions{Query: "k", CaseSensitive: false}, false)
	sawKelvin := false
	for _, h := range kHits {
		if h.Relative == "unicode-fold.md" && h.Line == 2 && strings.Contains(h.Preview, "\u212a") {
			sawKelvin = true
		}
	}
	if !sawKelvin {
		t.Fatalf("case-insensitive ASCII query 'k' missed Kelvin sign U+212A line: hits=%+v", kHits)
	}
}

func TestH62SearchLiteralFastPathCancellationOnLongLine(t *testing.T) {
	root := t.TempDir()
	longLine := strings.Repeat("a", 400<<10) + "NEEDLE" + strings.Repeat("b", 400<<10) + "\n"
	if err := os.WriteFile(filepath.Join(root, "huge.md"), []byte(longLine), 0o644); err != nil {
		t.Fatal(err)
	}

	for _, cs := range []bool{false, true} {
		parent, cancel := context.WithCancel(context.Background())
		ctx := &richSearchCancelContext{Context: parent, cancel: cancel, remaining: 4}
		_, err := Search(ctx, root, SearchOptions{Query: "needle", CaseSensitive: cs}, func(SearchHit) bool {
			return true
		})
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("long line fastpath (cs=%v) err = %v, want context.Canceled", cs, err)
		}
	}
}

func buildASCIISearchBenchmarkCorpusSize(tb testing.TB, root string, fileSize int) int64 {
	tb.Helper()
	var total int64
	for i := range searchBenchmarkFiles {
		folder := fmt.Sprintf("notes/%02d", i%8)
		name := fmt.Sprintf("%02d-note.md", i)
		var b strings.Builder
		fmt.Fprintf(&b, "# Note %02d Architecture Overview\n\n", i)
		if i%5 == 0 {
			b.WriteString("This paragraph contains BenchmarkLiteralNeedle for throughput verification.\n\n")
		}
		for line := 0; b.Len() < fileSize-64; line++ {
			switch line % 4 {
			case 0:
				fmt.Fprintf(&b, "Line %d: pure ASCII prose and technical notes for fast search benchmark.\n", line)
			case 1:
				b.WriteString("- Bullet item with `inline code` and **emphasis** formatting\n")
			case 2:
				b.WriteString("| Column A | Column B |\n| --- | --- |\n| Value 1 | Value 2 |\n")
			default:
				b.WriteString("Regular paragraph text with punctuation, numbers 12345, and symbols.\n")
			}
		}
		body := b.String()
		if len(body) > fileSize {
			body = body[:fileSize]
		} else if len(body) < fileSize {
			body += strings.Repeat("\n", fileSize-len(body))
		}
		p := filepath.Join(root, folder, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			tb.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			tb.Fatal(err)
		}
		total += int64(len(body))
	}
	return total
}

func BenchmarkWorkspaceSearchFastPath(b *testing.B) {
	asciiRoot := b.TempDir()
	asciiTotal := buildASCIISearchBenchmarkCorpusSize(b, asciiRoot, searchBenchmarkFileSize)

	ascii64kRoot := b.TempDir()
	ascii64kTotal := buildASCIISearchBenchmarkCorpusSize(b, ascii64kRoot, 64<<10)

	cjkRoot := b.TempDir()
	_, cjkTotal := buildSearchBenchmarkCorpus(b, cjkRoot)

	cases := []struct {
		name       string
		root       string
		total      int64
		opts       SearchOptions
		forceRegex bool
	}{
		{
			name:  "ascii-4k-ci-fastpath",
			root:  asciiRoot,
			total: asciiTotal,
			opts:  SearchOptions{Query: "benchmarkliteralneedle", CaseSensitive: false},
		},
		{
			name:       "ascii-4k-ci-regex-baseline",
			root:       asciiRoot,
			total:      asciiTotal,
			opts:       SearchOptions{Query: "benchmarkliteralneedle", CaseSensitive: false},
			forceRegex: true,
		},
		{
			name:  "ascii-64k-ci-fastpath",
			root:  ascii64kRoot,
			total: ascii64kTotal,
			opts:  SearchOptions{Query: "benchmarkliteralneedle", CaseSensitive: false},
		},
		{
			name:       "ascii-64k-ci-regex-baseline",
			root:       ascii64kRoot,
			total:      ascii64kTotal,
			opts:       SearchOptions{Query: "benchmarkliteralneedle", CaseSensitive: false},
			forceRegex: true,
		},
		{
			name:  "ascii-64k-cs-fastpath",
			root:  ascii64kRoot,
			total: ascii64kTotal,
			opts:  SearchOptions{Query: "BenchmarkLiteralNeedle", CaseSensitive: true},
		},
		{
			name:  "cjk-4k-cs-fastpath",
			root:  cjkRoot,
			total: cjkTotal,
			opts:  SearchOptions{Query: searchBenchmarkNeedle, CaseSensitive: true},
		},
	}

	for _, tc := range cases {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			b.SetBytes(tc.total)
			b.ResetTimer()
			for range b.N {
				summary, err := searchWorkspace(context.Background(), tc.root, tc.opts, func(SearchHit) bool { return true }, tc.forceRegex)
				if err != nil {
					b.Fatalf("%s: %v", tc.name, err)
				}
				if summary.Emitted == 0 {
					b.Fatalf("%s emitted 0 hits", tc.name)
				}
			}
		})
	}
}
