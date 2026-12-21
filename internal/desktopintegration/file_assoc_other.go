//go:build !windows

package desktopintegration

import "errors"

func CanRegisterOSFileAssociations() bool { return false }

func RegisterOSFileAssociations() error {
	return errors.New("per-user registry file associations are only needed on Windows; macOS and Linux bundles declare associations via Info.plist and .desktop")
}
