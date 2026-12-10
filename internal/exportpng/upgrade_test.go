package exportpng

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	htmlnode "golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"markstack/internal/exporthtml"
)

func TestExportThemeSnapshotChangesActualPNGPaletteWidthAndTypesetting(t *testing.T) {
	source := []byte("# Theme\n\nParagraph text repeated to verify line wrapping and body size. Paragraph text repeated to verify line wrapping and body size.\n\n> Quote\n\n```go\nvar n = 2\n```\n")
	theme := exporthtml.ThemeSnapshot{Paper: 0x201810, Text: 0xffe8bc, Muted: 0xbba078, Accent: 0xcc8844, Code: 0x302418, Rule: 0x705438, Quote: 0x382818, QuoteBar: 0xdd9944, TableHead: 0x402c18, BodySize: 21, LineHeight: 1.8, ColumnWidth: 500}
	data, err := RenderMarkdownWithOptions(source, nil, Options{Theme: &theme})
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if decoded.Bounds().Dx() != int((500+2*outerPad+2*cardPad)*pngScale) {
		t.Fatalf("snapshot column ignored: %v", decoded.Bounds())
	}
	want := color.NRGBA{R: 0x20, G: 0x18, B: 0x10, A: 255}
	if got := color.NRGBAModel.Convert(decoded.At(int((outerPad+5)*pngScale), int((outerPad+25)*pngScale))); got != want {
		t.Fatalf("paper pixel=%v, want %v", got, want)
	}
	plain, err := RenderMarkdown(source, nil)
	if err != nil {
		t.Fatal(err)
	}
	unchanged, err := RenderMarkdownWithOptions(source, nil, Options{})
	if err != nil || !bytes.Equal(plain, unchanged) {
		t.Fatal("nil snapshot changed existing output")
	}
	card, err := RenderShareCard(source, nil, ShareCardOptions{Theme: ShareThemePaper, Snapshot: &theme})
	if err != nil {
		t.Fatal(err)
	}
	cardImage, err := png.Decode(bytes.NewReader(card))
	if err != nil {
		t.Fatal(err)
	}
	if got := color.NRGBAModel.Convert(cardImage.At(90, 140)); got != want {
		t.Fatalf("share card snapshot was ignored: %v", got)
	}
}

func imageElementForTest(t *testing.T, source string) *htmlnode.Node {
	t.Helper()
	root := &htmlnode.Node{Type: htmlnode.ElementNode, Data: "div", DataAtom: atom.Div}
	nodes, err := htmlnode.ParseFragment(strings.NewReader(source), root)
	if err != nil || len(nodes) != 1 {
		t.Fatalf("image fixture parse: %v", err)
	}
	return nodes[0]
}

func TestImageFormatsAndAttributesPNGUseVerifiedPixels(t *testing.T) {
	encoded, err := os.ReadFile(filepath.Join("..", "imagecodec", "testdata", "alpha-webp.base64"))
	if err != nil {
		t.Fatal(err)
	}
	webp, err := base64.StdEncoding.DecodeString(string(encoded))
	if err != nil {
		t.Fatal(err)
	}
	load := func(name string) ([]byte, error) {
		if name == "alpha.webp" {
			return webp, nil
		}
		return []byte(`<svg viewBox="0 0 100 40"><path d="M0 0H100V40H0Z" fill="#ec1928"/></svg>`), nil
	}
	data, err := RenderMarkdown([]byte("![webp](alpha.webp)\n\n<img src=\"static.svg\" width=\"280\" align=\"right\" />\n"), load)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	left, right, count := decoded.Bounds().Max.X, 0, 0
	for y := decoded.Bounds().Min.Y; y < decoded.Bounds().Max.Y; y++ {
		for x := decoded.Bounds().Min.X; x < decoded.Bounds().Max.X; x++ {
			r, g, b, a := decoded.At(x, y).RGBA()
			if a != 0xffff {
				t.Fatalf("transparent image punched a hole in the output paper at %d,%d", x, y)
			}
			if a > 0 && r>>8 == 0xec && g>>8 == 0x19 && b>>8 == 0x28 {
				left = min(left, x)
				right = max(right, x)
				count++
			}
		}
	}
	if count == 0 || right-left+1 != 560 || right != int((outerPad+cardPad+contentWidth)*pngScale)-1 {
		t.Fatalf("SVG px width/alignment missing: red span=%d..%d count=%d", left, right, count)
	}
	var picture bytes.Buffer
	if err := png.Encode(&picture, image.NewNRGBA(image.Rect(0, 0, 320, 160))); err != nil {
		t.Fatal(err)
	}
	r := pngRenderer{images: make(map[string]image.Image), loadImage: func(string) ([]byte, error) { return picture.Bytes(), nil }}
	node := imageElementForTest(t, `<img src="p.png" title="markstack-width=50%" />`)
	r.drawImageNode(node, 0, 800)
	if r.y != 92 {
		t.Fatalf("legacy width uses column rather than natural image: y=%f", r.y)
	}
}

func TestFootnoteBacklinkPNGMatchesReadableTextAndRetainsAuthorArrow(t *testing.T) {
	source := []byte("Author arrow ↩︎ stays. A note[^one].\n\n[^one]: Footnote proof.\n")
	fragment, _, err := exporthtml.MarkdownFragmentWithVectors(source)
	if err != nil {
		t.Fatal(err)
	}
	expectedHTML := strings.Replace(string(fragment), ">&#x21a9;&#xfe0e;</a>", ">[back]</a>", 1)
	if expectedHTML == string(fragment) || !strings.Contains(expectedHTML, "Author arrow ↩︎ stays.") {
		t.Fatal("fixture did not distinguish the generated backlink from author text")
	}
	want, err := RenderRichHTML([]byte(expectedHTML), nil)
	if err != nil {
		t.Fatal(err)
	}
	got, err := RenderMarkdown(source, nil)
	if err != nil || !bytes.Equal(got, want) {
		t.Fatal("actual PNG did not render the readable generated backlink while retaining the author's arrow")
	}
}

func TestFootnoteBacklinkShareCardMatchesReadablePNGPixels(t *testing.T) {
	source := []byte("Main paragraph[^one].\n\n[^one]: Footnote proof.\n")
	theme := &exporthtml.ThemeSnapshot{Paper: 0xffffff, Text: 0x293238, Muted: 0x64748b, Accent: 0x0969da, Rule: 0xd0d7de, BodySize: 14.5, LineHeight: 23 / 14.5, ColumnWidth: 660}
	long, err := RenderMarkdownWithOptions(source, nil, Options{Theme: theme})
	if err != nil {
		t.Fatal(err)
	}
	share, err := RenderShareCard(source, nil, ShareCardOptions{Snapshot: theme})
	if err != nil {
		t.Fatal(err)
	}
	want, err := png.Decode(bytes.NewReader(long))
	if err != nil {
		t.Fatal(err)
	}
	got, err := png.Decode(bytes.NewReader(share))
	if err != nil {
		t.Fatal(err)
	}
	// Both formats use the same content width, palette and text metrics. Their
	// page padding differs by 16 logical pixels; compare actual body pixels.
	for y := 128; y < want.Bounds().Dy()-128; y++ {
		for x := 128; x < want.Bounds().Dx()-128; x++ {
			if color.NRGBAModel.Convert(want.At(x, y)) != color.NRGBAModel.Convert(got.At(x+32, y+32)) {
				t.Fatalf("share card differs from the readable footnote at body pixel %d,%d", x, y)
			}
		}
	}
}
