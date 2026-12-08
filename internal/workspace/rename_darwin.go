//go:build darwin

package workspace

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"syscall"

	"golang.org/x/sys/unix"
)

func init() {
	renameCaseOnly = renameCaseOnlyDarwin
}

func renameNoReplace(oldDir *os.File, oldName string, newDir *os.File, newName string) error {
	return unix.RenameatxNp(int(oldDir.Fd()), oldName, int(newDir.Fd()), newName, unix.RENAME_EXCL)
}

func renameCaseOnlyDarwin(dir *os.File, oldName, newName string, info, dstInfo os.FileInfo) error {
	return renameCaseOnlyDarwinWith(dir, oldName, newName, info, dstInfo, renameNoReplace)
}

func renameCaseOnlyDarwinWith(dir *os.File, oldName, newName string, info, dstInfo os.FileInfo, step func(*os.File, string, *os.File, string) error) error {
	if info.IsDir() != dstInfo.IsDir() {
		return ErrRenameTargetExists
	}
	if !info.IsDir() {
		srcStat, srcOK := info.Sys().(*syscall.Stat_t)
		dstStat, dstOK := dstInfo.Sys().(*syscall.Stat_t)
		if !srcOK || !dstOK || srcStat.Nlink != 1 || dstStat.Nlink != 1 {
			return ErrRenameTargetExists
		}
	}
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return err
	}
	tmpName := ".markstack-rename-" + hex.EncodeToString(nonce[:])
	if err := step(dir, oldName, dir, tmpName); err != nil {
		return err
	}
	if err := step(dir, tmpName, dir, newName); err != nil {
		if rbErr := step(dir, tmpName, dir, oldName); rbErr != nil {
			return fmt.Errorf("%w (rollback from %s failed: %v)", err, tmpName, rbErr)
		}
		return err
	}
	return nil
}

func RenameAvailable() bool { return true }
