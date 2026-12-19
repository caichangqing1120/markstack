package bundledfont

import (
	_ "embed"
	"sync"

	"golang.org/x/image/font/sfnt"
)

const (
	// MonoRegularDigest is the pinned SHA-256 hex digest of JetBrainsMono-Regular.ttf.
	MonoRegularDigest = "a0bf60ef0f83c5ed4d7a75d45838548b1f6873372dfac88f71804491898d138f"
	// MonoBoldDigest is the pinned SHA-256 hex digest of JetBrainsMono-Bold.ttf.
	MonoBoldDigest = "5590990c82e097397517f275f430af4546e1c45cff408bde4255dad142479dcb"
)

//go:embed font/JetBrainsMono-Regular.ttf
var monoRegular []byte

//go:embed font/JetBrainsMono-Bold.ttf
var monoBold []byte

//go:embed font/JetBrainsMono-OFL.txt
var monoLicense string

type bmpCoverage struct {
	bits [1024]uint64 // 65536 BMP code points
	ok   bool
}

var monoCoverageOnce = sync.OnceValue(func() *bmpCoverage {
	cov := &bmpCoverage{}
	face, err := sfnt.Parse(monoRegular)
	if err != nil {
		return cov
	}
	var buf sfnt.Buffer
	for r := rune(0); r <= 0xFFFF; r++ {
		gid, err := face.GlyphIndex(&buf, r)
		if err == nil && gid != 0 {
			cov.bits[r>>6] |= 1 << (uint(r) & 63)
		}
	}
	cov.ok = true
	return cov
})

// MonoRegular returns the embedded read-only JetBrains Mono Regular TrueType font.
// Callers MUST NOT mutate the returned slice; any consumer that writes into the
// buffer (such as go-pdf/fpdf) must bytes.Clone it at its own boundary.
func MonoRegular() []byte {
	return monoRegular
}

// MonoBold returns the embedded read-only JetBrains Mono Bold TrueType font.
// Callers MUST NOT mutate the returned slice.
func MonoBold() []byte {
	return monoBold
}

// MonoFonts returns the read-only JetBrains Mono font slices (Regular, Bold).
func MonoFonts() [][]byte {
	return [][]byte{monoRegular, monoBold}
}

// MonoLicense returns the SIL Open Font License 1.1 notice for JetBrains Mono.
func MonoLicense() string {
	return monoLicense
}

// MonoCoversRune reports whether the bundled JetBrains Mono Regular font
// contains a non-.notdef glyph for BMP rune r (r <= 0xFFFF).
func MonoCoversRune(r rune) bool {
	if r < 0 || r > 0xFFFF {
		return false
	}
	cov := monoCoverageOnce()
	if !cov.ok {
		return false
	}
	return (cov.bits[r>>6] & (1 << (uint(r) & 63))) != 0
}
