//go:build !windows && !linux

package assets

// BundledCodeFonts is empty on macOS, which ships a TrueType Courier.
func BundledCodeFonts() [][]byte { return nil }
