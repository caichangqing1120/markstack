// Package documenticon provides the same folded Markdown sheet for desktop file managers.
package documenticon

import (
	_ "embed"
	"image"

	"github.com/vivaui/viva/tools/appbundle"
	"github.com/vivaui/viva/tools/winpkg"
	"markstack/internal/imagecodec"
)

//go:embed markdown.svg
var SVG []byte

func imageSource() (image.Image, error) {
	img, _, err := imagecodec.Decode(SVG)
	return img, err
}

func ICO() ([]byte, error) {
	img, err := imageSource()
	if err != nil {
		return nil, err
	}
	data, _, err := winpkg.EncodeICO(img)
	return data, err
}

func ICNS() ([]byte, error) {
	img, err := imageSource()
	if err != nil {
		return nil, err
	}
	data, _, err := appbundle.EncodeICNS(img)
	return data, err
}
