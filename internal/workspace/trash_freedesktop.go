package workspace

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	freedesktopStickyBit   uint32 = 0o1000
	freedesktopOwnerRWX    uint32 = 0o0700
	freedesktopWriteOthers uint32 = 0o0022
	freedesktopMaxRetries         = 64
	freedesktopMaxNameLen         = 255 - len(".trashinfo")
)

var (
	errFreedesktopCrossDevice = errors.New("cross-device link")
	errFreedesktopReadOnly    = errors.New("read-only filesystem")
	errFreedesktopNoFollow    = errors.New("symlink or non-directory")
)

type freedesktopStat struct {
	Dev       uint64
	Uid       uint32
	Mode      uint32
	IsDir     bool
	IsSymlink bool
}

type freedesktopDir interface {
	Path() string
	Stat() (freedesktopStat, error)
	MkdirAt(name string, perm os.FileMode) error
	OpenDirAt(name string) (freedesktopDir, error)
	CreateExclusiveFileAt(name string, perm os.FileMode, data []byte) error
	UnlinkAt(name string) error
	Close() error
}

type freedesktopEnv struct {
	euid        uint32
	getenv      func(string) string
	userHomeDir func() (string, error)
	now         func() time.Time
	randRead    func([]byte) (int, error)
	stat        func(string) (freedesktopStat, error)
	lstat       func(string) (freedesktopStat, error)
	mkdir       func(string, os.FileMode) error
	mkdirAll    func(string, os.FileMode) error
	openDir     func(string) (freedesktopDir, error)
	verifyEntry func() error
	renameFile  func(srcName string, dstDir freedesktopDir, dstName string) error
}

type freedesktopTrashTarget struct {
	trashPath string
	infoPath  string
	storeDir  freedesktopDir
	filesDir  freedesktopDir
	infoDir   freedesktopDir
}

func (t *freedesktopTrashTarget) close() {
	if t == nil {
		return
	}
	if t.infoDir != nil {
		_ = t.infoDir.Close()
	}
	if t.filesDir != nil {
		_ = t.filesDir.Close()
	}
	if t.storeDir != nil {
		_ = t.storeDir.Close()
	}
}

func trashFreedesktop(env freedesktopEnv, absolute, entryName string, targetDev uint64) (TrashResult, error) {
	if env.now == nil {
		env.now = time.Now
	}
	if env.randRead == nil {
		env.randRead = rand.Read
	}
	absSlash := path.Clean(filepath.ToSlash(absolute))
	if !strings.HasPrefix(absSlash, "/") {
		return TrashResult{}, ErrOutsideWorkspace
	}

	dataHome := env.getenv("XDG_DATA_HOME")
	if !strings.HasPrefix(dataHome, "/") {
		home, err := env.userHomeDir()
		if err != nil {
			return TrashResult{}, err
		}
		dataHome = path.Join(filepath.ToSlash(home), ".local", "share")
	} else {
		dataHome = path.Clean(dataHome)
	}

	homeDev, hasHomeDev := resolveExistingDevice(env.stat, dataHome)

	var (
		target *freedesktopTrashTarget
		err    error
	)
	if hasHomeDev && homeDev == targetDev {
		target, err = prepareHomeTrash(env, dataHome, absSlash, targetDev)
	} else {
		target, err = prepareTopDirTrash(env, absSlash, targetDev)
	}
	if err != nil {
		return TrashResult{}, err
	}
	defer target.close()

	encoded := encodeTrashInfoPath(target.infoPath)
	deletionDate := env.now().Format("2006-01-02T15:04:05")
	payload := fmt.Appendf(nil, "[Trash Info]\nPath=%s\nDeletionDate=%s\n", encoded, deletionDate)

	for attempt := 0; attempt <= freedesktopMaxRetries+4; attempt++ {
		destination, err := freedesktopCandidateName(entryName, attempt, env.randRead)
		if err != nil {
			return TrashResult{}, err
		}
		infoName := destination + ".trashinfo"
		if err := target.infoDir.CreateExclusiveFileAt(infoName, 0o600, payload); err != nil {
			if errors.Is(err, os.ErrExist) {
				continue
			}
			if isTrashAccessFailure(err) {
				return TrashResult{}, ErrTrashUnsupported
			}
			return TrashResult{}, err
		}

		if env.verifyEntry != nil {
			if err := env.verifyEntry(); err != nil {
				_ = target.infoDir.UnlinkAt(infoName)
				return TrashResult{}, err
			}
		}

		if err := env.renameFile(entryName, target.filesDir, destination); err != nil {
			_ = target.infoDir.UnlinkAt(infoName)
			if errors.Is(err, os.ErrExist) {
				continue
			}
			if errors.Is(err, errFreedesktopCrossDevice) || isTrashAccessFailure(err) {
				return TrashResult{}, ErrTrashUnsupported
			}
			return TrashResult{}, err
		}

		return TrashResult{
			Original: absolute,
			Trashed:  path.Join(target.trashPath, "files", destination),
		}, nil
	}

	return TrashResult{}, ErrConflict
}

func resolveExistingDevice(statFn func(string) (freedesktopStat, error), p string) (uint64, bool) {
	cur := path.Clean(p)
	if !strings.HasPrefix(cur, "/") {
		return 0, false
	}
	for {
		st, err := statFn(cur)
		if err == nil {
			return st.Dev, true
		}
		if !errors.Is(err, os.ErrNotExist) {
			return 0, false
		}
		parent := path.Dir(cur)
		if parent == cur {
			return 0, false
		}
		cur = parent
	}
}

func findTopDir(lstatFn func(string) (freedesktopStat, error), absSlash string, targetDev uint64) (string, error) {
	top := path.Dir(absSlash)
	st, err := lstatFn(top)
	if err != nil || !st.IsDir || st.IsSymlink || st.Dev != targetDev {
		return "", ErrTrashUnsupported
	}
	for {
		parent := path.Dir(top)
		if parent == top {
			return top, nil
		}
		parentStat, err := lstatFn(parent)
		if err != nil {
			return "", ErrTrashUnsupported
		}
		if parentStat.IsSymlink || !parentStat.IsDir || parentStat.Dev != targetDev {
			return top, nil
		}
		top = parent
	}
}

func prepareHomeTrash(env freedesktopEnv, dataHome, absSlash string, targetDev uint64) (*freedesktopTrashTarget, error) {
	trashPath := path.Join(dataHome, "Trash")
	if isSubpath(absSlash, trashPath) {
		return nil, ErrOutsideWorkspace
	}
	if err := env.mkdirAll(dataHome, 0o700); err != nil {
		if isTrashAccessFailure(err) {
			return nil, ErrTrashUnsupported
		}
		return nil, err
	}
	if err := env.mkdir(trashPath, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
		if isTrashAccessFailure(err) {
			return nil, ErrTrashUnsupported
		}
		return nil, err
	}
	storeDir, err := env.openDir(trashPath)
	if err != nil {
		return nil, ErrTrashUnsupported
	}
	if err := verifyPrivateDir(storeDir, targetDev, env.euid); err != nil {
		_ = storeDir.Close()
		return nil, ErrTrashUnsupported
	}
	filesDir, infoDir, err := openTrashSubdirs(storeDir, targetDev, env.euid)
	if err != nil {
		_ = storeDir.Close()
		return nil, ErrTrashUnsupported
	}
	return &freedesktopTrashTarget{
		trashPath: trashPath,
		infoPath:  absSlash,
		storeDir:  storeDir,
		filesDir:  filesDir,
		infoDir:   infoDir,
	}, nil
}

func prepareTopDirTrash(env freedesktopEnv, absSlash string, targetDev uint64) (*freedesktopTrashTarget, error) {
	topDir, err := findTopDir(env.lstat, absSlash, targetDev)
	if err != nil {
		return nil, ErrTrashUnsupported
	}
	relToTop, ok := posixRel(topDir, absSlash)
	if !ok || relToTop == "." || strings.HasPrefix(relToTop, "/") {
		return nil, ErrTrashUnsupported
	}

	topHandle, err := env.openDir(topDir)
	if err != nil {
		return nil, ErrTrashUnsupported
	}
	defer topHandle.Close()

	topStat, err := topHandle.Stat()
	if err != nil || !topStat.IsDir || topStat.IsSymlink || topStat.Dev != targetDev {
		return nil, ErrTrashUnsupported
	}

	uidStr := strconv.FormatUint(uint64(env.euid), 10)

	// FreeDesktop Trash 1.0 Method (1): $topdir/.Trash/$uid
	// Administrator-created .Trash MUST be a non-symlink directory with sticky bit set.
	method1Path := path.Join(topDir, ".Trash", uidStr)
	if isSubpath(absSlash, method1Path) {
		return nil, ErrOutsideWorkspace
	}
	if target := trySharedTopDirTrash(topHandle, uidStr, method1Path, relToTop, targetDev, env.euid); target != nil {
		return target, nil
	}

	// FreeDesktop Trash 1.0 Method (2): fallback to user-private $topdir/.Trash-$uid
	userTrashName := ".Trash-" + uidStr
	method2Path := path.Join(topDir, userTrashName)
	if isSubpath(absSlash, method2Path) {
		return nil, ErrOutsideWorkspace
	}
	target, err := openPrivateChildTrash(topHandle, userTrashName, method2Path, relToTop, targetDev, env.euid)
	if err != nil {
		return nil, ErrTrashUnsupported
	}
	return target, nil
}

func trySharedTopDirTrash(topHandle freedesktopDir, uidStr, trashPath, relToTop string, targetDev uint64, euid uint32) *freedesktopTrashTarget {
	dotTrash, err := topHandle.OpenDirAt(".Trash")
	if err != nil {
		return nil
	}
	defer dotTrash.Close()

	st, err := dotTrash.Stat()
	if err != nil || !st.IsDir || st.IsSymlink || st.Dev != targetDev || st.Mode&freedesktopStickyBit == 0 {
		return nil
	}

	target, err := openPrivateChildTrash(dotTrash, uidStr, trashPath, relToTop, targetDev, euid)
	if err != nil {
		return nil
	}
	return target
}

func openPrivateChildTrash(parentDir freedesktopDir, childName, trashPath, infoPath string, targetDev uint64, euid uint32) (*freedesktopTrashTarget, error) {
	if err := parentDir.MkdirAt(childName, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
		return nil, err
	}
	storeDir, err := parentDir.OpenDirAt(childName)
	if err != nil {
		return nil, err
	}
	if err := verifyPrivateDir(storeDir, targetDev, euid); err != nil {
		_ = storeDir.Close()
		return nil, err
	}
	filesDir, infoDir, err := openTrashSubdirs(storeDir, targetDev, euid)
	if err != nil {
		_ = storeDir.Close()
		return nil, err
	}
	return &freedesktopTrashTarget{
		trashPath: trashPath,
		infoPath:  infoPath,
		storeDir:  storeDir,
		filesDir:  filesDir,
		infoDir:   infoDir,
	}, nil
}

func openTrashSubdirs(storeDir freedesktopDir, targetDev uint64, euid uint32) (freedesktopDir, freedesktopDir, error) {
	if err := storeDir.MkdirAt("files", 0o700); err != nil && !errors.Is(err, os.ErrExist) {
		return nil, nil, err
	}
	filesDir, err := storeDir.OpenDirAt("files")
	if err != nil {
		return nil, nil, err
	}
	if err := verifyPrivateDir(filesDir, targetDev, euid); err != nil {
		_ = filesDir.Close()
		return nil, nil, err
	}

	if err := storeDir.MkdirAt("info", 0o700); err != nil && !errors.Is(err, os.ErrExist) {
		_ = filesDir.Close()
		return nil, nil, err
	}
	infoDir, err := storeDir.OpenDirAt("info")
	if err != nil {
		_ = filesDir.Close()
		return nil, nil, err
	}
	if err := verifyPrivateDir(infoDir, targetDev, euid); err != nil {
		_ = infoDir.Close()
		_ = filesDir.Close()
		return nil, nil, err
	}
	return filesDir, infoDir, nil
}

func verifyPrivateDir(dir freedesktopDir, targetDev uint64, euid uint32) error {
	st, err := dir.Stat()
	if err != nil {
		return err
	}
	if !st.IsDir || st.IsSymlink || st.Dev != targetDev || st.Uid != euid || st.Mode&freedesktopWriteOthers != 0 || st.Mode&freedesktopOwnerRWX != freedesktopOwnerRWX {
		return ErrTrashUnsupported
	}
	return nil
}

func encodeTrashInfoPath(p string) string {
	return (&url.URL{Path: filepath.ToSlash(p)}).EscapedPath()
}

func freedesktopCandidateName(baseName string, attempt int, randRead func([]byte) (int, error)) (string, error) {
	if attempt == 0 && validTrashCandidateName(baseName) && len(baseName) <= freedesktopMaxNameLen {
		return baseName, nil
	}
	if attempt >= 1 && attempt <= freedesktopMaxRetries && validTrashCandidateName(baseName) {
		suffix := "." + strconv.Itoa(attempt+1)
		ext := path.Ext(baseName)
		if ext == baseName || len(ext) > 32 {
			ext = ""
		}
		stem := strings.TrimSuffix(baseName, ext)
		maxStem := freedesktopMaxNameLen - len(suffix) - len(ext)
		if maxStem > 0 {
			truncated := truncateUTF8Bytes(stem, maxStem)
			candidate := truncated + suffix + ext
			if truncated != "" && validTrashCandidateName(candidate) && len(candidate) <= freedesktopMaxNameLen {
				return candidate, nil
			}
		}
	}
	var nonce [16]byte
	if _, err := randRead(nonce[:]); err != nil {
		return "", err
	}
	return "markstack-" + hex.EncodeToString(nonce[:]), nil
}

func validTrashCandidateName(name string) bool {
	return name != "" && name != "." && name != ".." && !strings.ContainsAny(name, "/\x00")
}

func truncateUTF8Bytes(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	if maxBytes <= 0 {
		return ""
	}
	end := maxBytes
	for end > 0 && !utf8.RuneStart(s[end]) {
		end--
	}
	if end == 0 {
		return ""
	}
	return s[:end]
}

func posixRel(base, target string) (string, bool) {
	b := path.Clean(base)
	t := path.Clean(target)
	if !strings.HasPrefix(b, "/") || !strings.HasPrefix(t, "/") {
		return "", false
	}
	if b == t {
		return ".", true
	}
	prefix := b
	if !strings.HasSuffix(prefix, "/") {
		prefix += "/"
	}
	if !strings.HasPrefix(t, prefix) {
		return "", false
	}
	rel := strings.TrimPrefix(t, prefix)
	if rel == "" || strings.HasPrefix(rel, "/") || rel == ".." || strings.HasPrefix(rel, "../") {
		return "", false
	}
	return rel, true
}

func isSubpath(parent, target string) bool {
	_, ok := posixRel(parent, target)
	return ok
}

func isTrashAccessFailure(err error) bool {
	return errors.Is(err, os.ErrPermission) ||
		errors.Is(err, errFreedesktopReadOnly) ||
		errors.Is(err, errFreedesktopNoFollow)
}
