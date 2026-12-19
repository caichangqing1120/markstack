package main

import (
	"context"
	"testing"

	"markstack/internal/bundledfont"
	"markstack/internal/exportpdf"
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
	var out publicationResult
	_, err = exportpdf.RenderMarkdownWithOptions([]byte(src), nil, primary, exportpdf.Options{
		BoldFont: boldFont,
		Proof:    &out.proof,
	})
	if err != nil {
		t.Fatalf("RenderMarkdownWithOptions failed: %v", err)
	}
	out.glyphFindings(context.Background(), src, primary, nil, boldFont)
	if len(out.issues) != 0 {
		t.Fatalf("expected zero glyph findings for mixed CJK/mono/trueBold PDF, got: %+v", out.issues)
	}
}
