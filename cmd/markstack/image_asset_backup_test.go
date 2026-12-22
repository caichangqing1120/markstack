package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"markstack/internal/assetledger"
	"markstack/internal/imagehost"
	"markstack/internal/markdownmedia"
)

func collectAuthorizedImageAssets(state *model, files map[string][]byte) error {
	root, roots := state.session.Root, state.imageHost.cfg.Local.AuthorizedRoots
	return assetledger.CollectAuthorizedAssets(files, assetledger.AuthorizedBackupOptions{
		Root: root, AuthorizedRoots: roots, IsRemote: markdownmedia.IsRemoteImage,
		ReadImage: func(documentPath, savedLocation, destination string, authorized []string) ([]byte, string, error) {
			return markdownmedia.ReadImageAt(root, documentPath, savedLocation, destination, authorized)
		},
	})
}

func TestAuthorizedImageExportAndBackupUsePortableProjection(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	path := filepath.Join(root, "note.md")
	if err := os.WriteFile(path, []byte("before\r\n"), 0600); err != nil {
		t.Fatal(err)
	}
	state := newModel()
	defer state.shutdownBackground()
	if _, err := state.session.RequestWorkspace(root); err != nil {
		t.Fatal(err)
	}
	if !state.openFile(path) {
		t.Fatal(state.message)
	}
	data := imagePNG(t, 2, 1)
	state.imageHost.cfg = imagehost.DefaultConfig()
	state.imageHost.cfg.Local = imagehost.LocalConfig{Layout: imagehost.LayoutCustom, Naming: imagehost.NamingOriginal, CustomDirectory: outside, AuthorizedRoots: []string{outside}}
	current := state.session.Current()
	relative, err := writeConfiguredImage(current, state.imageHost.cfg.Local, &imageImportItem{data: data, name: "external photo.png", ext: ".png"})
	if err != nil {
		t.Fatal(err)
	}
	source := []byte("before\r\n" + markdownmedia.ImageMarkup("photo", relative) + "\r\nafter\r\n")
	current.Replace(string(source))
	if err := state.session.Save(state.session.Active, ""); err != nil {
		t.Fatal(err)
	}
	if bitmap, ok := previewImageBitmap(state, current, relative); !ok || bitmap.Width != 2 {
		t.Fatal("authorized image cannot preview")
	}
	projection, load, err := prepareExportMedia(state, current, source)
	if err != nil {
		t.Fatal(err)
	}
	refs := markdownmedia.ImageReferences(projection)
	if len(refs) != 1 || strings.HasPrefix(refs[0].Destination, "../") {
		t.Fatalf("export projection did not confine external reference: %q", projection)
	}
	if got, err := load(refs[0].Destination); err != nil || !bytes.Equal(got, data) {
		t.Fatalf("export lost external image: %v", err)
	}
	files := map[string][]byte{"workspace/note.md": source}
	if err := collectAuthorizedImageAssets(state, files); err != nil {
		t.Fatal(err)
	}
	refs = markdownmedia.ImageReferences(files["workspace/note.md"])
	if len(refs) != 1 || !strings.HasPrefix(refs[0].Destination, "assets/imported/") || !bytes.Equal(files["workspace/"+refs[0].Destination], data) {
		t.Fatalf("backup lost portable image: refs=%+v", refs)
	}
	if disk, err := os.ReadFile(path); err != nil || !bytes.Equal(disk, source) || current.Text() != string(source) {
		t.Fatal("projection rewrote the live source")
	}
	state.imageHost.cfg.Local.AuthorizedRoots = nil
	clearPreviewImageTargetCache(&state.media)
	clear(state.media.decodedImages)
	if _, _, err := readDocumentOrVaultAssetWithPath(state, current, relative); err == nil {
		t.Fatal("removed authorization still reads external file")
	}
}

func TestImageHostPortableImportDoesNotGrantExternalRoot(t *testing.T) {
	state := newModel()
	defer state.shutdownBackground()
	store := imagehost.ConfigStore{Path: filepath.Join(t.TempDir(), "private", "images.json"), Secrets: applicationSecretStore()}
	cfg := imagehost.DefaultConfig()
	cfg.Local = imagehost.LocalConfig{Layout: imagehost.LayoutCustom, CustomDirectory: t.TempDir()}
	cfg.Local.AuthorizedRoots = []string{cfg.Local.CustomDirectory}
	if err := store.Save(cfg); err != nil {
		t.Fatal(err)
	}
	raw, err := store.ExportPortable(cfg)
	if err != nil {
		t.Fatal(err)
	}
	other := imagehost.ConfigStore{Path: filepath.Join(t.TempDir(), "private", "images.json"), Secrets: applicationSecretStore()}
	imported, err := other.ImportPortable(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(imported.Local.AuthorizedRoots) != 0 {
		t.Fatal("portable import granted access to an absolute directory")
	}
}
