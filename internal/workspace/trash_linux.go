package workspace

import (
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

func TrashAvailable() bool { return true }

func Trash(root, relative string, expected ...os.FileInfo) (TrashResult, error) {
	return trashLinuxWithStatHook(root, relative, expected, nil)
}

func trashLinuxWithStatHook(root, relative string, expected []os.FileInfo, statTransform func(string, freedesktopStat) freedesktopStat) (TrashResult, error) {
	parent, name, absolute, err := workspaceParent(root, relative)
	if err != nil {
		return TrashResult{}, err
	}
	defer parent.Close()

	entry, err := parent.Lstat(name)
	if err != nil {
		return TrashResult{}, err
	}
	if entry.Mode()&os.ModeSymlink != 0 || !entry.IsDir() && !entry.Mode().IsRegular() {
		return TrashResult{}, ErrOutsideWorkspace
	}
	if !matchTrashFile(entry, expected) {
		return TrashResult{}, ErrConflict
	}

	oldDir, err := parent.Open(".")
	if err != nil {
		return TrashResult{}, err
	}
	defer oldDir.Close()

	var rawParentStat unix.Stat_t
	if err := unix.Fstat(int(oldDir.Fd()), &rawParentStat); err != nil {
		return TrashResult{}, err
	}
	var rawEntryStat unix.Stat_t
	if err := unix.Fstatat(int(oldDir.Fd()), name, &rawEntryStat, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return TrashResult{}, err
	}
	parentStat := applyStatTransform(filepath.Dir(absolute), unixToFreedesktopStat(rawParentStat), statTransform)
	entryStat := applyStatTransform(absolute, unixToFreedesktopStat(rawEntryStat), statTransform)
	if entryStat.Dev != parentStat.Dev {
		return TrashResult{}, ErrTrashUnsupported
	}

	env := freedesktopEnv{
		euid:        uint32(os.Geteuid()),
		getenv:      os.Getenv,
		userHomeDir: os.UserHomeDir,
		now:         time.Now,
		randRead:    rand.Read,
		stat: func(p string) (freedesktopStat, error) {
			var st unix.Stat_t
			if err := unix.Stat(p, &st); err != nil {
				return freedesktopStat{}, mapUnixTrashErr(err)
			}
			return applyStatTransform(p, unixToFreedesktopStat(st), statTransform), nil
		},
		lstat: func(p string) (freedesktopStat, error) {
			var st unix.Stat_t
			if err := unix.Lstat(p, &st); err != nil {
				return freedesktopStat{}, mapUnixTrashErr(err)
			}
			return applyStatTransform(p, unixToFreedesktopStat(st), statTransform), nil
		},
		mkdir: func(p string, perm os.FileMode) error {
			return mapUnixTrashErr(os.Mkdir(p, perm))
		},
		mkdirAll: func(p string, perm os.FileMode) error {
			return mapUnixTrashErr(os.MkdirAll(p, perm))
		},
		openDir: func(p string) (freedesktopDir, error) {
			return openUnixTrashDir(p, statTransform)
		},
		verifyEntry: func() error {
			current, err := parent.Lstat(name)
			if err != nil || !os.SameFile(entry, current) || !matchTrashFile(current, expected) {
				return ErrOutsideWorkspace
			}
			return nil
		},
		renameFile: func(srcName string, dstDir freedesktopDir, dstName string) error {
			uDir, ok := dstDir.(*unixTrashDir)
			if !ok {
				return ErrTrashUnsupported
			}
			if err := renameNoReplace(oldDir, srcName, uDir.file, dstName); err != nil {
				return mapUnixTrashErr(err)
			}
			return nil
		},
	}

	return trashFreedesktop(env, absolute, name, entryStat.Dev)
}

type unixTrashDir struct {
	file          *os.File
	path          string
	statTransform func(string, freedesktopStat) freedesktopStat
}

func openUnixTrashDir(p string, statTransform func(string, freedesktopStat) freedesktopStat) (freedesktopDir, error) {
	fd, err := unix.Open(p, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, mapUnixTrashErr(err)
	}
	return &unixTrashDir{
		file:          os.NewFile(uintptr(fd), p),
		path:          p,
		statTransform: statTransform,
	}, nil
}

func (d *unixTrashDir) Path() string { return d.path }

func (d *unixTrashDir) Stat() (freedesktopStat, error) {
	var st unix.Stat_t
	if err := unix.Fstat(int(d.file.Fd()), &st); err != nil {
		return freedesktopStat{}, mapUnixTrashErr(err)
	}
	return applyStatTransform(d.path, unixToFreedesktopStat(st), d.statTransform), nil
}

func (d *unixTrashDir) MkdirAt(name string, perm os.FileMode) error {
	if err := unix.Mkdirat(int(d.file.Fd()), name, uint32(perm)); err != nil {
		return mapUnixTrashErr(err)
	}
	return nil
}

func (d *unixTrashDir) OpenDirAt(name string) (freedesktopDir, error) {
	fd, err := unix.Openat(int(d.file.Fd()), name, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, mapUnixTrashErr(err)
	}
	return &unixTrashDir{
		file:          os.NewFile(uintptr(fd), filepath.Join(d.path, name)),
		path:          filepath.Join(d.path, name),
		statTransform: d.statTransform,
	}, nil
}

func (d *unixTrashDir) CreateExclusiveFileAt(name string, perm os.FileMode, data []byte) error {
	fd, err := unix.Openat(int(d.file.Fd()), name, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_CLOEXEC, uint32(perm))
	if err != nil {
		return mapUnixTrashErr(err)
	}
	file := os.NewFile(uintptr(fd), name)
	_, writeErr := file.Write(data)
	err = errors.Join(writeErr, file.Sync(), file.Close())
	if err != nil {
		_ = unix.Unlinkat(int(d.file.Fd()), name, 0)
		return mapUnixTrashErr(err)
	}
	return nil
}

func (d *unixTrashDir) UnlinkAt(name string) error {
	if err := unix.Unlinkat(int(d.file.Fd()), name, 0); err != nil {
		return mapUnixTrashErr(err)
	}
	return nil
}

func (d *unixTrashDir) Close() error {
	return d.file.Close()
}

func unixToFreedesktopStat(st unix.Stat_t) freedesktopStat {
	mode := uint32(st.Mode)
	return freedesktopStat{
		Dev:       uint64(st.Dev),
		Uid:       uint32(st.Uid),
		Mode:      mode,
		IsDir:     mode&unix.S_IFMT == unix.S_IFDIR,
		IsSymlink: mode&unix.S_IFMT == unix.S_IFLNK,
	}
}

func applyStatTransform(p string, st freedesktopStat, fn func(string, freedesktopStat) freedesktopStat) freedesktopStat {
	if fn == nil {
		return st
	}
	return fn(p, st)
}

func mapUnixTrashErr(err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, os.ErrExist) || errors.Is(err, unix.EEXIST) || errors.Is(err, syscall.EEXIST):
		return fmt.Errorf("%w: %v", os.ErrExist, err)
	case errors.Is(err, os.ErrNotExist) || errors.Is(err, unix.ENOENT) || errors.Is(err, syscall.ENOENT):
		return fmt.Errorf("%w: %v", os.ErrNotExist, err)
	case errors.Is(err, os.ErrPermission) || errors.Is(err, unix.EACCES) || errors.Is(err, unix.EPERM) || errors.Is(err, syscall.EACCES) || errors.Is(err, syscall.EPERM):
		return fmt.Errorf("%w: %v", os.ErrPermission, err)
	case errors.Is(err, unix.EXDEV) || errors.Is(err, syscall.EXDEV):
		return fmt.Errorf("%w: %v", errFreedesktopCrossDevice, err)
	case errors.Is(err, unix.EROFS) || errors.Is(err, syscall.EROFS):
		return fmt.Errorf("%w: %v", errFreedesktopReadOnly, err)
	case errors.Is(err, unix.ELOOP) || errors.Is(err, unix.ENOTDIR) || errors.Is(err, syscall.ELOOP) || errors.Is(err, syscall.ENOTDIR):
		return fmt.Errorf("%w: %v", errFreedesktopNoFollow, err)
	default:
		return err
	}
}
