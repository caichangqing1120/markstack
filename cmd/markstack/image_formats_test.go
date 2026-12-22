package main

import (
	"bytes"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"markstack/internal/imagecodec"
	"markstack/internal/markdownmedia"
)

func TestImageFormatsPreviewAndImportUseVerifiedCodec(t *testing.T) {
	encoded, err := os.ReadFile(filepath.Join("..", "..", "internal", "imagecodec", "testdata", "alpha-webp.base64"))
	if err != nil {
		t.Fatal(err)
	}
	webp, err := base64.StdEncoding.DecodeString(string(encoded))
	if err != nil {
		t.Fatal(err)
	}
	for _, sample := range []struct {
		name string
		data []byte
		ext  string
	}{
		{"alpha.webp", webp, ".webp"},
		{"static.svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 50"><path d="M0 0 H100 V50 H0 Z" fill="#ee1122"/><text x="10" y="30">Hi</text></svg>`), ".svg"},
	} {
		t.Run(sample.name, func(t *testing.T) {
			bitmap, err := decodeRichImage(sample.data)
			if err != nil || bitmap.Width <= 0 || bitmap.Height <= 0 {
				t.Fatalf("preview codec: %v", err)
			}
			path := filepath.Join(t.TempDir(), sample.name)
			if err := os.WriteFile(path, sample.data, 0600); err != nil {
				t.Fatal(err)
			}
			data, _, ext, err := markdownmedia.ReadImageAsset(path)
			if err != nil || ext != sample.ext || !bytes.Equal(data, sample.data) {
				t.Fatalf("import changed source or rejected %s: ext=%s err=%v", sample.name, ext, err)
			}
			if !markdownmedia.IsSupportedDropImage(path) {
				t.Fatal("drop still rejects verified format")
			}
		})
	}
	unsafe := []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`)
	if _, err := decodeRichImage(unsafe); !errors.Is(err, imagecodec.ErrUnsafeSVG) {
		t.Fatalf("unsafe SVG was not rejected: %v", err)
	}
}
