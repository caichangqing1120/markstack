package workspace

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"
)

type mockFSDirNode struct {
	dev      uint64
	uid      uint32
	mode     uint32
	isDir    bool
	symlink  string
	readOnly bool
	noAccess bool
	content  []byte
}

type mockFreedesktopFS struct {
	mu          sync.Mutex
	nodes       map[string]*mockFSDirNode
	roDevs      map[uint64]bool
	forceExdev  bool
	onBeforeRen func()
}

func newMockFreedesktopFS() *mockFreedesktopFS {
	return &mockFreedesktopFS{
		nodes: map[string]*mockFSDirNode{
			"/": {dev: 1, uid: 0, mode: 0o040755, isDir: true},
		},
		roDevs: map[uint64]bool{},
	}
}

func (fs *mockFreedesktopFS) addDir(p string, dev uint64, uid uint32, mode uint32) {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	p = path.Clean(p)
	fs.nodes[p] = &mockFSDirNode{dev: dev, uid: uid, mode: 0o040000 | (mode & 0o7777), isDir: true}
}

func (fs *mockFreedesktopFS) addFile(p string, dev uint64, uid uint32, content []byte) {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	p = path.Clean(p)
	cp := append([]byte(nil), content...)
	fs.nodes[p] = &mockFSDirNode{dev: dev, uid: uid, mode: 0o100600, isDir: false, content: cp}
}

func (fs *mockFreedesktopFS) addSymlink(p, target string, dev uint64, uid uint32) {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	p = path.Clean(p)
	fs.nodes[p] = &mockFSDirNode{dev: dev, uid: uid, mode: 0o120777, symlink: target}
}

func (fs *mockFreedesktopFS) setReadOnly(p string) {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	if n := fs.nodes[path.Clean(p)]; n != nil {
		n.readOnly = true
	}
}

func (fs *mockFreedesktopFS) setNoAccess(p string) {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	if n := fs.nodes[path.Clean(p)]; n != nil {
		n.noAccess = true
	}
}

func (fs *mockFreedesktopFS) getNode(p string) (*mockFSDirNode, bool) {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	n, ok := fs.nodes[path.Clean(p)]
	if !ok {
		return nil, false
	}
	cp := *n
	cp.content = append([]byte(nil), n.content...)
	return &cp, true
}

func (fs *mockFreedesktopFS) statLocked(p string, follow bool) (freedesktopStat, error) {
	cur := path.Clean(p)
	for depth := 0; depth < 8; depth++ {
		n, ok := fs.nodes[cur]
		if !ok {
			return freedesktopStat{}, os.ErrNotExist
		}
		if n.noAccess {
			return freedesktopStat{}, os.ErrPermission
		}
		if n.symlink != "" {
			if !follow {
				return freedesktopStat{Dev: n.dev, Uid: n.uid, Mode: n.mode, IsSymlink: true}, nil
			}
			if strings.HasPrefix(n.symlink, "/") {
				cur = path.Clean(n.symlink)
			} else {
				cur = path.Join(path.Dir(cur), n.symlink)
			}
			continue
		}
		return freedesktopStat{Dev: n.dev, Uid: n.uid, Mode: n.mode, IsDir: n.isDir}, nil
	}
	return freedesktopStat{}, errFreedesktopNoFollow
}

func (fs *mockFreedesktopFS) mkdirLocked(p string, perm os.FileMode, euid uint32) error {
	p = path.Clean(p)
	if _, exists := fs.nodes[p]; exists {
		parent := fs.nodes[path.Dir(p)]
		if parent != nil && (parent.readOnly || fs.roDevs[parent.dev]) {
			return errFreedesktopReadOnly
		}
		return os.ErrExist
	}
	parent, ok := fs.nodes[path.Dir(p)]
	if !ok {
		return os.ErrNotExist
	}
	if !parent.isDir || parent.symlink != "" {
		return errFreedesktopNoFollow
	}
	if parent.readOnly || fs.roDevs[parent.dev] {
		return errFreedesktopReadOnly
	}
	if parent.noAccess || (parent.uid == euid && parent.mode&0o0200 == 0) || (parent.uid != euid && parent.mode&0o0002 == 0) {
		return os.ErrPermission
	}
	fs.nodes[p] = &mockFSDirNode{
		dev:   parent.dev,
		uid:   euid,
		mode:  0o040000 | (uint32(perm) & 0o7777),
		isDir: true,
	}
	return nil
}

func (fs *mockFreedesktopFS) mkdirAllLocked(p string, perm os.FileMode, euid uint32) error {
	p = path.Clean(p)
	if p == "/" {
		return nil
	}
	if _, ok := fs.nodes[p]; ok {
		return nil
	}
	if err := fs.mkdirAllLocked(path.Dir(p), perm, euid); err != nil {
		return err
	}
	err := fs.mkdirLocked(p, perm, euid)
	if errors.Is(err, os.ErrExist) {
		return nil
	}
	return err
}

func (fs *mockFreedesktopFS) openDirLocked(p string, euid uint32) (freedesktopDir, error) {
	p = path.Clean(p)
	n, ok := fs.nodes[p]
	if !ok {
		return nil, os.ErrNotExist
	}
	if n.noAccess {
		return nil, os.ErrPermission
	}
	if n.symlink != "" || !n.isDir {
		return nil, errFreedesktopNoFollow
	}
	return &mockFreedesktopDir{fs: fs, path: p, euid: euid}, nil
}

type mockFreedesktopDir struct {
	fs   *mockFreedesktopFS
	path string
	euid uint32
}

func (d *mockFreedesktopDir) Path() string { return d.path }

func (d *mockFreedesktopDir) Stat() (freedesktopStat, error) {
	d.fs.mu.Lock()
	defer d.fs.mu.Unlock()
	return d.fs.statLocked(d.path, false)
}

func (d *mockFreedesktopDir) MkdirAt(name string, perm os.FileMode) error {
	d.fs.mu.Lock()
	defer d.fs.mu.Unlock()
	return d.fs.mkdirLocked(path.Join(d.path, name), perm, d.euid)
}

func (d *mockFreedesktopDir) OpenDirAt(name string) (freedesktopDir, error) {
	d.fs.mu.Lock()
	defer d.fs.mu.Unlock()
	return d.fs.openDirLocked(path.Join(d.path, name), d.euid)
}

func (d *mockFreedesktopDir) CreateExclusiveFileAt(name string, perm os.FileMode, data []byte) error {
	d.fs.mu.Lock()
	defer d.fs.mu.Unlock()
	parent, ok := d.fs.nodes[d.path]
	if !ok || !parent.isDir {
		return os.ErrNotExist
	}
	if parent.readOnly || d.fs.roDevs[parent.dev] {
		return errFreedesktopReadOnly
	}
	if parent.noAccess || (parent.uid == d.euid && parent.mode&0o0200 == 0) || (parent.uid != d.euid && parent.mode&0o0002 == 0) {
		return os.ErrPermission
	}
	full := path.Join(d.path, name)
	if _, exists := d.fs.nodes[full]; exists {
		return os.ErrExist
	}
	d.fs.nodes[full] = &mockFSDirNode{
		dev:     parent.dev,
		uid:     d.euid,
		mode:    0o100000 | (uint32(perm) & 0o7777),
		isDir:   false,
		content: append([]byte(nil), data...),
	}
	return nil
}

func (d *mockFreedesktopDir) UnlinkAt(name string) error {
	d.fs.mu.Lock()
	defer d.fs.mu.Unlock()
	full := path.Join(d.path, name)
	if _, ok := d.fs.nodes[full]; !ok {
		return os.ErrNotExist
	}
	delete(d.fs.nodes, full)
	return nil
}

func (d *mockFreedesktopDir) Close() error { return nil }

func (fs *mockFreedesktopFS) env(euid uint32, xdgDataHome, homeDir, srcDir string) freedesktopEnv {
	fixedTime := time.Date(2026, 12, 20, 10, 20, 30, 0, time.UTC)
	return freedesktopEnv{
		euid: euid,
		getenv: func(k string) string {
			if k == "XDG_DATA_HOME" {
				return xdgDataHome
			}
			return ""
		},
		userHomeDir: func() (string, error) {
			if homeDir == "" {
				return "", errors.New("no home")
			}
			return homeDir, nil
		},
		now: func() time.Time { return fixedTime },
		stat: func(p string) (freedesktopStat, error) {
			fs.mu.Lock()
			defer fs.mu.Unlock()
			return fs.statLocked(p, true)
		},
		lstat: func(p string) (freedesktopStat, error) {
			fs.mu.Lock()
			defer fs.mu.Unlock()
			return fs.statLocked(p, false)
		},
		mkdir: func(p string, perm os.FileMode) error {
			fs.mu.Lock()
			defer fs.mu.Unlock()
			return fs.mkdirLocked(p, perm, euid)
		},
		mkdirAll: func(p string, perm os.FileMode) error {
			fs.mu.Lock()
			defer fs.mu.Unlock()
			return fs.mkdirAllLocked(p, perm, euid)
		},
		openDir: func(p string) (freedesktopDir, error) {
			fs.mu.Lock()
			defer fs.mu.Unlock()
			return fs.openDirLocked(p, euid)
		},
		renameFile: func(srcName string, dstDir freedesktopDir, dstName string) error {
			if fs.onBeforeRen != nil {
				fs.onBeforeRen()
			}
			fs.mu.Lock()
			defer fs.mu.Unlock()
			srcPath := path.Join(srcDir, srcName)
			dstPath := path.Join(dstDir.Path(), dstName)
			srcNode, ok := fs.nodes[srcPath]
			if !ok {
				return os.ErrNotExist
			}
			dstParent, ok := fs.nodes[dstDir.Path()]
			if !ok || !dstParent.isDir {
				return os.ErrNotExist
			}
			if dstParent.readOnly || fs.roDevs[dstParent.dev] || fs.roDevs[srcNode.dev] {
				return errFreedesktopReadOnly
			}
			if fs.forceExdev || srcNode.dev != dstParent.dev {
				return errFreedesktopCrossDevice
			}
			if _, exists := fs.nodes[dstPath]; exists {
				return os.ErrExist
			}
			delete(fs.nodes, srcPath)
			fs.nodes[dstPath] = srcNode
			return nil
		},
	}
}

func TestFreedesktopSameDeviceUsesHomeTrashAbsolutePath(t *testing.T) {
	const uid uint32 = 1000
	fs := newMockFreedesktopFS()
	fs.addDir("/home", 10, 0, 0o755)
	fs.addDir("/home/alice", 10, uid, 0o700)
	fs.addDir("/home/alice/notes", 10, uid, 0o700)
	filePath := "/home/alice/notes/旧 档案 #1 100%?.md"
	fs.addFile(filePath, 10, uid, []byte("hello home trash"))

	// XDG_DATA_HOME does not exist yet; ancestor /home/alice is on dev 10.
	env := fs.env(uid, "/home/alice/.local/share", "/home/alice", "/home/alice/notes")
	res, err := trashFreedesktop(env, filePath, path.Base(filePath), 10)
	if err != nil {
		t.Fatalf("trashFreedesktop failed: %v", err)
	}
	if res.Original != filePath {
		t.Fatalf("Original=%q want %q", res.Original, filePath)
	}
	wantTrashed := "/home/alice/.local/share/Trash/files/旧 档案 #1 100%?.md"
	if res.Trashed != wantTrashed {
		t.Fatalf("Trashed=%q want %q", res.Trashed, wantTrashed)
	}
	if _, ok := fs.getNode(filePath); ok {
		t.Fatal("source file still exists")
	}
	trashedNode, ok := fs.getNode(res.Trashed)
	if !ok || string(trashedNode.content) != "hello home trash" {
		t.Fatalf("trashed node=%+v ok=%v", trashedNode, ok)
	}
	infoPath := "/home/alice/.local/share/Trash/info/" + path.Base(res.Trashed) + ".trashinfo"
	infoNode, ok := fs.getNode(infoPath)
	if !ok {
		t.Fatalf("missing .trashinfo at %s", infoPath)
	}
	wantInfo := "[Trash Info]\nPath=" + (&url.URL{Path: filePath}).EscapedPath() + "\nDeletionDate=2026-12-20T10:20:30\n"
	if string(infoNode.content) != wantInfo {
		t.Fatalf("trashinfo:\ngot:  %q\nwant: %q", string(infoNode.content), wantInfo)
	}
}

func TestFreedesktopCrossMountUsesSharedDotTrashWithStickyBit(t *testing.T) {
	const uid uint32 = 1000
	fs := newMockFreedesktopFS()
	fs.addDir("/home", 10, 0, 0o755)
	fs.addDir("/home/alice", 10, uid, 0o700)
	fs.addDir("/mnt", 1, 0, 0o755)
	fs.addDir("/mnt/data", 20, 0, 0o755)
	fs.addDir("/mnt/data/.Trash", 20, 0, 0o1777) // sticky bit set!
	fs.addDir("/mnt/data/book", 20, uid, 0o755)
	filePath := "/mnt/data/book/第1章 草案 #2.md"
	fs.addFile(filePath, 20, uid, []byte("chapter one"))

	env := fs.env(uid, "/home/alice/.local/share", "/home/alice", "/mnt/data/book")
	res, err := trashFreedesktop(env, filePath, path.Base(filePath), 20)
	if err != nil {
		t.Fatalf("trashFreedesktop failed: %v", err)
	}
	wantTrashed := "/mnt/data/.Trash/1000/files/第1章 草案 #2.md"
	if res.Trashed != wantTrashed {
		t.Fatalf("Trashed=%q want %q", res.Trashed, wantTrashed)
	}
	// Verify XDG_DATA_HOME was NOT needlessly created for cross-mount trash.
	if _, ok := fs.getNode("/home/alice/.local/share"); ok {
		t.Fatal("XDG_DATA_HOME should not be created on cross-mount trash")
	}
	infoPath := "/mnt/data/.Trash/1000/info/第1章 草案 #2.md.trashinfo"
	infoNode, ok := fs.getNode(infoPath)
	if !ok {
		t.Fatalf("missing .trashinfo at %s", infoPath)
	}
	relEncoded := (&url.URL{Path: "book/第1章 草案 #2.md"}).EscapedPath()
	if strings.HasPrefix(relEncoded, "/") {
		t.Fatalf("relative Path must not start with /: %q", relEncoded)
	}
	wantInfo := "[Trash Info]\nPath=" + relEncoded + "\nDeletionDate=2026-12-20T10:20:30\n"
	if string(infoNode.content) != wantInfo {
		t.Fatalf("trashinfo:\ngot:  %q\nwant: %q", string(infoNode.content), wantInfo)
	}
}

func TestFreedesktopCrossMountFallbackToUserDotTrashUID(t *testing.T) {
	const uid uint32 = 1000
	cases := []struct {
		name  string
		setup func(fs *mockFreedesktopFS)
	}{
		{
			name:  "no .Trash directory",
			setup: func(fs *mockFreedesktopFS) {},
		},
		{
			name: ".Trash missing sticky bit (0777)",
			setup: func(fs *mockFreedesktopFS) {
				fs.addDir("/mnt/usb/.Trash", 20, 0, 0o0777)
			},
		},
		{
			name: ".Trash is symlink",
			setup: func(fs *mockFreedesktopFS) {
				fs.addDir("/mnt/usb/real-trash", 20, 0, 0o1777)
				fs.addSymlink("/mnt/usb/.Trash", "/mnt/usb/real-trash", 20, 0)
			},
		},
		{
			name: ".Trash is regular file",
			setup: func(fs *mockFreedesktopFS) {
				fs.addFile("/mnt/usb/.Trash", 20, 0, []byte("not a dir"))
			},
		},
		{
			name: ".Trash on different device",
			setup: func(fs *mockFreedesktopFS) {
				fs.addDir("/mnt/usb/.Trash", 99, 0, 0o1777)
			},
		},
		{
			name: ".Trash/$uid owned by another user",
			setup: func(fs *mockFreedesktopFS) {
				fs.addDir("/mnt/usb/.Trash", 20, 0, 0o1777)
				fs.addDir("/mnt/usb/.Trash/1000", 20, 2000, 0o0700)
			},
		},
		{
			name: ".Trash/$uid group-writable (0770)",
			setup: func(fs *mockFreedesktopFS) {
				fs.addDir("/mnt/usb/.Trash", 20, 0, 0o1777)
				fs.addDir("/mnt/usb/.Trash/1000", 20, uid, 0o0770)
			},
		},
		{
			name: ".Trash/$uid is symlink",
			setup: func(fs *mockFreedesktopFS) {
				fs.addDir("/mnt/usb/.Trash", 20, 0, 0o1777)
				fs.addDir("/mnt/usb/elsewhere", 20, uid, 0o0700)
				fs.addSymlink("/mnt/usb/.Trash/1000", "/mnt/usb/elsewhere", 20, uid)
			},
		},
		{
			name: ".Trash/$uid/files is symlink",
			setup: func(fs *mockFreedesktopFS) {
				fs.addDir("/mnt/usb/.Trash", 20, 0, 0o1777)
				fs.addDir("/mnt/usb/.Trash/1000", 20, uid, 0o0700)
				fs.addSymlink("/mnt/usb/.Trash/1000/files", "/tmp", 20, uid)
			},
		},
		{
			name: ".Trash/$uid is read-only (0500)",
			setup: func(fs *mockFreedesktopFS) {
				fs.addDir("/mnt/usb/.Trash", 20, 0, 0o1777)
				fs.addDir("/mnt/usb/.Trash/1000", 20, uid, 0o0500)
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fs := newMockFreedesktopFS()
			fs.addDir("/home", 10, 0, 0o755)
			fs.addDir("/home/alice", 10, uid, 0o700)
			fs.addDir("/mnt", 1, 0, 0o755)
			fs.addDir("/mnt/usb", 20, uid, 0o755)
			fs.addDir("/mnt/usb/sub", 20, uid, 0o755)
			filePath := "/mnt/usb/sub/draft 100%.md"
			fs.addFile(filePath, 20, uid, []byte("usb payload"))
			tc.setup(fs)

			env := fs.env(uid, "/home/alice/.local/share", "/home/alice", "/mnt/usb/sub")
			res, err := trashFreedesktop(env, filePath, path.Base(filePath), 20)
			if err != nil {
				t.Fatalf("expected fallback to .Trash-%d, got err: %v", uid, err)
			}
			wantTrashed := fmt.Sprintf("/mnt/usb/.Trash-%d/files/draft 100%%.md", uid)
			if res.Trashed != wantTrashed {
				t.Fatalf("Trashed=%q want %q", res.Trashed, wantTrashed)
			}
			infoPath := fmt.Sprintf("/mnt/usb/.Trash-%d/info/draft 100%%.md.trashinfo", uid)
			infoNode, ok := fs.getNode(infoPath)
			if !ok {
				t.Fatalf("missing .trashinfo at %s", infoPath)
			}
			wantInfo := "[Trash Info]\nPath=sub/draft%20100%25.md\nDeletionDate=2026-12-20T10:20:30\n"
			if string(infoNode.content) != wantInfo {
				t.Fatalf("trashinfo:\ngot:  %q\nwant: %q", string(infoNode.content), wantInfo)
			}
		})
	}
}

func TestFreedesktopCrossMountRootTopDirRelativePath(t *testing.T) {
	const uid uint32 = 1000
	fs := newMockFreedesktopFS()
	// Root filesystem is dev 1; /home is separate partition dev 10.
	fs.addDir("/home", 10, 0, 0o755)
	fs.addDir("/home/alice", 10, uid, 0o700)
	fs.addDir("/.Trash", 1, 0, 0o1777)
	fs.addDir("/var", 1, 0, 0o755)
	fs.addDir("/var/notes", 1, uid, 0o755)
	filePath := "/var/notes/hello world.md"
	fs.addFile(filePath, 1, uid, []byte("on root"))

	env := fs.env(uid, "/home/alice/.local/share", "/home/alice", "/var/notes")
	res, err := trashFreedesktop(env, filePath, path.Base(filePath), 1)
	if err != nil {
		t.Fatalf("trashFreedesktop failed: %v", err)
	}
	if res.Trashed != "/.Trash/1000/files/hello world.md" {
		t.Fatalf("Trashed=%q", res.Trashed)
	}
	infoNode, ok := fs.getNode("/.Trash/1000/info/hello world.md.trashinfo")
	if !ok {
		t.Fatal("missing .trashinfo")
	}
	wantInfo := "[Trash Info]\nPath=var/notes/hello%20world.md\nDeletionDate=2026-12-20T10:20:30\n"
	if string(infoNode.content) != wantInfo {
		t.Fatalf("trashinfo:\ngot:  %q\nwant: %q", string(infoNode.content), wantInfo)
	}
}

func TestFreedesktopReadOnlyOrUnwritableReturnsUnsupportedAndPreservesSource(t *testing.T) {
	const uid uint32 = 1000
	cases := []struct {
		name  string
		setup func(fs *mockFreedesktopFS)
	}{
		{
			name: "topdir on read-only mount",
			setup: func(fs *mockFreedesktopFS) {
				fs.roDevs[20] = true
			},
		},
		{
			name: "topdir owned by root without write permission and no .Trash",
			setup: func(fs *mockFreedesktopFS) {
				fs.addDir("/mnt/ro", 20, 0, 0o0755)
			},
		},
		{
			name: "topdir .Trash-$uid is symlink",
			setup: func(fs *mockFreedesktopFS) {
				fs.addDir("/mnt/ro", 20, uid, 0o0755)
				fs.addDir("/mnt/ro/other", 20, uid, 0o0700)
				fs.addSymlink("/mnt/ro/.Trash-1000", "/mnt/ro/other", 20, uid)
			},
		},
		{
			name: "topdir .Trash-$uid owned by another user",
			setup: func(fs *mockFreedesktopFS) {
				fs.addDir("/mnt/ro", 20, uid, 0o0755)
				fs.addDir("/mnt/ro/.Trash-1000", 20, 9999, 0o0700)
			},
		},
		{
			name: "topdir .Trash-$uid world-writable (0777)",
			setup: func(fs *mockFreedesktopFS) {
				fs.addDir("/mnt/ro", 20, uid, 0o0755)
				fs.addDir("/mnt/ro/.Trash-1000", 20, uid, 0o0777)
			},
		},
		{
			name: "topdir .Trash-$uid/info read-only (0500)",
			setup: func(fs *mockFreedesktopFS) {
				fs.addDir("/mnt/ro", 20, uid, 0o0755)
				fs.addDir("/mnt/ro/.Trash-1000", 20, uid, 0o0700)
				fs.addDir("/mnt/ro/.Trash-1000/files", 20, uid, 0o0700)
				fs.addDir("/mnt/ro/.Trash-1000/info", 20, uid, 0o0500)
			},
		},
		{
			name: "rename triggers EXDEV and cleans up trashinfo",
			setup: func(fs *mockFreedesktopFS) {
				fs.addDir("/mnt/ro", 20, uid, 0o0755)
				fs.forceExdev = true
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fs := newMockFreedesktopFS()
			fs.addDir("/home", 10, 0, 0o755)
			fs.addDir("/home/alice", 10, uid, 0o700)
			fs.addDir("/mnt", 1, 0, 0o755)
			fs.addDir("/mnt/ro", 20, uid, 0o0755)
			fs.addDir("/mnt/ro/docs", 20, uid, 0o0755)
			filePath := "/mnt/ro/docs/keep.md"
			fs.addFile(filePath, 20, uid, []byte("precious data"))
			tc.setup(fs)

			env := fs.env(uid, "/home/alice/.local/share", "/home/alice", "/mnt/ro/docs")
			if _, err := trashFreedesktop(env, filePath, "keep.md", 20); !errors.Is(err, ErrTrashUnsupported) {
				t.Fatalf("got err=%v want ErrTrashUnsupported", err)
			}
			src, ok := fs.getNode(filePath)
			if !ok || string(src.content) != "precious data" {
				t.Fatalf("source damaged or deleted: node=%+v ok=%v", src, ok)
			}
			if _, leaked := fs.getNode("/mnt/ro/.Trash-1000/info/keep.md.trashinfo"); leaked {
				t.Fatal("leaked .trashinfo after failure")
			}
		})
	}
}

func TestFreedesktopHomeTrashSymlinkRejectedWithoutFallback(t *testing.T) {
	const uid uint32 = 1000
	fs := newMockFreedesktopFS()
	fs.addDir("/home", 10, 0, 0o755)
	fs.addDir("/home/alice", 10, uid, 0o700)
	fs.addDir("/home/alice/notes", 10, uid, 0o700)
	fs.addDir("/home/alice/other", 10, uid, 0o700)
	fs.addSymlink("/home/alice/Trash", "/home/alice/other", 10, uid)
	filePath := "/home/alice/notes/keep.md"
	fs.addFile(filePath, 10, uid, []byte("keep"))

	env := fs.env(uid, "/home/alice", "/home/alice", "/home/alice/notes")
	if _, err := trashFreedesktop(env, filePath, "keep.md", 10); !errors.Is(err, ErrTrashUnsupported) {
		t.Fatalf("got err=%v want ErrTrashUnsupported", err)
	}
	if _, ok := fs.getNode(filePath); !ok {
		t.Fatal("source deleted")
	}
	if _, ok := fs.getNode("/home/.Trash-1000"); ok {
		t.Fatal("home-device failure must not fall back to topdir trash")
	}
}

func TestFreedesktopCollisionSuffixesAndOrphanedFileRecovery(t *testing.T) {
	const uid uint32 = 1000
	fs := newMockFreedesktopFS()
	fs.addDir("/home", 10, 0, 0o755)
	fs.addDir("/home/alice", 10, uid, 0o700)
	fs.addDir("/mnt", 1, 0, 0o755)
	fs.addDir("/mnt/usb", 20, uid, 0o755)
	fs.addDir("/mnt/usb/notes", 20, uid, 0o755)
	// Pre-seed an orphaned files/note.md without a matching .trashinfo.
	fs.addDir("/mnt/usb/.Trash-1000", 20, uid, 0o700)
	fs.addDir("/mnt/usb/.Trash-1000/files", 20, uid, 0o700)
	fs.addDir("/mnt/usb/.Trash-1000/info", 20, uid, 0o700)
	fs.addFile("/mnt/usb/.Trash-1000/files/note.md", 20, uid, []byte("orphan"))

	env := fs.env(uid, "/home/alice/.local/share", "/home/alice", "/mnt/usb/notes")
	filePath := "/mnt/usb/notes/note.md"

	// First trash must detect files/note.md collision, unlink note.md.trashinfo, and land as note.2.md.
	fs.addFile(filePath, 20, uid, []byte("v1"))
	res1, err := trashFreedesktop(env, filePath, "note.md", 20)
	if err != nil {
		t.Fatalf("first trash failed: %v", err)
	}
	if res1.Trashed != "/mnt/usb/.Trash-1000/files/note.2.md" {
		t.Fatalf("res1.Trashed=%q want note.2.md", res1.Trashed)
	}
	if _, leaked := fs.getNode("/mnt/usb/.Trash-1000/info/note.md.trashinfo"); leaked {
		t.Fatal("orphaned collision leaked note.md.trashinfo")
	}

	// Second trash of same name must collide on note.md (files) and note.2.md (info) and land as note.3.md.
	fs.addFile(filePath, 20, uid, []byte("v2"))
	res2, err := trashFreedesktop(env, filePath, "note.md", 20)
	if err != nil {
		t.Fatalf("second trash failed: %v", err)
	}
	if res2.Trashed != "/mnt/usb/.Trash-1000/files/note.3.md" {
		t.Fatalf("res2.Trashed=%q want note.3.md", res2.Trashed)
	}

	// Extensionless file collision: Makefile -> Makefile, then Makefile.2.
	makePath := "/mnt/usb/notes/Makefile"
	fs.addFile(makePath, 20, uid, []byte("m1"))
	m1, err := trashFreedesktop(env, makePath, "Makefile", 20)
	if err != nil || m1.Trashed != "/mnt/usb/.Trash-1000/files/Makefile" {
		t.Fatalf("m1=%+v err=%v", m1, err)
	}
	fs.addFile(makePath, 20, uid, []byte("m2"))
	m2, err := trashFreedesktop(env, makePath, "Makefile", 20)
	if err != nil || m2.Trashed != "/mnt/usb/.Trash-1000/files/Makefile.2" {
		t.Fatalf("m2=%+v err=%v", m2, err)
	}
}

func TestFreedesktopConcurrentAtomicTrashInfoRaceFree(t *testing.T) {
	const uid uint32 = 1000
	const workers = 16
	fs := newMockFreedesktopFS()
	fs.addDir("/home", 10, 0, 0o755)
	fs.addDir("/home/alice", 10, uid, 0o700)
	fs.addDir("/mnt", 1, 0, 0o755)
	fs.addDir("/mnt/usb", 20, uid, 0o755)
	for i := range workers {
		dir := fmt.Sprintf("/mnt/usb/w%d", i)
		fs.addDir(dir, 20, uid, 0o755)
		fs.addFile(path.Join(dir, "same.md"), 20, uid, []byte(fmt.Sprintf("payload-%d", i)))
	}

	var (
		wg      sync.WaitGroup
		mu      sync.Mutex
		trashed = make(map[string]bool, workers)
		errs    []error
	)
	for i := range workers {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			dir := fmt.Sprintf("/mnt/usb/w%d", idx)
			env := fs.env(uid, "/home/alice/.local/share", "/home/alice", dir)
			res, err := trashFreedesktop(env, path.Join(dir, "same.md"), "same.md", 20)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				errs = append(errs, err)
				return
			}
			trashed[res.Trashed] = true
		}(i)
	}
	wg.Wait()
	if len(errs) > 0 {
		t.Fatalf("concurrent trash errors: %v", errs)
	}
	if len(trashed) != workers {
		t.Fatalf("unique trashed files=%d want %d", len(trashed), workers)
	}
}

func TestFreedesktopVerifyEntryFailureCleansUpTrashInfo(t *testing.T) {
	const uid uint32 = 1000
	fs := newMockFreedesktopFS()
	fs.addDir("/home", 10, 0, 0o755)
	fs.addDir("/home/alice", 10, uid, 0o700)
	fs.addDir("/home/alice/notes", 10, uid, 0o700)
	filePath := "/home/alice/notes/doc.md"
	fs.addFile(filePath, 10, uid, []byte("original"))

	env := fs.env(uid, "/home/alice/.local/share", "/home/alice", "/home/alice/notes")
	env.verifyEntry = func() error { return ErrOutsideWorkspace }

	if _, err := trashFreedesktop(env, filePath, "doc.md", 10); !errors.Is(err, ErrOutsideWorkspace) {
		t.Fatalf("got err=%v want ErrOutsideWorkspace", err)
	}
	if _, leaked := fs.getNode("/home/alice/.local/share/Trash/info/doc.md.trashinfo"); leaked {
		t.Fatal("leaked .trashinfo after verifyEntry failure")
	}
	if _, ok := fs.getNode(filePath); !ok {
		t.Fatal("source missing")
	}
}

func TestFreedesktopRejectsTrashingParentOfTrashDir(t *testing.T) {
	const uid uint32 = 1000
	fs := newMockFreedesktopFS()
	fs.addDir("/home", 10, 0, 0o755)
	fs.addDir("/home/alice", 10, uid, 0o700)
	fs.addDir("/home/alice/xdg", 10, uid, 0o700)

	env := fs.env(uid, "/home/alice/xdg", "/home/alice", "/home/alice")
	if _, err := trashFreedesktop(env, "/home/alice/xdg", "xdg", 10); !errors.Is(err, ErrOutsideWorkspace) {
		t.Fatalf("got err=%v want ErrOutsideWorkspace", err)
	}
}

func TestFreedesktopCandidateNameLongUTF8Truncation(t *testing.T) {
	longCJK := strings.Repeat("汉", 90) + ".md" // 273 bytes > 245
	cand, err := freedesktopCandidateName(longCJK, 1, func(b []byte) (int, error) { return len(b), nil })
	if err != nil {
		t.Fatalf("freedesktopCandidateName failed: %v", err)
	}
	if len(cand) > freedesktopMaxNameLen {
		t.Fatalf("candidate len=%d exceeds %d", len(cand), freedesktopMaxNameLen)
	}
	if !utf8.ValidString(cand) {
		t.Fatalf("candidate is not valid UTF-8: %q", cand)
	}
	if !strings.HasSuffix(cand, ".2.md") {
		t.Fatalf("candidate=%q missing .2.md suffix", cand)
	}
}
