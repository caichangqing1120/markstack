package corpus

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/vivaui/viva/text"

	_ "markstack/cmd/markstack/editoradapter"
	"markstack/internal/editorcore"
	"markstack/internal/exportdocx"
	"markstack/internal/exporthtml"
	"markstack/internal/exportpdf"
	"markstack/internal/markdownedit"
	"markstack/internal/markdownsyntax"
	"markstack/internal/session"
)

func TestGoldenCorpusDistributionAndSize(t *testing.T) {
	docs := Load300()
	if len(docs) != 300 {
		t.Fatalf("corpus length = %d, want 300", len(docs))
	}
	counts := map[string]int{}
	totalBytes := 0
	for _, d := range docs {
		counts[d.Lang]++
		totalBytes += len(d.Raw)
	}
	if counts["zh"] < 150 || counts["en"] < 90 || counts["bi"] < 60 {
		t.Fatalf("unexpected language share: %+v", counts)
	}
	if totalBytes > 5<<20 {
		t.Fatalf("corpus totalBytes = %d exceeds 5 MiB cap", totalBytes)
	}
}

func TestGoldenCorpusByteIdenticalRoundTripAndUndo(t *testing.T) {
	docs := Load300()
	tmpDir := t.TempDir()
	for _, d := range docs {
		path := filepath.Join(tmpDir, d.Name)
		if err := os.WriteFile(path, d.Raw, 0o644); err != nil {
			t.Fatal(err)
		}
		sess := session.New()
		if _, err := sess.Open(path); err != nil {
			t.Fatalf("%s: open: %v", d.Name, err)
		}
		cur := sess.Current()

		// 1. Unmodified save preserves 100% of bytes (including UTF-8 BOM & CRLF).
		if err := sess.Save(sess.Active, ""); err != nil {
			t.Fatalf("%s: unmodified save: %v", d.Name, err)
		}
		saved, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(saved, d.Raw) {
			t.Fatalf("%s: byte drift on unmodified save (got %d bytes, want %d)", d.Name, len(saved), len(d.Raw))
		}

		// 2. Parse & editorcore analysis never panic.
		src := cur.Text()
		_ = markdownedit.Parse([]byte(src))
		ym, _, hasFM := editorcore.SplitFrontMatter(src)
		if hasFM {
			_ = editorcore.ParseFrontMatterFields(ym)
		}
		_ = editorcore.CountStats(src)

		// 3. Scripted patch edits + undo-all return 100% exact bytes!
		endByte := len(src)
		endRune := utf8.RuneCountInString(src)
		insert := " [edit]"
		if err := cur.ApplyPatches(
			[]session.Patch{{Start: endByte, End: endByte, Text: insert}},
			text.Range{Start: endRune, End: endRune},
			text.Range{Start: endRune + utf8.RuneCountInString(insert), End: endRune + utf8.RuneCountInString(insert)},
		); err != nil {
			t.Fatalf("%s: ApplyPatches insert: %v", d.Name, err)
		}
		cur.Editor.Undo()
		if cur.Text() != src {
			t.Fatalf("%s: undo did not restore original bytes", d.Name)
		}
		if err := sess.Save(sess.Active, ""); err != nil {
			t.Fatalf("%s: post-undo save: %v", d.Name, err)
		}
		afterUndo, _ := os.ReadFile(path)
		if !bytes.Equal(afterUndo, d.Raw) {
			t.Fatalf("%s: disk bytes drifted after edit+undo+save", d.Name)
		}
	}
}

func TestGoldenCorpusExportsHTMLDOCXPDF(t *testing.T) {
	docs := Load300()
	noImage := func(string) ([]byte, error) { return nil, os.ErrNotExist }

	// All 300 documents export cleanly to HTML.
	for _, d := range docs {
		htmlOut, err := exporthtml.RenderMarkdown(d.Raw, noImage)
		if err != nil || len(htmlOut) == 0 {
			t.Fatalf("%s: HTML export failed: err=%v len=%d", d.Name, err, len(htmlOut))
		}
	}

	// 30 representative documents export valid OOXML DOCX archives.
	for i := 0; i < len(docs); i += 10 {
		d := docs[i]
		docxBytes, err := exportdocx.RenderMarkdown(d.Raw, noImage)
		if err != nil || len(docxBytes) < 100 {
			t.Fatalf("%s: DOCX export failed: err=%v len=%d", d.Name, err, len(docxBytes))
		}
		if _, err := zip.NewReader(bytes.NewReader(docxBytes), int64(len(docxBytes))); err != nil {
			t.Fatalf("%s: invalid DOCX zip: %v", d.Name, err)
		}
	}

	// 15 representative documents (covering zh/en/bi) export valid PDFs.
	font, err := exportpdf.BundledFont()
	if err != nil {
		t.Fatalf("BundledFont: %v", err)
	}
	for i := 0; i < len(docs); i += 20 {
		d := docs[i]
		pdfBytes, err := exportpdf.RenderMarkdown(d.Raw, noImage, font)
		if err != nil {
			t.Fatalf("%s: PDF export failed: %v", d.Name, err)
		}
		if !bytes.HasPrefix(pdfBytes, []byte("%PDF-")) || !bytes.Contains(pdfBytes, []byte("%%EOF")) {
			t.Fatalf("%s: malformed PDF header/trailer", d.Name)
		}
	}
}

func FuzzApplyPatches(f *testing.F) {
	f.Add("尾", len("尾"), len("尾"), "追加")
	f.Add("0", 56, 0, "")
	for _, d := range Load300()[:12] {
		f.Add(string(d.Raw), 0, 0, "hello 世界\n")
	}
	f.Fuzz(func(t *testing.T, src string, start, end int, insert string) {
		if !utf8.ValidString(src) || !utf8.ValidString(insert) || len(src) > 16<<10 || len(insert) > 1024 {
			return
		}
		sess := session.New()
		cur := sess.Current()
		cur.ResetCleanContent("fuzz.md", src)
		if start < 0 {
			start = 0
		}
		if start > len(src) {
			start = len(src)
		}
		for start > 0 && start < len(src) && !utf8.RuneStart(src[start]) {
			start--
		}
		if end < start {
			end = start
		}
		if end > len(src) {
			end = len(src)
		}
		for end < len(src) && !utf8.RuneStart(src[end]) {
			end++
		}
		sr := utf8.RuneCountInString(src[:start])
		er := utf8.RuneCountInString(src[:end])
		nr := sr + utf8.RuneCountInString(insert)
		if err := cur.ApplyPatches([]session.Patch{{Start: start, End: end, Text: insert}}, text.Range{Start: sr, End: er}, text.Range{Start: nr, End: nr}); err != nil {
			return
		}
		want := src[:start] + insert + src[end:]
		if cur.Text() != want {
			t.Fatalf("patch mismatch")
		}
		cur.Editor.Undo()
		if cur.Text() != src {
			t.Fatalf("undo mismatch")
		}
	})
}

func FuzzHTMLBlocks(f *testing.F) {
	f.Add(`<details open><summary>Hi</summary>Body</details>`)
	f.Add(`<table><tr><td onclick="alert(1)">x</td></tr></table>`)
	f.Add(`<img src="javascript:alert(1)" width="200">`)
	f.Add(`<div align="center">hello</div>`)
	f.Fuzz(func(t *testing.T, raw string) {
		if len(raw) > 8<<10 {
			return
		}
		_, _, _, _ = markdownsyntax.ParseDetailsBlock(raw)
		_ = markdownsyntax.IsSafeHTMLTableBlock(raw)
		_, _, _ = markdownsyntax.ParseAlignedHTMLBlock(raw)
		_, _, _ = markdownsyntax.ParseSingleLineTransclusion(raw)
		src, _, _, _, _, ok := markdownsyntax.ParseHTMLImgBlock(raw)
		if ok && strings.HasPrefix(strings.ToLower(strings.TrimSpace(src)), "javascript:") {
			t.Fatalf("unsafe javascript: img src accepted: %q", src)
		}
		_, _ = markdownsyntax.NormalizeSafeCSSColor(raw)
	})
}

func FuzzFrontMatter(f *testing.F) {
	f.Add("---\ntitle: test\npublished: true\n---\nbody")
	f.Add("\xef\xbb\xbf---\r\na: 1\r\n...\r\nrest")
	f.Fuzz(func(t *testing.T, raw string) {
		if len(raw) > 8<<10 {
			return
		}
		ym, _, ok := editorcore.SplitFrontMatter(raw)
		if ok {
			_ = editorcore.ParseFrontMatterFields(ym)
		}
	})
}

func FuzzCSV(f *testing.F) {
	f.Add("a,b,c\n1,\"2,3\",4\n")
	f.Add("col1\tcol2\r\n中文\t\"quote\"\"here\"\r\n")
	f.Fuzz(func(t *testing.T, raw string) {
		if len(raw) > 8<<10 {
			return
		}
		r := csv.NewReader(strings.NewReader(raw))
		r.FieldsPerRecord = -1
		r.LazyQuotes = true
		_, _ = r.ReadAll()
	})
}
