package main

import (
	"errors"
	"testing"

	"markstack/internal/session"
)

func assertLiveDraftKept(t *testing.T, state *model, view, source string) {
	t.Helper()
	if state.rich.revealState.live == nil {
		t.Fatal("forced commit failure exited the live draft")
	}
	if state.rich.input == nil || state.rich.input.String() != view {
		got := ""
		if state.rich.input != nil {
			got = state.rich.input.String()
		}
		t.Fatalf("draft input = %q, want %q", got, view)
	}
	if got := state.session.Current().Text(); got != source {
		t.Fatalf("document changed after failed forced commit: %q", got)
	}
}

func TestLiveInlineForcedCommitFailureKeepsDraftAndBlocksSwitch(t *testing.T) {
	const source = "$x+y$\n"
	enterDirtyDraft := func(t *testing.T) (*model, string) {
		t.Helper()
		state, driver := liveTestDriver(t, source)
		if err := driver.SelectText(1, 1); err != nil {
			t.Fatal(err)
		}
		if state.rich.revealState.live == nil {
			t.Fatal("live draft not active")
		}
		if err := driver.Type("z"); err != nil {
			t.Fatal(err)
		}
		if !state.rich.revealState.live.dirty {
			t.Fatal("draft not dirty")
		}
		return state, state.rich.input.String()
	}

	t.Run("size-limit", func(t *testing.T) {
		state, view := enterDirtyDraft(t)
		original := liveSpanFitsSavedSize
		liveSpanFitsSavedSize = func(*session.Document, int) bool { return false }
		t.Cleanup(func() { liveSpanFitsSavedSize = original })
		if surfaces(state).FlushDraft() {
			t.Fatal("FlushDraft succeeded beyond the size limit")
		}
		assertLiveDraftKept(t, state, view, source)
		if state.message != "内容超过文档大小限制，原文未改" {
			t.Fatalf("message = %q", state.message)
		}
		if surfaces(state).Deactivate(surfaceRich) {
			t.Fatal("surface switch was not blocked")
		}
		if surfaces(state).ActivateExclusive(surfaceTable) {
			t.Fatal("exclusive switch was not blocked")
		}
		assertLiveDraftKept(t, state, view, source)
	})

	t.Run("edit-range-error", func(t *testing.T) {
		state, view := enterDirtyDraft(t)
		original := liveSpanEditRange
		liveSpanEditRange = func(*session.Document, int, int, string) error {
			return errors.New("injected edit failure")
		}
		t.Cleanup(func() { liveSpanEditRange = original })
		if surfaces(state).FlushDraft() {
			t.Fatal("FlushDraft succeeded after EditRange failed")
		}
		assertLiveDraftKept(t, state, view, source)
		if state.message != "injected edit failure" {
			t.Fatalf("message = %q", state.message)
		}
		if surfaces(state).Deactivate(surfaceRich) {
			t.Fatal("surface switch was not blocked")
		}
		assertLiveDraftKept(t, state, view, source)
	})
}
