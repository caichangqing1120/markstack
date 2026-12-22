package main

import (
	"strings"
	"testing"

	"markstack/internal/exporthtml"
	"markstack/internal/session"
)

func TestBytesEqualStringZeroCopy(t *testing.T) {
	if !bytesEqualString(nil, "") || !bytesEqualString([]byte{}, "") {
		t.Fatal("empty comparison failed")
	}
	if !bytesEqualString([]byte("墨栈 MarkStack"), "墨栈 MarkStack") {
		t.Fatal("equal UTF-8 comparison failed")
	}
	if bytesEqualString([]byte("墨栈 A"), "墨栈 B") || bytesEqualString([]byte("short"), "longer") {
		t.Fatal("distinct strings reported equal")
	}
}

func TestResolveBodyFontFamilyPriority(t *testing.T) {
	installed := []string{"Helvetica Neue", "Georgia", "Noto Serif CJK SC", "Menlo", "JetBrains Mono"}
	if got := session.ResolveBodyFontFamily("", installed); got != "" {
		t.Fatalf("system font = %q, want empty", got)
	}
	if got := session.ResolveBodyFontFamily("system", installed); got != "" {
		t.Fatalf("system alias = %q, want empty", got)
	}
	if got := session.ResolveBodyFontFamily("serif", installed); got != "Noto Serif CJK SC" {
		t.Fatalf("serif font = %q, want Noto Serif CJK SC", got)
	}
	if got := session.ResolveBodyFontFamily("mono", installed); got != "JetBrains Mono" {
		t.Fatalf("mono font = %q, want JetBrains Mono", got)
	}
	if got := session.ResolveBodyFontFamily("serif", nil); got != "Georgia" {
		t.Fatalf("serif fallback = %q, want Georgia", got)
	}
}

func TestExportHTMLHonorsBodyFont(t *testing.T) {
	src := []byte("# 标题\n\n正文段落。\n")
	serifOut, err := exporthtml.RenderMarkdownWithOptions(src, nil, exporthtml.Options{BodyFont: "serif"})
	if err != nil {
		t.Fatalf("RenderMarkdownWithOptions(serif): %v", err)
	}
	if !strings.Contains(string(serifOut), "Songti SC") {
		t.Fatal("expected serif font-family override in exported HTML")
	}
	monoOut, err := exporthtml.RenderMarkdownWithOptions(src, nil, exporthtml.Options{BodyFont: "mono"})
	if err != nil {
		t.Fatalf("RenderMarkdownWithOptions(mono): %v", err)
	}
	if !strings.Contains(string(monoOut), "JetBrains Mono") {
		t.Fatal("expected monospace font-family override in exported HTML")
	}
}
