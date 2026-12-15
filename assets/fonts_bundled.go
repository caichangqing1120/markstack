//go:build darwin || windows || linux

package assets

import _ "embed"

// Desktop fonts are registered for the process. See fonts/README.md for
// provenance and the separate SIL Open Font License notices.
var (
	//go:embed fonts/JetBrainsMono-Regular.ttf
	jetBrainsMonoRegular []byte
	//go:embed fonts/JetBrainsMono-Bold.ttf
	jetBrainsMonoBold []byte
	//go:embed fonts/OpenSans-Regular.ttf
	openSansRegular []byte
	//go:embed fonts/OpenSans-Bold.ttf
	openSansBold []byte
	//go:embed fonts/OpenSans-Italic.ttf
	openSansItalic []byte
	//go:embed fonts/OpenSans-BoldItalic.ttf
	openSansBoldItalic []byte
)

// BundledCodeFonts is the font data registered for code text at startup.
func BundledCodeFonts() [][]byte {
	return [][]byte{jetBrainsMonoRegular, jetBrainsMonoBold}
}

// BundledOpenSansFonts returns the optional reading family, regular first.
func BundledOpenSansFonts() [][]byte {
	return [][]byte{openSansRegular, openSansBold, openSansItalic, openSansBoldItalic}
}
