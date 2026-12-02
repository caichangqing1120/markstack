package command_test

import (
	"strings"
	"testing"

	"markstack/internal/editing"
	"markstack/internal/markdownedit"
	"markstack/internal/markdownedit/command"
)

func TestInlineCommandsCrossBoundaries(t *testing.T) {
	for _, tc := range []struct {
		src  string
		a, b int
		kind command.InlineKind
		want string
	}{
		{"ab **cd** ef", 1, 7, command.Strong, "a**b cd** ef"},
		{"**abcd**", 3, 5, command.Strong, "**a**bc**d**"},
		{"**ab** cd **ef**", 2, 13, command.Strong, "**ab cd ef**"},
		{"ab *cd* ef", 1, 5, command.Strong, "a**b _c_**_d_ ef"},
		{"word", 0, 4, command.Emphasis, "*word*"},
		{"word", 0, 4, command.Strike, "~~word~~"},
		{"word", 0, 4, command.Highlight, "==word=="},
		{"word", 0, 4, command.Code, "`word`"},
		{"a`b", 0, 3, command.Code, "``a`b``"},
		{"word", 0, 4, command.Math, "$word$"},
		{"word", 0, 4, command.Subscript, "<sub>word</sub>"},
		{"word", 0, 4, command.Superscript, "<sup>word</sup>"},
	} {
		t.Run(tc.src+string(tc.kind), func(t *testing.T) {
			r := command.ToggleInline([]byte(tc.src), editing.TextSelection(tc.a, tc.b), tc.kind, "\n")
			if r.Err != nil {
				t.Fatal(r.Err)
			}
			got := string(command.Apply([]byte(tc.src), r.Patches))
			if got != tc.want {
				t.Fatalf("got %q want %q", got, tc.want)
			}
			if r.Sel.Validate(got) != nil {
				t.Fatal("invalid selection")
			}
			// Toggle twice removes the requested style from the selected content.
			again := command.ToggleInline([]byte(got), r.Sel, tc.kind, "\n")
			if again.Err != nil {
				t.Fatal(again.Err)
			}
			twice := command.Apply([]byte(got), again.Patches)
			if again.Sel.Validate(string(twice)) != nil {
				t.Fatal("invalid toggled selection")
			}
		})
	}
}
func TestSetLinkCrossBoundaryAndIdempotent(t *testing.T) {
	src := []byte("ab **cd** [ef](https://old.test) gh")
	r := command.SetLink(src, editing.TextSelection(1, 12), "https://new.test", "\n")
	if r.Err != nil {
		t.Fatalf("%v blocks=%+v inlines=%+v", r.Err, markdownedit.NewLocator(src).Blocks, markdownedit.ParseInlines(src))
	}
	got := command.Apply(src, r.Patches)
	if string(got) != "a[b **cd** e](https://new.test)[f](https://old.test) gh" {
		t.Fatalf("%q", got)
	}
	again := command.SetLink(got, r.Sel, "https://new.test", "\n")
	if again.Err != nil || len(again.Patches) != 0 {
		t.Fatalf("not idempotent %+v %q", again, command.Apply(got, again.Patches))
	}
}
func TestInlineCommandPreservesCRLFBOMAndDirection(t *testing.T) {
	src := []byte("\xef\xbb\xbf# 中文 **文字**\r\n\r\nTail\r\n")
	a, b := strings.Index(string(src), "中文"), strings.Index(string(src), "字")+len("字")
	r := command.ToggleInline(src, editing.TextSelection(b, a), command.Strong, "\r\n")
	if r.Err != nil {
		t.Fatalf("%v blocks=%+v inlines=%+v", r.Err, markdownedit.NewLocator(src).Blocks, markdownedit.ParseInlines(src))
	}
	got := command.Apply(src, r.Patches)
	if !strings.HasPrefix(string(got), "\xef\xbb\xbf# ") || !strings.HasSuffix(string(got), "\r\n\r\nTail\r\n") || r.Sel.Anchor <= r.Sel.Head {
		t.Fatalf("%q %+v", got, r.Sel)
	}
}
func TestInlineCommandRejectsUnsafeRanges(t *testing.T) {
	for _, src := range []string{"```\ntext\n```", "<!-- text -->"} {
		r := command.ToggleInline([]byte(src), editing.TextSelection(1, len(src)-1), command.Strong, "\n")
		if r.Err == nil || len(r.Patches) != 0 {
			t.Fatalf("accepted unsafe %q: %+v", src, r)
		}
	}
	r := command.SetLink([]byte("word"), editing.TextSelection(0, 4), "javascript:alert(1)", "\n")
	if r.Err == nil || len(r.Patches) != 0 {
		t.Fatal("unsafe URL accepted")
	}
}

func TestSetLinkPreservesExistingTitle(t *testing.T) {
	src := []byte(`[word](https://example.com "title")`)
	r := command.SetLink(src, editing.TextSelection(2, 4), "https://example.com", "\n")
	if r.Err != nil || len(r.Patches) != 0 {
		t.Fatalf("same target changed title %+v", r)
	}
}
func TestInlineToggleSemanticRoundTrip(t *testing.T) {
	for _, kind := range []command.InlineKind{command.Strong, command.Emphasis, command.Strike, command.Highlight, command.Code, command.Math, command.Subscript, command.Superscript} {
		for _, word := range []string{"word", "中文", "hello world", "a😀b"} {
			src := []byte("Before " + word + " after\r\n\r\nTail\r\n")
			sel := editing.TextSelection(7, 7+len(word))
			first := command.ToggleInline(src, sel, kind, "\r\n")
			if first.Err != nil {
				t.Fatalf("%s %q: %v", kind, word, first.Err)
			}
			next := command.Apply(src, first.Patches)
			second := command.ToggleInline(next, first.Sel, kind, "\r\n")
			if second.Err != nil {
				t.Fatalf("%s %q inverse: %v", kind, word, second.Err)
			}
			if got := command.Apply(next, second.Patches); string(got) != string(src) {
				t.Fatalf("%s %q inverse %q", kind, word, got)
			}
		}
	}
}

func TestInlineCommandRefusesCodeSplitThatChangesVisibleWhitespace(t *testing.T) {
	src := []byte("` a b `")
	r := command.ToggleInline(src, editing.TextSelection(4, 5), command.Strong, "\n")
	if r.Err == nil || len(r.Patches) != 0 {
		t.Fatalf("normalization-sensitive code split accepted: %q", command.Apply(src, r.Patches))
	}
}

func TestInlineCommandRefusesPartialEntitySelection(t *testing.T) {
	src := []byte("a &amp; b")
	r := command.ToggleInline(src, editing.TextSelection(0, 4), command.Strong, "\n")
	if r.Err == nil || len(r.Patches) != 0 {
		t.Fatalf("half entity accepted: %q", command.Apply(src, r.Patches))
	}
}
