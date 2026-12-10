//go:build perfgate

package session

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"markstack/internal/workspace"
)

func largeEncodingBoundaryRaw(t *testing.T, kind workspace.TextEncoding) []byte {
	t.Helper()
	limit := workspace.MaxDocumentSize
	if kind == workspace.EncodingUTF8 {
		raw := bytes.Repeat([]byte{'a'}, limit)
		raw[len(raw)-1] = 'x'
		return raw
	}
	if kind == workspace.EncodingUTF16LE || kind == workspace.EncodingUTF16BE {
		// BOM + this prefix have equal raw/UTF-8 lengths; every subsequent
		// Chinese/ASCII pair contributes four bytes to each representation.
		value := "中中é" + strings.Repeat("中x", (limit-8)/4)
		raw, err := workspace.EncodeText(value, kind, true)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	// Preserve both valid euro spellings. GB18030's real U+FFFD character
	// balances raw/decoded expansion so both hit the cap in the same file.
	raw := []byte{0x80, '|', 0xa2, 0xe3}
	if kind == workspace.EncodingGB18030 {
		balance, err := workspace.EncodeText("\ufffd\ufffd\ufffd", kind, false)
		if err != nil {
			t.Fatal(err)
		}
		raw = append(raw, balance...)
		unit, err := workspace.EncodeText("中\ufffd", kind, false)
		if err != nil {
			t.Fatal(err)
		}
		raw = append(raw, bytes.Repeat(unit, (limit-len(raw)-1)/len(unit))...)
		raw = append(raw, bytes.Repeat([]byte{'a'}, limit-len(raw)-1)...)
	} else {
		unit, err := workspace.EncodeText("中", kind, false)
		if err != nil {
			t.Fatal(err)
		}
		count := (limit - 7 - 1) / 3
		raw = append(raw, bytes.Repeat(unit, count)...)
		raw = append(raw, bytes.Repeat([]byte{'a'}, limit-7-count*3-1)...)
	}
	return append(raw, 'x')
}

// This opt-in milestone gate writes large journals; ordinary focused editing
// tests stay small. It verifies actual production caps, not an overlay.
func TestLegacyEncoding32MiBRecoveryBoundaries(t *testing.T) {
	if workspace.MaxDocumentSize != 32<<20 || maxDraftBytes != workspace.MaxDocumentSize || maxRecoveryBytes != 128<<20 {
		t.Fatal("document and recovery budgets no longer match the verified 32 MiB candidate")
	}
	for _, kind := range []workspace.TextEncoding{workspace.EncodingUTF8, workspace.EncodingUTF16LE, workspace.EncodingUTF16BE, workspace.EncodingGB18030, workspace.EncodingGBK} {
		t.Run(kind.String(), func(t *testing.T) {
			raw := largeEncodingBoundaryRaw(t, kind)
			path := filepath.Join(t.TempDir(), "boundary.md")
			if err := os.WriteFile(path, raw, 0600); err != nil {
				t.Fatal(err)
			}
			s := New()
			d, err := s.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			if kind == workspace.EncodingGBK {
				if err := s.ReopenEncoding(s.Active, kind); err != nil {
					t.Fatal(err)
				}
			}
			if d.ReadOnly() || len(d.Text()) != workspace.MaxDocumentSize || len(raw) > workspace.MaxDocumentSize {
				t.Fatalf("boundary opened incorrectly: raw=%d decoded=%d readonly=%v", len(raw), len(d.Text()), d.ReadOnly())
			}
			if err := d.EditRange(len(d.Text())-1, len(d.Text()), "y"); err != nil {
				t.Fatal(err)
			}
			snapshot := s.RecoverySnapshot()
			if len(snapshot.Drafts) != 1 {
				t.Fatal("large dirty draft was omitted")
			}
			draft := snapshot.Drafts[0]
			sourceBytes := 0
			if draft.Source != nil {
				sourceBytes = len(draft.Source.Raw)
				for _, origin := range draft.Source.Origins {
					sourceBytes += len(origin)
				}
			}
			store := RecoveryStore{Path: filepath.Join(t.TempDir(), "private", "recovery.json")}
			started := time.Now()
			if err := store.Save(snapshot); err != nil {
				t.Fatal(err)
			}
			writeTime := time.Since(started)
			info, err := os.Stat(store.Path)
			if err != nil || info.Size() > maxRecoveryBytes {
				t.Fatalf("journal=%v err=%v", info, err)
			}
			t.Logf("RECOVERY32 encoding=%s body_bytes=%d saved_bytes=%d source_raw_bytes=%d journal_bytes=%d budget_bytes=%d write_ms=%.3f", kind, len(draft.Body), len(draft.Saved), sourceBytes, info.Size(), maxRecoveryBytes, float64(writeTime)/float64(time.Millisecond))
			tail, err := workspace.EncodeText("y", kind, false)
			if err != nil {
				t.Fatal(err)
			}
			copy(raw[len(raw)-len(tail):], tail)
			want := sha256.Sum256(raw)
			raw, s, d = nil, nil, nil
			snapshot, draft = RecoverySnapshot{}, RecoveryDraft{}
			runtime.GC()
			started = time.Now()
			loaded, err := store.Load()
			if err != nil {
				t.Fatal(err)
			}
			restored := New()
			if err := restored.RestoreRecovery(loaded); err != nil {
				t.Fatal(err)
			}
			if !restored.Current().Dirty() || restored.Current().Encoding() != kind {
				t.Fatal("restored draft lost its content or encoding")
			}
			if err := restored.Save(restored.Active, ""); err != nil {
				t.Fatal(err)
			}
			readTime := time.Since(started)
			got, err := os.ReadFile(path)
			if err != nil || sha256.Sum256(got) != want {
				t.Fatalf("restored raw bytes changed: err=%v", err)
			}
			t.Logf("RECOVERY32 encoding=%s load_restore_save_ms=%.3f output_bytes=%d", kind, float64(readTime)/float64(time.Millisecond), len(got))
		})
	}
}

func TestExplicitLineEndingConversionRejects32MiBRawExpansion(t *testing.T) {
	for _, kind := range []workspace.TextEncoding{workspace.EncodingUTF8, workspace.EncodingUTF16LE, workspace.EncodingGB18030} {
		t.Run(kind.String(), func(t *testing.T) {
			var raw []byte
			switch kind {
			case workspace.EncodingUTF8:
				raw = bytes.Repeat([]byte{'a'}, workspace.MaxDocumentSize)
				copy(raw, []byte{0xef, 0xbb, 0xbf})
				raw[len(raw)-1] = '\n'
			case workspace.EncodingUTF16LE:
				var err error
				raw, err = workspace.EncodeText(strings.Repeat("a", (workspace.MaxDocumentSize-2)/2-1)+"\n", kind, true)
				if err != nil {
					t.Fatal(err)
				}
			case workspace.EncodingGB18030:
				raw = []byte{0x80, '|', 0xa2, 0xe3}
				unit, err := workspace.EncodeText("\ufffd", kind, false)
				if err != nil {
					t.Fatal(err)
				}
				raw = append(raw, bytes.Repeat(unit, (workspace.MaxDocumentSize-len(raw)-1)/len(unit))...)
				raw = append(raw, bytes.Repeat([]byte{'a'}, workspace.MaxDocumentSize-len(raw)-1)...)
				raw = append(raw, '\n')
			}
			if len(raw) != workspace.MaxDocumentSize {
				t.Fatal("fixture missed raw boundary")
			}
			_, d, path := legacyDocument(t, raw)
			if len(d.Text()) >= workspace.MaxDocumentSize {
				t.Fatal("fixture must isolate raw expansion below the decoded limit")
			}
			before, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			if changed, err := d.ConvertLineEndings("\r\n"); changed || !errors.Is(err, workspace.ErrDocumentTooLarge) {
				t.Fatalf("raw expansion changed=%v err=%v", changed, err)
			}
			if d.Dirty() || d.Newline() != "\n" || d.Editor.CanUndo() {
				t.Fatal("size refusal changed draft or native history")
			}
			after, err := os.Stat(path)
			if err != nil || !os.SameFile(before, after) || !before.ModTime().Equal(after.ModTime()) {
				t.Fatal("refusal wrote the original file")
			}
			assertDiskBytes(t, path, raw)
		})
	}
}
