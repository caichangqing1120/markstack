package main

import (
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

func liveTestDriver(t *testing.T, source string) (*model, *app.Driver) {
	t.Helper()
	state, driver := testDriver(t)
	state.session.Current().ResetCleanContent("live.md", source)
	state.mode = renderedMode
	if err := driver.Resize(1000, 720); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedRows.At(0))
	if !state.rich.active {
		t.Fatal("paragraph did not activate")
	}
	return state, driver
}

// liveAltEnter delivers the raw Option/Alt+Return key event. The native text
// field owns plain Return, so headless tests route this chord through the
// application key handler directly, as a window's key event would.
func liveAltEnter(t *testing.T, state *model) {
	t.Helper()
	result := state.onKey(gfx.KeyEvent{Target: richInputID, Key: gfx.KeyEnter, Modifiers: gfx.ModifierAlt})
	if !result.Handled {
		t.Fatal("Alt+Enter was not handled")
	}
}

func TestH88RenderedInlineMarkerUnwrapBoundaries(t *testing.T) {
	t.Run("closing-outer-backspace", func(t *testing.T) {
		state, driver, filename, original := renderedSourceCollisionFixture(t, "前文 **粗体** 后文\n", false, 1000)
		clickID(t, driver, renderedRows.At(0))
		// Place the caret at the end of the styled text and cross the closing
		// marker into the inline-exit position.
		if err := driver.SelectText(5, 5); err != nil {
			t.Fatal(err)
		}
		if err := driver.Key(gfx.KeyRight, 0); err != nil {
			t.Fatal(err)
		}
		if err := driver.Key(gfx.KeyBackspace, 0); err != nil {
			t.Fatal(err)
		}
		want := []byte(strings.Replace(string(original), "**粗体**", "粗体", 1))
		if got := state.session.Current().Text(); got != string(want[3:]) {
			t.Fatalf("source = %q want %q", got, string(want[3:]))
		}
		expectRenderedCollisionSave(t, state, driver, filename, want)
		m1Shortcut(t, driver, primaryModifier(), 'z')
		expectRenderedCollisionSave(t, state, driver, filename, original)
		m1Shortcut(t, driver, primaryModifier()|gfx.ModifierShift, 'z')
		expectRenderedCollisionSave(t, state, driver, filename, want)
	})
	t.Run("closing-inner-delete", func(t *testing.T) {
		state, driver := liveTestDriver(t, "前文 **粗体** 后文\n")
		// Move the caret to the end of the styled span, before its closing marker.
		if err := driver.SelectText(5, 5); err != nil {
			t.Fatal(err)
		}
		if err := driver.Key(gfx.KeyDelete, 0); err != nil {
			t.Fatal(err)
		}
		if got := state.session.Current().Text(); got != "前文 粗体 后文\n" {
			t.Fatalf("source = %q", got)
		}
	})
	t.Run("opening-outer-delete", func(t *testing.T) {
		state, driver := liveTestDriver(t, "**粗体** 后文\n")
		if err := driver.Key(gfx.KeyHome, 0); err != nil {
			t.Fatal(err)
		}
		if err := driver.Key(gfx.KeyDelete, 0); err != nil {
			t.Fatal(err)
		}
		if got := state.session.Current().Text(); got != "粗体 后文\n" {
			t.Fatalf("source = %q", got)
		}
	})
	t.Run("line-start-backspace", func(t *testing.T) {
		state, driver := liveTestDriver(t, "前文\n**粗体**\n")
		if err := driver.SelectText(3, 3); err != nil {
			t.Fatal(err)
		}
		if err := driver.Key(gfx.KeyBackspace, 0); err != nil {
			t.Fatal(err)
		}
		if got := state.session.Current().Text(); got != "前文\n粗体\n" {
			t.Fatalf("source = %q", got)
		}
	})
	t.Run("nested-peels-one-layer-per-press", func(t *testing.T) {
		state, driver := liveTestDriver(t, "***重点***\n")
		for i := 0; i < 2; i++ {
			if err := driver.Key(gfx.KeyEnd, 0); err != nil {
				t.Fatal(err)
			}
		}
		if err := driver.Key(gfx.KeyBackspace, 0); err != nil {
			t.Fatal(err)
		}
		if got := state.session.Current().Text(); got != "**重点**\n" {
			t.Fatalf("after first peel = %q", got)
		}
		if err := driver.Key(gfx.KeyBackspace, 0); err != nil {
			t.Fatal(err)
		}
		if got := state.session.Current().Text(); got != "重点\n" {
			t.Fatalf("after second peel = %q", got)
		}
	})
	t.Run("dangerous-adhesion-rejected", func(t *testing.T) {
		state, driver := liveTestDriver(t, "*left***beta***right*\n")
		if err := driver.SelectText(8, 8); err != nil {
			t.Fatal(err)
		}
		before := state.session.Current().Text()
		if err := driver.Key(gfx.KeyDelete, 0); err != nil {
			t.Fatal(err)
		}
		after := state.session.Current().Text()
		if after != before && !strings.HasPrefix(after, "*left*") {
			t.Fatalf("dangerous adhesion mutated source: %q", after)
		}
	})
}

func TestH89LiveInlineMathEditing(t *testing.T) {
	const source = "质能方程 $E=mc^2$ 与后续\r\n"
	state, driver := liveTestDriver(t, source)
	if err := driver.SelectText(6, 6); err != nil {
		t.Fatal(err)
	}
	if state.rich.revealState.live == nil {
		t.Fatal("moving caret into math did not enter live draft")
	}
	if state.rich.input.String() != "质能方程 $E=mc^2$ 与后续" {
		t.Fatalf("live view = %q", state.rich.input.String())
	}
	if err := driver.SelectText(5, 13); err != nil {
		t.Fatal(err)
	}
	const edited = "$E=mc^2 + \\frac{p^2}{2m}$"
	if err := driver.Type(edited); err != nil {
		t.Fatal(err)
	}
	if state.session.Current().Text() != source {
		t.Fatalf("draft mutated document: %q", state.session.Current().Text())
	}
	if !state.rich.revealState.live.dirty {
		t.Fatal("draft not marked dirty")
	}
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	want := "质能方程 " + edited + " 与后续\r\n"
	if got := state.session.Current().Text(); got != want {
		t.Fatalf("committed source = %q want %q", got, want)
	}
	if state.rich.revealState.live != nil {
		t.Fatal("live draft stayed active after Enter")
	}
	m1Shortcut(t, driver, primaryModifier(), 'z')
	if got := state.session.Current().Text(); got != source {
		t.Fatalf("single undo = %q", got)
	}
	m1Shortcut(t, driver, primaryModifier()|gfx.ModifierShift, 'z')
	if got := state.session.Current().Text(); got != want {
		t.Fatalf("redo = %q", got)
	}
}

func TestH89LiveInlineMathCommitAfterPrecedingBlocks(t *testing.T) {
	const source = "# 标题\n\n质能方程 $E=mc^2$ 与后续\n\n尾段\n"
	state, driver := testDriver(t)
	state.session.Current().ResetCleanContent("live.md", source)
	state.mode = renderedMode
	if err := driver.Resize(1000, 720); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedRows.At(1))
	if !state.rich.active {
		t.Fatal("paragraph after heading did not activate")
	}
	if err := driver.SelectText(6, 6); err != nil {
		t.Fatal(err)
	}
	if state.rich.revealState.live == nil {
		t.Fatal("moving caret into math did not enter live draft")
	}
	if err := driver.SelectText(5, 13); err != nil {
		t.Fatal(err)
	}
	const edited = "$E=mc^3$"
	if err := driver.Type(edited); err != nil {
		t.Fatal(err)
	}
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	want := "# 标题\n\n质能方程 " + edited + " 与后续\n\n尾段\n"
	if got := state.session.Current().Text(); got != want {
		t.Fatalf("committed source = %q want %q", got, want)
	}
	if state.rich.revealState.live != nil {
		t.Fatal("live draft stayed active after Enter")
	}
}

func TestH89LiveInlineMathClickEntersDraft(t *testing.T) {
	state, driver := liveTestDriver(t, "a $x+y$ z\n")
	if err := driver.SelectText(0, 0); err != nil {
		t.Fatal(err)
	}
	state.invalidator.Invalidate()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	caret, ok := state.rich.caretBoundsAt(len("a x+"), false)
	if !ok {
		t.Fatal("math content has no caret geometry")
	}
	if err := driver.Click(caret.X+0.5, caret.Y+caret.Height/2); err != nil {
		t.Fatal(err)
	}
	if state.rich.revealState.live == nil || state.rich.input == nil || state.rich.input.String() != "a $x+y$ z" {
		view := ""
		if state.rich.input != nil {
			view = state.rich.input.String()
		}
		t.Fatalf("clicking math did not enter live draft: live=%v view=%q", state.rich.revealState.live != nil, view)
	}
	if state.session.Current().Text() != "a $x+y$ z\n" {
		t.Fatalf("click mutated source: %q", state.session.Current().Text())
	}
}

func TestH90LiveInlineLinkAndCodeEditing(t *testing.T) {
	t.Run("link-alt-enter-edit-url", func(t *testing.T) {
		state, driver := liveTestDriver(t, "[官网](https://example.com/old)\n")
		if err := driver.SelectText(1, 1); err != nil {
			t.Fatal(err)
		}
		liveAltEnter(t, state)
		if state.rich.revealState.live == nil || state.rich.input.String() != "[官网](https://example.com/old)" {
			t.Fatalf("alt+enter did not enter live link draft: live=%v view=%q", state.rich.revealState.live != nil, state.rich.input.String())
		}
		if _, ok := activeInlineLink(state); !ok {
			t.Fatal("link toolbar lost active link during live draft")
		}
		// Replace the destination text while the draft stays in place.
		value := state.rich.input.String()
		destStart := strings.Index(value, "https://example.com/old")
		startRune := len([]rune(value[:destStart]))
		if err := driver.SelectText(startRune, startRune+len("https://example.com/old")); err != nil {
			t.Fatal(err)
		}
		if err := driver.Type("new"); err != nil {
			t.Fatal(err)
		}
		if err := driver.Key(gfx.KeyEnter, 0); err != nil {
			t.Fatal(err)
		}
		if got := state.session.Current().Text(); got != "[官网](new)\n" {
			t.Fatalf("link source = %q", got)
		}
		if link, ok := activeInlineLink(state); !ok || link.address != "new" {
			t.Fatalf("link toolbar after commit = (%+v, %v)", link, ok)
		}
	})
	t.Run("link-click-faded-url", func(t *testing.T) {
		state, driver := liveTestDriver(t, "[官网](https://example.com/old)\n")
		if err := driver.SelectText(1, 1); err != nil {
			t.Fatal(err)
		}
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		if state.rich.markers == nil {
			t.Fatal("marker view not built for active link")
		}
		var clickX, clickY float32
		found := false
		origin := state.rich.markers.layout.technicalOrigin
		for _, run := range state.rich.markers.layout.technical {
			if strings.Contains(run.text, "example.com") {
				clickX = origin.X + run.bounds.X + run.bounds.Width/2
				clickY = origin.Y + run.rowTop + run.rowHeight/2
				found = true
				break
			}
		}
		if !found {
			t.Fatal("faded destination marker run not painted")
		}
		if err := driver.Click(clickX, clickY); err != nil {
			t.Fatal(err)
		}
		if state.rich.revealState.live == nil {
			t.Fatal("clicking faded destination did not enter live draft")
		}
	})
	t.Run("code-upgrade-double-backtick", func(t *testing.T) {
		state, driver := liveTestDriver(t, "前文 `code` 后文\n")
		if err := driver.SelectText(4, 4); err != nil {
			t.Fatal(err)
		}
		liveAltEnter(t, state)
		if state.rich.revealState.live == nil {
			t.Fatal("alt+enter did not enter live code draft")
		}
		if err := driver.SelectText(3, 9); err != nil {
			t.Fatal(err)
		}
		if err := driver.Type("``code ` x``"); err != nil {
			t.Fatal(err)
		}
		if err := driver.Key(gfx.KeyEnter, 0); err != nil {
			t.Fatal(err)
		}
		if got := state.session.Current().Text(); got != "前文 ``code ` x`` 后文\n" {
			t.Fatalf("code source = %q", got)
		}
	})
}

func TestH91LiveInlineUnclosedResidentAndEscFlush(t *testing.T) {
	t.Run("link-unclosed", func(t *testing.T) {
		state, driver := liveTestDriver(t, "[文档](url)\n")
		if err := driver.SelectText(1, 1); err != nil {
			t.Fatal(err)
		}
		liveAltEnter(t, state)
		if state.rich.revealState.live == nil {
			t.Fatal("live draft not active")
		}
		// The draft caret starts at the end of the destination; move past the
		// closing parenthesis before deleting it.
		if end := len([]rune(state.rich.input.String())); true {
			if err := driver.SelectText(end, end); err != nil {
				t.Fatal(err)
			}
		}
		if err := driver.Key(gfx.KeyBackspace, 0); err != nil {
			t.Fatal(err)
		}
		if got := state.rich.input.String(); got != "[文档](url" {
			t.Fatalf("draft view after deleting ) = %q", got)
		}
		if err := driver.Key(gfx.KeyEnter, 0); err != nil {
			t.Fatal(err)
		}
		if state.rich.revealState.live == nil || !state.rich.revealState.live.warnUnclosed {
			t.Fatal("unclosed link did not stay in place with warning")
		}
		if state.session.Current().Text() != "[文档](url)\n" || state.session.Current().Dirty() {
			t.Fatal("unclosed commit mutated document")
		}
		if err := driver.Key(gfx.KeyEscape, 0); err != nil {
			t.Fatal(err)
		}
		if state.rich.revealState.live != nil {
			t.Fatal("Escape did not exit live draft")
		}
		if state.session.Current().Text() != "[文档](url)\n" || state.session.Current().Dirty() {
			t.Fatal("Escape mutated document or dirty state")
		}
		// Re-enter, delete ')', then force FlushDraft: typed characters are kept.
		if err := driver.SelectText(1, 1); err != nil {
			t.Fatal(err)
		}
		liveAltEnter(t, state)
		if end := len([]rune(state.rich.input.String())); true {
			if err := driver.SelectText(end, end); err != nil {
				t.Fatal(err)
			}
		}
		if err := driver.Key(gfx.KeyBackspace, 0); err != nil {
			t.Fatal(err)
		}
		if !surfaces(state).FlushDraft() {
			t.Fatal("FlushDraft failed for unclosed literal draft")
		}
		if got := state.session.Current().Text(); got != "[文档](url\n" {
			t.Fatalf("flush lost typed characters: %q", got)
		}
		if state.rich.revealState.live != nil {
			t.Fatal("FlushDraft did not close live draft")
		}
	})
	t.Run("math-unclosed", func(t *testing.T) {
		state, driver := liveTestDriver(t, "$a+b$\n")
		if err := driver.SelectText(1, 1); err != nil {
			t.Fatal(err)
		}
		if state.rich.revealState.live == nil {
			t.Fatal("live draft not active")
		}
		if err := driver.SelectText(5, 5); err != nil {
			t.Fatal(err)
		}
		if err := driver.Key(gfx.KeyBackspace, 0); err != nil {
			t.Fatal(err)
		}
		if got := state.rich.input.String(); got != "$a+b" {
			t.Fatalf("draft view after deleting $ = %q", got)
		}
		if err := driver.Key(gfx.KeyEnter, 0); err != nil {
			t.Fatal(err)
		}
		if state.rich.revealState.live == nil || !state.rich.revealState.live.warnUnclosed {
			t.Fatal("unclosed math did not stay in place")
		}
		if err := driver.Key(gfx.KeyEscape, 0); err != nil {
			t.Fatal(err)
		}
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		if state.rich.revealState.live != nil {
			t.Fatal("Escape re-entered live draft")
		}
		if state.session.Current().Text() != "$a+b$\n" || state.session.Current().Dirty() {
			t.Fatal("Escape mutated math document")
		}
	})
}

func TestH92LiveInlineIMECompositionHardLock(t *testing.T) {
	for _, tc := range []struct {
		name, source string
		enter        func(state *model, driver *app.Driver) error
	}{
		{"link", "[链接](url)\n", func(state *model, driver *app.Driver) error {
			if err := driver.SelectText(1, 1); err != nil {
				return err
			}
			liveAltEnter(t, state)
			return nil
		}},
		{"math", "$x_1$\n", func(state *model, driver *app.Driver) error {
			return driver.SelectText(2, 2)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state, driver := liveTestDriver(t, tc.source)
			if err := tc.enter(state, driver); err != nil {
				t.Fatal(err)
			}
			if state.rich.revealState.live == nil {
				t.Fatal("live draft not active")
			}
			beforeCaret, ok := state.rich.CaretBounds()
			if !ok {
				t.Fatal("missing caret bounds")
			}
			beforeView := state.rich.input.String()
			if err := driver.Compose("zhongwen"); err != nil {
				t.Fatal(err)
			}
			if !state.rich.richComposing() {
				t.Fatal("composition did not start")
			}
			if !surfaces(state).liveSpanComposing() {
				t.Fatal("liveSpanComposing missed active composition")
			}
			if state.rich.revealState.live == nil || !strings.Contains(state.rich.input.String(), "zhongwen") {
				t.Fatal("composition lost the live draft or preedit text")
			}
			if got := state.session.Current().Text(); got != tc.source {
				t.Fatalf("preedit mutated document: %q", got)
			}
			afterCaret, ok := state.rich.CaretBounds()
			if !ok || afterCaret.Y != beforeCaret.Y {
				t.Fatalf("caret Y jumped during composition: %v -> %v", beforeCaret.Y, afterCaret.Y)
			}
			// Candidate switch keeps the expanded span and caret row fixed.
			if err := driver.Compose("zhongw"); err != nil {
				t.Fatal(err)
			}
			switchedCaret, ok := state.rich.CaretBounds()
			if !ok || switchedCaret.Y != beforeCaret.Y || state.session.Current().Text() != tc.source {
				t.Fatal("candidate switch moved caret or document")
			}
			// Cancel restores preedit with zero document change.
			if _, err := state.onRenderedTextEvent(app.TextEvent{Kind: app.TextCancelComposition}); err != nil {
				t.Fatal(err)
			}
			if state.rich.revealState.live == nil || state.rich.input.String() != beforeView || state.session.Current().Text() != tc.source {
				t.Fatal("cancel lost live draft or mutated document")
			}
			// Commit applies atomically to the document while keeping the live editor.
			if err := driver.Compose("zhongwen"); err != nil {
				t.Fatal(err)
			}
			if err := driver.Type("中文"); err != nil {
				t.Fatal(err)
			}
			got := state.session.Current().Text()
			if got == tc.source || !strings.Contains(got, "中文") {
				t.Fatalf("IME commit did not apply atomically: %q", got)
			}
			if state.rich.revealState.live == nil {
				t.Fatal("IME commit exited live draft prematurely")
			}
			if err := driver.Key(gfx.KeyEscape, 0); err != nil {
				t.Fatal(err)
			}
			if state.rich.revealState.live != nil {
				t.Fatal("Escape did not exit after IME commit")
			}
		})
	}
}
