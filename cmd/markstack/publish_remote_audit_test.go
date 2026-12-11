package main

import (
	"bytes"
	"context"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"image"
	"image/color"
	"image/gif"
	"markstack/internal/exporthtml"
	"markstack/internal/imagehost"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPublishPreservesRemoteURLsWithOfflineExportOptIn(t *testing.T) {
	for _, cached := range []bool{false, true} {
		for _, preset := range []exporthtml.PublishPreset{exporthtml.PublishWeChat, exporthtml.PublishZhihu} {
			t.Run(string(preset)+map[bool]string{false: "-uncached", true: "-cached"}[cached], func(t *testing.T) {
				dir := privateRemoteCacheDir(t)
				t.Setenv("MARKSTACK_REMOTE_IMAGE_CACHE", dir)
				const remote = "https://images.example/photo.jpg?token=keep%20this"
				if cached {
					seedRemoteImage(t, dir, remote, imagePNG(t, 2, 1))
				}
				state, driver := mediaAuditDriver(t)
				t.Cleanup(state.shutdownBackground)
				state.preferences.ExportCachedRemoteImages = true
				state.session.Current().Replace("![photo](<" + remote + ">)")
				state.imageHost.cfg.Mode = imagehost.ModeHTTP
				state.imageHost.upload = func(context.Context, imagehost.Config, string, []byte, string) (string, error) {
					t.Error("remote image was uploaded again")
					return "https://cdn.example/duplicate", nil
				}
				if !copyActiveForPublish(state, preset) {
					t.Fatalf("publish failed: %s", state.message)
				}
				if preset == exporthtml.PublishWeChat {
					pumpAIUntil(t, driver, func() bool { return strings.Contains(driver.ClipboardHTML(), remote) })
				}
				if got := driver.ClipboardHTML(); !strings.Contains(got, remote) || strings.Contains(got, "data:image/") {
					t.Fatalf("URL changed: %s", got)
				}
			})
		}
	}
}

func TestPublishAuthorizedImageKeepsUploadMIME(t *testing.T) {
	state, driver := mediaAuditDriver(t)
	t.Cleanup(state.shutdownBackground)
	dir := canonicalTestDir(t)
	var picture bytes.Buffer
	if err := gif.Encode(&picture, image.NewPaletted(image.Rect(0, 0, 2, 2), color.Palette{color.Black, color.White}), nil); err != nil {
		t.Fatal(err)
	}
	asset := filepath.Join(dir, "photo.gif")
	if err := os.WriteFile(asset, picture.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	state.session.Root = canonicalTestDir(t)
	sourcePath := filepath.Join(state.session.Root, "post.md")
	relative, err := filepath.Rel(filepath.Dir(sourcePath), asset)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sourcePath, []byte("![photo](<"+filepath.ToSlash(relative)+">)"), 0600); err != nil {
		t.Fatal(err)
	}
	if !state.openFile(sourcePath) {
		t.Fatal(state.message)
	}
	state.imageHost.cfg = imagehost.Config{Mode: imagehost.ModeHTTP, Local: imagehost.LocalConfig{AuthorizedRoots: []string{dir}}}
	results := make(chan string, 1)
	state.imageHost.upload = func(_ context.Context, _ imagehost.Config, _ string, data []byte, mime string) (string, error) {
		results <- mime
		return "https://cdn.example/photo.gif", nil
	}
	if !copyActiveForPublish(state, exporthtml.PublishWeChat) {
		t.Fatal(state.message)
	}
	pumpAIUntil(t, driver, func() bool { return strings.Contains(driver.ClipboardHTML(), "https://cdn.example/photo.gif") })
	if got := <-results; got != "image/gif" {
		t.Fatalf("GIF uploaded as %s", got)
	}
}

func mediaAuditDriver(t *testing.T) (*model, *app.Driver) {
	t.Helper()
	state := syncSafetyModel(t)
	var canvas gfx.Canvas
	driver, err := app.NewDriver(newConfig(state), &canvas)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Close)
	return state, driver
}
