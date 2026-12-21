package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

func TestLiveInlineRecoveryIncludesTypedDraftButNeverMarkedText(t *testing.T) {
	for _, enc := range []workspace.TextEncoding{workspace.EncodingUTF8, workspace.EncodingUTF16LE} {
		t.Run(enc.String(), func(t *testing.T) {
			root := t.TempDir()
			filename := filepath.Join(root, "draft.md")
			store := session.RecoveryStore{Path: filepath.Join(root, "journal", "recovery.json")}
			const source = "$x+y$\r\n\r\n保留原文\r\n"
			const want = "$x未保存+y$\r\n\r\n保留原文\r\n"
			old, err := workspace.EncodeText(source, enc, true)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filename, old, 0600); err != nil {
				t.Fatal(err)
			}
			s, d := testDriver(t)
			if err := s.enableRecovery(store); err != nil {
				t.Fatal(err)
			}
			defer s.stopRecovery()
			if !s.openFile(filename) {
				t.Fatal(s.message)
			}
			s.mode = renderedMode
			if err := d.Resize(1000, 720); err != nil {
				t.Fatal(err)
			}
			clickID(t, d, renderedRows.At(0))
			if err := d.SelectText(1, 1); err != nil {
				t.Fatal(err)
			}
			if err := d.SelectText(2, 2); err != nil {
				t.Fatal(err)
			}
			if err := d.Type("未保存"); err != nil {
				t.Fatal(err)
			}
			if err := d.Compose("pinyin"); err != nil {
				t.Fatal(err)
			}
			if !s.rich.richComposing() || s.session.Current().Text() != source {
				t.Fatal("preedit or draft changed the document")
			}
			if err := s.flushRecovery(); err != nil {
				t.Fatal(err)
			}
			snap, err := store.Load()
			if err != nil || len(snap.Drafts) != 1 || snap.Drafts[0].Body != want {
				t.Fatalf("journal lost draft or included preedit: drafts=%+v err=%v", snap.Drafts, err)
			}
			restarted := session.New()
			if err := restarted.RestoreRecovery(snap); err != nil {
				t.Fatal(err)
			}
			got, err := restarted.Current().EncodeCurrent()
			expected, _ := workspace.EncodeText(want, enc, true)
			if err != nil || !bytes.Equal(got, expected) {
				t.Fatalf("recovered %x want %x err=%v", got, expected, err)
			}
			if b, err := os.ReadFile(filename); err != nil || !bytes.Equal(b, old) {
				t.Fatalf("journal changed source %x %v", b, err)
			}
			if _, err := s.onRenderedTextEvent(app.TextEvent{Kind: app.TextCancelComposition}); err != nil {
				t.Fatal(err)
			}
			if err := d.Key(gfx.KeyEscape, 0); err != nil {
				t.Fatal(err)
			}
			if err := s.flushRecovery(); err != nil {
				t.Fatal(err)
			}
			snap, err = store.Load()
			if err != nil || len(snap.Drafts) != 0 {
				t.Fatalf("canceled draft still on disk %+v %v", snap.Drafts, err)
			}
		})
	}
}
