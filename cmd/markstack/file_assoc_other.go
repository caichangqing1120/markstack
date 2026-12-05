//go:build !windows

package main

import "errors"

func canRegisterOSFileAssociations() bool { return false }

func registerOSFileAssociations() error {
	return errors.New("per-user registry file associations are only needed on Windows; macOS and Linux bundles declare associations via Info.plist and .desktop")
}
