package workspace

import (
	"archive/zip"
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestWriteNewDOCX(t *testing.T) {
	var data bytes.Buffer
	archive := zip.NewWriter(&data)
	for _, name := range []string{"[Content_Types].xml", "_rels/.rels", "word/document.xml"} {
		part, err := archive.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write([]byte("<xml/>")); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	target := filepath.Join(root, "export.DOCX")
	if err := WriteNewDOCX(target, data.Bytes()); err != nil {
		t.Fatal(err)
	}
	if err := WriteNewDOCX(target, data.Bytes()); !errors.Is(err, ErrConflict) {
		t.Fatalf("overwrite error=%v", err)
	}
	link := filepath.Join(root, "linked.docx")
	if err := os.Symlink(target, link); err == nil {
		if err := WriteNewDOCX(link, data.Bytes()); !errors.Is(err, ErrConflict) {
			t.Fatalf("symlink target error=%v", err)
		}
	} else {
		t.Logf("symlink unavailable: %v", err)
	}
	if actual, err := os.ReadFile(target); err != nil || !bytes.Equal(actual, data.Bytes()) {
		t.Fatalf("export not preserved: %v", err)
	}
	if err := WriteNewDOCX(filepath.Join(root, "wrong.zip"), data.Bytes()); !errors.Is(err, ErrInvalidDOCXExport) {
		t.Fatalf("wrong extension error=%v", err)
	}
	invalid := filepath.Join(root, "invalid.docx")
	if err := WriteNewDOCX(invalid, data.Bytes()[:data.Len()/2]); !errors.Is(err, ErrInvalidDOCXExport) {
		t.Fatalf("truncated export error=%v", err)
	}
	if _, err := os.Lstat(invalid); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("invalid export left a target: %v", err)
	}
	if staged, err := filepath.Glob(filepath.Join(root, ".markstack-*")); err != nil || len(staged) != 0 {
		t.Fatalf("temporary files remain: %v, %v", staged, err)
	}
}

func TestWriteNewHTMLPublishesOnlyFreshTarget(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "export.html")
	want := []byte("<!doctype html><h1>中文</h1>")
	if err := WriteNew(target, want); err != nil {
		t.Fatal(err)
	}
	actual, err := os.ReadFile(target)
	if err != nil || !bytes.Equal(actual, want) {
		t.Fatalf("new export=%q, %v", actual, err)
	}
	if err := WriteNew(target, []byte("replace")); !errors.Is(err, ErrConflict) {
		t.Fatalf("existing target error=%v", err)
	}
	if actual, _ := os.ReadFile(target); !bytes.Equal(actual, want) {
		t.Fatalf("existing target overwritten: %q", actual)
	}
	if err := WriteNew(filepath.Join(root, "wrong.md"), want); err == nil {
		t.Fatal("export accepted a non-HTML target")
	}
}

func TestWriteNewHTMLNeverFollowsExistingTargetSymlink(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(t.TempDir(), "outside.html")
	if err := os.WriteFile(outside, []byte("private"), 0600); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(root, "linked.html")
	if err := os.Symlink(outside, target); err != nil {
		t.Fatal(err)
	}
	if err := WriteNew(target, []byte("new")); !errors.Is(err, ErrConflict) {
		t.Fatalf("symlink export=%v", err)
	}
	if data, err := os.ReadFile(outside); err != nil || string(data) != "private" {
		t.Fatalf("outside target modified: %q, %v", data, err)
	}
	if staged, err := filepath.Glob(filepath.Join(root, ".markstack-*")); err != nil || len(staged) != 0 {
		t.Fatalf("temporary files remain: %v, %v", staged, err)
	}
}

func TestWriteNewPDFAllowsBinaryAndRejectsOverwrite(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "export.pdf")
	want := []byte("%PDF-1.4\n\x00binary\n%%EOF\n")
	if err := WriteNewPDF(target, want); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(target); err != nil || !bytes.Equal(data, want) {
		t.Fatalf("PDF output=%q, %v", data, err)
	}
	if err := WriteNewPDF(target, want); !errors.Is(err, ErrConflict) {
		t.Fatalf("existing PDF target error=%v", err)
	}
	if data, err := os.ReadFile(target); err != nil || !bytes.Equal(data, want) {
		t.Fatalf("existing PDF changed=%q, %v", data, err)
	}
	for _, invalid := range []struct {
		name string
		path string
		data []byte
	}{
		{"extension", "wrong.html", want},
		{"header", "bad.pdf", []byte("not a PDF\n%%EOF")},
		{"truncated", "truncated.pdf", []byte("%PDF-1.4\nmissing trailer")},
	} {
		if err := WriteNewPDF(filepath.Join(root, invalid.path), invalid.data); !errors.Is(err, ErrInvalidPDFExport) {
			t.Errorf("%s error=%v", invalid.name, err)
		}
	}
}

func TestWriteNewPDFNeverFollowsExistingTargetSymlink(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(t.TempDir(), "outside.pdf")
	if err := os.WriteFile(outside, []byte("private"), 0600); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(root, "linked.pdf")
	if err := os.Symlink(outside, target); err != nil {
		t.Fatal(err)
	}
	if err := WriteNewPDF(target, []byte("%PDF-1.4\n%%EOF")); !errors.Is(err, ErrConflict) {
		t.Fatalf("symlink PDF target error=%v", err)
	}
	if data, err := os.ReadFile(outside); err != nil || string(data) != "private" {
		t.Fatalf("outside PDF modified: %q, %v", data, err)
	}
}

func TestWriteExportReplacesRegularFileAndBlocksSymlink(t *testing.T) {
	root := t.TempDir()
	var validDOCX bytes.Buffer
	zw := zip.NewWriter(&validDOCX)
	for _, name := range []string{"[Content_Types].xml", "_rels/.rels", "word/document.xml"} {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte("<xml/>")); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		ext   string
		first []byte
		next  []byte
		write func(string, []byte) error
	}{
		{"pdf", []byte("%PDF-1.4\nfirst\n%%EOF\n"), []byte("%PDF-1.4\nreplaced\n%%EOF\n"), WriteExportPDF},
		{"html", []byte("<html>first</html>"), []byte("<html>replaced</html>"), WriteExportHTML},
		{"docx", validDOCX.Bytes(), validDOCX.Bytes(), WriteExportDOCX},
	}

	for _, tc := range cases {
		t.Run(tc.ext, func(t *testing.T) {
			target := filepath.Join(root, "doc."+tc.ext)
			if err := tc.write(target, tc.first); err != nil {
				t.Fatalf("initial write failed: %v", err)
			}
			if err := os.Chmod(target, 0600); err != nil {
				t.Fatal(err)
			}
			if err := tc.write(target, tc.next); err != nil {
				t.Fatalf("overwrite regular file failed: %v", err)
			}
			got, err := os.ReadFile(target)
			if err != nil || !bytes.Equal(got, tc.next) {
				t.Fatalf("overwritten content mismatch: err=%v len=%d", err, len(got))
			}
			info, err := os.Stat(target)
			if err != nil || runtime.GOOS != "windows" && info.Mode().Perm() != 0600 {
				t.Fatalf("mode not preserved: info=%v err=%v", info, err)
			}

			outside := filepath.Join(t.TempDir(), "outside."+tc.ext)
			if err := os.WriteFile(outside, []byte("keep"), 0600); err != nil {
				t.Fatal(err)
			}
			link := filepath.Join(root, "link."+tc.ext)
			if err := os.Symlink(outside, link); err != nil {
				t.Fatal(err)
			}
			if err := tc.write(link, tc.next); !errors.Is(err, ErrConflict) {
				t.Fatalf("expected ErrConflict for symlink, got %v", err)
			}
			if data, err := os.ReadFile(outside); err != nil || string(data) != "keep" {
				t.Fatalf("symlink target modified: %q err=%v", data, err)
			}

			dir := filepath.Join(root, "dir."+tc.ext)
			if err := os.Mkdir(dir, 0755); err != nil {
				t.Fatal(err)
			}
			if err := tc.write(dir, tc.next); !errors.Is(err, ErrConflict) {
				t.Fatalf("expected ErrConflict for dir, got %v", err)
			}
		})
	}
}
