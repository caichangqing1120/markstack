package command_test

import (
	"strings"
	"testing"

	"markstack/internal/editing"
	"markstack/internal/markdownedit"
	"markstack/internal/markdownedit/command"
)

func TestInlineColorEditsEffectivePropertiesWithoutNesting(t *testing.T) {
	for _, tc := range []struct {
		name, source, text, color, want string
		property                        command.ColorProperty
		clear                           bool
	}{
		{"different backgrounds", `<span style="background-color:yellow">one</span> <span style="background-color:blue">two</span>`, "one</span> <span style=\"background-color:blue\">two", "#F00", `<span style="color:#ff0000;background-color:#ca8a04">one</span><span style="color:#ff0000"> </span><span style="color:#ff0000;background-color:#2563eb">two</span>`, command.ForegroundColor, false},
		{"clear background only", `<span style="color:red;background-color:yellow">word</span>`, "word", "", `<span style="color:#dc2626">word</span>`, command.BackgroundColor, false},
		{"font compatibility", `<font color="red">before word after</font>`, "word", "blue", `<font color="red">before </font><span style="color:#2563eb">word</span><font color="red"> after</font>`, command.ForegroundColor, false},
		{"nested inherited foreground", `<span style="color:red">before <span style="background-color:yellow">word</span> after</span>`, "word", "blue", `<span style="color:red">before </span><span style="color:#2563eb;background-color:#ca8a04">word</span><span style="color:red"> after</span>`, command.ForegroundColor, false},
		{"clear colors keeps link and bold", `<span style="color:red;background-color:yellow">[**word**](https://example.com)</span>`, "word", "", `[**word**](https://example.com)`, command.ForegroundColor, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := []byte(tc.source)
			a := strings.Index(tc.source, tc.text)
			sel := editing.TextSelection(a+len(tc.text), a)
			var result command.Result
			if tc.clear {
				result = command.ClearInlineColors(src, sel, "\n")
			} else {
				result = command.SetInlineColor(src, sel, tc.property, tc.color, "\n")
			}
			if result.Err != nil {
				t.Fatal(result.Err)
			}
			got := command.Apply(src, result.Patches)
			if string(got) != tc.want || result.Sel.Anchor <= result.Sel.Head || result.Sel.Validate(string(got)) != nil {
				t.Fatalf("got %q selection=%+v, want %q", got, result.Sel, tc.want)
			}
			if markdownedit.NewLocator(src).Blocks[0].Visible != markdownedit.NewLocator(got).Blocks[0].Visible {
				t.Fatal("color edit changed visible text")
			}
		})
	}
}

func TestInlineColorPreservesNoopAndRejectsUnsafePayloads(t *testing.T) {
	src := []byte(`<font color="red">word</font>`)
	a := strings.Index(string(src), "word")
	sel := editing.TextSelection(a, a+4)
	for _, result := range []command.Result{
		command.SetInlineColor(src, sel, command.ForegroundColor, "red", "\n"),
		command.SetInlineColor(src, sel, command.BackgroundColor, "", "\n"),
	} {
		if result.Err != nil || len(result.Patches) != 0 {
			t.Fatalf("no-op rewrote original color syntax: %+v", result)
		}
	}
	for _, source := range []string{"`word`", "<script>word</script>", "before <i>word</i> after", "![word](image.png)"} {
		a := strings.Index(source, "word")
		result := command.SetInlineColor([]byte(source), editing.TextSelection(a, a+4), command.ForegroundColor, "#f00", "\n")
		if result.Err == nil || len(result.Patches) != 0 {
			t.Fatalf("unsafe color surface accepted: %q", source)
		}
	}
	result := command.SetInlineColor(src, sel, command.ForegroundColor, `red;position:fixed`, "\n")
	if result.Err == nil || len(result.Patches) != 0 {
		t.Fatal("unsafe CSS accepted")
	}
}

func TestInlineClearFormattingKeepsProseMarkersAndUntouchedBytes(t *testing.T) {
	source := []byte("# **Title**\r\n\r\n> <span style=\"color:red\">[word](https://example.com)</span>\n")
	a, b := strings.Index(string(source), "Title"), len(source)-1
	result := command.ClearInlineFormatting(source, editing.TextSelection(b, a), "\r\n")
	want := "# Title\r\n\r\n> word\n"
	if result.Err != nil || string(command.Apply(source, result.Patches)) != want || len(result.Patches) != 2 {
		t.Fatalf("clear flattened block markers or EOL: %+v %q", result, command.Apply(source, result.Patches))
	}
}
