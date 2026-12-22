package main

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/vivaui/viva/gfx"

	"markstack/internal/markdownedit"
)

func TestPastedURLAfterPunctuationDoesNotCreateImage(t *testing.T) {
	prev := readNativeClipboardHTML
	t.Cleanup(func() { readNativeClipboardHTML = prev })
	readNativeClipboardHTML = func() string { return "" }
	const address = "https://example.org/docs"
	for _, before := range []string{"Wow!", "text\\", "!"} {
		s, d, _, _ := renderedSourceCollisionFixture(t, before, false, 1000)
		clickID(t, d, renderedRows.At(0))
		end := s.rich.input.RuneCount()
		if err := d.SelectText(end, end); err != nil {
			t.Fatal(err)
		}
		d.SetClipboard(address)
		m1Shortcut(t, d, primaryModifier(), 'v')
		if got := s.session.Current().Text(); got != before+address {
			t.Fatalf("got %q, %s", got, s.message)
		}
		m1Shortcut(t, d, primaryModifier(), 'z')
		if got := s.session.Current().Text(); got != before {
			t.Fatalf("undo = %q", got)
		}
	}
}

func TestPastedURLWithChinesePunctuationKeepsTrailingText(t *testing.T) {
	prev := readNativeClipboardHTML
	t.Cleanup(func() { readNativeClipboardHTML = prev })
	readNativeClipboardHTML = func() string { return "" }
	s, d, _, _ := renderedSourceCollisionFixture(t, "", false, 1000)
	const url = "https://example.org/docs"
	d.SetClipboard(url + "，详见下文")
	m1Shortcut(t, d, primaryModifier(), 'v')
	source := s.session.Current().Text()
	spans := markdownedit.ParseInlines([]byte(source))
	if len(spans) != 1 || spans[0].Destination != url || source[spans[0].Span.End:] != "，详见下文" {
		t.Fatalf("unexpected link: %q %+v", source, spans)
	}
}

func TestPastedWebAddressRejectsProseAndControls(t *testing.T) {
	for _, address := range []string{"https://example.com\nhttps://example.org", "https://example.com/ 说明", "https://example.com/\u3000说明", "https://example.com/\t", "https://example.com/\n", "https://example.com/\x00", "https://[not-ipv6]/docs"} {
		if got := markdownedit.PastedWebAddress(address); got != "" {
			t.Errorf("accepted %q as %q", address, got)
		}
	}
}

func TestPastedLinkInEmptyListAndQuote(t *testing.T) {
	prev := readNativeClipboardHTML
	t.Cleanup(func() { readNativeClipboardHTML = prev })
	readNativeClipboardHTML = func() string { return "" }
	const url = "https://example.org/docs"
	for _, prefix := range []string{"- ", "> ", "- [ ] ", "# "} {
		t.Run(prefix, func(t *testing.T) {
			s, d, _, _ := renderedSourceCollisionFixture(t, "", false, 1100)
			for _, r := range prefix {
				if err := d.Type(string(r)); err != nil {
					t.Fatal(err)
				}
			}
			d.SetClipboard(url)
			m1Shortcut(t, d, primaryModifier(), 'v')
			if err := d.Type("tail"); err != nil {
				t.Fatal(err)
			}
			if got, want := s.session.Current().Text(), prefix+"["+url+"]("+url+")tail"; got != want {
				t.Fatalf("got %q, want %q", got, want)
			}
		})
	}
}

func TestPastedLinkExitsAtVisibleBoundary(t *testing.T) {
	prev := readNativeClipboardHTML
	t.Cleanup(func() { readNativeClipboardHTML = prev })
	readNativeClipboardHTML = func() string { return "" }
	const url = "https://example.com/docs"
	for _, tc := range []struct {
		name, before, clip, label, tail string
		at                              int
		ime                             bool
	}{
		{"empty", "", url, url, "后文", 0, false},
		{"after space", "前文 ", url, url, " 后文", 3, true},
		{"middle", "开头 结尾", url, url, "text", 3, false},
		{"heading", "# 标题 ", url, url, "后文", 3, false},
		{"link", "", "[文档](" + url + ")", "文档", "后文", 0, true},
		{"existing", "见  续", "[文档](" + url + ")", "文档", "后文", 2, false},
		{"query", "", url + "?x=1&y=2", url + "?x=1&y=2", "text", 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, d, _, _ := renderedSourceCollisionFixture(t, tc.before, false, 1100)
			if tc.before != "" {
				clickID(t, d, renderedRows.At(0))
				if err := d.SelectText(tc.at, tc.at); err != nil {
					t.Fatal(err)
				}
			}
			d.SetClipboard(tc.clip)
			m1Shortcut(t, d, primaryModifier(), 'v')
			doc := s.session.Current()
			pasted := doc.Text()
			if !strings.Contains(pasted, url) || !s.rich.active || s.rich.input.Caret() != tc.at+utf8.RuneCountInString(tc.label) {
				t.Fatalf("paste = %q; %s", pasted, s.message)
			}
			if tc.ime {
				if err := d.Compose("houwen"); err != nil {
					t.Fatal(err)
				}
				if doc.Text() != pasted {
					t.Fatal("preedit changed source")
				}
			}
			if err := d.Type(tc.tail); err != nil {
				t.Fatal(err)
			}
			spans := markdownedit.ParseInlines([]byte(doc.Text()))
			if len(spans) != 1 || spans[0].Kind != "link" || !strings.HasPrefix(doc.Text()[spans[0].Span.End:], tc.tail) || markdownedit.VisibleLiteralMarkdown(doc.Text()[spans[0].Content.Start:spans[0].Content.End]) != tc.label {
				t.Fatalf("typing after paste = %q spans=%+v %s", doc.Text(), spans, s.message)
			}
			m1Shortcut(t, d, primaryModifier(), 'z')
			if doc.Text() != pasted {
				t.Fatalf("undo typing = %q", doc.Text())
			}
			m1Shortcut(t, d, primaryModifier(), 'z')
			if doc.Text() != tc.before {
				t.Fatalf("undo paste = %q", doc.Text())
			}
			m1Shortcut(t, d, primaryModifier(), 'y')
			if err := d.Type("!"); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(doc.Text(), pasted[:spans[0].Span.End]+"!") {
				t.Fatalf("redo lost outside caret: %q", doc.Text())
			}
		})
	}
}

func TestExistingBareURLStaysEditable(t *testing.T) {
	const url = "https://example.com/docs"
	for _, before := range []string{url, "前文 " + url, "# 标题 " + url, "- 资料 " + url, "**说明** " + url} {
		t.Run(before, func(t *testing.T) {
			s, d, path, _ := renderedSourceCollisionFixture(t, before+"\n\n尾段\n", false, 1000)
			clickID(t, d, renderedRows.At(0))
			if !s.rich.active || !strings.HasSuffix(s.rich.input.String(), url) {
				t.Fatal("existing autolink not editable")
			}
			if err := d.Key(gfx.KeyEnd, 0); err != nil {
				t.Fatal(err)
			}
			if err := d.Type(" 继续"); err != nil {
				t.Fatal(err)
			}
			want := before + " 继续\r\n\r\n尾段\r\n"
			if got := s.session.Current().Text(); got != want {
				t.Fatalf("got %q; want %q", got, want)
			}
			expectRenderedCollisionSave(t, s, d, path, []byte("\ufeff"+want))
		})
	}
}

func TestRightStepsOutOfExistingLink(t *testing.T) {
	const link = "[文字](https://example.com)"
	s, d, _, _ := renderedSourceCollisionFixture(t, link+"\n\n下一段", false, 1100)
	clickID(t, d, renderedRows.At(0))
	if err := d.Key(gfx.KeyRight, 0); err != nil {
		t.Fatal(err)
	}
	if err := d.Type("后文"); err != nil {
		t.Fatal(err)
	}
	if got := s.session.Current().Text(); got != link+"后文\r\n\r\n下一段" {
		t.Fatalf("right at link = %q", got)
	}
}
