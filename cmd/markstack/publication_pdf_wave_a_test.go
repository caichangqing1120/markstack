package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"markstack/internal/bundledfont"
	"markstack/internal/exportpdf"
	"markstack/internal/publication"
)

func TestH32PublicationGlyphFindingsFourBucketsZeroFalsePositives(t *testing.T) {
	primary, err := exportpdf.BundledFont()
	if err != nil {
		t.Fatal(err)
	}
	// Use JetBrainsMono-Bold as a partial-coverage BoldFont (ASCII only) to verify
	// that primary / mono / trueBold buckets all check against their own font face
	// with zero false positives for CJK fallback and mixed inline/block code.
	boldFont := bundledfont.MonoBold()
	src := "# Heading 标题\n\n行内代码 `foo中文bar` 与 **Bold 粗体**。\n\n```go\n// 中文注释\nfunc hello() { println(\"ok\") }\n```\n"
	var out publication.Result
	_, err = exportpdf.RenderMarkdownWithOptions([]byte(src), nil, primary, exportpdf.Options{
		BoldFont: boldFont,
		Proof:    &out.Proof,
	})
	if err != nil {
		t.Fatalf("RenderMarkdownWithOptions failed: %v", err)
	}
	out.GlyphFindings(context.Background(), src, primary, nil, boldFont)
	if len(out.Issues) != 0 {
		t.Fatalf("expected zero glyph findings for mixed CJK/mono/trueBold PDF, got: %+v", out.Issues)
	}
}

func TestPublicationPDFRenderPassesBoldFontToGlyphFindings(t *testing.T) {
	requirePDFFont(t)
	state, _ := testDriver(t)
	defer state.shutdownBackground()

	const src = "# 出版标题 Heading\n\n正文含 **粗体文字 Bold** 与 `code中文`。\n\n```go\n// 中文注释\nvar ok = true\n```\n"
	state.session.Current().Replace(src)
	opts := publication.DefaultSettings(state.preferences)
	opts.Target = publication.PDF

	req, err := newPublicationRequest(state, opts, false)
	if err != nil {
		t.Fatal(err)
	}
	res, err := req.Render(context.Background())
	if err != nil {
		t.Fatalf("publication PDF render failed: %v", err)
	}
	for _, issue := range res.Issues {
		if issue.Kind == "glyph" {
			t.Fatalf("unexpected glyph issue from publication PDF render: %+v", issue)
		}
	}

	// When MARKSTACK_PDF_FONT is explicitly set, publication.BuildPDFExportOptions keeps BoldFont nil;
	// verify publication_render forwards nil BoldFont explicitly instead of probing system bold.
	bundled, err := exportpdf.BundledFont()
	if err != nil {
		t.Fatal(err)
	}
	customFont := filepath.Join(t.TempDir(), "custom-primary.ttf")
	if err := os.WriteFile(customFont, bundled, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MARKSTACK_PDF_FONT", customFont)
	resCustom, err := req.Render(context.Background())
	if err != nil {
		t.Fatalf("publication PDF render with custom MARKSTACK_PDF_FONT failed: %v", err)
	}
	for _, page := range resCustom.Proof.Pages {
		for _, item := range page {
			if item.TrueBold {
				t.Fatalf("expected no TrueBold proof items when custom MARKSTACK_PDF_FONT suppresses BoldFont, got %+v", item)
			}
		}
	}
	for _, issue := range resCustom.Issues {
		if issue.Kind == "glyph" {
			t.Fatalf("unexpected glyph issue with custom primary font: %+v", issue)
		}
	}
}
