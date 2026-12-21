package exporthtml

import (
	"bytes"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"markstack/internal/docir"
	"markstack/internal/imagecodec"
)

type recordingBudget struct {
	charges []int
	accept  bool
}

func (b *recordingBudget) Charge(data []byte) bool {
	b.charges = append(b.charges, len(data))
	return b.accept
}

func billingWebP(t *testing.T) []byte {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "imagecodec", "testdata", "alpha-webp.base64"))
	if err != nil {
		t.Fatalf("read webp fixture: %v", err)
	}
	data, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(raw)))
	if err != nil {
		t.Fatalf("decode webp fixture: %v", err)
	}
	if _, format, err := imagecodec.Decode(data); err != nil || format != "webp" {
		t.Fatalf("webp fixture decode: format=%q err=%v", format, err)
	}
	return data
}

func billingPaddedSVG(t *testing.T, padding int) []byte {
	t.Helper()
	raw := []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="8" height="8"><!--` + strings.Repeat("x", padding) + `--><rect width="8" height="8" fill="#ff0000"/></svg>`)
	if _, format, err := imagecodec.Decode(raw); err != nil || format != "svg" {
		t.Fatalf("padded svg decode: format=%q err=%v", format, err)
	}
	return raw
}

// TestImageQuotaBillingUsesNormalizedBytesForWebPAndSVG verifies that WebP and
// SVG inputs converted to PNG are billed against the legacy 32 MiB quota by
// their normalized PNG byte length in both the legacy and direct-asset paths,
// and that the retention budget only observes normalized bytes without
// changing which images are accepted.
func TestImageQuotaBillingUsesNormalizedBytesForWebPAndSVG(t *testing.T) {
	cases := []struct {
		name string
		raw  []byte
	}{
		{"webp", billingWebP(t)},
		{"svg", billingPaddedSVG(t, 128<<10)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			normalized, format, err := imagecodec.ForExport(tc.raw)
			if err != nil || format != "png" {
				t.Fatalf("ForExport: format=%q err=%v", format, err)
			}
			if bytes.Equal(normalized, tc.raw) || len(normalized) == len(tc.raw) {
				t.Fatalf("fixture raw bytes (%d) and normalized png (%d) are indistinguishable", len(tc.raw), len(normalized))
			}
			encoded := base64.StdEncoding.EncodedLen(len(normalized))
			load := func(string) ([]byte, error) { return tc.raw, nil }
			for _, step := range []struct {
				label  string
				limit  int
				accept bool
			}{
				{"exact normalized quota", encoded, true},
				{"one byte under normalized quota", encoded - 1, false},
			} {
				t.Run(step.label, func(t *testing.T) {
					legacy := &sanitizer{load: load, cache: make(map[string]imageValue), limit: step.limit, pdf: true, markdown: true}
					legacyValue := legacy.image("img")
					if legacyValue.ok != step.accept {
						t.Fatalf("legacy accepted=%v, want %v (used=%d limit=%d)", legacyValue.ok, step.accept, legacy.used, step.limit)
					}
					budget := &recordingBudget{accept: true}
					doc := &docir.Document{Images: make(map[string]docir.ImageAsset)}
					ir := &sanitizer{load: load, cache: make(map[string]imageValue), limit: step.limit, pdf: true, markdown: true, directAssets: true, doc: doc, budget: budget}
					irValue := ir.image("img")
					if irValue.ok != legacyValue.ok {
						t.Fatalf("IR accepted=%v legacy=%v (used=%d limit=%d)", irValue.ok, legacyValue.ok, ir.used, step.limit)
					}
					if ir.used != legacy.used {
						t.Fatalf("quota used IR=%d legacy=%d, want equal", ir.used, legacy.used)
					}
					if step.accept {
						if len(doc.Images) != 1 {
							t.Fatalf("accepted IR assets = %d, want 1", len(doc.Images))
						}
						for _, asset := range doc.Images {
							if !bytes.Equal(asset.Data, normalized) {
								t.Fatal("IR asset bytes are not the normalized PNG payload")
							}
						}
						if len(budget.charges) != 1 || budget.charges[0] != len(normalized) {
							t.Fatalf("budget charges = %v, want normalized %d bytes", budget.charges, len(normalized))
						}
					} else if len(budget.charges) != 0 || len(doc.Images) != 0 {
						t.Fatalf("quota-rejected image charged budget %v or produced %d assets", budget.charges, len(doc.Images))
					}
					reject := &recordingBudget{accept: false}
					doc2 := &docir.Document{Images: make(map[string]docir.ImageAsset)}
					irReject := &sanitizer{load: load, cache: make(map[string]imageValue), limit: step.limit, pdf: true, markdown: true, directAssets: true, doc: doc2, budget: reject}
					if got := irReject.image("img"); got.ok != step.accept {
						t.Fatalf("budget rejection changed selection: accepted=%v want %v", got.ok, step.accept)
					}
					if len(reject.charges) > 1 {
						t.Fatalf("budget charged %d times, want at most once", len(reject.charges))
					}
				})
			}
		})
	}
}
