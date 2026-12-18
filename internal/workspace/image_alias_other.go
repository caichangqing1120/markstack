//go:build !windows

package workspace

func imageShortRootRelative(root, target string) string { return "" }
