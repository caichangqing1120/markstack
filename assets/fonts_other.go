//go:build !darwin && !windows && !linux

package assets

// Non-desktop builds use the platform's fonts.
func BundledCodeFonts() [][]byte { return nil }

func BundledOpenSansFonts() [][]byte { return nil }
