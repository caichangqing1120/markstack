package exportpdf

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"markstack/internal/exporthtml"
)

func TestPDFExportsTechnicalTextAndVectorStrokes(t *testing.T) {
	source := "Before $x_2$ after.\n\n$$\n\\frac{m}{n}+\\sqrt{y}\n$$\n\n" +
		"```mermaid\nsequenceDiagram\nparticipant A as 客户端\nparticipant B as 服务端\nA->>B: 请求\nB-->>A: 完成\n```\n\n" +
		"| Term | Value |\n| --- | --- |\n| math | $z^3$ |\n\n```mermaid\npie\nA: 5\n```\n\n$\\unknown{x}$"
	data, err := RenderMarkdown([]byte(source), nil, testFont(t))
	if err != nil || !bytes.HasPrefix(data, []byte("%PDF-")) || len(data) < 1000 {
		t.Fatalf("PDF size=%d err=%v", len(data), err)
	}
	inspected := inspectPDF(t, data)
	var runs []string
	var strokes int
	for index, page := range inspected.pages {
		runs = append(runs, inspected.pageTexts[index]...)
		strokes += bytes.Count(page, []byte(" l S"))
		if len(inspected.images[index]) != 0 {
			t.Fatal("technical vectors were rasterized")
		}
	}
	if strokes < 4 || len(inspected.fontFile) == 0 || !inspected.toUnicode {
		t.Fatalf("expected graphics strokes and an embedded Unicode font, strokes=%d", strokes)
	}
	text := strings.Join(runs, "\n")
	for _, expected := range []string{"Before", "after.", "客户端", "服务端", "请求", "完成", "pie", `\unknown{x}`, "不支持的公式", "z"} {
		if !strings.Contains(text, expected) {
			t.Errorf("missing %q in %q", expected, text)
		}
	}
}

func TestPDFMathStylesReachTextAndMonospaceFace(t *testing.T) {
	for _, style := range []string{"mathrm", "mathbf", "mathit", "mathtt"} {
		t.Run(style, func(t *testing.T) {
			data, err := RenderMarkdown([]byte("$$\n\\"+style+"{WiMW0123}\n$$"), nil, testFont(t))
			if err != nil {
				t.Fatal(err)
			}
			inspected := inspectPDF(t, data)
			content := bytes.Join(inspected.pages, nil)
			if style == "mathbf" && !bytes.Contains(content, []byte("2 Tr")) {
				t.Error("bold math was painted with ordinary text")
			}
			if style == "mathit" && !bytes.Contains(content, []byte("0.17633")) {
				t.Error("italic math lost the PDF text shear")
			}
			if style == "mathtt" && !bytes.Contains(data, []byte("/BaseFont /utf8codemono")) {
				t.Error("monospace math did not select bundled CodeMono face")
			}
			if dir := os.Getenv("MARKSTACK_MATH_OUTLINES_ARTIFACT_DIR"); dir != "" {
				if err := os.WriteFile(filepath.Join(dir, "style-"+style+".pdf"), data, 0600); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestPDFMathOutlinesAreExtractableByPDFKit(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("native PDFKit extraction is a macOS check")
	}
	compiler, err := exec.LookPath("clang")
	if err != nil {
		t.Skip("PDFKit extraction requires Apple's command-line compiler")
	}
	dir := t.TempDir()
	helper, program := filepath.Join(dir, "extract.m"), filepath.Join(dir, "extract")
	const code = `#import <Foundation/Foundation.h>
#import <AppKit/AppKit.h>
#import <PDFKit/PDFKit.h>
#include <stdio.h>
int main(int argc, const char *argv[]) {
    @autoreleasepool {
        if (argc != 2 && argc != 3) return 2;
        PDFDocument *doc = [[PDFDocument alloc] initWithURL:[NSURL fileURLWithPath:[NSString stringWithUTF8String:argv[1]]]];
        if (!doc) return 3;
        if (argc == 3) {
            NSMutableArray *sizes = [NSMutableArray array];
            for (NSUInteger p = 0; p < doc.pageCount; p++) {
                NSAttributedString *text = [doc pageAtIndex:p].attributedString;
                for (NSUInteger i = 0; i < text.length; i++) {
                    if ([[NSCharacterSet whitespaceAndNewlineCharacterSet] characterIsMember:[text.string characterAtIndex:i]]) continue;
                    NSFont *font = [text attribute:NSFontAttributeName atIndex:i effectiveRange:NULL];
                    if (font) [sizes addObject:@(font.pointSize)];
                }
            }
            NSData *json = [NSJSONSerialization dataWithJSONObject:sizes options:0 error:NULL];
            fwrite(json.bytes, 1, json.length, stdout);
            return 0;
        }
        const char *text = [doc.string UTF8String];
        if (text) fputs(text, stdout);
        return 0;
    }
}
`
	if err := os.WriteFile(helper, []byte(code), 0600); err != nil {
		t.Fatal(err)
	}
	if output, err := exec.Command(compiler, "-fobjc-arc", "-framework", "Foundation", "-framework", "AppKit", "-framework", "PDFKit", helper, "-o", program).CombinedOutput(); err != nil {
		t.Fatalf("PDFKit probe build: %v\n%s", err, output)
	}
	const source = "Before.\n\n$$\n\\mathscr{ABCDEFGHIJKLMNOPQRSTUVWXYZ}\n$$\n\n" +
		"$$\n\\coprod+\\bigcup+\\bigcap+\\bigoplus+\\bigotimes+\\bigvee+\\bigwedge+\\ast+\\setminus+\\longrightarrow+\\Longrightarrow\n$$\n\n" +
		"$$\\mathtt{中文}+\\mathbf{中文}+\\mathit{中文}$$\n\nAfter."
	const expected = "𝒜ℬ𝒞𝒟ℰℱ𝒢ℋℐ𝒥𝒦ℒℳ𝒩𝒪𝒫𝒬ℛ𝒮𝒯𝒰𝒱𝒲𝒳𝒴𝒵∐⋃⋂⨁⨂⋁⋀∗∖⟶⟹"
	for _, dark := range []bool{false, true} {
		var options Options
		if dark {
			options.Theme = &exporthtml.ThemeSnapshot{Paper: 0x22221f, Text: 0xeeeae1, BodySize: 16, LineHeight: 1.6, ColumnWidth: 800}
		}
		data, err := RenderMarkdownWithOptions([]byte(source), nil, testFont(t), options)
		if err != nil {
			t.Fatal(err)
		}
		filename := filepath.Join(dir, fmt.Sprintf("semantic-full-dark-%v.pdf", dark))
		if err := os.WriteFile(filename, data, 0600); err != nil {
			t.Fatal(err)
		}
		output, err := exec.Command(program, filename).CombinedOutput()
		if err != nil {
			t.Fatalf("PDFKit extraction: %v\n%s", err, output)
		}
		for _, glyph := range expected {
			if strings.Count(string(output), string(glyph)) != 1 {
				t.Errorf("dark=%v native PDF text lost or duplicated %c: %q", dark, glyph, output)
			}
		}
		if !bytes.Contains(output, []byte("Before.")) || !bytes.Contains(output, []byte("After.")) {
			t.Errorf("dark=%v math text mode hid or removed surrounding text: %q", dark, output)
		}
		if strings.Count(string(output), "中") != 3 || strings.Count(string(output), "文") != 3 {
			t.Errorf("dark=%v math styles lost the Unicode fallback: %q", dark, output)
		}
		if artifacts := os.Getenv("MARKSTACK_MATH_OUTLINES_ARTIFACT_DIR"); artifacts != "" {
			if err := os.WriteFile(filepath.Join(artifacts, filepath.Base(filename)), data, 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(artifacts, strings.TrimSuffix(filepath.Base(filename), ".pdf")+".txt"), output, 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	// A q/Q used for faux italic must not undo a cached font-size change.
	// Read the actual PDF text attributes, not just its shear operator.
	data, err := RenderMarkdown([]byte("$$\\mathit{WiMW0123}$$"), nil, testFont(t))
	if err != nil {
		t.Fatal(err)
	}
	filename := filepath.Join(dir, "italic-sizes.pdf")
	if err := os.WriteFile(filename, data, 0600); err != nil {
		t.Fatal(err)
	}
	output, err := exec.Command(program, filename, "sizes").Output()
	if err != nil {
		t.Fatalf("PDFKit font attributes: %v\n%s", err, output)
	}
	var sizes []float64
	if err := json.Unmarshal(output, &sizes); err != nil || len(sizes) < 8 {
		t.Fatalf("PDFKit font attributes = %s, %v", output, err)
	}
	for _, size := range sizes {
		if size < sizes[0]-.01 || size > sizes[0]+.01 {
			t.Fatalf("italic changed later glyph sizes: %v", sizes)
		}
	}
}

func TestPDFMathOutlinesRetainSemanticTextAndThemeContrast(t *testing.T) {
	const source = "$$\n\\mathscr{ABC} + \\coprod + \\bigcup + \\bigcap + \\bigoplus + \\bigotimes + \\bigvee + \\bigwedge\n$$\n"
	for _, dark := range []bool{false, true} {
		var options Options
		if dark {
			options.Theme = &exporthtml.ThemeSnapshot{Paper: 0x22221f, Text: 0xeeeae1, BodySize: 16, LineHeight: 1.6, ColumnWidth: 800}
		}
		data, err := RenderMarkdownWithOptions([]byte(source), nil, testFont(t), options)
		if err != nil {
			t.Fatal(err)
		}
		pdf := inspectPDF(t, data)
		var pages strings.Builder
		for _, page := range pdf.pages {
			pages.Write(page)
		}
		content := pages.String()
		for _, semantic := range []string{"FEFFD835DC9C", "FEFF212C", "FEFFD835DC9E", "FEFF2210", "FEFF22C3", "FEFF22C2", "FEFF2A01", "FEFF2A02", "FEFF22C1", "FEFF22C0"} {
			if !strings.Contains(content, "/ActualText <"+semantic+">") {
				t.Errorf("dark=%v PDF lost outlined glyph semantic %s", dark, semantic)
			}
		}
		if dark && !strings.Contains(content, "0.973 0.980 0.988 rg") {
			t.Error("technical vector lost its readable plate on dark paper")
		}
		if strings.Count(content, "\nf\n")+strings.Count(content, " f\n") < 10 {
			t.Error("mathematical glyphs were not drawn as filled vector outlines")
		}
		if dir := os.Getenv("MARKSTACK_MATH_OUTLINES_ARTIFACT_DIR"); dir != "" {
			if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("math-dark-%v.pdf", dark)), data, 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
}
