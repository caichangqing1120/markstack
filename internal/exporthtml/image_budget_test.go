package exporthtml

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"os"
	"strings"
	"testing"

	htmlnode "golang.org/x/net/html"
	"markstack/internal/docir"
)

type imageByteBudget struct {
	limit    int
	used     int
	exceeded bool
}

func (b *imageByteBudget) Charge(data []byte) bool {
	if b.used+len(data) > b.limit {
		b.exceeded = true
		return false
	}
	b.used += len(data)
	return true
}

type rejectAllBudget struct {
	calls int
}

func (b *rejectAllBudget) Charge([]byte) bool {
	b.calls++
	return false
}

func imageBudgetPNG(t *testing.T, c color.RGBA, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.SetRGBA(x, y, c)
		}
	}
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func renderBudgetNode(t *testing.T, node *htmlnode.Node) string {
	t.Helper()
	var out bytes.Buffer
	if err := htmlnode.Render(&out, node); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

// TestCompileIRImageBudgetDoesNotChangeSelection pins the separation between
// the retention budget and the legacy export quota: exceeding the retention
// budget records accounting pressure but never drops or degrades an image.
func TestCompileIRImageBudgetDoesNotChangeSelection(t *testing.T) {
	a := imageBudgetPNG(t, color.RGBA{200, 20, 20, 255}, 2, 1)
	b := imageBudgetPNG(t, color.RGBA{20, 200, 20, 255}, 3, 1)
	c := imageBudgetPNG(t, color.RGBA{20, 20, 200, 255}, 4, 1)
	load := func(name string) ([]byte, error) {
		switch name {
		case "assets/a.png":
			return a, nil
		case "assets/b.png":
			return b, nil
		case "assets/c.png":
			return c, nil
		}
		return nil, os.ErrNotExist
	}
	markdown := []byte("![a](assets/a.png)\n\n![b](assets/b.png)\n\n![c](assets/c.png)\n")
	rich := []byte(`<p>rich</p><img src="assets/a.png" alt="a"><img src="assets/b.png" alt="b"><img src="assets/c.png" alt="c">`)
	for _, tc := range []struct {
		name  string
		rich  bool
		asset string
	}{
		{"markdown", false, "![图片不可用"},
		{"rich", true, "![图片不可用"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			budget := &imageByteBudget{limit: len(a) + len(b)}
			var doc *docir.Document
			var err error
			if tc.rich {
				doc, err = CompileRichHTMLForPDF(rich, load, CompileOptions{ImageBudget: budget})
			} else {
				doc, err = CompileMarkdownForPDF(markdown, load, true, CompileOptions{ImageBudget: budget})
			}
			if err != nil {
				t.Fatal(err)
			}
			if len(doc.Images) != 3 {
				t.Fatalf("assets = %d, want all 3 (budget must not change selection)", len(doc.Images))
			}
			if budget.used != len(a)+len(b) || !budget.exceeded {
				t.Fatalf("budget used=%d exceeded=%v, want %d/true", budget.used, budget.exceeded, len(a)+len(b))
			}
			html := renderBudgetNode(t, doc.Main)
			if strings.Contains(html, tc.asset) {
				t.Fatalf("budget degradation changed selection: %s", html)
			}
		})
	}
}

// TestSanitizerImageBudgetDoesNotChangeQuotaSelection verifies that a budget
// rejecting every charge leaves the legacy base64 quota as the only selector
// and is only charged for images the quota accepts.
func TestSanitizerImageBudgetDoesNotChangeQuotaSelection(t *testing.T) {
	a := imageBudgetPNG(t, color.RGBA{200, 20, 20, 255}, 2, 1)
	b := imageBudgetPNG(t, color.RGBA{20, 200, 20, 255}, 3, 1)
	c := imageBudgetPNG(t, color.RGBA{20, 20, 200, 255}, 4, 1)
	encodedA := base64.StdEncoding.EncodedLen(len(a))
	encodedB := base64.StdEncoding.EncodedLen(len(b))
	limit := encodedA + encodedB
	if limit >= encodedA+encodedB+base64.StdEncoding.EncodedLen(len(c)) {
		t.Fatal("fixtures do not exercise quota accounting")
	}
	load := func(name string) ([]byte, error) {
		switch name {
		case "assets/a.png":
			return a, nil
		case "assets/b.png":
			return b, nil
		case "assets/c.png":
			return c, nil
		}
		return nil, os.ErrNotExist
	}
	budget := &rejectAllBudget{}
	doc := &docir.Document{Images: make(map[string]docir.ImageAsset)}
	filter := &sanitizer{load: load, cache: make(map[string]imageValue), limit: limit, directAssets: true, doc: doc, budget: budget}
	if value := filter.image("assets/a.png"); !value.ok {
		t.Fatal("budget-rejected image was rejected by the sanitizer")
	}
	if value := filter.image("assets/b.png"); !value.ok {
		t.Fatal("second image was rejected")
	}
	if value := filter.image("assets/c.png"); value.ok {
		t.Fatal("quota-exceeding third image was accepted")
	}
	if filter.used != encodedA+encodedB {
		t.Fatalf("quota used = %d, want %d", filter.used, encodedA+encodedB)
	}
	if len(doc.Images) != 2 {
		t.Fatalf("assets = %d, want 2", len(doc.Images))
	}
	if budget.calls != 2 {
		t.Fatalf("budget charges = %d, want 2 (only quota-accepted images)", budget.calls)
	}
}
