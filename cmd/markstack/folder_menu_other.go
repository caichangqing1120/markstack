//go:build !windows && !linux

package main

import "os"

func folderMenuEnabled() bool          { return false }
func setFolderMenu(bool, string) error { return os.ErrInvalid }
