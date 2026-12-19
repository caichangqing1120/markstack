package bundledfont

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"sync"
	"sync/atomic"
)

const (
	// Digest is the pinned SHA-256 hex digest of the decompressed Noto Sans SC Regular TTF.
	Digest = "26305be85f5378dc7d53f3dfa6c852a7e46621b226423400c1821aca9fc01c41"

	maxFontBytes = 32 << 20
)

// ErrTooLarge indicates the decompressed bundled font exceeded maxFontBytes or was empty.
var ErrTooLarge = errors.New("bundled font exceeds size limit")

//go:embed font/NotoSansSC-Regular.ttf.gz
var compressedFont []byte

//go:embed font/OFL.txt
var bundledFontLicense string

var (
	decodeCalls atomic.Int64
	loadOnce    = sync.OnceValues(loadBundledFont)
)

func loadBundledFont() ([]byte, error) {
	decodeCalls.Add(1)
	reader, err := gzip.NewReader(bytes.NewReader(compressedFont))
	if err != nil {
		return nil, fmt.Errorf("bundled font archive: %w", err)
	}
	font, readErr := io.ReadAll(io.LimitReader(reader, maxFontBytes+1))
	closeErr := reader.Close()
	if readErr != nil {
		return nil, fmt.Errorf("bundled font archive: %w", readErr)
	}
	if closeErr != nil {
		return nil, fmt.Errorf("bundled font archive: %w", closeErr)
	}
	if len(font) == 0 || len(font) > maxFontBytes {
		return nil, ErrTooLarge
	}
	if actual := fmt.Sprintf("%x", sha256.Sum256(font)); actual != Digest {
		return nil, errors.New("bundled font checksum mismatch")
	}
	return font, nil
}

// Load returns the decompressed, SHA-256-verified Noto Sans SC Regular TrueType font.
//
// The returned byte slice is a process-wide read-only singleton cached via
// sync.OnceValues. Callers MUST NOT mutate the returned slice; any consumer or
// third-party library that may write into the font buffer must bytes.Clone it
// at its own boundary.
func Load() ([]byte, error) {
	return loadOnce()
}

// License returns the SIL Open Font License 1.1 notice for the bundled font.
func License() string {
	return bundledFontLicense
}
