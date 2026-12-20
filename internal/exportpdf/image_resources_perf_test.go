package exportpdf

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"testing"

	"github.com/go-pdf/fpdf"
)

func makeOpaqueRGBPNG(t testing.TB, w, h int, seed byte) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	// Fast deterministic stripe fill with A=255 so image/png emits colorType=2 (RGB).
	row := make([]byte, w*4)
	for x := 0; x < w; x++ {
		off := x * 4
		row[off] = byte((x + int(seed)*17) & 0xff)
		row[off+1] = byte((x/3 + int(seed)*31) & 0xff)
		row[off+2] = byte((int(seed)*53 + 19) & 0xff)
		row[off+3] = 255
	}
	for y := 0; y < h; y++ {
		copy(img.Pix[y*img.Stride:y*img.Stride+w*4], row)
	}
	// Vary one pixel uniquely per seed so every image has distinct pixels.
	img.SetRGBA(int(seed)%w, (int(seed)*7)%h, color.RGBA{R: seed ^ 0xaa, G: seed + 13, B: 255 - seed, A: 255})
	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := enc.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	out := buf.Bytes()
	if len(out) < 33 || out[25] != 2 || out[28] != 0 {
		t.Fatalf("expected non-interlaced RGB PNG (colorType=2), got len=%d colorType=%d interlace=%d", len(out), out[25], out[28])
	}
	return out
}

func TestPDFDistinctOpaque1080pPNGsZeroProbeCollisions(t *testing.T) {
	const count = 20
	const w, h = 1920, 1080
	size := image.Pt(w, h)

	pngs := make([][]byte, count)
	seenBuckets := make(map[pdfImageBucket]int, count)
	for i := range count {
		data := makeOpaqueRGBPNG(t, w, h, byte(i+1))
		pngs[i] = data
		bucket, err := bucketPDFImage(data, size)
		if err != nil {
			t.Fatalf("bucketPDFImage(%d): %v", i, err)
		}
		if bucket.alpha8 {
			t.Fatalf("opaque RGB PNG %d unexpectedly flagged alpha8", i)
		}
		if bucket.content == ([sha256.Size]byte{}) {
			t.Fatalf("opaque RGB PNG %d produced zero content hash", i)
		}
		if prev, dup := seenBuckets[bucket]; dup {
			t.Fatalf("distinct 1080p RGB PNGs %d and %d collided in the same bucket", prev, i)
		}
		seenBuckets[bucket] = i
	}
	if len(seenBuckets) != count {
		t.Fatalf("got %d distinct buckets, want %d", len(seenBuckets), count)
	}

	pdf := fpdf.New("P", "mm", "A4", "")
	pdf.AddPage()
	opts := fpdf.ImageOptions{ImageType: "PNG", ReadDpi: false}
	var images pdfImages
	seenNames := make(map[string]int, count)
	for i, data := range pngs {
		name, err := images.register(pdf, data, opts, size)
		if err != nil {
			t.Fatalf("register(%d): %v", i, err)
		}
		if prev, dup := seenNames[name]; dup {
			t.Fatalf("distinct PNGs %d and %d merged to %q", prev, i, name)
		}
		seenNames[name] = i
	}
	if images.probeCount != 0 {
		t.Fatalf("expected 0 fpdf probe collisions for %d distinct 1080p RGB PNGs, got %d", count, images.probeCount)
	}
}

func TestPDFNonAlphaPNGMetadataAndSplitIDATDedup(t *testing.T) {
	makeGray := func(v byte) []byte {
		img := image.NewGray(image.Rect(0, 0, 24, 16))
		img.SetGray(0, 0, color.Gray{Y: v})
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			t.Fatal(err)
		}
		return buf.Bytes()
	}
	makePaletted := func(idx uint8) []byte {
		img := image.NewPaletted(image.Rect(0, 0, 24, 16), color.Palette{color.Black, color.White, color.RGBA{R: 200, G: 40, B: 40, A: 255}})
		img.SetColorIndex(2, 3, idx)
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			t.Fatal(err)
		}
		return buf.Bytes()
	}
	splitFirstIDAT := func(orig []byte) []byte {
		chunks := orig[33:]
		var out []byte
		out = append(out, orig[:33]...)
		splitDone := false
		for len(chunks) >= 12 {
			length := int(binary.BigEndian.Uint32(chunks[:4]))
			kind := string(chunks[4:8])
			payload := chunks[8 : 8+length]
			if kind == "IDAT" && !splitDone && length > 2 {
				out = appendPNGChunk(out, "IDAT", payload[:2])
				out = appendPNGChunk(out, "IDAT", payload[2:])
				splitDone = true
			} else {
				out = append(out, chunks[:12+length]...)
			}
			chunks = chunks[12+length:]
		}
		if !splitDone {
			t.Fatal("failed to split IDAT chunk")
		}
		return out
	}

	cases := []struct {
		name     string
		orig     []byte
		distinct []byte
		size     image.Point
	}{
		{"rgb", makeOpaqueRGBPNG(t, 24, 16, 5), makeOpaqueRGBPNG(t, 24, 16, 9), image.Pt(24, 16)},
		{"gray", makeGray(10), makeGray(200), image.Pt(24, 16)},
		{"paletted", makePaletted(1), makePaletted(2), image.Pt(24, 16)},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			withNote := pngWithNote(tc.orig)
			withSplit := splitFirstIDAT(tc.orig)

			bOrig, err := bucketPDFImage(tc.orig, tc.size)
			if err != nil {
				t.Fatal(err)
			}
			bNote, err := bucketPDFImage(withNote, tc.size)
			if err != nil {
				t.Fatal(err)
			}
			bSplit, err := bucketPDFImage(withSplit, tc.size)
			if err != nil {
				t.Fatal(err)
			}
			bDistinct, err := bucketPDFImage(tc.distinct, tc.size)
			if err != nil {
				t.Fatal(err)
			}
			if bOrig != bNote {
				t.Fatalf("tEXt alias did not share bucket: orig=%+v note=%+v", bOrig, bNote)
			}
			if bOrig != bSplit {
				t.Fatalf("split IDAT alias did not share bucket: orig=%+v split=%+v", bOrig, bSplit)
			}
			if bOrig == bDistinct {
				t.Fatalf("distinct %s images unexpectedly collided in bucket", tc.name)
			}

			pdf := fpdf.New("P", "mm", "A4", "")
			pdf.AddPage()
			opts := fpdf.ImageOptions{ImageType: "PNG", ReadDpi: false}
			var images pdfImages
			nameOrig, err := images.register(pdf, tc.orig, opts, tc.size)
			if err != nil {
				t.Fatal(err)
			}
			nameNote, err := images.register(pdf, withNote, opts, tc.size)
			if err != nil {
				t.Fatal(err)
			}
			nameSplit, err := images.register(pdf, withSplit, opts, tc.size)
			if err != nil {
				t.Fatal(err)
			}
			nameDistinct, err := images.register(pdf, tc.distinct, opts, tc.size)
			if err != nil {
				t.Fatal(err)
			}
			if nameNote != nameOrig || nameSplit != nameOrig {
				t.Fatalf("metadata/split aliases failed to deduplicate: orig=%q note=%q split=%q", nameOrig, nameNote, nameSplit)
			}
			if nameDistinct == nameOrig {
				t.Fatalf("distinct image merged into %q", nameOrig)
			}
		})
	}
}

func TestPDFBucketTruncatedPNGFallback(t *testing.T) {
	samples := [][]byte{
		[]byte("short"),
		[]byte("not-a-png-header-at-all-0123456789abcdef"),
		// Valid PNG signature + IHDR but truncated trailing chunk header.
		append(bytes.Clone(makeOpaqueRGBPNG(t, 4, 4, 1)[:33]), 0x00, 0x00, 0x01),
		// Valid PNG signature + IHDR + IEND only (missing IDAT).
		appendPNGChunk(bytes.Clone(makeOpaqueRGBPNG(t, 4, 4, 1)[:33]), "IEND", nil),
	}
	for i, sample := range samples {
		bucket, err := bucketPDFImage(sample, image.Pt(4, 4))
		if err != nil {
			t.Fatalf("sample %d returned error: %v", i, err)
		}
		want := sha256.Sum256(sample)
		if bucket.content != want {
			t.Fatalf("sample %d content=%x, want sha256 fallback %x", i, bucket.content, want)
		}
	}
}

func BenchmarkRegister20Distinct1080pRGBPNGs(b *testing.B) {
	const count = 20
	size := image.Pt(1920, 1080)
	pngs := make([][]byte, count)
	for i := range count {
		pngs[i] = makeOpaqueRGBPNG(b, 1920, 1080, byte(i+1))
	}
	opts := fpdf.ImageOptions{ImageType: "PNG", ReadDpi: false}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		pdf := fpdf.New("P", "mm", "A4", "")
		pdf.AddPage()
		var images pdfImages
		for i, data := range pngs {
			if _, err := images.register(pdf, data, opts, size); err != nil {
				b.Fatalf("register %d: %v", i, err)
			}
		}
		if images.probeCount != 0 {
			b.Fatalf("unexpected probeCount=%d", images.probeCount)
		}
	}
	b.ReportMetric(float64(count), fmt.Sprintf("images/op"))
}
