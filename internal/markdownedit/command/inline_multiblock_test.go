package command_test

import (
	"bytes"
	"strings"
	"testing"

	"markstack/internal/editing"
	"markstack/internal/markdownedit/command"
)

func TestInlineCrossBlockFormattingPreservesMarkersMixedEOLAndDirection(t *testing.T) {
	source := []byte("\xef\xbb\xbf# 标题\r\n\r\n正文\n\n> 引用\r\n\r\n- 列表\n\nTail\r\n")
	a, b := strings.Index(string(source), "标题"), strings.Index(string(source), "列表")+len("列表")
	sel := editing.TextSelection(b, a)
	sel.Affinity = editing.Upstream
	result := command.ToggleInline(source, sel, command.Strong, "\r\n")
	if result.Err != nil {
		t.Fatal(result.Err)
	}
	want := "\xef\xbb\xbf# **标题**\r\n\r\n**正文**\n\n> **引用**\r\n\r\n- **列表**\n\nTail\r\n"
	next := command.Apply(source, result.Patches)
	if string(next) != want || len(result.Patches) != 4 || result.Sel.Anchor <= result.Sel.Head || result.Sel.Affinity != sel.Affinity {
		t.Fatalf("got %q patches=%+v selection=%+v", next, result.Patches, result.Sel)
	}
	for _, patch := range result.Patches {
		if strings.ContainsAny(patch.Text, "\r\n") {
			t.Fatalf("cross-block formatting rewrote an untouched EOL: %+v", patch)
		}
	}
	again := command.ToggleInline(next, result.Sel, command.Strong, "\r\n")
	if again.Err != nil || !bytes.Equal(command.Apply(next, again.Patches), source) {
		t.Fatalf("inverse did not preserve source: %+v %q", again, command.Apply(next, again.Patches))
	}
}

func TestInlineCrossBlockToggleUsesOneGlobalStyleDecision(t *testing.T) {
	source := []byte("# **Title**\n\nBody\n")
	result := command.ToggleInline(source, editing.TextSelection(2, len(source)-1), command.Strong, "\n")
	if result.Err != nil || string(command.Apply(source, result.Patches)) != "# **Title**\n\n**Body**\n" {
		t.Fatalf("mixed selection toggled an already-bold block off: %+v %q", result, command.Apply(source, result.Patches))
	}
}

func TestInlineCrossBlockColorAndAtomicRejection(t *testing.T) {
	source := []byte("# Title\r\n\r\nBody\n")
	result := command.SetInlineColor(source, editing.TextSelection(2, len(source)-1), command.ForegroundColor, "#09F", "\r\n")
	want := "# <span style=\"color:#0099ff\">Title</span>\r\n\r\n<span style=\"color:#0099ff\">Body</span>\n"
	if result.Err != nil || string(command.Apply(source, result.Patches)) != want || len(result.Patches) != 2 {
		t.Fatalf("cross-block color: %+v %q", result, command.Apply(source, result.Patches))
	}
	for _, source := range []string{"# Title\n\n```go\ncode\n```\n\nBody\n", "Title\n\n<div>unknown</div>\n\nBody\n"} {
		result := command.ToggleInline([]byte(source), editing.TextSelection(0, len(source)), command.Strong, "\n")
		if result.Err == nil || len(result.Patches) != 0 {
			t.Fatalf("unsupported block partially formatted: %+v", result)
		}
	}
}

func TestInlineSoftLineFormattingPreservesQuotePrefixes(t *testing.T) {
	source := []byte("> first\r\n> second\n")
	result := command.ToggleInline(source, editing.TextSelection(2, len(source)-1), command.Strong, "\r\n")
	want := "> **first**\r\n> **second**\n"
	if result.Err != nil || string(command.Apply(source, result.Patches)) != want || len(result.Patches) != 2 {
		t.Fatalf("soft-line formatting changed quote prefixes: %+v %q", result, command.Apply(source, result.Patches))
	}
}
