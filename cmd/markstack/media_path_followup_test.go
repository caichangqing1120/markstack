package main

import (
	"bytes"
	"markstack/internal/exportdocx"
	"markstack/internal/exporthtml"
	"markstack/internal/exportpdf"
	"markstack/internal/exportpng"
	"markstack/internal/markdownmedia"
	"os"
	"path/filepath"
	"testing"
)

func TestVaultParentImageExportAndEncodedPreview(t *testing.T) {
	state := syncSafetyModel(t)
	if err := os.MkdirAll(filepath.Join(state.session.Root, "docs"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(state.session.Root, "assets"), 0700); err != nil {
		t.Fatal(err)
	}
	data := imagePNG(t, 2, 2)
	asset := filepath.Join(state.session.Root, "assets", "中文 space.png")
	if err := os.WriteFile(asset, data, 0600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(state.session.Root, "docs", "note.md")
	if err := os.WriteFile(path, []byte("![image](<../assets/中文 space.png>)"), 0600); err != nil {
		t.Fatal(err)
	}
	doc, err := state.session.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, destination := range []string{"%2e%2e/assets/%E4%B8%AD%E6%96%87%20space.png", "assets/%2e%2e/%2e%2e/assets/%E4%B8%AD%E6%96%87%20space.png"} {
		if _, _, err := readDocumentOrVaultAssetWithPath(state, doc, destination); err == nil {
			t.Fatalf("decoded traversal reached an existing vault image: %s", destination)
		}
	}
	for _, source := range []string{doc.Text(), "![image](../assets/%E4%B8%AD%E6%96%87%20space.png)"} {
		refs := markdownmedia.ImageReferences([]byte(source))
		got, _, err := readDocumentOrVaultAssetWithPath(state, doc, refs[0].Destination)
		if err != nil || !bytes.Equal(got, data) {
			t.Errorf("preview %q: %v", source, err)
		}
		projected, load, err := prepareExportMedia(state, doc, []byte(source))
		if err != nil {
			t.Fatal(err)
		}
		checkAllMediaFormats(t, projected, load, data)
		if bitmap, ok := previewImageBitmap(state, doc, refs[0].Destination); !ok || bitmap.Width != 2 {
			t.Errorf("preview bitmap missing for %q", source)
		}
	}
}

func TestSingleFileDotEncodedPreviewAndTraversal(t *testing.T) {
	state := syncSafetyModel(t)
	path := filepath.Join(state.session.Root, "note.md")
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(state.session.Root, "assets"), 0700); err != nil {
		t.Fatal(err)
	}
	data := imagePNG(t, 2, 2)
	if err := os.WriteFile(filepath.Join(state.session.Root, "assets", "a b.png"), data, 0600); err != nil {
		t.Fatal(err)
	}
	doc, err := state.session.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	state.session.Root = ""
	for _, destination := range []string{"./assets/a b.png", "./assets/a%20b.png"} {
		got, _, err := readDocumentOrVaultAssetWithPath(state, doc, destination)
		if err != nil || !bytes.Equal(got, data) {
			t.Errorf("single file %q: %v", destination, err)
		}
	}
	for _, destination := range []string{"../a.png", "%2e%2e/assets/a.png", "assets/%2e%2e/%2e%2e/a.png"} {
		if _, _, err := readDocumentOrVaultAssetWithPath(state, doc, destination); err == nil {
			t.Errorf("escaped image read: %s", destination)
		}
	}
}

func checkAllMediaFormats(t *testing.T, source []byte, load func(string) ([]byte, error), picture []byte) {
	t.Helper()
	font, err := exportpdf.BundledFont()
	if err != nil {
		t.Fatal(err)
	}
	for name, render := range map[string]func([]byte, func(string) ([]byte, error)) ([]byte, error){
		"HTML": exporthtml.RenderMarkdown, "DOCX": exportdocx.RenderMarkdown, "PNG": exportpng.RenderMarkdown,
		"PDF": func(source []byte, load func(string) ([]byte, error)) ([]byte, error) {
			return exportpdf.RenderMarkdown(source, load, font)
		},
		"share": func(source []byte, load func(string) ([]byte, error)) ([]byte, error) {
			return exportpng.RenderShareCard(source, load, exportpng.ShareCardOptions{})
		},
		"clipboard": func(source []byte, load func(string) ([]byte, error)) ([]byte, error) {
			html, _, err := exporthtml.RenderClipboardHTML(source, load)
			return []byte(html), err
		},
		"wechat": func(source []byte, load func(string) ([]byte, error)) ([]byte, error) {
			result, err := exporthtml.RenderPublishHTML(source, exporthtml.PublishOptions{Preset: exporthtml.PublishWeChat, LoadImage: load})
			return []byte(result.HTML), err
		},
		"zhihu": func(source []byte, load func(string) ([]byte, error)) ([]byte, error) {
			result, err := exporthtml.RenderPublishHTML(source, exporthtml.PublishOptions{Preset: exporthtml.PublishZhihu, LoadImage: load})
			return []byte(result.HTML), err
		},
	} {
		t.Run(name, func(t *testing.T) {
			loaded := 0
			output, err := render(source, func(candidate string) ([]byte, error) {
				data, err := load(candidate)
				if err == nil {
					loaded++
					if !bytes.Equal(data, picture) {
						t.Fatal("wrong image loaded")
					}
				}
				return data, err
			})
			if err != nil || len(output) == 0 || loaded == 0 {
				t.Fatalf("image missing: loaded=%d err=%v", loaded, err)
			}
		})
	}
}

func TestMediaManagerInsertedImagePreviewsAndExports(t *testing.T) {
	state, _ := mediaAuditDriver(t)
	path := m5File(t, state.session.Root, "docs/note.md", "body\n")
	picture := imagePNG(t, 2, 2)
	imagePath := m5File(t, state.session.Root, "assets/中文 space.png", string(picture))
	if !state.openFile(path) {
		t.Fatal(state.message)
	}
	state.mode = editMode
	state.media.manager = mediaManager{open: true, root: state.session.Root}
	if err := state.insertMediaImage("assets/中文 space.png"); err != nil {
		t.Fatal(err)
	}
	doc := state.session.Current()
	refs := markdownmedia.ImageReferences([]byte(doc.Text()))
	if len(refs) != 1 {
		t.Fatal(doc.Text())
	}
	if bitmap, ok := previewImageBitmap(state, doc, refs[0].Destination); !ok || bitmap.Width != 2 {
		t.Fatal("inserted image cannot preview")
	}
	projected, load, err := prepareExportMedia(state, doc, []byte(doc.Text()))
	if err != nil {
		t.Fatal(err)
	}
	checkAllMediaFormats(t, projected, load, picture)
	if got, err := os.ReadFile(imagePath); err != nil || !bytes.Equal(got, picture) {
		t.Fatal("manager changed image")
	}
}
