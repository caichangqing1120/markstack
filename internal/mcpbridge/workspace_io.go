package mcpbridge

import (
	"crypto/rand"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"markstack/internal/workspace"
)

// ReadWorkspaceFileVersion reads a regular file from an os.Root and verifies
// the expected revision both before and after reading to defeat TOCTOU swaps.
func ReadWorkspaceFileVersion(root *os.Root, relative string, expected os.FileInfo) ([]byte, error) {
	if !expected.Mode().IsRegular() || expected.Size() > workspace.MaxDocumentSize {
		return nil, workspace.ErrDocumentTooLarge
	}
	file, err := root.Open(relative)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !workspace.SameFileRevision(expected, opened) {
		return nil, workspace.ErrConflict
	}
	raw, err := io.ReadAll(io.LimitReader(file, workspace.MaxDocumentSize+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > workspace.MaxDocumentSize {
		return nil, workspace.ErrDocumentTooLarge
	}
	after, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !workspace.SameFileRevision(expected, after) || int64(len(raw)) != expected.Size() {
		return nil, workspace.ErrConflict
	}
	return raw, nil
}

// TextLimit truncates value to at most limit UTF-8 bytes on a rune boundary.
func TextLimit(value string, limit int) (string, bool) {
	if len(value) <= limit {
		return value, false
	}
	for limit > 0 && !utf8.RuneStart(value[limit]) {
		limit--
	}
	return value[:limit], true
}

// VisiblePath reports whether clean is a local path without hidden components.
func VisiblePath(clean string) bool {
	if !filepath.IsLocal(clean) {
		return false
	}
	for _, part := range strings.Split(filepath.ToSlash(clean), "/") {
		if strings.HasPrefix(part, ".") {
			return false
		}
	}
	return true
}

// NewRequestID returns a random 128-bit hex request identifier.
func NewRequestID() string {
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		panic("crypto/rand unavailable: " + err.Error())
	}
	return hex.EncodeToString(nonce[:])
}
