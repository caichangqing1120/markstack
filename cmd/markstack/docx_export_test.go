package main

import (
	"archive/zip"
	"bytes"
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/vivaui/viva/app"

	"markstack/internal/publication"
)

func assertDOCXFooterPageNumbers(t *testing.T, archive fs.FS, expectFootnotes bool) {
	t.Helper()
	footer, err := fs.ReadFile(archive, "word/footer1.xml")
	if err != nil {
		t.Fatalf("missing word/footer1.xml: %v", err)
	}
	if !bytes.Contains(footer, []byte("PAGE")) || !bytes.Contains(footer, []byte("NUMPAGES")) {
		t.Fatalf("word/footer1.xml missing PAGE/NUMPAGES fields: %s", footer)
	}
	docXML, err := fs.ReadFile(archive, "word/document.xml")
	if err != nil {
		t.Fatalf("missing word/document.xml: %v", err)
	}
	footerRefIdx := bytes.Index(docXML, []byte("<w:footerReference"))
	pgSzIdx := bytes.Index(docXML, []byte("<w:pgSz"))
	if footerRefIdx < 0 || pgSzIdx < 0 || footerRefIdx >= pgSzIdx {
		t.Fatalf("expected <w:footerReference before <w:pgSz in word/document.xml (footerRef=%d pgSz=%d)", footerRefIdx, pgSzIdx)
	}
	if expectFootnotes {
		footnotes, err := fs.ReadFile(archive, "word/footnotes.xml")
		if err != nil {
			t.Fatalf("missing word/footnotes.xml: %v", err)
		}
		if !bytes.Contains(footnotes, []byte(`w:type="separator"`)) || !bytes.Contains(footnotes, []byte(`w:type="continuationSeparator"`)) {
			t.Fatalf("word/footnotes.xml missing required separators: %s", footnotes)
		}
		if !bytes.Contains(docXML, []byte("<w:footnoteReference")) {
			t.Fatalf("word/document.xml missing <w:footnoteReference")
		}
	}
}

func TestDOCXExportWithPickerEmbedsLocalAsset(t *testing.T) {
	for _, fixture := range []struct{ extension, draft string }{
		{"md", "## 草稿\n\n![照片](<./assets/本地 图片.png>)\n"},
		{"mh", `<h2>草稿</h2><p><img src="./assets/本地 图片.png" alt="照片"></p>`},
	} {
		t.Run(fixture.extension, func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, "note."+fixture.extension)
			original := []byte("\xef\xbb\xbfOriginal\r\n")
			if err := os.WriteFile(path, original, 0644); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(filepath.Join(root, "assets"), 0755); err != nil {
				t.Fatal(err)
			}
			image := imagePNG(t, 8, 4)
			if err := os.WriteFile(filepath.Join(root, "assets", "本地 图片.png"), image, 0644); err != nil {
				t.Fatal(err)
			}
			state, driver := testDriver(t)
			if !state.openFile(path) {
				t.Fatal(state.message)
			}
			document := state.session.Current()
			document.Replace(fixture.draft)
			target := filepath.Join(root, "output.docx")
			state.exportDOCXWithPicker(func(options app.SaveFileOptions) (string, error) {
				if options.SuggestedName != "note.docx" || options.DefaultExtension != "docx" {
					t.Fatalf("picker options=%+v", options)
				}
				return target, nil
			})
			waitForDirectExport(t, state, driver)
			archive, err := zip.OpenReader(target)
			if err != nil {
				t.Fatalf("open export: %v, status=%q", err, state.message)
			}
			defer archive.Close()
			body, err := fs.ReadFile(archive, "word/document.xml")
			if err != nil || !bytes.Contains(body, []byte("草稿")) || !bytes.Contains(body, []byte(`w:val="Heading2"`)) {
				t.Fatalf("DOCX did not render the committed draft: %s, %v", body, err)
			}
			if embedded, err := fs.ReadFile(archive, "word/media/image1.png"); err != nil || !bytes.Equal(image, embedded) {
				t.Fatalf("DOCX did not embed the workspace asset: %v", err)
			}
			assertDOCXFooterPageNumbers(t, archive, false)
			if stored, err := os.ReadFile(path); err != nil || !bytes.Equal(stored, original) || !document.Dirty() {
				t.Fatalf("export changed the source or dirty state: %v", err)
			}
		})
	}
}

func TestDOCXExportWithPickerIncludesFooterPageNumbersAndFootnotes(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "footnotes.md")
	if err := os.WriteFile(path, []byte("# 初始\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	state, driver := testDriver(t)
	defer state.shutdownBackground()
	if !state.openFile(path) {
		t.Fatal(state.message)
	}
	state.session.Current().Replace("# 页脚与脚注测试\n\n正文引用脚注[^1]。\n\n[^1]: 这是原生 Word 页底脚注。\n")
	target := filepath.Join(root, "footnotes.docx")
	state.exportDOCXWithPicker(func(app.SaveFileOptions) (string, error) {
		return target, nil
	})
	waitForDirectExport(t, state, driver)
	archive, err := zip.OpenReader(target)
	if err != nil {
		t.Fatalf("open exported DOCX: %v (status=%q)", err, state.message)
	}
	defer archive.Close()
	assertDOCXFooterPageNumbers(t, archive, true)
}

func TestPublicationDOCXRenderIncludesFooterPageNumbersAndFootnotes(t *testing.T) {
	state, _ := testDriver(t)
	defer state.shutdownBackground()
	state.session.Current().Replace("# 出版预览 DOCX\n\n含脚注引用[^fn1]。\n\n[^fn1]: 出版预览脚注内容。\n")
	opts := publication.DefaultSettings(state.preferences)
	opts.Target = publication.DOCX
	req, err := newPublicationRequest(state, opts, false)
	if err != nil {
		t.Fatal(err)
	}
	res, err := req.Render(context.Background())
	if err != nil {
		t.Fatalf("publication DOCX render failed: %v", err)
	}
	archive, err := zip.NewReader(bytes.NewReader(res.Data), int64(len(res.Data)))
	if err != nil {
		t.Fatalf("open rendered DOCX bytes: %v", err)
	}
	assertDOCXFooterPageNumbers(t, archive, true)
}

func TestManuscriptBinderDOCXExportIncludesFooterPageNumbers(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "01-intro.md"), []byte("# 第一章\n\n合订正文[^1]。\n\n[^1]: 合订脚注。\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	state, _ := testDriver(t)
	defer state.shutdownBackground()
	state.session.Root = root
	state.openManuscriptBinderModal()
	target := filepath.Join(t.TempDir(), "compiled-book.docx")
	if err := state.exportManuscriptWithPicker(true, func(app.SaveFileOptions) (string, error) {
		return target, nil
	}); err != nil {
		t.Fatalf("exportManuscriptWithPicker(DOCX) failed: %v", err)
	}
	archive, err := zip.OpenReader(target)
	if err != nil {
		t.Fatalf("open compiled DOCX: %v", err)
	}
	defer archive.Close()
	assertDOCXFooterPageNumbers(t, archive, true)
}
