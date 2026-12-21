package exportpdf

import (
	"bytes"
	"encoding/base64"
	"errors"
	"os"
	"strings"
	"testing"

	"markstack/internal/docir"
	"markstack/internal/exporthtml"
)

func h98NoImages(string) ([]byte, error) { return nil, os.ErrNotExist }

func h98RequireDifferential(t *testing.T, label string, source []byte, load func(string) ([]byte, error), rich, wantErr bool) {
	t.Helper()
	var legacyErr, irErr error
	if rich {
		_, legacyErr = exporthtml.RenderRichHTML(source, load)
		_, irErr = exporthtml.CompileRichHTMLForPDF(source, load)
	} else {
		_, _, legacyErr = exporthtml.MarkdownForPDFSourcesOnly(source, load, nil)
		_, irErr = exporthtml.CompileMarkdownForPDF(source, load, true)
	}
	if wantErr {
		if !errors.Is(legacyErr, exporthtml.ErrTooLarge) {
			t.Fatalf("%s: legacy err = %v, want ErrTooLarge", label, legacyErr)
		}
		if !errors.Is(irErr, exporthtml.ErrTooLarge) {
			t.Fatalf("%s: IR err = %v, want ErrTooLarge", label, irErr)
		}
		return
	}
	if legacyErr != nil {
		t.Fatalf("%s: legacy unexpectedly failed: %v", label, legacyErr)
	}
	if irErr != nil {
		t.Fatalf("%s: IR unexpectedly failed: %v", label, irErr)
	}
}

func TestH98OutputQuotaDifferential(t *testing.T) {
	const limit = 32 << 20
	ampOver := strings.Repeat("&", 6_720_000)
	ampUnder := strings.Repeat("&", 6_000_000)
	h98RequireDifferential(t, "markdown body escape over", []byte(ampOver), h98NoImages, false, true)
	h98RequireDifferential(t, "markdown body escape under", []byte(ampUnder), h98NoImages, false, false)
	h98RequireDifferential(t, "rich body escape over", []byte(ampOver), h98NoImages, true, true)
	h98RequireDifferential(t, "rich body escape under", []byte(ampUnder), h98NoImages, true, false)

	bigImage := makeBenchmarkPNG(1024, 1024, 7)
	encoded := base64.StdEncoding.EncodedLen(len(bigImage))
	if encoded < 4<<20 || encoded > 8<<20 {
		t.Fatalf("large image fixture encoded size = %d, want 4-8 MiB", encoded)
	}
	loadImage := func(name string) ([]byte, error) {
		if name == "img/big.png" {
			return bigImage, nil
		}
		return nil, os.ErrNotExist
	}
	overBody := (limit-encoded-4096)/5 + 2000
	underBody := (limit-encoded-131072)/5 - 2000
	if overBody <= 0 || underBody <= 0 {
		t.Fatalf("invalid image+body sizes: over=%d under=%d", overBody, underBody)
	}
	h98RequireDifferential(t, "markdown image+body over", []byte(strings.Repeat("&", overBody)+"\n\n![big](img/big.png)\n"), loadImage, false, true)
	h98RequireDifferential(t, "markdown image+body under", []byte(strings.Repeat("&", underBody)+"\n\n![big](img/big.png)\n"), loadImage, false, false)
	h98RequireDifferential(t, "rich image+body over", []byte("<p>"+strings.Repeat("&", overBody)+"</p><img src=\"img/big.png\" alt=\"big\">"), loadImage, true, true)
	h98RequireDifferential(t, "rich image+body under", []byte("<p>"+strings.Repeat("&", underBody)+"</p><img src=\"img/big.png\" alt=\"big\">"), loadImage, true, false)

	mdRawOver := []byte("<script>\n" + strings.Repeat("&", 6_720_000) + "\n</script>\n")
	mdRawUnder := []byte("<script>\n" + strings.Repeat("&", 6_000_000) + "\n</script>\n")
	h98RequireDifferential(t, "markdown raw appendix over", mdRawOver, h98NoImages, false, true)
	h98RequireDifferential(t, "markdown raw appendix under", mdRawUnder, h98NoImages, false, false)
	richRawOver := []byte("<p>small</p><script>" + strings.Repeat("&", 6_720_000) + "</script>")
	richRawUnder := []byte("<p>small</p><script>" + strings.Repeat("&", 6_000_000) + "</script>")
	h98RequireDifferential(t, "rich raw appendix over", richRawOver, h98NoImages, true, true)
	h98RequireDifferential(t, "rich raw appendix under", richRawUnder, h98NoImages, true, false)
}

func h98RepeatedImageSources(bodyChars int) (md, rich []byte) {
	body := strings.Repeat("&", bodyChars)
	md = []byte(body + "\n\n![big](img/big.png)\n\n![big](img/big.png)\n")
	rich = []byte("<p>" + body + "</p><img src=\"img/big.png\" alt=\"big\"><img src=\"img/big.png\" alt=\"big\">")
	return md, rich
}

func TestH98RepeatedImageQuotaDifferential(t *testing.T) {
	const limit = 32 << 20
	bigImage := makeBenchmarkPNG(1024, 1024, 7)
	encoded := base64.StdEncoding.EncodedLen(len(bigImage))
	loadImage := func(name string) ([]byte, error) {
		if name == "img/big.png" {
			return bigImage, nil
		}
		return nil, os.ErrNotExist
	}
	// Legacy serializes the full data-URI src attribute for every image node,
	// so two references cost roughly two encoded images plus the body.
	overBody := (limit-2*encoded)/5 + 4000
	underBody := (limit-2*encoded-131072)/5 - 2000
	if overBody <= 0 || underBody <= 0 {
		t.Fatalf("invalid repeated image+body sizes: over=%d under=%d", overBody, underBody)
	}
	mdOver, richOver := h98RepeatedImageSources(overBody)
	mdUnder, richUnder := h98RepeatedImageSources(underBody)
	h98RequireDifferential(t, "markdown repeated image over", mdOver, loadImage, false, true)
	h98RequireDifferential(t, "markdown repeated image under", mdUnder, loadImage, false, false)
	h98RequireDifferential(t, "rich repeated image over", richOver, loadImage, true, true)
	h98RequireDifferential(t, "rich repeated image under", richUnder, loadImage, true, false)

	t.Cleanup(func() { exporthtml.TestLegacyOutputSizeHook = nil })
	for _, tc := range []struct {
		label  string
		source []byte
		rich   bool
	}{
		{"markdown", mdUnder, false},
		{"rich", richUnder, true},
	} {
		var legacy []byte
		var err error
		if tc.rich {
			legacy, err = exporthtml.RenderRichHTML(tc.source, loadImage)
		} else {
			legacy, _, err = exporthtml.MarkdownForPDFSourcesOnly(tc.source, loadImage, nil)
		}
		if err != nil {
			t.Fatalf("%s repeated under: legacy failed: %v", tc.label, err)
		}
		var irSize int
		exporthtml.TestLegacyOutputSizeHook = func(size int) { irSize = size }
		loads := 0
		countingLoad := func(name string) ([]byte, error) {
			loads++
			return loadImage(name)
		}
		var doc *docir.Document
		if tc.rich {
			doc, err = exporthtml.CompileRichHTMLForPDF(tc.source, countingLoad)
		} else {
			doc, err = exporthtml.CompileMarkdownForPDF(tc.source, countingLoad, true)
		}
		exporthtml.TestLegacyOutputSizeHook = nil
		if err != nil {
			t.Fatalf("%s repeated under: IR failed: %v", tc.label, err)
		}
		if irSize != len(legacy) {
			t.Fatalf("%s repeated image: IR quota size = %d, want legacy serialized length %d", tc.label, irSize, len(legacy))
		}
		if loads != 1 {
			t.Fatalf("%s repeated image: image loads = %d, want 1", tc.label, loads)
		}
		if len(doc.Images) != 1 {
			t.Fatalf("%s repeated image: IR assets = %d, want 1", tc.label, len(doc.Images))
		}
	}
}

func TestH98HighlightedCodeImageQuotaDifferential(t *testing.T) {
	const limit = 32 << 20
	const margin = 64 << 10
	bigImage := makeBenchmarkPNG(1024, 1024, 7)
	encoded := base64.StdEncoding.EncodedLen(len(bigImage))
	if encoded < 4<<20 || encoded > 8<<20 {
		t.Fatalf("large image fixture encoded size = %d, want 4-8 MiB", encoded)
	}
	if encoded <= margin {
		t.Fatalf("encoded image size %d must exceed quota margin %d", encoded, margin)
	}
	loadImage := func(name string) ([]byte, error) {
		if name == "img/big.png" {
			return bigImage, nil
		}
		return nil, os.ErrNotExist
	}
	highlighted := `<pre><code class="language-go">var x = 1` + "\n" + `<img src="img/big.png" alt="big">` + "\n" + `</code></pre>`
	sourceFor := func(bodyChars int, images string) []byte {
		return []byte("<p>" + strings.Repeat("&", bodyChars) + "</p>" + images + highlighted)
	}
	base, err := exporthtml.RenderRichHTML(sourceFor(0, ""), loadImage)
	if err != nil {
		t.Fatalf("baseline rich render failed: %v", err)
	}
	if bytes.Contains(base, []byte("data:image/png;base64,")) {
		t.Fatal("highlighted code block should drop the image node before serialization")
	}
	overhead := len(base)

	under := sourceFor((limit-overhead-margin)/5, "")
	over := sourceFor((limit-overhead+margin)/5, "")
	h98RequireDifferential(t, "rich highlighted code image under", under, loadImage, true, false)
	h98RequireDifferential(t, "rich highlighted code image over", over, loadImage, true, true)

	legacy, err := exporthtml.RenderRichHTML(under, loadImage)
	if err != nil {
		t.Fatalf("legacy highlighted under: %v", err)
	}
	var irSize int
	exporthtml.TestLegacyOutputSizeHook = func(size int) { irSize = size }
	t.Cleanup(func() { exporthtml.TestLegacyOutputSizeHook = nil })
	loads := 0
	countingLoad := func(name string) ([]byte, error) {
		loads++
		return loadImage(name)
	}
	if _, err := exporthtml.CompileRichHTMLForPDF(under, countingLoad); err != nil {
		t.Fatalf("IR highlighted under: %v", err)
	}
	if loads != 1 {
		t.Fatalf("highlighted code image: loads = %d, want 1", loads)
	}
	if irSize != len(legacy) {
		t.Fatalf("highlighted code image: IR quota size = %d, want legacy serialized length %d", irSize, len(legacy))
	}

	twoImages := `<img src="img/big.png" alt="big"><img src="img/big.png" alt="big">`
	repUnder := sourceFor((limit-2*encoded-overhead-margin)/5, twoImages)
	repOver := sourceFor((limit-2*encoded-overhead+margin)/5, twoImages)
	h98RequireDifferential(t, "rich repeated images plus highlighted image under", repUnder, loadImage, true, false)
	h98RequireDifferential(t, "rich repeated images plus highlighted image over", repOver, loadImage, true, true)

	repLegacy, err := exporthtml.RenderRichHTML(repUnder, loadImage)
	if err != nil {
		t.Fatalf("legacy repeated highlighted under: %v", err)
	}
	irSize = 0
	if _, err := exporthtml.CompileRichHTMLForPDF(repUnder, loadImage); err != nil {
		t.Fatalf("IR repeated highlighted under: %v", err)
	}
	if irSize != len(repLegacy) {
		t.Fatalf("repeated images plus highlighted image: IR quota size = %d, want legacy serialized length %d", irSize, len(repLegacy))
	}
}
