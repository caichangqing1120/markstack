package main

import (
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

func TestRenderedRightExitsInlineBeforeNextCharacterOrBlock(t *testing.T) {
	for _, tc := range []struct {
		styled, tail string
	}{
		{"**重点**", ""}, {"*重点*", "后续"}, {"==重点==", ""}, {"~~重点~~", ""},
		{"`代码`", ""}, {"***重点***", ""}, {"<u>重点</u>", ""}, {"**重点**", "\r\n\r\n第二段"},
	} {
		t.Run(tc.styled+tc.tail, func(t *testing.T) {
			state, d := testDriver(t)
			before := tc.styled + tc.tail + "\r\n"
			state.session.Current().Replace(before)
			clickID(t, d, renderedModeID)
			clickID(t, d, renderedRows.At(0))
			if err := d.SelectText(2, 2); err != nil {
				t.Fatal(err)
			}
			if err := d.Key(gfx.KeyRight, 0); err != nil {
				t.Fatal(err)
			}
			if err := d.Compose("zhong"); err != nil {
				t.Fatal(err)
			}
			if got := state.session.Current().Text(); got != before {
				t.Fatalf("preedit wrote %q", got)
			}
			if err := d.Type("中"); err != nil {
				t.Fatal(err)
			}
			if got, want := state.session.Current().Text(), tc.styled+"中"+tc.tail+"\r\n"; got != want {
				t.Fatalf("outside = %q, want %q (%s)", got, want, state.message)
			}
			m1Shortcut(t, d, primaryModifier(), 'z')
			if got := state.session.Current().Text(); got != before {
				t.Fatalf("undo = %q", got)
			}
		})
	}
}

func TestRenderedExitKeepsAdjacentMarkdownInput(t *testing.T) {
	state, d, _, _ := renderedSourceCollisionFixture(t, "**粗体**\n", false, 1100)
	state.preferences.AutoPairs = true
	clickID(t, d, renderedRows.At(0))
	if err := d.Key(gfx.KeyRight, 0); err != nil {
		t.Fatal(err)
	}
	for _, c := range "**新**" {
		if err := d.Type(string(c)); err != nil {
			t.Fatal(err)
		}
	}
	if got := state.session.Current().Text(); got != "**粗体****新**\r\n" {
		t.Fatalf("adjacent delimiters lost text: %q", got)
	}
}

func TestRenderedInlineExitCancelLeftAndContinue(t *testing.T) {
	for _, tc := range []struct {
		name    string
		command app.TextCommand
		want    string
	}{
		{"cancel", 0, "**重点**x"}, {"reenter", app.TextMoveLeft, "**重点x**"}, {"next", app.TextMoveRight, "**重点**"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state, d := testDriver(t)
			const before = "**重点**\n\n第二段\n"
			state.session.Current().Replace(before)
			clickID(t, d, renderedModeID)
			clickID(t, d, renderedRows.At(0))
			state.onRenderedTextEvent(app.TextEvent{Kind: app.TextCommandEvent, Command: app.TextMoveRight})
			if err := d.Compose("pin"); err != nil {
				t.Fatal(err)
			}
			state.onRenderedTextEvent(app.TextEvent{Kind: app.TextCancelComposition})
			if got := state.session.Current().Text(); got != before {
				t.Fatalf("cancel changed %q", got)
			}
			if tc.command != 0 {
				state.onRenderedTextEvent(app.TextEvent{Kind: app.TextCommandEvent, Command: tc.command})
			}
			if err := d.Type("x"); err != nil {
				t.Fatal(err)
			}
			want := tc.want + "\n\n第二段\n"
			if tc.name == "next" {
				want = tc.want + "\n\nx第二段\n"
			}
			if got := state.session.Current().Text(); got != want {
				t.Fatalf("after cancel = %q, want %q", got, want)
			}
		})
	}
}
