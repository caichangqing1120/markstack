package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"

	"markstack/internal/publication"
)

func TestPublicationSaveDialogRunsAfterClickPass(t *testing.T) {
	s := newModel()
	defer s.shutdownBackground()
	cfg := newConfig(s)
	var driver *app.Driver
	paint := cfg.Paint
	cfg.Paint = func(c *gfx.Canvas, size gfx.Size) {
		paint(c, size)
		if c.Clicked(publicationSave) {
			if _, opened := driver.LastSaveFileRequest(); opened {
				t.Error("opened native save dialog during its own click pass")
			}
		}
	}
	var canvas gfx.Canvas
	var err error
	driver, err = app.NewDriver(cfg, &canvas)
	if err != nil {
		t.Fatal(err)
	}
	defer driver.Close()
	if err := driver.Resize(1240, 920); err != nil {
		t.Fatal(err)
	}
	s.mode = editMode
	s.session.Current().Replace("# Save preview\n\n正文\n")
	openPublication(s)
	p := &s.panels.publication
	p.options.Target = publication.HTML
	p.refresh(s)
	pumpAIUntil(t, driver, func() bool { return p.scan.ready == nil })
	if p.err != nil {
		t.Fatal(p.err)
	}
	expected := bytes.Clone(p.result.Data)
	out := filepath.Join(t.TempDir(), "preview.html")
	if err := driver.QueueSaveFile(out, nil); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, publicationSave)
	if p.open {
		t.Fatal("successful export did not close preview")
	}
	got, err := os.ReadFile(out)
	if err != nil || !bytes.Equal(got, expected) {
		t.Fatalf("export mismatch: %v", err)
	}
}

func TestPublicationSaveRejectsReentryAndAllowsRetry(t *testing.T) {
	s, driver := testDriver(t)
	defer s.shutdownBackground()
	s.mode = editMode
	s.session.Current().Replace("# Save\n\n正文\n")
	openPublication(s)
	p := &s.panels.publication
	p.options.Target = publication.HTML
	p.refresh(s)
	pumpAIUntil(t, driver, func() bool { return p.scan.ready == nil })
	calls := 0
	err := p.save(s, func(app.SaveFileOptions) (string, error) {
		calls++
		nested := p.save(s, func(app.SaveFileOptions) (string, error) {
			calls++
			return "", app.ErrCanceled
		})
		if nested != app.ErrCanceled {
			t.Fatalf("reentry error = %v", nested)
		}
		return "", app.ErrCanceled
	})
	if err != app.ErrCanceled || calls != 1 || p.saving || !p.open {
		t.Fatalf("cancel/reentry err=%v calls=%d saving=%v open=%v", err, calls, p.saving, p.open)
	}
	out := filepath.Join(t.TempDir(), "retry.html")
	if err := p.save(s, func(app.SaveFileOptions) (string, error) { calls++; return out, nil }); err != nil {
		t.Fatal(err)
	}
	if calls != 2 || p.saving {
		t.Fatal("explicit retry did not complete")
	}
}
