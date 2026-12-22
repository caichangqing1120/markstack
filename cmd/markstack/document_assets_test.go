package main

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/app"

	"markstack/internal/exporthtml"
	"markstack/internal/imagehost"
	"markstack/internal/markdownmedia"
)

func TestExperienceAssetRepair(t *testing.T) {
	state, driver, docpath, img := imageHostPasteFixture(t)
	d := state.session.Current()
	before := "首行\r\n![a](lost.png)\n![b](lost.png)"
	docpath = filepath.Join(filepath.Dir(docpath), "修复.md")
	if err := os.WriteFile(docpath, []byte(before), 0600); err != nil {
		t.Fatal(err)
	}
	if !state.openFile(docpath) {
		t.Fatal(state.message)
	}
	d = state.session.Current()
	if err := d.VerifyDisk(); err != nil {
		t.Fatal(err)
	}
	picked := filepath.Join(filepath.Dir(docpath), "chosen.png")
	if err := os.WriteFile(picked, img, 0600); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	state.openMediaManager()
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, assetControls.At(0))
	a := state.media.manager.documentAssets
	if a == nil || len(a.refs) != 2 {
		t.Fatal("document image list")
	}
	if err := a.prepare(state, map[string]string{"lost.png": picked}, false); err != nil {
		t.Fatal(err)
	}
	if d.Text() != before {
		t.Fatal("preview changed document")
	}
	if err := a.apply(state); err != nil {
		t.Fatal(err)
	}
	if strings.Count(d.Text(), "assets/") != 2 || !d.Editor.Undo() || d.Text() != before {
		t.Fatal(d.Text())
	}
}
func TestExperienceAssetBundle(t *testing.T) {
	state, driver, path, img := imageHostPasteFixture(t)
	d := state.session.Current()
	if err := os.WriteFile(filepath.Join(filepath.Dir(path), "a.png"), img, 0600); err != nil {
		t.Fatal(err)
	}
	src := "中文\r\n![图](a.png)\n![网](https://example.org/a.png)"
	path = filepath.Join(filepath.Dir(path), "包.md")
	if err := os.WriteFile(path, append([]byte{0xef, 0xbb, 0xbf}, []byte(src)...), 0600); err != nil {
		t.Fatal(err)
	}
	if !state.openFile(path) {
		t.Fatal(state.message)
	}
	d = state.session.Current()
	if err := d.VerifyDisk(); err != nil {
		t.Fatal(err)
	}
	openDocumentAssets(state)
	a := state.media.manager.documentAssets
	target := filepath.Join(t.TempDir(), "bundle.zip")
	if err := a.startBundle(state, target); err != nil {
		t.Fatal(err)
	}
	m5Wait(t, driver, func() bool { return a.bundleScan.ready == nil })
	if err := a.publishBundle(state, target, []byte("replacement")); err == nil {
		t.Fatal("overwrote package")
	}
	archive, err := zip.OpenReader(target)
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	if len(archive.File) != 2 || d.Text() != src {
		t.Fatal("contents")
	}
	for _, f := range archive.File {
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(r)
		r.Close()
		if err != nil {
			t.Fatal(err)
		}
		if strings.HasPrefix(f.Name, "assets/") {
			if !bytes.Equal(img, data) {
				t.Fatal("asset")
			}
		} else if !bytes.HasPrefix(data, []byte{0xef, 0xbb, 0xbf}) || !bytes.Contains(data, []byte("\r\n")) || !bytes.Contains(data, []byte("assets/")) {
			t.Fatal(string(data))
		}
	}
}

func TestExperienceHiddenImagesImportPreviewReopenExport(t *testing.T) {
	for _, folder := range []string{"./.imgs", `.\imgs`, "./.插图", "./.IMGS"} {
		t.Run(folder, func(t *testing.T) {
			state, _, docpath, img := imageHostPasteFixture(t)
			d := state.session.Current()
			cfg := imagehost.LocalConfig{Layout: imagehost.LayoutCustom, Naming: imagehost.NamingOriginal, CustomDirectory: folder}
			markup, err := localImportMarkup(d, cfg, []imageImportItem{{alt: "图", name: "图 像.PNG", data: img, ext: ".png"}})
			if err != nil {
				t.Fatal(err)
			}
			if err := d.EditRange(0, 0, markup+"\r\n"); err != nil {
				t.Fatal(err)
			}
			if err := state.session.Save(state.session.Active, ""); err != nil {
				t.Fatal(err)
			}
			fresh := newModel()
			if !fresh.openFile(docpath) {
				t.Fatal(fresh.message)
			}
			d = fresh.session.Current()
			refs := markdownmedia.ImageReferences([]byte(d.Text()))
			if len(refs) != 1 {
				t.Fatalf("%q", d.Text())
			}
			projection, loader, err := prepareExportMedia(fresh, d, []byte(d.Text()))
			if err != nil {
				t.Fatal(err)
			}
			web, err := exporthtml.RenderMarkdown(projection, loader)
			if err != nil || !bytes.Contains(web, []byte("data:image/png;base64,")) {
				t.Fatalf("HTML missing embedded image %v", err)
			}
			for _, target := range []string{refs[0].Destination, folder + "/图%20像.png"} {
				if _, ok := previewImageBitmap(fresh, d, target); !ok {
					t.Fatal("preview", target)
				}
				_, load, err := prepareExportMedia(fresh, d, []byte(d.Text()))
				if err != nil {
					t.Fatal(err)
				}
				data, _, err := markdownmedia.ReadLocalImage(target, load)
				if err != nil || !bytes.Equal(data, img) {
					t.Fatal("export", target, err)
				}
			}
		})
	}
}
func TestExperienceAssetRepairStaleInputsAndRetry(t *testing.T) {
	state, _, docpath, img := imageHostPasteFixture(t)
	d := state.session.Current()
	if err := d.EditRange(0, 0, "![a](lost.png)"); err != nil {
		t.Fatal(err)
	}
	openDocumentAssets(state)
	a := state.media.manager.documentAssets
	if err := a.prepare(state, nil, true); err == nil {
		t.Fatal("accepted missing image")
	}
	imgpath := filepath.Join(filepath.Dir(docpath), "lost.png")
	if err := os.WriteFile(imgpath, img, 0600); err != nil {
		t.Fatal(err)
	}
	if err := a.prepare(state, nil, true); err != nil {
		t.Fatal(err)
	}
	src := d.Text()
	if err := os.WriteFile(imgpath, imagePNG(t, 4, 2), 0600); err != nil {
		t.Fatal(err)
	}
	if err := a.apply(state); err == nil || src != d.Text() {
		t.Fatal("changed image committed")
	}
	if err := a.prepare(state, nil, true); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(docpath, []byte("external"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := a.apply(state); err == nil || src != d.Text() {
		t.Fatal("disk conflict committed")
	}
}
func TestExperienceAssetBundlePreservesHTMLSpelling(t *testing.T) {
	raw := `<IMG alt='text src="wrong.png"'   SRC = 'before.png' width='240' />`
	ref := markdownmedia.ImageReferences([]byte(raw))
	if len(ref) != 1 {
		t.Fatal(ref)
	}
	patch, err := markdownmedia.AssetReferencePatch(ref[0], "assets/after.png")
	if err != nil {
		t.Fatal(err)
	}
	if got := raw[:patch.Start] + patch.Text + raw[patch.End:]; got != strings.Replace(raw, "before.png", "assets/after.png", 1) {
		t.Fatal(got)
	}
}

func TestExperienceAssetRepairSaveAsCopiesOriginals(t *testing.T) {
	state, _, oldPath, img := imageHostPasteFixture(t)
	state.imageHost.cfg.Local.AuthorizedRoots = []string{t.TempDir()}
	doc := state.session.Current()
	if err := os.WriteFile(filepath.Join(filepath.Dir(oldPath), "photo.png"), img, 0600); err != nil {
		t.Fatal(err)
	}
	defaultLink, err := markdownmedia.WriteLocalImageAsset(oldPath, doc.SavedLocation(), img, ".png")
	if err != nil {
		t.Fatal(err)
	}
	if err := doc.EditRange(0, 0, "![本地](photo.png) ![哈希]("+defaultLink+")"); err != nil {
		t.Fatal(err)
	}
	newPath := filepath.Join(t.TempDir(), "新稿.md")
	state.saveActiveWithPicker(true, func(app.SaveFileOptions) (string, error) { return newPath, nil })
	a := state.media.manager.documentAssets
	if a == nil || doc.Path != newPath {
		t.Fatalf("new path missing or no repair offered: %s", state.message)
	}
	original := doc.Text()
	if err := a.prepare(state, nil, true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(newPath), "assets")); !errors.Is(err, os.ErrNotExist) || doc.Text() != original {
		t.Fatal("preview modified files")
	}
	if err := a.apply(state); err != nil {
		t.Fatal(err)
	}
	refs := markdownmedia.ImageReferences([]byte(doc.Text()))
	if len(refs) != 2 || refs[1].Destination != defaultLink {
		t.Fatal(doc.Text())
	}
	got, err := os.ReadFile(filepath.Join(filepath.Dir(newPath), filepath.FromSlash(refs[0].Destination)))
	if err != nil || !bytes.Equal(got, img) {
		t.Fatal(err)
	}
	got, err = os.ReadFile(filepath.Join(filepath.Dir(oldPath), "photo.png"))
	if err != nil || !bytes.Equal(got, img) {
		t.Fatal("source image changed")
	}
}

func TestExperienceAssetRenameKeepsUsableLinksQuiet(t *testing.T) {
	state, _, oldPath, img := imageHostPasteFixture(t)
	doc := state.session.Current()
	if err := os.WriteFile(filepath.Join(filepath.Dir(oldPath), "photo.png"), img, 0600); err != nil {
		t.Fatal(err)
	}
	if err := doc.EditRange(0, 0, "![图片](photo.png)"); err != nil {
		t.Fatal(err)
	}
	newPath := filepath.Join(filepath.Dir(oldPath), "改名.md")
	state.saveActiveWithPicker(true, func(app.SaveFileOptions) (string, error) { return newPath, nil })
	if doc.Path != newPath || state.media.manager.documentAssets != nil {
		t.Fatal("unchanged image directory opened the repair panel", state.message)
	}
}

func TestExperienceAssetRepairRestoresMissingHash(t *testing.T) {
	state, _, path, img := imageHostPasteFixture(t)
	doc := state.session.Current()
	name := markdownmedia.LocalImageAssetPath(img, ".png")
	other := filepath.Join(t.TempDir(), "original.png")
	if err := os.WriteFile(other, img, 0600); err != nil {
		t.Fatal(err)
	}
	if err := doc.EditRange(0, 0, "![missing]("+name+")"); err != nil {
		t.Fatal(err)
	}
	if err := state.session.Save(state.session.Active, ""); err != nil {
		t.Fatal(err)
	}
	before := doc.Text()
	if _, ok := previewImageBitmap(state, doc, name); ok {
		t.Fatal("expected missing preview")
	}
	openDocumentAssets(state)
	a := state.media.manager.documentAssets
	if err := a.prepare(state, map[string]string{name: other}, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(path), name)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("wrote before confirmation")
	}
	if err := a.apply(state); err != nil {
		t.Fatal(err)
	}
	if doc.Dirty() || doc.Text() != before {
		t.Fatal("restoring bytes changed document")
	}
	if _, ok := previewImageBitmap(state, doc, name); !ok {
		t.Fatal("negative preview cache survived repair")
	}
}

func TestExperienceAssetBundleSaveAsUsesCurrentImage(t *testing.T) {
	state, _, path, oldImg := imageHostPasteFixture(t)
	d := state.session.Current()
	newImg := imagePNG(t, 4, 3)
	target := filepath.Join(t.TempDir(), "new.md")
	for name, data := range map[string][]byte{filepath.Join(filepath.Dir(path), "pic.png"): oldImg, filepath.Join(filepath.Dir(target), "pic.png"): newImg} {
		if err := os.WriteFile(name, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := d.EditRange(0, 0, "![current](pic.png)"); err != nil {
		t.Fatal(err)
	}
	state.saveActiveWithPicker(true, func(app.SaveFileOptions) (string, error) { return target, nil })
	a := state.media.manager.documentAssets
	if a == nil {
		t.Fatal("expected image panel after Save As")
	}
	bitmap, ok := previewImageBitmap(state, d, "pic.png")
	if !ok || bitmap.Width != 4 {
		t.Fatal("preview does not show new article image")
	}
	work, err := a.bundleWork(state, filepath.Join(t.TempDir(), "article.zip"))
	if err != nil {
		t.Fatal(err)
	}
	data, err := work(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	image, err := fs.ReadFile(archive, markdownmedia.LocalImageAssetPath(newImg, ".png"))
	if err != nil || !bytes.Equal(image, newImg) {
		t.Fatal("bundle does not match current preview", err)
	}
	if err := a.prepare(state, nil, true); err != nil {
		t.Fatal(err)
	}
	if len(a.changes) != 1 || a.changes[0].target != markdownmedia.LocalImageAssetPath(newImg, ".png") {
		t.Fatalf("collection differs from preview: %+v", a.changes)
	}
	if err := a.apply(state); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(filepath.Dir(target), markdownmedia.LocalImageAssetPath(newImg, ".png")))
	if err != nil || !bytes.Equal(got, newImg) {
		t.Fatal("collected the old image", err)
	}
}

func TestExperienceAssetReadModeGuards(t *testing.T) {
	s, driver, path, img := imageHostPasteFixture(t)
	d := s.session.Current()
	if err := os.WriteFile(filepath.Join(filepath.Dir(path), "pic.png"), img, 0600); err != nil {
		t.Fatal(err)
	}
	if err := d.EditRange(0, 0, "![pic](pic.png)"); err != nil {
		t.Fatal(err)
	}
	before := d.Text()
	openDocumentAssets(s)
	a := s.media.manager.documentAssets
	if err := a.prepare(s, nil, true); err != nil {
		t.Fatal(err)
	}
	s.mode = readMode
	if err := a.apply(s); err == nil || d.Text() != before {
		t.Fatal("locked document accepted pending repair")
	}
	if err := a.prepare(s, nil, true); err == nil {
		t.Fatal("locked document allowed a new repair")
	}
	s.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	for _, hit := range driver.Snapshot().Hits {
		if id, ok := hit.ID.In(assetControls); ok && id >= 9 && id <= 11 && !hit.Disabled {
			t.Errorf("active edit action %d", id)
		}
	}
	if _, err := a.bundleWork(s, filepath.Join(t.TempDir(), "copy.zip")); err != nil {
		t.Fatal("reading should allow a portable copy", err)
	}
}

func TestExperienceAssetRepairReconnectCorruptImage(t *testing.T) {
	state, driver, path, img := imageHostPasteFixture(t)
	d := state.session.Current()
	if err := os.WriteFile(filepath.Join(filepath.Dir(path), "photo.png"), []byte("damaged"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := d.EditRange(0, 0, "![图](photo.png)"); err != nil {
		t.Fatal(err)
	}
	before := d.Text()
	picked := t.TempDir()
	if err := os.WriteFile(filepath.Join(picked, "photo.png"), img, 0600); err != nil {
		t.Fatal(err)
	}
	openDocumentAssets(state)
	a := state.media.manager.documentAssets
	if a.resolved != "" {
		t.Fatal("corrupt image passed inspection")
	}
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if err := driver.QueueOpenDirectory(picked, nil); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, assetControls.At(10))
	if len(a.changes) != 1 || d.Text() != before {
		t.Fatalf("no replacement preview: %s", a.status)
	}
	clickID(t, driver, assetControls.At(4))
	if !strings.Contains(d.Text(), markdownmedia.LocalImageAssetPath(img, ".png")) || !d.Editor.Undo() || d.Text() != before {
		t.Fatal("reconnect or Undo failed")
	}
}
