package main

import (
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"markstack/internal/markdownedit"
)

func TestAutoPairsPunctuationIMEAndHistory(t *testing.T) {
	for _, pair := range [][2]string{{"（", "）"}, {"【", "】"}, {"《", "》"}, {"“", "”"}, {"‘", "’"}, {"(", ")"}, {"[", "]"}, {"{", "}"}, {"\"", "\""}} {
		t.Run(pair[0], func(t *testing.T) {
			state, d, _, _ := renderedSourceCollisionFixture(t, "", false, 1200)
			state.preferences.AutoPairs = true
			if err := d.Type(pair[0]); err != nil {
				t.Fatal(err)
			}
			if got := state.rich.input.String(); got != pair[0]+pair[1] || state.rich.input.Caret() != 1 {
				t.Fatalf("pair = %q at %d", got, state.rich.input.Caret())
			}
			if err := d.Compose("zhong"); err != nil {
				t.Fatal(err)
			}
			if got := state.session.Current().Text(); got != pair[0]+pair[1] {
				t.Fatalf("preedit wrote %q", got)
			}
			if err := d.Type("中"); err != nil {
				t.Fatal(err)
			}
			if err := d.Type(pair[1]); err != nil {
				t.Fatal(err)
			}
			if got := state.session.Current().Text(); got != pair[0]+"中"+pair[1] || state.rich.input.Caret() != 3 {
				t.Fatalf("closer = %q at %d", got, state.rich.input.Caret())
			}
			m1Shortcut(t, d, primaryModifier(), 'z')
			if got := state.session.Current().Text(); got != pair[0]+pair[1] {
				t.Fatalf("undo = %q", got)
			}
		})
	}
}

func TestAutoPairsMarkdown(t *testing.T) {
	for _, marker := range []string{"*", "**", "==", "~~", "`"} {
		t.Run(marker, func(t *testing.T) {
			state, d, _, _ := renderedSourceCollisionFixture(t, "", true, 1200)
			state.preferences.AutoPairs = true
			for _, r := range marker {
				if err := d.Type(string(r)); err != nil {
					t.Fatal(err)
				}
			}
			if got := state.rich.input.String(); got != marker+marker || state.rich.input.Caret() != len(marker) {
				t.Fatalf("marker = %q at %d", got, state.rich.input.Caret())
			}
			if err := d.Compose("pin"); err != nil {
				t.Fatal(err)
			}
			if err := d.Type("拼音"); err != nil {
				t.Fatal(err)
			}
			if got := state.session.Current().Text(); got != marker+"拼音"+marker || state.rich.input.String() != "拼音" {
				t.Fatalf("format = %q %q", got, state.rich.input.String())
			}
			for _, r := range marker {
				if err := d.Type(string(r)); err != nil {
					t.Fatal(err)
				}
			}
			if err := d.Type("正文"); err != nil {
				t.Fatal(err)
			}
			if got := state.session.Current().Text(); got != marker+"拼音"+marker+"正文" {
				t.Fatalf("closing marker = %q", got)
			}
		})
	}
}

func TestAutoPairsBackspaceAndTriggers(t *testing.T) {
	for _, marker := range []string{"（", "[", "*", "**", "`", "==", "~~"} {
		t.Run(marker, func(t *testing.T) {
			state, d, _, _ := renderedSourceCollisionFixture(t, "", false, 1200)
			state.preferences.AutoPairs = true
			for _, c := range marker {
				if err := d.Type(string(c)); err != nil {
					t.Fatal(err)
				}
			}
			if err := d.Key(gfx.KeyBackspace, 0); err != nil {
				t.Fatal(err)
			}
			if got := state.session.Current().Text(); got != "" {
				t.Fatalf("pair deletion = %q", got)
			}
			m1Shortcut(t, d, primaryModifier(), 'z')
			if got := state.rich.input.String(); got == "" {
				t.Fatal("empty pair was not restored by undo")
			}
		})
	}
	for _, input := range []string{"* ", "```go", "~~~python", "[[", "- [ ] "} {
		t.Run(input, func(t *testing.T) {
			state, d, _, _ := renderedSourceCollisionFixture(t, "", false, 1200)
			state.preferences.AutoPairs = true
			for _, c := range input {
				if err := d.Type(string(c)); err != nil {
					t.Fatal(err)
				}
			}
			switch input {
			case "* ", "- [ ] ":
				if state.rich.block.Kind != markdownedit.ListItem || state.session.Current().Text() != input {
					t.Fatalf("list = %q (%v)", state.session.Current().Text(), state.rich.block.Kind)
				}
			case "[[":
				if got := state.rich.input.String(); got != "[[" {
					t.Fatalf("wikilink = %q", got)
				}
			default:
				if err := d.Key(gfx.KeyEnter, 0); err != nil {
					t.Fatal(err)
				}
				nl := state.session.Current().Newline()
				if !state.codeBlock.active || state.session.Current().Text() != input+nl+nl+input[:3] {
					t.Fatalf("fence = %q", state.session.Current().Text())
				}
			}
		})
	}
}

func TestAutoPairsContinueWithinParagraph(t *testing.T) {
	for _, tc := range []struct {
		source, typed, want string
		smart               bool
	}{
		{"以前", "（“新”）", "以前（“新”）", false},
		{"正文", "（新", "正文（新）", false},
		{"正文", "**加粗**之后", "正文**加粗**之后", false},
		{"正文", "**加粗** 后续", "正文**加粗** 后续", false},
		{"正文", "*强调*（内容", "正文*强调*（内容）", false},
		{"**上文** 与", "**重点", "**上文** 与**重点**", false},
		{"正文", "====", "正文====", false},
		{"正文", "***强调***继续", "正文***强调***继续", false},
		{"a", " == b", "a == b", false},
		{"2", " ** 3", "2 ** 3", false},
		{"a", " ~~ b", "a ~~ b", false},
		{"use", " ` to", "use ` to", false},
		{"正文", "\\*", "正文\\*", false},
		{"正文", "`abc`之后", "正文`abc`之后", false},
		{"正文", "（\"中文\"）", "正文（“中文”）", true},
		{"don't", "'", "don't'", false},
		{"`code`", "(", "`code(`", false},
	} {
		t.Run(tc.source+tc.typed, func(t *testing.T) {
			state, d := testDriver(t)
			state.session.Current().Replace(tc.source + "\r\n")
			state.preferences.AutoPairs = true
			state.preferences.SmartPunctuation = tc.smart
			clickID(t, d, renderedModeID)
			clickID(t, d, renderedRows.At(0))
			end := state.rich.input.RuneCount()
			if err := d.SelectText(end, end); err != nil {
				t.Fatal(err)
			}
			for _, r := range tc.typed {
				if err := d.Type(string(r)); err != nil {
					t.Fatal(err)
				}
			}
			if got := state.session.Current().Text(); got != tc.want+"\r\n" {
				t.Fatalf("got %q, want %q (%s)", got, tc.want, state.message)
			}
		})
	}
}

func TestAutoPairsIMEAfterLeavingPairPreservesLiteralText(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		state, d, _, _ := renderedSourceCollisionFixture(t, "", false, 980)
		state.preferences.AutoPairs = enabled
		if enabled {
			if err := d.Type("（"); err != nil {
				t.Fatal(err)
			}
			if err := d.Key(gfx.KeyRight, 0); err != nil {
				t.Fatal(err)
			}
		} else if err := d.Type("（）"); err != nil {
			t.Fatal(err)
		}
		if err := d.Compose("pin"); err != nil {
			t.Fatal(err)
		}
		if err := d.Type("**强调**"); err != nil {
			t.Fatal(err)
		}
		if got := state.rich.input.String(); got != "（）**强调**" || state.session.Current().Text() != "（）\\*\\*强调\\*\\*" {
			t.Fatalf("auto=%v: got %q (%q)", enabled, got, state.session.Current().Text())
		}
		m1Shortcut(t, d, primaryModifier(), 'z')
		if got := state.session.Current().Text(); got != "（）" {
			t.Fatalf("IME undo: %q", got)
		}
	}
}

func TestAutoPairsIMEKeepsMarkedInputAcrossParagraphs(t *testing.T) {
	for _, tc := range []struct {
		source      string
		caret       int
		stepOut     bool
		input, want string
	}{
		{"**上文** 与", 4, false, "**强调**", "**上文** 与\\*\\*强调\\*\\*"},
		{"正文（）。", 4, false, "==重点==", "正文（）\\=\\=重点\\=\\=。"},
		{"正文", 2, false, "**强调**之后", "正文\\*\\*强调\\*\\*之后"},
		{"**粗体**", 2, true, "**新**", "**粗体**\\*\\*新\\*\\*"},
		{"`code`", 4, false, "**text**", "`code**text**`"},
	} {
		t.Run(tc.source, func(t *testing.T) {
			state, d, _, _ := renderedSourceCollisionFixture(t, tc.source+"\n", false, 1000)
			state.preferences.AutoPairs = true
			clickID(t, d, renderedRows.At(0))
			if err := d.SelectText(tc.caret, tc.caret); err != nil {
				t.Fatal(err)
			}
			if tc.stepOut {
				if err := d.Key(gfx.KeyRight, 0); err != nil {
					t.Fatal(err)
				}
			}
			if err := d.Compose("pin"); err != nil {
				t.Fatal(err)
			}
			if err := d.Type(tc.input); err != nil {
				t.Fatal(err)
			}
			if got := state.session.Current().Text(); got != tc.want+"\r\n" {
				t.Fatalf("commit = %q want %q", got, tc.want)
			}
			m1Shortcut(t, d, primaryModifier(), 'z')
			if got := state.session.Current().Text(); got != tc.source+"\r\n" {
				t.Fatalf("undo = %q", got)
			}
		})
	}
}

func TestAutoPairsRespectSettingsPasteAndIME(t *testing.T) {
	state, d, _, _ := renderedSourceCollisionFixture(t, "", false, 1200)
	if err := d.Type("（"); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != "（" {
		t.Fatalf("default = %q", got)
	}
	state.preferences.AutoPairs = true
	if err := d.Compose("("); err != nil {
		t.Fatal(err)
	}
	state.onRenderedTextEvent(app.TextEvent{Kind: app.TextCancelComposition})
	state.onRenderedTextEvent(app.TextEvent{Kind: app.TextPaste, Text: "【"})
	if got := state.session.Current().Text(); got != "（【" {
		t.Fatalf("marked or pasted pair expanded: %q", got)
	}
}
