package workspace

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestWriteExportAtomicThreeStates(t *testing.T) {
	t.Run("committed", func(t *testing.T) {
		dir := t.TempDir()
		target := filepath.Join(dir, "out.pdf")
		if err := os.WriteFile(target, []byte("old"), 0o600); err != nil {
			t.Fatal(err)
		}
		payload := []byte("%PDF-1.4\n%%EOF\n")
		res := WriteExportPDFContext(context.Background(), target, payload)
		if res.State != ExportCommitted || res.Err != nil {
			t.Fatalf("got (%v, %v), want (ExportCommitted, nil)", res.State, res.Err)
		}
		got, err := os.ReadFile(target)
		if err != nil || !bytes.Equal(got, payload) {
			t.Fatalf("target=%q err=%v", got, err)
		}
		if info, err := os.Stat(target); err != nil || (runtime.GOOS != "windows" && info.Mode().Perm() != 0o600) {
			t.Fatalf("target mode changed: %v err=%v", info, err)
		}
	})

	t.Run("uncommitted when canceled before rename", func(t *testing.T) {
		dir := t.TempDir()
		target := filepath.Join(dir, "out.html")
		original := []byte("original-content")
		if err := os.WriteFile(target, original, 0o640); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		res := WriteExportHTMLContext(ctx, target, []byte("<!doctype html><html></html>"))
		if res.State != ExportUncommitted || !errors.Is(res.Err, context.Canceled) {
			t.Fatalf("got (%v, %v), want (ExportUncommitted, context.Canceled)", res.State, res.Err)
		}
		got, err := os.ReadFile(target)
		if err != nil || !bytes.Equal(got, original) {
			t.Fatalf("canceled write altered target: %q err=%v", got, err)
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, entry := range entries {
			if strings.HasPrefix(entry.Name(), ".markstack-") {
				t.Fatalf("leftover temp file: %s", entry.Name())
			}
		}
	})

	t.Run("committed but dir sync failed", func(t *testing.T) {
		dir := t.TempDir()
		target := filepath.Join(dir, "out.pdf")
		if err := os.WriteFile(target, []byte("previous"), 0o644); err != nil {
			t.Fatal(err)
		}
		syncErr := errors.New("simulated EIO on parent dir fsync")
		ctx, cancel := context.WithCancel(context.Background())
		payload := []byte("%PDF-1.4\ncommitted\n%%EOF\n")
		res := WriteExportRegularAtomicContext(ctx, target, payload, func(string) error {
			// Even if canceled after os.Rename has committed, state MUST remain committed.
			cancel()
			return syncErr
		})
		if res.State != ExportCommittedDirSyncFailed || !errors.Is(res.Err, syncErr) {
			t.Fatalf("got (%v, %v), want (ExportCommittedDirSyncFailed, %v)", res.State, res.Err, syncErr)
		}
		got, err := os.ReadFile(target)
		if err != nil || !bytes.Equal(got, payload) {
			t.Fatalf("expected committed target on disk, got %q err=%v", got, err)
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, entry := range entries {
			if strings.HasPrefix(entry.Name(), ".markstack-") {
				t.Fatalf("leftover temp file: %s", entry.Name())
			}
		}
	})

	t.Run("symlink target rejected uncommitted", func(t *testing.T) {
		dir := t.TempDir()
		outside := filepath.Join(t.TempDir(), "outside.html")
		if err := os.WriteFile(outside, []byte("secret"), 0o600); err != nil {
			t.Fatal(err)
		}
		link := filepath.Join(dir, "link.html")
		if err := os.Symlink(outside, link); err != nil {
			t.Fatal(err)
		}
		res := WriteExportHTMLContext(context.Background(), link, []byte("<!doctype html>"))
		if res.State != ExportUncommitted || !errors.Is(res.Err, ErrConflict) {
			t.Fatalf("got (%v, %v), want (ExportUncommitted, ErrConflict)", res.State, res.Err)
		}
		if got, err := os.ReadFile(outside); err != nil || string(got) != "secret" {
			t.Fatalf("symlink destination modified: %q err=%v", got, err)
		}
	})
}
