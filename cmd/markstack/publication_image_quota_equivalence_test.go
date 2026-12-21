package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"

	htmlnode "golang.org/x/net/html"

	"markstack/internal/exporthtml"
	"markstack/internal/imagecodec"
	"markstack/internal/publication"
)

func h98FileLoader(root string) func(string) ([]byte, error) {
	return func(dest string) ([]byte, error) {
		return os.ReadFile(filepath.Join(root, filepath.FromSlash(dest)))
	}
}

func h98LegacyImageSets(t *testing.T, source string, load func(string) ([]byte, error), alts []string) (accepted, missing []string) {
	t.Helper()
	out, err := exporthtml.RenderMarkdownWithOptions([]byte(source), load, exporthtml.Options{})
	if err != nil {
		t.Fatalf("legacy render failed: %v", err)
	}
	html := string(out)
	for _, alt := range alts {
		if strings.Contains(html, "[图片不可用: "+alt+"]") {
			missing = append(missing, alt)
			continue
		}
		if !strings.Contains(html, `alt="`+alt+`"`) {
			t.Fatalf("legacy output lost image %q: %s", alt, html)
		}
		accepted = append(accepted, alt)
	}
	return accepted, missing
}

func h98RenderNode(t *testing.T, node *htmlnode.Node) string {
	t.Helper()
	var out bytes.Buffer
	if err := htmlnode.Render(&out, node); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

// TestH98PublicationImageQuotaSixImageOrderEquivalence is the ordered
// regression for the legacy 32 MiB base64 quota: A/B/C (7 MiB each) and F
// (2 MiB) must be accepted while D/E (5 MiB each) are rejected as placeholders
// in both the legacy sanitizer and the IR build, even though the retention
// budget evicts F from the shared snapshot after pre-checking D/E.
func TestH98PublicationImageQuotaSixImageOrderEquivalence(t *testing.T) {
	root := t.TempDir()
	docPath := filepath.Join(root, "note.md")
	names := []string{"a", "b", "c", "d", "e", "f"}
	sizes := []int{7 << 20, 7 << 20, 7 << 20, 5 << 20, 5 << 20, 2 << 20}
	colors := []color.RGBA{
		{200, 20, 20, 255}, {20, 200, 20, 255}, {20, 20, 200, 255},
		{200, 200, 20, 255}, {200, 20, 200, 255}, {20, 200, 200, 255},
	}
	images := make([][]byte, len(names))
	var doc strings.Builder
	for i, name := range names {
		images[i] = h100SizedPNG(t, colors[i], 24, 16, sizes[i])
		h100Write(t, filepath.Join(root, "assets", name+".png"), images[i])
		doc.WriteString("![" + name + "](assets/" + name + ".png)\n\n")
	}
	source := doc.String()
	h100Write(t, docPath, []byte(source))
	legacyAccepted, legacyMissing := h98LegacyImageSets(t, source, h98FileLoader(root), names)
	if strings.Join(legacyAccepted, ",") != "a,b,c,f" || strings.Join(legacyMissing, ",") != "d,e" {
		t.Fatalf("legacy sets accepted=%v missing=%v, want [a b c f] / [d e]", legacyAccepted, legacyMissing)
	}

	// IR compile path with the retention budget: selection must match legacy.
	byName := map[string][]byte{}
	for i, name := range names {
		byName["assets/"+name+".png"] = images[i]
	}
	load := func(name string) ([]byte, error) {
		if data, ok := byName[name]; ok {
			return data, nil
		}
		return nil, os.ErrNotExist
	}
	budget := newPublicationImageBudget()
	compiled, err := exporthtml.CompileMarkdownForPDF([]byte(source), load, true, exporthtml.CompileOptions{ImageBudget: budget})
	if err != nil {
		t.Fatalf("IR compile: %v", err)
	}
	if len(compiled.Images) != 4 {
		t.Fatalf("IR accepted assets = %d, want 4", len(compiled.Images))
	}
	compiledHTML := h98RenderNode(t, compiled.Main)
	for _, name := range []string{"d", "e"} {
		if !strings.Contains(compiledHTML, "[图片不可用: "+name+"]") {
			t.Fatalf("IR missing placeholder for %s: %s", name, compiledHTML)
		}
	}
	for _, name := range []string{"a", "b", "c", "f"} {
		if strings.Contains(compiledHTML, "[图片不可用: "+name+"]") || !strings.Contains(compiledHTML, `alt="`+name+`"`) {
			t.Fatalf("IR placeholder mismatch for %s: %s", name, compiledHTML)
		}
	}

	// Full publication build: the retention budget must not degrade F.
	h100InstallCounters(t)
	r := h100Request(root, docPath, nil, source, publication.PDF, "")
	out, err := r.render(context.Background())
	if err != nil {
		t.Fatalf("publication render: %v", err)
	}
	if out.irCache != nil {
		t.Fatalf("over-budget six-image render froze a cache: %+v", out.irCache)
	}
	for _, issue := range out.issues {
		if issue.Kind == "image" || issue.Kind == "missing" {
			t.Fatalf("six-image render reported spurious issue: %+v", issue)
		}
	}
	h100AssertImageMultiset(t, "six-image order", out.images, images[0], images[1], images[2], images[5])

	// ErrTooLarge boundary stays identical when the accepted images plus body
	// push the serialized output past the 32 MiB quota.
	overSource := source + "\n\n" + strings.Repeat("&", 350_000) + "\n"
	h100Write(t, docPath, []byte(overSource))
	_, legacyErr := exporthtml.RenderMarkdownWithOptions([]byte(overSource), h98FileLoader(root), exporthtml.Options{})
	if !errors.Is(legacyErr, exporthtml.ErrTooLarge) {
		t.Fatalf("legacy over-quota err = %v, want ErrTooLarge", legacyErr)
	}
	overReq := h100Request(root, docPath, nil, overSource, publication.PDF, "")
	if _, irErr := overReq.render(context.Background()); !errors.Is(irErr, exporthtml.ErrTooLarge) {
		t.Fatalf("IR over-quota err = %v, want ErrTooLarge", irErr)
	}
	if _, compileErr := exporthtml.CompileMarkdownForPDF([]byte(overSource), load, true, exporthtml.CompileOptions{ImageBudget: newPublicationImageBudget()}); !errors.Is(compileErr, exporthtml.ErrTooLarge) {
		t.Fatalf("IR compile over-quota err = %v, want ErrTooLarge", compileErr)
	}
}

func h98PaddedSVG(padding int) []byte {
	return []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="8" height="8"><!--` + strings.Repeat("x", padding) + `--><rect width="8" height="8" fill="#ff0000"/></svg>`)
}

func h98WebPFixture(t *testing.T) []byte {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "internal", "imagecodec", "testdata", "alpha-webp.base64"))
	if err != nil {
		t.Fatalf("read webp fixture: %v", err)
	}
	data, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(raw)))
	if err != nil {
		t.Fatalf("decode webp fixture: %v", err)
	}
	return data
}

// TestH98PublicationImageQuotaWebPAndSVGBilling verifies that WebP/SVG inputs
// converted to PNG are billed both by their original raw bytes (retention
// budget) and by their normalized PNG bytes (legacy base64 quota), and that
// exceeding either budget never changes the selected image set compared with
// the legacy sanitizer.
func TestH98PublicationImageQuotaWebPAndSVGBilling(t *testing.T) {
	root := t.TempDir()
	docPath := filepath.Join(root, "note.md")
	svgRaw := h98PaddedSVG(256 << 10)
	svgPNG, format, err := imagecodec.ForExport(svgRaw)
	if err != nil || format != "png" {
		t.Fatalf("svg export: format=%q err=%v", format, err)
	}
	webpRaw := h98WebPFixture(t)
	webpPNG, format, err := imagecodec.ForExport(webpRaw)
	if err != nil || format != "png" {
		t.Fatalf("webp export: format=%q err=%v", format, err)
	}
	if len(svgRaw) == len(svgPNG) || bytes.Equal(svgRaw, svgPNG) {
		t.Fatalf("svg raw %d and normalized %d are indistinguishable", len(svgRaw), len(svgPNG))
	}
	h100Write(t, filepath.Join(root, "assets", "vec.svg"), svgRaw)
	h100Write(t, filepath.Join(root, "assets", "pic.webp"), webpRaw)
	source := "![vec](assets/vec.svg)\n\n![pic](assets/pic.webp)\n"
	h100Write(t, docPath, []byte(source))

	legacyAccepted, legacyMissing := h98LegacyImageSets(t, source, h98FileLoader(root), []string{"vec", "pic"})
	if strings.Join(legacyAccepted, ",") != "vec,pic" || len(legacyMissing) != 0 {
		t.Fatalf("legacy sets accepted=%v missing=%v, want both accepted", legacyAccepted, legacyMissing)
	}

	rawTotal := len(svgRaw) + len(webpRaw)
	normalizedTotal := len(svgPNG) + len(webpPNG)
	for _, tc := range []struct {
		name  string
		limit int
	}{
		{"raw plus normalized exceed budget", rawTotal + normalizedTotal - 1},
		{"raw alone exceeds budget", len(svgRaw) - 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h100InstallCounters(t)
			h100SetImageBudget(t, tc.limit)
			r := h100Request(root, docPath, nil, source, publication.PDF, "")
			out, err := r.render(context.Background())
			if err != nil {
				t.Fatalf("render: %v", err)
			}
			if out.irCache != nil {
				t.Fatalf("over-budget render froze a cache: %+v", out.irCache)
			}
			for _, issue := range out.issues {
				if issue.Kind == "image" || issue.Kind == "missing" {
					t.Fatalf("reported spurious image issue: %+v", issue)
				}
			}
			h100AssertImageMultiset(t, tc.name, out.images, svgPNG, webpPNG)
		})
	}
}
