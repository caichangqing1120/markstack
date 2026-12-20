package workspace

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLinuxTrashWritesRecoverablePayloadAndMetadata(t *testing.T) {
	root := t.TempDir()
	dataHome := filepath.Join(root, "private", "xdg")
	t.Setenv("XDG_DATA_HOME", dataHome)
	const name = "旧 档案 #1.md"
	path := filepath.Join(root, name)
	if err := os.WriteFile(path, []byte("recover me"), 0600); err != nil {
		t.Fatal(err)
	}
	result, err := Trash(root, name)
	if err != nil || result.Original != path {
		t.Fatalf("trash result=%+v err=%v", result, err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("source remains: %v", err)
	}
	if data, err := os.ReadFile(result.Trashed); err != nil || string(data) != "recover me" {
		t.Fatalf("payload=%q err=%v", data, err)
	}
	metadata, err := os.ReadFile(filepath.Join(dataHome, "Trash", "info", filepath.Base(result.Trashed)+".trashinfo"))
	if err != nil || !strings.HasPrefix(string(metadata), "[Trash Info]\nPath="+(&url.URL{Path: path}).EscapedPath()+"\nDeletionDate=") {
		t.Fatalf("metadata=%q err=%v", metadata, err)
	}
}

func TestLinuxTrashRejectsSymlinkAndUnsafeTrashDirectory(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_DATA_HOME", root)
	path := filepath.Join(root, "keep.md")
	if err := os.WriteFile(path, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(path, filepath.Join(root, "link.md")); err != nil {
		t.Fatal(err)
	}
	if _, err := Trash(root, "link.md"); !errors.Is(err, ErrOutsideWorkspace) {
		t.Fatalf("symlink accepted: %v", err)
	}
	if err := os.Symlink(t.TempDir(), filepath.Join(root, "Trash")); err != nil {
		t.Fatal(err)
	}
	if _, err := Trash(root, "keep.md"); err == nil {
		t.Fatal("symlinked destination accepted")
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "keep" {
		t.Fatalf("source changed: %q %v", data, err)
	}
}

func TestLinuxTrashHandlesDuplicateNamesWithCollisionSuffix(t *testing.T) {
	root := t.TempDir()
	dataHome := filepath.Join(root, "xdg")
	t.Setenv("XDG_DATA_HOME", dataHome)

	for i, body := range []string{"first", "second", "third"} {
		p := filepath.Join(root, "note.md")
		if err := os.WriteFile(p, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		res, err := Trash(root, "note.md")
		if err != nil {
			t.Fatalf("trash #%d failed: %v", i+1, err)
		}
		data, err := os.ReadFile(res.Trashed)
		if err != nil || string(data) != body {
			t.Fatalf("trash #%d payload=%q err=%v", i+1, data, err)
		}
		info := filepath.Join(dataHome, "Trash", "info", filepath.Base(res.Trashed)+".trashinfo")
		if _, err := os.Stat(info); err != nil {
			t.Fatalf("trash #%d missing info %s: %v", i+1, info, err)
		}
	}
}

func TestLinuxTrashCrossMountStickyAndFallback(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	homeXDG := filepath.Join(base, "home-xdg")
	topDir := filepath.Join(base, "mount-usb")
	workspaceDir := filepath.Join(topDir, "notes")
	if err := os.MkdirAll(homeXDG, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(workspaceDir, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_DATA_HOME", homeXDG)

	// Virtualize mount boundary: anything inside topDir is dev 200, outside is dev 100.
	mountHook := func(p string, st freedesktopStat) freedesktopStat {
		if isSubpath(filepath.ToSlash(topDir), filepath.ToSlash(p)) {
			st.Dev = 200
		} else {
			st.Dev = 100
		}
		return st
	}

	// Case 1: $topdir/.Trash with sticky bit -> uses $topdir/.Trash/$uid with relative Path=.
	dotTrash := filepath.Join(topDir, ".Trash")
	if err := os.Mkdir(dotTrash, 0777); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dotTrash, os.ModeSticky|0777); err != nil {
		t.Fatal(err)
	}
	file1 := filepath.Join(workspaceDir, "sticky #1.md")
	if err := os.WriteFile(file1, []byte("sticky-ok"), 0600); err != nil {
		t.Fatal(err)
	}
	res1, err := trashLinuxWithStatHook(workspaceDir, "sticky #1.md", nil, mountHook)
	if err != nil {
		t.Fatalf("sticky .Trash failed: %v", err)
	}
	uidStr := fmt.Sprintf("%d", os.Geteuid())
	wantPrefix := filepath.Join(topDir, ".Trash", uidStr, "files") + string(filepath.Separator)
	if !strings.HasPrefix(res1.Trashed, wantPrefix) {
		t.Fatalf("res1.Trashed=%q want prefix %q", res1.Trashed, wantPrefix)
	}
	info1, err := os.ReadFile(filepath.Join(topDir, ".Trash", uidStr, "info", filepath.Base(res1.Trashed)+".trashinfo"))
	if err != nil {
		t.Fatal(err)
	}
	wantPath1 := (&url.URL{Path: "notes/sticky #1.md"}).EscapedPath()
	if !strings.HasPrefix(string(info1), "[Trash Info]\nPath="+wantPath1+"\nDeletionDate=") {
		t.Fatalf("info1=%q want relative Path=%q", info1, wantPath1)
	}

	// Case 2: Remove sticky bit from .Trash -> must fall back to $topdir/.Trash-$uid.
	if err := os.Chmod(dotTrash, 0777); err != nil {
		t.Fatal(err)
	}
	file2 := filepath.Join(workspaceDir, "fallback.md")
	if err := os.WriteFile(file2, []byte("fallback-ok"), 0600); err != nil {
		t.Fatal(err)
	}
	res2, err := trashLinuxWithStatHook(workspaceDir, "fallback.md", nil, mountHook)
	if err != nil {
		t.Fatalf("fallback .Trash-$uid failed: %v", err)
	}
	wantPrefix2 := filepath.Join(topDir, ".Trash-"+uidStr, "files") + string(filepath.Separator)
	if !strings.HasPrefix(res2.Trashed, wantPrefix2) {
		t.Fatalf("res2.Trashed=%q want prefix %q", res2.Trashed, wantPrefix2)
	}
	info2, err := os.ReadFile(filepath.Join(topDir, ".Trash-"+uidStr, "info", filepath.Base(res2.Trashed)+".trashinfo"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(info2), "[Trash Info]\nPath=notes/fallback.md\nDeletionDate=") {
		t.Fatalf("info2=%q", info2)
	}

	// Case 3: Symlinked .Trash and read-only topDir -> ErrTrashUnsupported, source untouched.
	roTop := filepath.Join(base, "mount-ro")
	roWork := filepath.Join(roTop, "notes")
	if err := os.MkdirAll(roWork, 0700); err != nil {
		t.Fatal(err)
	}
	file3 := filepath.Join(roWork, "intact.md")
	if err := os.WriteFile(file3, []byte("must stay"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(roTop, 0555); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chmod(roTop, 0700) }()
	roHook := func(p string, st freedesktopStat) freedesktopStat {
		if isSubpath(filepath.ToSlash(roTop), filepath.ToSlash(p)) {
			st.Dev = 300
		} else {
			st.Dev = 100
		}
		return st
	}
	if os.Geteuid() != 0 {
		if _, err := trashLinuxWithStatHook(roWork, "intact.md", nil, roHook); !errors.Is(err, ErrTrashUnsupported) {
			t.Fatalf("read-only topdir got err=%v want ErrTrashUnsupported", err)
		}
		if data, err := os.ReadFile(file3); err != nil || string(data) != "must stay" {
			t.Fatalf("source damaged: %q %v", data, err)
		}
	}
}
