package main

import (
	"archive/zip"
	"bytes"
	"markstack/internal/exportdocx"
	"markstack/internal/exporthtml"
	"markstack/internal/exportpdf"
	"markstack/internal/exportpng"
	"markstack/internal/imagehost"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOriginalFilenamePercentDOCX(t *testing.T) {
	for _, name := range []string{"plain.png", "a%20b.png", "a%2520b.png", "中文 #.png", "space name.png", "100%.png", "a%5cb.png"} {
		t.Run(name, func(t *testing.T) {
			state := syncSafetyModel(t)
			path := filepath.Join(state.session.Root, "note.md")
			if err := os.WriteFile(path, []byte("# Note\n"), 0600); err != nil {
				t.Fatal(err)
			}
			doc, err := state.session.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			data := imagePNG(t, 2, 2)
			markup, err := localImportMarkup(doc, imagehost.LocalConfig{Layout: imagehost.LayoutAssets, Naming: imagehost.NamingOriginal}, []imageImportItem{{data: data, alt: "image", name: name, ext: ".png"}})
			if err != nil {
				t.Fatal(err)
			}
			projection, load, err := prepareExportMedia(state, doc, []byte(markup))
			if err != nil {
				t.Fatal(err)
			}
			for format, render := range map[string]func([]byte, func(string) ([]byte, error)) ([]byte, error){
				"HTML": exporthtml.RenderMarkdown, "PNG": exportpng.RenderMarkdown,
				"Clipboard": func(source []byte, load func(string) ([]byte, error)) ([]byte, error) {
					rich, _, err := exporthtml.RenderClipboardHTML(source, load)
					return []byte(rich), err
				},
				"ShareCard": func(source []byte, load func(string) ([]byte, error)) ([]byte, error) {
					return exportpng.RenderShareCard(source, load, exportpng.ShareCardOptions{})
				},
				"Publish": func(source []byte, load func(string) ([]byte, error)) ([]byte, error) {
					result, err := exporthtml.RenderPublishHTML(source, exporthtml.PublishOptions{Preset: exporthtml.PublishGeneric, LoadImage: load})
					return []byte(result.HTML), err
				},
				"PDF": func(source []byte, load func(string) ([]byte, error)) ([]byte, error) {
					font, err := exportpdf.BundledFont()
					if err != nil {
						return nil, err
					}
					return exportpdf.RenderMarkdown(source, load, font)
				},
			} {
				for _, prefix := range []string{"", "./"} {
					t.Run(format+"/"+prefix, func(t *testing.T) {
						source := projection
						if prefix != "" {
							source = []byte(strings.ReplaceAll(string(projection), "assets/", "./assets/"))
						}
						calls, loaded := 0, 0
						output, err := render(source, func(path string) ([]byte, error) {
							calls++
							got, err := load(path)
							if err != nil {
								return nil, err
							}
							loaded++
							if !bytes.Equal(got, data) {
								t.Fatalf("wrong file loaded for %s", name)
							}
							return got, err
						})
						if err != nil || len(output) == 0 || calls == 0 || loaded == 0 {
							t.Fatalf("image not consumed: calls=%d loaded=%d err=%v", calls, loaded, err)
						}
					})
				}
			}

			output, err := exportdocx.RenderMarkdown(projection, load)
			if err != nil {
				t.Fatal(err)
			}
			zr, err := zip.NewReader(bytes.NewReader(output), int64(len(output)))
			if err != nil {
				t.Fatal(err)
			}
			media := 0
			for _, f := range zr.File {
				if strings.HasPrefix(f.Name, "word/media/") {
					media++
				}
			}
			if media != 1 {
				t.Fatalf("imported %q; DOCX contains %d images", markup, media)
			}
		})
	}
}
