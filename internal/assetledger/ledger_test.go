package assetledger

import (
	"bytes"
	"crypto/sha256"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"markstack/internal/imagecodec"
	"markstack/internal/markdownmedia"
	"markstack/internal/syncbackup"
	"markstack/internal/workspace"
)

func TestH96AssetLedger(t *testing.T) {
	t.Run("rename-a-to-b-to-a-cancels-pending", func(t *testing.T) {
		var ledger Ledger
		edit := RenameEdit{DocumentPath: "/doc.md", From: "a.png", To: "b.png"}
		ledger.AppendHistory(1, edit)
		ledger.RecordPending(1, edit)
		if len(ledger.PendingFor(1)) != 1 {
			t.Fatalf("pending = %+v", ledger.PendingFor(1))
		}
		reverse := RenameEdit{DocumentPath: "/doc.md", From: "b.png", To: "a.png"}
		ledger.RecordPending(1, reverse)
		if len(ledger.PendingFor(1)) != 0 {
			t.Fatalf("reverse pair did not cancel: %+v", ledger.PendingFor(1))
		}
		ledger.CommitPending(1)
		if len(ledger.History(1)) != 1 {
			t.Fatalf("history = %+v", ledger.History(1))
		}
		// History is capped at 256 entries.
		for i := 0; i < 300; i++ {
			ledger.AppendHistory(2, RenameEdit{From: "a", To: "b"})
		}
		if len(ledger.History(2)) != 256 {
			t.Fatalf("history cap = %d", len(ledger.History(2)))
		}
	})

	t.Run("discard-rolls-back-pending-renames-in-reverse", func(t *testing.T) {
		root := t.TempDir()
		assets := filepath.Join(root, "assets")
		if err := os.MkdirAll(assets, 0o755); err != nil {
			t.Fatal(err)
		}
		orig := filepath.Join(assets, "a.png")
		if err := os.WriteFile(orig, []byte("png"), 0o600); err != nil {
			t.Fatal(err)
		}
		docPath := filepath.Join(root, "doc.md")
		if err := os.WriteFile(docPath, []byte("![x](assets/a.png)\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		canonicalDoc, err := workspace.CanonicalLocation(docPath)
		if err != nil {
			t.Fatal(err)
		}
		from, to := "assets/a.png", "assets/b.png"
		file, err := workspace.RenameImageAsset(root, docPath, canonicalDoc, from, to, nil)
		if err != nil {
			t.Fatal(err)
		}
		var ledger Ledger
		edit := RenameEdit{DocumentPath: docPath, From: from, To: to, File: file}
		ledger.AppendHistory(1, edit)
		ledger.RecordPending(1, edit)
		if _, err := os.Stat(filepath.Join(assets, "b.png")); err != nil {
			t.Fatal("rename did not happen")
		}
		if err := ledger.RollbackPending(root, RollbackDocument{ID: 1, Path: docPath, SavedLocation: canonicalDoc}); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(orig); err != nil {
			t.Fatalf("rollback did not restore original: %v", err)
		}
		if _, err := os.Stat(filepath.Join(assets, "b.png")); !os.IsNotExist(err) {
			t.Fatalf("rollback left renamed file: %v", err)
		}
		if len(ledger.History(1)) != 0 || len(ledger.PendingFor(1)) != 0 {
			t.Fatal("rollback did not clear ledger records")
		}
	})

	t.Run("deferred-rollback-queue", func(t *testing.T) {
		var ledger Ledger
		ledger.DeferRollback("doc1")
		ledger.DeferRollback("doc2")
		items := ledger.TakeDeferredRollbacks()
		if len(items) != 2 || items[0] != "doc1" || ledger.DeferredRollbacks != nil {
			t.Fatalf("deferred = %v", items)
		}
		ledger.DeferRollback("doc3")
		ledger.ClearDeferredRollbacks()
		if ledger.DeferredRollbacks != nil {
			t.Fatal("clear failed")
		}
	})

	t.Run("authorized-asset-backup-quota", func(t *testing.T) {
		root := t.TempDir()
		outside := t.TempDir()
		docPath := filepath.Join(root, "note.md")
		external := filepath.Join(outside, "photo.png")
		// 1x1 PNG from imagecodec tests: encode via a minimal PNG bytes fixture.
		data := testPNG(t)
		if err := os.WriteFile(external, data, 0o600); err != nil {
			t.Fatal(err)
		}
		source := []byte("![photo](" + filepath.ToSlash(external) + ")\n")
		files := map[string][]byte{"workspace/note.md": source}
		readImage := func(documentPath, savedLocation, destination string, roots []string) ([]byte, string, error) {
			if roots == nil {
				return nil, "", os.ErrNotExist
			}
			return data, external, nil
		}
		opts := AuthorizedBackupOptions{Root: root, AuthorizedRoots: []string{outside}, ReadImage: readImage}
		if err := CollectAuthorizedAssets(files, opts); err != nil {
			t.Fatal(err)
		}
		projected := files["workspace/note.md"]
		if !bytes.Contains(projected, []byte("assets/imported/")) {
			t.Fatalf("projection not rewritten: %q", projected)
		}
		if err := os.WriteFile(docPath, source, 0o600); err != nil {
			t.Fatal(err)
		}
		// Quota failure when archived assets already fill the media cap.
		big := map[string][]byte{"workspace/note.md": source}
		big["workspace/filler.bin"] = make([]byte, syncbackup.MaxSyncAssetsTotalBytes-int64(len(data))+1)
		if err := CollectAuthorizedAssets(big, opts); err == nil {
			t.Fatal("quota overflow was accepted")
		}
		// Pure repair helpers.
		if MissingImageName("assets/missing%20photo.png") != "missing photo.png" {
			t.Fatalf("missing name = %q", MissingImageName("assets/missing%20photo.png"))
		}
		if markdownmedia.LocalImageAssetPath(data, ".png") != workspace.PNGAssetPath(data) {
			t.Fatal("png asset path mismatch")
		}
		digest := sha256.Sum256(data)
		if got := markdownmedia.LocalImageAssetPath(data, ".jpeg"); !strings.HasSuffix(got, ".jpg") || !strings.Contains(got, hexString(digest[:])) {
			t.Fatalf("jpeg asset path = %q", got)
		}
	})
}

func hexString(b []byte) string {
	const digits = "0123456789abcdef"
	out := make([]byte, len(b)*2)
	for i, v := range b {
		out[i*2], out[i*2+1] = digits[v>>4], digits[v&0xf]
	}
	return string(out)
}

func testPNG(t *testing.T) []byte {
	t.Helper()
	// 1x1 opaque red PNG.
	return []byte{
		0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a,
		0x00, 0x00, 0x00, 0x0d, 0x49, 0x48, 0x44, 0x52,
		0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
		0x08, 0x02, 0x00, 0x00, 0x00, 0x90, 0x77, 0x53,
		0xde, 0x00, 0x00, 0x00, 0x0c, 0x49, 0x44, 0x41,
		0x54, 0x08, 0xd7, 0x63, 0xf8, 0xcf, 0xc0, 0x00,
		0x00, 0x03, 0x01, 0x01, 0x00, 0x18, 0xdd, 0x8d,
		0xb0, 0x00, 0x00, 0x00, 0x00, 0x49, 0x45, 0x4e,
		0x44, 0xae, 0x42, 0x60, 0x82,
	}
}

var _ = imagecodec.MaxBytes
