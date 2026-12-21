//go:build !windows && !linux

package desktopintegration

import "os"

func ChooseMarkdownDefault() error { return os.ErrInvalid }

func FolderMenuEnabled() bool          { return false }
func SetFolderMenu(bool, string) error { return os.ErrInvalid }
