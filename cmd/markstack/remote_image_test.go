package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"

	"markstack/internal/remotemedia"
)

func seedRemoteImage(t *testing.T, directory, raw string, data []byte) {
	t.Helper()
	key := fmt.Sprintf("%x", sha256.Sum256([]byte(raw)))
	metadata, err := json.Marshal(map[string]any{"size": len(data), "digest": fmt.Sprintf("%x", sha256.Sum256(data)), "accessed": time.Now().UnixNano()})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directory, key+".img"), data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directory, key+".json"), metadata, 0600); err != nil {
		t.Fatal(err)
	}
}

func privateRemoteCacheDir(t *testing.T) string {
	t.Helper()
	directory := t.TempDir()
	if err := os.Chmod(directory, 0700); err != nil {
		t.Fatal(err)
	}
	return directory
}

func TestRemoteImageDefaultPermissionAndOfflineCache(t *testing.T) {
	cacheDirectory := privateRemoteCacheDir(t)
	t.Setenv("MARKSTACK_REMOTE_IMAGE_CACHE", cacheDirectory)
	const cachedURL = "https://images.example/cached.png?token=signed"
	seedRemoteImage(t, cacheDirectory, cachedURL, imagePNG(t, 2, 1))
	state := newModel()
	defer state.shutdownBackground()
	current := state.session.Current()
	current.Replace("![cached](<" + cachedURL + ">)\n\n![not loaded](https://images.example/unknown.png)")
	original := current.Text()
	owner := ensureRemoteImages(state)
	if owner.err != nil {
		t.Fatal(owner.err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		bitmap, _ := remotePreviewImage(state, cachedURL)
		remotePreviewImage(state, "https://images.example/unknown.png")
		if bitmap.Width == 2 && owner.cache.Lookup("https://images.example/unknown.png").State == remotemedia.Missing {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("offline lookup did not complete")
		}
		time.Sleep(time.Millisecond)
	}
	if state.preferences.AllowRemoteImages || current.Text() != original {
		t.Fatal("loading changed source or enabled automatic networking")
	}
	if err := requestRemoteImage(state, current, "https://images.example/not-in-document.png"); err == nil {
		t.Fatal("stale reference authorized a request")
	}
	current.Replace("new text")
	syncRemoteImageResults(state)
	if current.Text() != "new text" {
		t.Fatal("late image changed the new source")
	}
}

func TestRemoteImagePlaceholderAndSharedWindowLifecycle(t *testing.T) {
	t.Setenv("MARKSTACK_REMOTE_IMAGE_CACHE", privateRemoteCacheDir(t))
	state := newModel()
	peer := newModel()
	defer peer.shutdownBackground()
	first, second := ensureRemoteImages(state), ensureRemoteImages(peer)
	if first.err != nil || second.err != nil {
		t.Fatalf("shared cache open: %v %v", first.err, second.err)
	}
	if first.cache != second.cache {
		t.Fatal("windows have competing caches")
	}
	state.shutdownBackground()
	if result := peer.media.remote.cache.RequestCached("https://images.example/none.png"); result.Err != nil {
		t.Fatalf("closing peer closed shared cache: %v", result.Err)
	}
	root := t.TempDir()
	path := filepath.Join(root, "remote.md")
	if err := os.WriteFile(path, []byte("![Remote](https://127.0.0.1/blocked.png)\n"), 0600); err != nil {
		t.Fatal(err)
	}
	peer.openFile(path)
	var canvas gfx.Canvas
	driver, err := app.NewDriver(newConfig(peer), &canvas)
	if err != nil {
		t.Fatal(err)
	}
	defer driver.Close()
	if err := driver.Resize(900, 700); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, readModeID)
	if !hasText(driver, "HTTPS") {
		t.Fatal("blocked remote image has no visible explanation")
	}
	before := peer.session.Current().Text()
	clickID(t, driver, previewImages.At(0))
	if peer.session.Current().Text() != before || len(canvas.Images()) != 0 {
		t.Fatal("blocked request changed text or decoded an image")
	}
}

func TestRemoteImageExportProjectionIsOfflineAndPreservesSource(t *testing.T) {
	directory := privateRemoteCacheDir(t)
	t.Setenv("MARKSTACK_REMOTE_IMAGE_CACHE", directory)
	const raw = "https://images.example/export.png?token=signed"
	data := imagePNG(t, 2, 1)
	seedRemoteImage(t, directory, raw, data)
	state := newModel()
	defer state.shutdownBackground()
	current := state.session.Current()
	source := []byte("before\r\n![alt](<" + raw + "> \"photo\")\r\nafter\r\n")
	current.Replace(string(source))
	projection, _, err := prepareExportMedia(state, current, source)
	if err != nil || !bytes.Equal(projection, source) {
		t.Fatalf("default export opted in: %v", err)
	}
	state.preferences.ExportCachedRemoteImages = true
	projection, load, err := prepareExportMedia(state, current, source)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(projection), raw) || !strings.Contains(string(projection), `"photo"`) || current.Text() != string(source) {
		t.Fatalf("projection/source/title changed incorrectly: %q", projection)
	}
	alias := fmt.Sprintf("__markstack_media__/%x.image", sha256.Sum256(data))
	got, err := load(alias)
	if err != nil || !bytes.Equal(got, data) {
		t.Fatalf("alias loader failed: %v", err)
	}
	if _, _, err := prepareExportMedia(state, current, []byte("![missing](https://images.example/missing.png)")); err == nil {
		t.Fatal("cache miss silently exported")
	}
}
