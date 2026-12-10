package main

import (
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
)

func TestAIGhostFIMOverlapAndNaturalSentence(t *testing.T) {
	for _, test := range []struct{ prefix, suffix, generated, want string }{
		{"Before text", "\nAfter text", "Before text continues. After text", " continues."},
		{"中文开头", "下一段保留", "中文开头新的句子。下一段保留", "新的句子。"},
		{"Hello", "", "love this", "love this"},
		{"copycat", "", "catalog", "catalog"},
	} {
		if got := trimGhostOverlap(test.prefix, test.suffix, test.generated); got != test.want {
			t.Errorf("trim overlap=%q want%q", got, test.want)
		}
	}
	for _, test := range []struct{ input, chunk, rest string }{
		{"这是第一句。下一句。", "这是第一句。", "下一句。"},
		{"He said, “Done!” Next.", "He said, “Done!”", " Next."},
		{"Value 3.14 is exact. Next.", "Value 3.14 is exact.", " Next."},
		{"Use e.g. a table. Next.", "Use e.g. a table.", " Next."},
	} {
		chunk, rest := nextGhostSentence(test.input)
		if chunk != test.chunk || rest != test.rest {
			t.Errorf("sentence=(%q,%q) want(%q,%q)", chunk, rest, test.chunk, test.rest)
		}
	}
}

func TestAIGhostSentenceAcceptanceRejectsChangedBaseline(t *testing.T) {
	state, driver := testDriver(t)
	t.Cleanup(state.shutdownBackground)
	state.preferences.Labs.GhostText = true
	state.ai.config.Provider = "openai"
	state.mode = editMode
	document := state.session.Current()
	document.Replace("Prefix\nSuffix")
	document.Editor.MoveTo(len("Prefix"), false)
	ghost := &state.ai.ghost
	ghost.docID, ghost.generation, ghost.caretByte = document.ID, state.documentGeneration(document), len("Prefix")
	ghost.source, ghost.suggestion, ghost.active = document.Editor.CommittedString(), " first sentence. Next sentence.", true
	if !state.aiCtrl().onAIGhostKey(gfx.KeyEvent{Target: sourceID, Key: gfx.KeyRight, Modifiers: gfx.ModifierAlt | gfx.ModifierShift}).Handled {
		t.Fatal("sentence shortcut did not accept")
	}
	if document.Text() != "Prefix first sentence.\nSuffix" || ghost.suggestion != " Next sentence." || !state.aiCtrl().ghostSuggestionValid() {
		t.Fatalf("sentence acceptance=%q remaining=%q", document.Text(), ghost.suggestion)
	}
	// Change bytes elsewhere while restoring the same caret. Generation and
	// caret equality alone cannot authorize the old suggestion.
	caret := document.Editor.Caret()
	document.Editor.MoveTo(document.Editor.RuneCount(), false)
	document.Editor.Insert("changed")
	document.Editor.MoveTo(caret, false)
	if state.aiCtrl().ghostSuggestionValid() || state.aiCtrl().acceptAIGhost(false) {
		t.Fatal("changed source accepted a stale FIM completion")
	}
	sequence := ghost.seq
	state.aiCtrl().clearAIGhost()
	if ghost.seq <= sequence || ghost.source != "" {
		t.Fatal("cancel did not invalidate queued ghost results")
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(document.Text(), "Suffixchanged") {
		t.Fatal("ghost cancellation changed document text")
	}
}
