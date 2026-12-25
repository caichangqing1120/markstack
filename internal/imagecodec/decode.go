// Package imagecodec validates and decodes the image formats used by the
// editor and its portable exports. Source assets are never rewritten here.
package imagecodec

import (
	"bytes"
	"errors"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"

	_ "golang.org/x/image/tiff"
	_ "golang.org/x/image/webp"
)

const (
	MaxBytes     = 20 << 20
	MaxDimension = 8192
	MaxPixels    = 24 << 20
)

var (
	ErrTooLarge       = errors.New("image exceeds the byte, dimension or pixel limit")
	ErrUnsafeSVG      = errors.New("SVG contains active or external content")
	ErrUnsupportedSVG = errors.New("SVG uses an unsupported static feature")
)

// Pixels is the immutable premultiplied BGRA buffer consumed by the native UI.
type Pixels struct {
	Pix                   []byte
	Width, Height, Stride int
}

func ValidDimensions(width, height int) bool {
	return width > 0 && height > 0 && width <= MaxDimension && height <= MaxDimension && width <= MaxPixels/height
}

// ProbeDimensions validates image bytes, format header, and dimensions without
// allocating or decoding pixel buffers. Static SVGs derive validated dimensions
// from width/height and viewBox fallbacks.
func ProbeDimensions(data []byte) (int, int, error) {
	if len(data) > MaxBytes {
		return 0, 0, ErrTooLarge
	}
	trimmed := bytes.TrimSpace(bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf}))
	if bytes.HasPrefix(trimmed, []byte("<")) {
		root, err := parseStaticSVG(trimmed)
		if err != nil {
			return 0, 0, err
		}
		_, width, height, err := svgViewport(root)
		return width, height, err
	}
	config, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return 0, 0, err
	}
	if !ValidDimensions(config.Width, config.Height) {
		return 0, 0, ErrTooLarge
	}
	if format != "png" && format != "jpeg" && format != "gif" && format != "webp" && format != "tiff" {
		return 0, 0, image.ErrFormat
	}
	return config.Width, config.Height, nil
}

// ProbeHeader validates image byte size, format header, and dimensions without
// allocating or decoding pixel buffers. Static SVG inputs are validated for
// allowed XML structure and viewport bounds without rasterization.
func ProbeHeader(data []byte) error {
	_, _, err := ProbeDimensions(data)
	return err
}

// Decode detects content rather than trusting a filename or Content-Type.
// Raster dimensions and SVG structure are checked before allocating pixels.
func Decode(data []byte) (image.Image, string, error) {
	if len(data) > MaxBytes {
		return nil, "", ErrTooLarge
	}
	trimmed := bytes.TrimSpace(bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf}))
	if bytes.HasPrefix(trimmed, []byte("<")) {
		decoded, err := decodeSVG(trimmed)
		return decoded, "svg", err
	}
	config, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, "", err
	}
	if !ValidDimensions(config.Width, config.Height) {
		return nil, format, ErrTooLarge
	}
	if format != "png" && format != "jpeg" && format != "gif" && format != "webp" && format != "tiff" {
		return nil, format, image.ErrFormat
	}
	decoded, _, err := image.Decode(bytes.NewReader(data))
	return decoded, format, err
}

func DecodePixels(data []byte) (Pixels, string, error) {
	decoded, format, err := Decode(data)
	if err != nil {
		return Pixels{}, format, err
	}
	bounds := decoded.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	pixels := make([]byte, width*height*4)
	for y := range height {
		for x := range width {
			r, g, b, a := decoded.At(bounds.Min.X+x, bounds.Min.Y+y).RGBA()
			offset := (y*width + x) * 4
			pixels[offset], pixels[offset+1], pixels[offset+2], pixels[offset+3] = uint8(b>>8), uint8(g>>8), uint8(r>>8), uint8(a>>8)
		}
	}
	return Pixels{Pix: pixels, Width: width, Height: height, Stride: width * 4}, format, nil
}

// ForExport retains validated PNG/JPEG/GIF bytes, and rasterizes WebP/SVG to
// PNG so every output uses the same pixels even without a WebP/SVG consumer.
func ForExport(data []byte) ([]byte, string, error) {
	decoded, format, err := Decode(data)
	if err != nil {
		return nil, format, err
	}
	if format != "webp" && format != "svg" && format != "tiff" {
		return data, format, nil
	}
	var output bytes.Buffer
	if err := png.Encode(&output, decoded); err != nil {
		return nil, "", err
	}
	if output.Len() > MaxBytes {
		return nil, "", ErrTooLarge
	}
	return output.Bytes(), "png", nil
}
