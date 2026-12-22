package main

import (
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"

	"markstack/internal/markdownedit"
	"markstack/internal/markdownview"
)

func TestInlineLinkBarEditsOnlyTarget(t *testing.T) {
	const src = "先 [链接](https://example.com/a \"保留标题\")，再 [链接](https://example.com/b)\n\n<!--keep-->\n"
	state, d, path, original := renderedSourceCollisionFixture(t, src, false, 740)
	clickID(t, d, renderedRows.At(0))
	if err := d.SelectText(3, 3); err != nil {
		t.Fatal(err)
	}
	for _, id := range []gfx.ID{linkFollowID, linkCopyID, linkChangeID, linkUnlinkID} {
		if !m3HasHit(d, id) {
			t.Fatalf("missing link action %v", id)
		}
	}
	clickID(t, d, linkCopyID)
	if d.Clipboard() != "https://example.com/a" {
		t.Fatalf("copied %q", d.Clipboard())
	}
	clickID(t, d, linkChangeID)
	if !m3HasHit(d, linkLabelID) || state.chrome.linkInput.Editor.String() != "https://example.com/a" {
		t.Fatal("editor not filled")
	}
	clickID(t, d, linkLabelID)
	if err := d.SelectText(0, 2); err != nil {
		t.Fatal(err)
	}
	if err := d.Compose("zhong"); err != nil {
		t.Fatal(err)
	}
	if state.session.Current().Dirty() {
		t.Fatal("preedit mutated document")
	}
	if err := d.Type("新版"); err != nil {
		t.Fatal(err)
	}
	clickID(t, d, linkInputID)
	if err := d.SelectText(0, len("https://example.com/a")); err != nil {
		t.Fatal(err)
	}
	if err := d.Type("https://example.org/updated"); err != nil {
		t.Fatal(err)
	}
	clickID(t, d, linkApplyID)
	want := strings.Replace(string(original), "[链接](https://example.com/a", "[新版](https://example.org/updated", 1)
	expectRenderedCollisionSave(t, state, d, path, []byte(want))
	m1Shortcut(t, d, primaryModifier(), 'z')
	expectRenderedCollisionSave(t, state, d, path, original)
}

func TestInlineLinkBarUnlinkPastedAddress(t *testing.T) {
	prev := readNativeClipboardHTML
	t.Cleanup(func() { readNativeClipboardHTML = prev })
	readNativeClipboardHTML = func() string { return "" }
	for _, address := range []string{"https://example.org/path_(1)", "https://example.com/a_b?q=1&x=2", "https://example.org/list?arg[]=v", "https://example.org/**bold**", "https://[::1]:1234/path"} {
		t.Run(address, func(t *testing.T) {
			s, d, _, _ := renderedSourceCollisionFixture(t, "", false, 1100)
			d.SetClipboard(address)
			m1Shortcut(t, d, primaryModifier(), 'v')
			if err := d.Key(gfx.KeyLeft, 0); err != nil {
				t.Fatal(err)
			}
			clickID(t, d, linkUnlinkID)
			raw := s.session.Current().Text()
			if len(markdownedit.ParseInlines([]byte(raw))) > 0 || markdownview.Plain(&s.parsed, 0) != address {
				t.Fatalf("unlink=%q visible=%q", raw, markdownview.Plain(&s.parsed, 0))
			}
		})
	}
}

func TestInlineLinkBarUnlinkAndRejectUnsafe(t *testing.T) {
	for _, tc := range []struct{ input, label string }{
		{"[文档](https://example.com)", "文档"},
		{"https://example.com", "https://example.com"},
		{"[**文档**](https://example.com)", "文档"},
		{"[www.example.com](https://example.com)", "www.example.com"},
		{"www.example.com", "www.example.com"},
		{"mail@example.com", "mail@example.com"},
		{"[联系 a.b@example.org](https://example.com)", "联系 a.b@example.org"},
		{"[见 https://example.org](https://example.com)", "见 https://example.org"},
		{"[# 标签](https://example.com)", "# 标签"},
		{"[1. 引言](https://example.com)", "1. 引言"},
	} {
		t.Run(tc.input, func(t *testing.T) {
			state, d, _, _ := renderedSourceCollisionFixture(t, tc.input+"\n", true, 1000)
			clickID(t, d, renderedRows.At(0))
			if err := d.SelectText(0, 0); err != nil {
				t.Fatal(err)
			}
			clickID(t, d, linkChangeID)
			if err := d.SelectText(0, state.chrome.linkInput.Editor.RuneCount()); err != nil {
				t.Fatal(err)
			}
			if err := d.Type("javascript:bad"); err != nil {
				t.Fatal(err)
			}
			clickID(t, d, linkApplyID)
			if state.session.Current().Dirty() || !state.chrome.linkOpen {
				t.Fatal("unsafe destination accepted")
			}
			clickID(t, d, linkCancelID)
			clickID(t, d, linkUnlinkID)
			got := state.session.Current().Text()
			for _, in := range markdownedit.ParseInlines([]byte(got)) {
				if in.Kind == "link" {
					t.Fatalf("autolink recreated %q", got)
				}
			}
			if visible := markdownview.Plain(&state.parsed, 0); visible != tc.label {
				t.Fatalf("label=%q source=%q", visible, got)
			}
			if strings.Contains(tc.input, "**") && !strings.Contains(got, "**文档**") {
				t.Fatalf("lost emphasis: %q", got)
			}
			m1Shortcut(t, d, primaryModifier(), 'z')
			if got := state.session.Current().Text(); got != tc.input+"\r\n" {
				t.Fatalf("undo=%q", got)
			}
		})
	}
}

func TestInlineLinkBarAddressDecodingAndRename(t *testing.T) {
	for _, tc := range []struct{ source, actual string }{
		{"[a](https://example.org/?a=1&amp;x=2 \"标题\")", "https://example.org/?a=1&x=2"},
		{"[a](https://example.org/a\\_b '标题')", "https://example.org/a_b"},
		{"[a](<https://example.org/a(b)> \"标题\")", "https://example.org/a(b)"},
	} {
		s, d, _, _ := renderedSourceCollisionFixture(t, tc.source+"\n", false, 1000)
		clickID(t, d, renderedRows.At(0))
		clickID(t, d, linkCopyID)
		if got := d.Clipboard(); got != tc.actual {
			t.Errorf("copied %q want %q", got, tc.actual)
		}
		clickID(t, d, linkChangeID)
		clickID(t, d, linkLabelID)
		if err := d.SelectText(0, 1); err != nil {
			t.Fatal(err)
		}
		if err := d.Type("新标签"); err != nil {
			t.Fatal(err)
		}
		clickID(t, d, linkApplyID)
		if got := s.session.Current().Text(); got != strings.Replace(tc.source, "[a]", "[新标签]", 1)+"\r\n" {
			t.Errorf("label change modified destination or title: %q %s", got, s.message)
		}
	}
}

func TestInlineLinkBarKeepsTitleWhenEditingDestination(t *testing.T) {
	for _, tc := range []struct{ link, edit, want string }{
		{"[a](https://example.com/?p=1&amp;x=2 \"标题\")", "https://example.org/new", "[a](https://example.org/new \"标题\")"},
		{"[a](https://example.com/a\\_b '标题')", "https://example.org/new", "[a](https://example.org/new '标题')"},
		{"[a](a.md)", "my notes (1).md", "[a](my%20notes%20%281%29.md)"},
	} {
		s, d, _, _ := renderedSourceCollisionFixture(t, tc.link+"\n", false, 1000)
		clickID(t, d, renderedRows.At(0))
		clickID(t, d, linkChangeID)
		if err := d.SelectText(0, s.chrome.linkInput.Editor.RuneCount()); err != nil {
			t.Fatal(err)
		}
		if err := d.Type(tc.edit); err != nil {
			t.Fatal(err)
		}
		clickID(t, d, linkApplyID)
		if got := s.session.Current().Text(); got != tc.want+"\r\n" {
			t.Fatalf("got %q want %q, %s", got, tc.want, s.message)
		}
	}
}
