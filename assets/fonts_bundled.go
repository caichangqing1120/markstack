//go:build windows || linux

package assets

import _ "embed"

// JetBrains Mono v2.304 (SIL OFL 1.1, fonts/OFL.txt). Windows has no usable
// TrueType "Courier", and Linux maps it through fontconfig to whatever is
// installed, sometimes a proportional face, so the code font ships with both
// builds; see fonts/README.md for provenance.
var (
	//go:embed fonts/JetBrainsMono-Regular.ttf
	jetBrainsMonoRegular []byte
	//go:embed fonts/JetBrainsMono-Bold.ttf
	jetBrainsMonoBold []byte
)

// BundledCodeFonts is the font data registered for code text at startup.
func BundledCodeFonts() [][]byte {
	return [][]byte{jetBrainsMonoRegular, jetBrainsMonoBold}
}
