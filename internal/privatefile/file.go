package privatefile

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
)

var (
	ErrUnsafe   = errors.New("unsafe private file path or permissions")
	ErrTooLarge = errors.New("private file is too large")
)

func OpenRoot(dir string, create bool) (*os.Root, error) {
	if create {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return nil, err
		}
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() || !privateMode(info.Mode()) {
		return nil, ErrUnsafe
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	opened, err := root.Stat(".")
	if err != nil || !os.SameFile(info, opened) || !privateMode(opened.Mode()) {
		root.Close()
		return nil, ErrUnsafe
	}
	return root, nil
}

func SplitPath(path string) (dir, name string, err error) {
	if path == "" {
		return "", "", ErrUnsafe
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", "", err
	}
	dir, name = filepath.Dir(absolute), filepath.Base(absolute)
	if dir == absolute || name == "." || !filepath.IsLocal(name) || filepath.Base(name) != name {
		return "", "", ErrUnsafe
	}
	return dir, name, nil
}

func Read(root *os.Root, name string, limit int64) ([]byte, error) {
	info, err := checkedInfo(root, name)
	if err != nil {
		return nil, err
	}
	if info.Size() > limit {
		return nil, ErrTooLarge
	}
	file, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil || !os.SameFile(info, opened) || !privateMode(opened.Mode()) {
		return nil, ErrUnsafe
	}
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if int64(len(data)) > limit {
		return nil, ErrTooLarge
	}
	return data, err
}

func WriteNew(root *os.Root, name string, data []byte) error {
	file, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	writeErr := write(file, data)
	err = errors.Join(writeErr, file.Close())
	if err != nil {
		root.Remove(name)
	}
	return err
}

func Replace(root *os.Root, name string, data []byte) error {
	if _, err := checkedInfo(root, name); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return err
	}
	temporary := ".markstack-" + hex.EncodeToString(nonce[:])
	if err := WriteNew(root, temporary, data); err != nil {
		return err
	}
	defer root.Remove(temporary)
	return root.Rename(temporary, name)
}

func checkedInfo(root *os.Root, name string) (os.FileInfo, error) {
	info, err := root.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || !privateMode(info.Mode()) {
		return nil, ErrUnsafe
	}
	return info, nil
}

func privateMode(mode os.FileMode) bool {
	return runtime.GOOS == "windows" || mode.Perm()&0077 == 0
}

func write(file *os.File, data []byte) error {
	if err := file.Chmod(0600); err != nil {
		return err
	}
	if _, err := file.Write(data); err != nil {
		return err
	}
	return file.Sync()
}
