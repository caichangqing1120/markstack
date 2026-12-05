package editproposal

import (
	"reflect"
	"testing"
)

func TestComputeInlineDiffSpansCJKAndLatin(t *testing.T) {
	before := "Hello 世界 world foo"
	after := "Hello 新世界 world bar"
	bSpans, aSpans := ComputeInlineDiffSpans(before, after)

	applyHighlight := func(text string, spans []DiffSpan) []string {
		var changed []string
		for _, s := range spans {
			if s.Changed {
				changed = append(changed, text[s.Start:s.End])
			}
		}
		return changed
	}
	if got := applyHighlight(before, bSpans); !reflect.DeepEqual(got, []string{"foo"}) {
		t.Fatalf("removed highlights = %v, want [foo] (spans=%+v)", got, bSpans)
	}
	if got := applyHighlight(after, aSpans); !reflect.DeepEqual(got, []string{"新", "bar"}) {
		t.Fatalf("added highlights = %v, want [新 bar] (spans=%+v)", got, aSpans)
	}
}

func TestBuildAndApplyHunksPartialAndCRLF(t *testing.T) {
	before := "# Title\r\n\r\nalpha one\r\nkeep middle\r\nbeta two\r\n"
	after := "# Title\r\n\r\nalpha ONE\r\nkeep middle\r\nbeta TWO\r\n"

	hunks := BuildHunks(before, after)
	if len(hunks) != 2 {
		t.Fatalf("got %d hunks, want 2: %+v", len(hunks), hunks)
	}

	// Accept all -> matches after.
	if got := ApplyHunks(before, hunks, "\r\n"); got != after {
		t.Fatalf("accept all = %q, want %q", got, after)
	}

	// Reject first hunk, keep second hunk.
	hunks[0].Decision = HunkRejected
	wantPartial := "# Title\r\n\r\nalpha one\r\nkeep middle\r\nbeta TWO\r\n"
	if got := ApplyHunks(before, hunks, "\r\n"); got != wantPartial {
		t.Fatalf("partial apply = %q, want %q", got, wantPartial)
	}

	// Reject both -> matches before.
	hunks[1].Decision = HunkRejected
	if got := ApplyHunks(before, hunks, "\r\n"); got != before {
		t.Fatalf("reject all = %q, want %q", got, before)
	}
}

func TestBuildSentenceHunksAndStageSingleHunk(t *testing.T) {
	before := "墨栈是一款原生写作应用。中间这句保持不变。最后一句有点啰嗦需要精简。"
	after := "墨栈是一款极速跨平台原生写作应用。中间这句保持不变。末句已精炼。"

	hunks := BuildHunks(before, after)
	if len(hunks) != 2 || !hunks[0].SentenceMode {
		t.Fatalf("expected 2 sentence hunks, got %d: %+v", len(hunks), hunks)
	}

	// Stage hunk 0 as accepted immediately; hunk 1 stays pending in newAfter.
	midBefore, midAfter := StageSingleHunk(before, hunks, 0, true, "\n")
	wantMidBefore := "墨栈是一款极速跨平台原生写作应用。中间这句保持不变。最后一句有点啰嗦需要精简。"
	if midBefore != wantMidBefore || midAfter != after {
		t.Fatalf("StageSingleHunk accept 0 = (%q, %q)", midBefore, midAfter)
	}

	// Remaining hunks should now be 1 (only the third sentence).
	rem := BuildHunks(midBefore, midAfter)
	if len(rem) != 1 {
		t.Fatalf("expected 1 remaining hunk, got %d: %+v", len(rem), rem)
	}

	// Stage remaining hunk 0 as rejected -> converges cleanly to midBefore.
	finalBefore, finalAfter := StageSingleHunk(midBefore, rem, 0, false, "\n")
	if finalBefore != wantMidBefore || finalAfter != wantMidBefore {
		t.Fatalf("StageSingleHunk reject remaining = (%q, %q)", finalBefore, finalAfter)
	}
}
