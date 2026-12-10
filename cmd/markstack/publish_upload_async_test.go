package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vivaui/viva/gfx"

	"markstack/internal/exporthtml"
	"markstack/internal/imagehost"
)

func startPublishWithoutBlocking(t *testing.T, state *model, release func()) {
	t.Helper()
	expired := make(chan struct{})
	timer := time.AfterFunc(2*time.Second, func() {
		close(expired)
		release()
	})
	ok := copyActiveForPublish(state, exporthtml.PublishWeChat)
	if !timer.Stop() {
		<-expired
		t.Fatal("publish copy blocked the UI waiting for image upload")
	}
	if !ok {
		t.Fatalf("publish copy did not start: %s", state.message)
	}
}

func TestPublishImageUploadKeepsUIResponsiveAndCapturesRequest(t *testing.T) {
	state, driver := testDriver(t)
	t.Cleanup(state.shutdownBackground)
	dir := canonicalTestDir(t)
	for _, name := range []string{"one.png", "two.png"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(name), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	const source = "Original article\n\n![one](one.png)\n\n![two](two.png)\n"
	path := filepath.Join(dir, "post.md")
	if err := os.WriteFile(path, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	if !state.openFile(path) {
		t.Fatal(state.message)
	}
	doc := state.session.Current()
	state.session.Root = dir
	state.mode = editMode
	state.focusRequest = sourceID
	if err := driver.Key(gfx.KeyEnd, 0); err != nil {
		t.Fatal(err)
	}
	state.imageHost.cfg = imagehost.Config{Mode: imagehost.ModeHTTP, HTTP: imagehost.HTTPConfig{
		Headers: map[string]string{"X-Upload-Key": "original-key"},
	}}
	gate := make(chan struct{})
	release := sync.OnceFunc(func() { close(gate) })
	t.Cleanup(release)
	started := make(chan struct{})
	type uploadRecord struct{ name, data, key string }
	records := make(chan uploadRecord, 2)
	state.imageHost.upload = func(ctx context.Context, cfg imagehost.Config, name string, data []byte, _ string) (string, error) {
		if name == "one.png" {
			close(started)
			select {
			case <-gate:
			case <-ctx.Done():
				return "", ctx.Err()
			}
		}
		records <- uploadRecord{name, string(data), cfg.HTTP.Headers["X-Upload-Key"]}
		return "https://cdn.example.test/" + name, nil
	}
	driver.SetClipboard("previous clipboard")
	startPublishWithoutBlocking(t, state, release)
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("image upload did not start")
	}
	if driver.Clipboard() != "previous clipboard" {
		t.Fatal("clipboard changed before publishing finished")
	}
	if err := driver.Type("Still editable"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(doc.Text(), "Still editable") {
		t.Fatal("editor did not accept input during upload")
	}
	state.session.Root = canonicalTestDir(t)
	doc.Path = filepath.Join(state.session.Root, "other.md")
	state.imageHost.cfg.HTTP.Headers["X-Upload-Key"] = "changed-key"
	release()
	pumpAIUntil(t, driver, func() bool {
		return strings.Contains(driver.ClipboardHTML(), "https://cdn.example.test/two.png")
	})
	for _, name := range []string{"one.png", "two.png"} {
		record := <-records
		if record != (uploadRecord{name, name, "original-key"}) {
			t.Fatalf("publish used mutable document/configuration: %+v", record)
		}
	}
	if plain := driver.Clipboard(); !strings.Contains(plain, "Original article") || strings.Contains(plain, "Still editable") {
		t.Fatalf("clipboard did not retain the requested article: %q", plain)
	}
	if !strings.Contains(state.message, "2") {
		t.Fatalf("missing upload completion feedback: %q", state.message)
	}
}

func TestPendingPublishUploadIsCancelled(t *testing.T) {
	for _, action := range []string{"new publish", "rich copy", "shutdown"} {
		t.Run(action, func(t *testing.T) {
			state, driver := testDriver(t)
			t.Cleanup(state.shutdownBackground)
			dir := canonicalTestDir(t)
			if err := os.WriteFile(filepath.Join(dir, "image.png"), []byte("image"), 0o600); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(dir, "post.md")
			if err := os.WriteFile(path, []byte("Old article\n\n![image](image.png)\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			if !state.openFile(path) {
				t.Fatal(state.message)
			}
			state.imageHost.cfg = imagehost.Config{Mode: imagehost.ModeHTTP}
			gate := make(chan struct{})
			release := sync.OnceFunc(func() { close(gate) })
			t.Cleanup(release)
			started := make(chan context.Context, 1)
			finished := make(chan struct{})
			state.imageHost.upload = func(ctx context.Context, _ imagehost.Config, _ string, _ []byte, _ string) (string, error) {
				defer close(finished)
				started <- ctx
				select {
				case <-gate:
					return "https://cdn.example.test/old.png", nil
				case <-ctx.Done():
					return "", ctx.Err()
				}
			}
			startPublishWithoutBlocking(t, state, release)
			var ctx context.Context
			select {
			case ctx = <-started:
			case <-time.After(5 * time.Second):
				t.Fatal("image upload did not start")
			}
			state.session.Current().Replace("New article")
			switch action {
			case "new publish":
				if !copyActiveForPublish(state, exporthtml.PublishGeneric) {
					t.Fatal(state.message)
				}
			case "rich copy":
				state.copyActiveAsRichHTML()
			case "shutdown":
				driver.SetClipboard("keep on shutdown")
				state.shutdownBackground()
			}
			want := driver.Clipboard()
			select {
			case <-ctx.Done():
			case <-time.After(5 * time.Second):
				t.Fatal("obsolete image upload was not cancelled")
			}
			<-finished
			pumpProposal(t, driver)
			if driver.Clipboard() != want || strings.Contains(driver.ClipboardHTML(), "Old article") {
				t.Fatal("obsolete publish result replaced the newer clipboard")
			}
		})
	}
}

func TestPublishUploadFailureKeepsPendingImageFeedback(t *testing.T) {
	state, driver := testDriver(t)
	t.Cleanup(state.shutdownBackground)
	dir := canonicalTestDir(t)
	if err := os.WriteFile(filepath.Join(dir, "image.png"), []byte("image"), 0o600); err != nil {
		t.Fatal(err)
	}
	const source = "Article\n\n![image](image.png)\n"
	path := filepath.Join(dir, "post.md")
	if err := os.WriteFile(path, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	if !state.openFile(path) {
		t.Fatal(state.message)
	}
	state.imageHost.cfg = imagehost.Config{Mode: imagehost.ModeHTTP}
	state.imageHost.upload = func(context.Context, imagehost.Config, string, []byte, string) (string, error) {
		return "", errors.New("upload unavailable")
	}
	if !copyActiveForPublish(state, exporthtml.PublishWeChat) {
		t.Fatal(state.message)
	}
	pumpAIUntil(t, driver, func() bool { return strings.Contains(driver.Clipboard(), "Article") })
	if !strings.Contains(state.message, "1") || !strings.Contains(state.message, "图片") && !strings.Contains(state.message, "image") {
		t.Fatalf("missing pending-image warning: %s", state.message)
	}
	if state.session.Current().Text() != source {
		t.Fatal("failed upload changed the source document")
	}
}
