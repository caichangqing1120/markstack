package imagecodec

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"os"
	"strings"
	"testing"

	"golang.org/x/image/tiff"
)

func TestDecodeAndExportKeepExistingRasterFormats(t *testing.T) {
	bitmap := image.NewNRGBA(image.Rect(0, 0, 3, 2))
	bitmap.SetNRGBA(1, 0, color.NRGBA{R: 220, A: 128})
	for _, format := range []string{"png", "jpeg", "gif"} {
		t.Run(format, func(t *testing.T) {
			var encoded bytes.Buffer
			var err error
			switch format {
			case "png":
				err = png.Encode(&encoded, bitmap)
			case "jpeg":
				err = jpeg.Encode(&encoded, bitmap, nil)
			case "gif":
				err = gif.Encode(&encoded, bitmap, nil)
			}
			if err != nil {
				t.Fatal(err)
			}
			decoded, actual, err := Decode(encoded.Bytes())
			if err != nil || actual != format || decoded.Bounds() != image.Rect(0, 0, 3, 2) {
				t.Fatalf("decode format=%q bounds=%v err=%v", actual, decoded, err)
			}
			output, actual, err := ForExport(encoded.Bytes())
			if err != nil || actual != format || !bytes.Equal(output, encoded.Bytes()) {
				t.Fatal("validated existing raster bytes were unnecessarily rewritten")
			}
		})
	}
}

func TestDecodeAndExportTIFFAsPortablePNG(t *testing.T) {
	bitmap := image.NewNRGBA(image.Rect(0, 0, 3, 2))
	bitmap.SetNRGBA(1, 0, color.NRGBA{R: 220, G: 30, B: 10, A: 180})
	var encoded bytes.Buffer
	if err := tiff.Encode(&encoded, bitmap, nil); err != nil {
		t.Fatal(err)
	}
	decoded, format, err := Decode(encoded.Bytes())
	if err != nil || format != "tiff" || decoded.Bounds() != image.Rect(0, 0, 3, 2) {
		t.Fatalf("decode TIFF=%v format=%q err=%v", decoded, format, err)
	}
	output, outputFormat, err := ForExport(encoded.Bytes())
	if err != nil || outputFormat != "png" || !bytes.HasPrefix(output, []byte("\x89PNG")) {
		t.Fatalf("TIFF export format=%q err=%v", outputFormat, err)
	}
	portable, err := png.Decode(bytes.NewReader(output))
	if err != nil || portable.Bounds() != image.Rect(0, 0, 3, 2) {
		t.Fatalf("portable TIFF PNG=%v err=%v", portable, err)
	}
}

func TestTIFFRejectsOversizedDimensionsBeforeRasterizing(t *testing.T) {
	bitmap := image.NewNRGBA(image.Rect(0, 0, MaxDimension+1, 1))
	var encoded bytes.Buffer
	if err := tiff.Encode(&encoded, bitmap, nil); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Decode(encoded.Bytes()); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("oversized TIFF decode err=%v, want ErrTooLarge", err)
	}
}

func TestDecodePixelsUsesPremultipliedBGRA(t *testing.T) {
	bitmap := image.NewNRGBA(image.Rect(0, 0, 3, 2))
	bitmap.SetNRGBA(1, 0, color.NRGBA{R: 220, A: 128})
	var source bytes.Buffer
	if err := png.Encode(&source, bitmap); err != nil {
		t.Fatal(err)
	}
	decoded, format, err := DecodePixels(source.Bytes())
	if err != nil || format != "png" || decoded.Width != 3 || decoded.Height != 2 || decoded.Stride != 12 || !bytes.Equal(decoded.Pix[4:8], []byte{0, 0, 110, 128}) {
		t.Fatalf("decoded BGRA=%+v format=%q err=%v", decoded, format, err)
	}
}

func TestDecodeWebPAlphaAndExportAsPNG(t *testing.T) {
	encoded, err := os.ReadFile("testdata/alpha-webp.base64")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := base64.StdEncoding.DecodeString(string(encoded))
	if err != nil {
		t.Fatal(err)
	}
	decoded, format, err := Decode(raw)
	if err != nil || format != "webp" || decoded.Bounds() != image.Rect(0, 0, 75, 100) {
		t.Fatalf("WebP decode=%v format=%q err=%v", decoded, format, err)
	}
	_, _, _, alpha := decoded.At(0, 0).RGBA()
	if alpha == 0xffff {
		t.Fatal("WebP transparency was flattened")
	}
	output, format, err := ForExport(raw)
	if err != nil || format != "png" {
		t.Fatalf("WebP export format=%q err=%v", format, err)
	}
	result, err := png.Decode(bytes.NewReader(output))
	if err != nil || result.Bounds() != image.Rect(0, 0, 75, 100) {
		t.Fatal("WebP export did not produce a usable portable raster")
	}
	_, _, _, afterAlpha := result.At(0, 0).RGBA()
	if afterAlpha != alpha {
		t.Fatal("portable WebP output changed alpha")
	}
}

func TestDecodeSVGViewBoxPathStrokeAndText(t *testing.T) {
	raw := []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="40" height="40" viewBox="0 0 20 20"><path d="M1 1H19V19H1Z" fill="#ff0000" stroke="#0000ff" stroke-width="2"/><text x="3" y="15" font-size="12" fill="#000000">Hi</text></svg>`)
	decoded, format, err := Decode(raw)
	if err != nil || format != "svg" || decoded.Bounds() != image.Rect(0, 0, 40, 40) {
		t.Fatalf("SVG decode=%v format=%q err=%v", decoded, format, err)
	}
	red, _, blue, alpha := decoded.At(1, 20).RGBA()
	if alpha == 0 || blue <= red {
		t.Fatal("SVG viewBox/path stroke was not rasterized")
	}
	dark := 0
	for y := 8; y < 32; y++ {
		for x := 4; x < 36; x++ {
			r, g, b, a := decoded.At(x, y).RGBA()
			if a != 0 && r < 0x7000 && g < 0x7000 && b < 0x7000 {
				dark++
			}
		}
	}
	if dark == 0 {
		t.Fatal("supported SVG text was silently dropped")
	}
	output, format, err := ForExport(raw)
	if err != nil || format != "png" || !bytes.HasPrefix(output, []byte("\x89PNG")) {
		t.Fatal("SVG did not reach the same portable export pipeline")
	}
}

func TestSVGTextKeepsPaintOrder(t *testing.T) {
	raw := []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="32" height="32"><text x="1" y="24" font-size="20">Hi</text><rect width="32" height="32" fill="#ff0000"/></svg>`)
	decoded, _, err := Decode(raw)
	if err != nil {
		t.Fatal(err)
	}
	for y := 2; y < 30; y++ {
		for x := 2; x < 30; x++ {
			r, g, b, a := decoded.At(x, y).RGBA()
			if r < 0xf000 || g > 0x1000 || b > 0x1000 || a < 0xf000 {
				t.Fatal("SVG text was painted over a later opaque shape")
			}
		}
	}
}

func TestDecodeRejectsActiveUnknownAndUnboundedSVG(t *testing.T) {
	for _, content := range []string{
		`<script>alert(1)</script>`, `<foreignObject><div>active</div></foreignObject>`,
		`<image href="https://example.invalid/secret.png"/>`, `<use href="#loop"/>`,
		`<filter id="heavy"><feTurbulence numOctaves="999999"/></filter>`,
		`<rect width="1" height="1" onclick="run()"/>`,
		`<rect width="1" height="1" style="fill:url(https://example.invalid/image)"/>`,
		`<animate attributeName="width" dur="1s"/>`, `<unknown-shape/>`,
	} {
		t.Run(content, func(t *testing.T) {
			_, _, err := Decode([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="32" height="32">` + content + `</svg>`))
			if !errors.Is(err, ErrUnsafeSVG) && !errors.Is(err, ErrUnsupportedSVG) {
				t.Fatalf("active/unknown SVG returned %v", err)
			}
		})
	}
	for _, raw := range []string{
		`<!DOCTYPE svg [<!ENTITY a "payload">]><svg width="32" height="32"><text>&a;</text></svg>`,
		`<svg width="NaN" height="32"/>`, `<svg width="9000" height="9000"/>`,
		`<svg width="32" height="32">` + strings.Repeat(`<g>`, 40) + strings.Repeat(`</g>`, 40) + `</svg>`,
		`<svg width="32" height="32"><rect width="20" height="20" style="fill-opacity:NaN"/></svg>`,
		`<svg width="32" height="32"><rect width="20" height="20" fill-opacity="NaN"/></svg>`,
	} {
		if _, _, err := Decode([]byte(raw)); err == nil {
			t.Fatalf("accepted unbounded SVG: %.80s", raw)
		}
	}
}

func TestSVGTextOffsetsAreApplied(t *testing.T) {
	decoded, _, err := Decode([]byte(`<svg width="48" height="32"><rect width="48" height="32" fill="white"/><text x="1" y="24" dx="20" font-size="16" fill="black">A</text></svg>`))
	if err != nil {
		t.Fatal(err)
	}
	left, right := 0, 0
	for y := 2; y < 30; y++ {
		for x := 1; x < 45; x++ {
			r, g, b, _ := decoded.At(x, y).RGBA()
			if r < 0x7000 && g < 0x7000 && b < 0x7000 {
				if x < 20 {
					left++
				} else {
					right++
				}
			}
		}
	}
	if left != 0 || right == 0 {
		t.Fatalf("SVG text offset was ignored: dark pixels left=%d right=%d", left, right)
	}
}

func TestDecodeRejectsPixelBombBeforeRasterAllocation(t *testing.T) {
	var raw bytes.Buffer
	raw.WriteString("\x89PNG\r\n\x1a\n")
	var header [13]byte
	binary.BigEndian.PutUint32(header[0:4], 8193)
	binary.BigEndian.PutUint32(header[4:8], 2)
	header[8], header[9] = 8, 6
	binary.Write(&raw, binary.BigEndian, uint32(len(header)))
	raw.WriteString("IHDR")
	raw.Write(header[:])
	binary.Write(&raw, binary.BigEndian, crc32.ChecksumIEEE(append([]byte("IHDR"), header[:]...)))
	if _, _, err := Decode(raw.Bytes()); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("oversized raster header returned %v", err)
	}
}
