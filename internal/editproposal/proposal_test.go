package editproposal

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestValidateRange(t *testing.T) {
	committed := "中🙂\r\n尾"
	for _, test := range []struct {
		start, end int
		want       error
	}{
		{0, 7, nil}, {3, 7, nil}, {9, len(committed), nil},
		{1, 3, ErrInvalidRange}, {3, 6, ErrInvalidRange}, {4, 4, ErrInvalidRange},
		{-1, 0, ErrInvalidRange}, {9, 7, ErrInvalidRange}, {0, 13, ErrInvalidRange},
		{8, 9, ErrSplitCRLF}, {7, 8, ErrSplitCRLF}, {8, 8, ErrSplitCRLF},
	} {
		if err := ValidateRange(committed, test.start, test.end); !errors.Is(err, test.want) {
			t.Errorf("ValidateRange(%d, %d) = %v, want %v", test.start, test.end, err, test.want)
		}
	}
}

func TestTargetRange(t *testing.T) {
	if hash := ComputeHash("abc"); hash != "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad" {
		t.Fatalf("unexpected SHA-256: %s", hash)
	}
	committed := "中🙂\r\n尾"
	for _, test := range []struct {
		name            string
		end             int
		original        string
		mode            ApplyMode
		newline         string
		start, stop     int
		wantReplacement string
	}{
		{"replace CRLF", 7, "中🙂", ModeReplace, "\r\n", 0, 7, "甲\r\n乙\r\n丙\r\n丁"},
		{"replace LF", 7, "中🙂", ModeReplace, "\n", 0, 7, "甲\n乙\n丙\n丁"},
		{"insert within line", 3, "中", ModeInsertAfter, "\r\n", 3, 3, "\r\n甲\r\n乙\r\n丙\r\n丁"},
		{"insert after newline", 9, "中🙂\r\n", ModeInsertAfter, "\r\n", 9, 9, "甲\r\n乙\r\n丙\r\n丁"},
		{"insert at start", 0, "", ModeInsertAfter, "\n", 0, 0, "甲\n乙\n丙\n丁"},
	} {
		t.Run(test.name, func(t *testing.T) {
			proposal := Proposal{End: test.end, BaseHash: ComputeHash(committed), OriginalText: test.original, ProposedText: "甲\r乙\r\n丙\n丁"}
			start, end, replacement, err := TargetRange(committed, proposal, test.mode, test.newline)
			if err != nil || start != test.start || end != test.stop || replacement != test.wantReplacement {
				t.Fatalf("TargetRange = %d, %d, %q, %v", start, end, replacement, err)
			}
		})
	}
	proposal := Proposal{End: 7, BaseHash: ComputeHash(committed), OriginalText: "中🙂"}
	if _, _, _, err := TargetRange(committed+"!", proposal, ModeReplace, "\n"); !errors.Is(err, ErrStaleDocument) {
		t.Fatalf("hash drift: %v", err)
	}
	if _, _, _, err := TargetRange(committed, proposal, "unknown", "\n"); !errors.Is(err, ErrUnsupportedMode) {
		t.Fatalf("unsupported mode: %v", err)
	}
	proposal.OriginalText = "其他"
	if _, _, _, err := TargetRange(committed, proposal, ModeReplace, "\n"); !errors.Is(err, ErrStaleDocument) {
		t.Fatalf("original text drift: %v", err)
	}
}

func TestBuildLineDiff(t *testing.T) {
	before := "hidden\nfirst\nsecond\nthird\nold\nfourth\nfifth\nsixth\nhidden"
	after := strings.Replace(before, "old", "new", 1)
	lines, truncated := BuildLineDiff(before, after, 40)
	want := []DiffLine{{DiffContext, "first"}, {DiffContext, "second"}, {DiffContext, "third"},
		{DiffRemoved, "old"}, {DiffAdded, "new"}, {DiffContext, "fourth"}, {DiffContext, "fifth"}, {DiffContext, "sixth"}}
	if truncated || !slices.Equal(lines, want) {
		t.Fatalf("diff = %#v, truncated = %v", lines, truncated)
	}
	if lines, truncated := BuildLineDiff(before, after, 2); !truncated || len(lines) != 2 || lines[0].Kind != DiffRemoved || lines[1].Kind != DiffAdded {
		t.Fatalf("bounded diff = %#v, truncated = %v", lines, truncated)
	}
	if lines, truncated := BuildLineDiff("", "new", 10); truncated || !slices.Equal(lines, []DiffLine{{DiffAdded, "new"}}) {
		t.Fatalf("insertion diff = %#v, truncated = %v", lines, truncated)
	}
	large := "head\n" + strings.Repeat("middle\n", 400) + "tail"
	lines, truncated = BuildLineDiff(large, strings.ReplaceAll(strings.ReplaceAll(large, "head", "new head"), "tail", "new tail"), 8)
	if !truncated || len(lines) > 8 || !slices.Contains(lines, DiffLine{DiffRemoved, "head"}) || !slices.Contains(lines, DiffLine{DiffAdded, "new tail"}) {
		t.Fatalf("large diff = %#v, truncated = %v", lines, truncated)
	}
}

func TestQueueCapacityHistoryAndFIFO(t *testing.T) {
	var queue Queue
	for index := range 9 {
		if err := queue.Enqueue(Proposal{ID: fmt.Sprint(index), Status: StatusPending}); err != nil {
			t.Fatal(err)
		}
	}
	if err := queue.Enqueue(Proposal{ID: "9", Status: StatusPending}); !errors.Is(err, ErrQueueFull) || queue.Waiting(0) != 8 {
		t.Fatalf("queue capacity: %v, waiting %d", err, queue.Waiting(0))
	}
	for index := range 40 {
		id := fmt.Sprint(index)
		if index >= 9 {
			if err := queue.Enqueue(Proposal{ID: id, Status: StatusPending}); err != nil {
				t.Fatal(err)
			}
		}
		if active, ok := queue.Active(0); !ok || active.ID != id || !queue.Finish(id, StatusAccepted) {
			t.Fatalf("active = %+v, present = %v, wanted %s", active, ok, id)
		}
	}
	if queue.Status("7") != "not_found" || queue.Status("8") != StatusAccepted || queue.Status("39") != StatusAccepted || queue.Status("missing") != "not_found" {
		t.Fatal("history did not keep exactly the 32 most recent completions")
	}
}

func TestQueueSupersedesStreaming(t *testing.T) {
	var queue Queue
	for _, proposal := range []Proposal{
		{ID: "old", Status: StatusStreaming}, {ID: "pending", Status: StatusPending}, {ID: "new", Status: StatusStreaming},
	} {
		if err := queue.Enqueue(proposal); err != nil {
			t.Fatal(err)
		}
	}
	active, _ := queue.Active(0)
	if active.ID != "pending" || queue.Status("old") != StatusCancelled || queue.Status("new") != StatusStreaming {
		t.Fatalf("wrong stream replacement: active %s, old %s, new %s", active.ID, queue.Status("old"), queue.Status("new"))
	}
	if queue.AppendDelta("old", "late") || !queue.AppendDelta("new", "partial") {
		t.Fatal("stream update was accepted in the wrong state")
	}
	if _, ok := queue.MarkPending("new"); !ok || queue.AppendDelta("new", "late") {
		t.Fatal("stream update was accepted in the wrong state")
	}
	queue.Finish("pending", StatusRejected)
	active, _ = queue.Active(0)
	if active.ID != "new" || active.ProposedText != "partial" || active.Status != StatusPending {
		t.Fatalf("pending stream = %+v", active)
	}
}

func TestQueueHistoryBoundAcrossDocuments(t *testing.T) {
	var queue Queue
	for index := range 40 {
		docID := index % 2
		id := fmt.Sprint(index)
		if err := queue.Enqueue(Proposal{ID: id, DocumentID: docID, Status: StatusPending}); err != nil {
			t.Fatal(err)
		}
		active, ok := queue.Active(docID)
		if !ok || active.ID != id || !queue.Finish(id, StatusAccepted) {
			t.Fatalf("document %d has active proposal %+v", docID, active)
		}
	}
	if queue.Status("7") != StatusNotFound || queue.Status("8") != StatusAccepted || queue.Status("39") != StatusAccepted {
		t.Fatal("terminal history was not bounded across documents")
	}
	for _, docID := range []int{1, 2} {
		if err := queue.Enqueue(Proposal{ID: fmt.Sprint("stream", docID), DocumentID: docID, Status: StatusStreaming}); err != nil {
			t.Fatal(err)
		}
	}
	if queue.Status("stream1") != StatusStreaming || queue.Status("stream2") != StatusStreaming {
		t.Fatal("one document's stream cancelled another document's stream")
	}
}
