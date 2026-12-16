package main

import (
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/gfx"
)

func TestCopyPlainTextSurfaces(t *testing.T) {
	const source = "读 [文档](https://example.com) **重点** `code`\n\n## 第二段\n"
	const plain = "读 文档 重点 code"
	for _, mode := range []string{"paragraph", "selection", "source", "reading", "context", "ime"} {
		t.Run(mode, func(t *testing.T) {
			s, d, _, _ := renderedSourceCollisionFixture(t, source, false, 1050)
			clickID(t, d, renderedRows.At(0))
			want := plain
			d.SetClipboard("previous")
			switch mode {
			case "selection":
				if err := d.SelectText(2, 7); err != nil {
					t.Fatal(err)
				}
				want = "文档 重点"
			case "reading":
				clickID(t, d, readModeID)
				clickID(t, d, readingRows.At(1))
				want = "第二段"
			case "source":
				clickID(t, d, editModeID)
				clickID(t, d, sourceID)
				if err := d.SelectText(0, 0); err != nil {
					t.Fatal(err)
				}
			case "context":
				openRenderedContextForTest(t, s, d, richInputID)
				clickRenderedMenuLabel(t, d, s.local("复制为纯文本", "Copy as Plain Text"))
			case "ime":
				if err := d.Compose("pinyin"); err != nil {
					t.Fatal(err)
				}
				want = "previous"
			}
			if mode != "context" {
				if _, err := d.ShortcutChord(primaryModifier()|gfx.ModifierShift, 'c'); err != nil {
					t.Fatal(err)
				}
			}
			if got := d.Clipboard(); got != want || s.session.Current().Dirty() {
				t.Fatalf("copied %q want %q dirty=%v", got, want, s.session.Current().Dirty())
			}
		})
	}
}

func TestCopyPlainSourceInsideFenceKeepsCodeLiteral(t *testing.T) {
	const body = "**raw**"
	s, d, _, _ := renderedSourceCollisionFixture(t, "```text\n"+body+"\n```\n", false, 980)
	clickID(t, d, editModeID)
	clickID(t, d, sourceID)
	at := strings.Index(s.session.Current().Text(), body)
	for _, end := range []int{at, at + len(body)} {
		if err := d.SelectText(at, end); err != nil {
			t.Fatal(err)
		}
		d.SetClipboard("previous")
		m1Shortcut(t, d, primaryModifier()|gfx.ModifierShift, 'c')
		if got := d.Clipboard(); got != body {
			t.Fatalf("code became Markdown: %q", got)
		}
	}
}

func TestCopyPlainTextTableAndFences(t *testing.T) {
	for _, tc := range []struct{ name, src, want string }{
		{"table", "| A | B |\n| --- | --- |\n| **甲** | [链接](https://example.com) |\n", "A\tB\n甲\t链接"},
		{"code", "```go\n**raw**\n```\n", "**raw**"},
		{"diagram", "```mermaid\nflowchart TD\n A --> B\n```\n", "flowchart TD\n A --> B"},
		{"math", "$$\nx+1\n$$\n", "x+1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, d, _, _ := renderedSourceCollisionFixture(t, tc.src, false, 1100)
			if tc.name == "table" {
				clickID(t, d, renderedTableCells.At(0))
			} else {
				clickID(t, d, renderedRows.At(0))
			}
			d.SetClipboard("previous")
			m1Shortcut(t, d, primaryModifier()|gfx.ModifierShift, 'c')
			if got := d.Clipboard(); got != tc.want || s.session.Current().Dirty() {
				t.Fatalf("got=%q, want %q", got, tc.want)
			}
			id := codeCopyButtons.At(0)
			if tc.name == "table" {
				id = tableCopyID
			}
			d.SetClipboard("before click")
			clickID(t, d, id)
			if strings.ReplaceAll(d.Clipboard(), "\r\n", "\n") != tc.want || (!hasText(d, "✓") && !m12Hit(t, d, id).Selected) {
				t.Fatalf("copy button feedback missing or wrong text %q", d.Clipboard())
			}
			if err := d.Advance(3 * time.Second); err != nil {
				t.Fatal(err)
			}
			if hasText(d, "✓ 已复制") || m12Hit(t, d, id).Selected {
				t.Fatal("copy feedback did not expire")
			}
		})
	}
}
