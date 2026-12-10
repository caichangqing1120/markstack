package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/vivaui/viva/text"
	"markstack/internal/editproposal"
)

func TestAIRefineTwoRoundsKeepOriginalBaselineAndOneUndo(t *testing.T) {
	state, driver := testDriver(t)
	t.Cleanup(state.shutdownBackground)
	original := "# 标题\r\n\r\n旧段落。\r\n\r\n<unknown data-x=\"keep\">untouched</unknown>\r\n"
	path := filepath.Join(t.TempDir(), "draft.md")
	if err := os.WriteFile(path, []byte("\ufeff"+original), 0600); err != nil || !state.openFile(path) {
		t.Fatalf("fixture: %v %s", err, state.message)
	}
	var mu sync.Mutex
	var requests []string
	answers := []string{"第一份草稿。", "第二份草稿。", "最终稿。"}
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		body, _ := io.ReadAll(request.Body)
		mu.Lock()
		index := len(requests)
		requests = append(requests, string(body))
		mu.Unlock()
		writeMockSSEContent(writer, answers[min(index, len(answers)-1)])
	}))
	t.Cleanup(server.Close)
	configureAIAssistantTest(state, server.URL)
	document := state.session.Current()
	start := strings.Index(original, "旧段落。")
	target, _, err := state.aiCtrl().prepareAITarget()
	if err != nil {
		t.Fatal(err)
	}
	target.start, target.end = start, start+len("旧段落。")
	if !state.aiCtrl().runAI(aiRunParams{Target: target, Instruction: "Polish the paragraph"}) {
		t.Fatal("initial generation did not start")
	}
	wait := func(expected string) {
		t.Helper()
		pumpAIUntil(t, driver, func() bool {
			p, _ := state.aiCtrl().currentProposal()
			return p.Status == editproposal.StatusPending && p.ProposedText == expected
		})
	}
	wait(answers[0])
	initial, _ := state.aiCtrl().currentProposal()
	for index, instruction := range []string{"Make it shorter", "Keep the original voice"} {
		if !state.aiCtrl().refineAIProposal(initial.ID, instruction) {
			t.Fatal("refinement did not start")
		}
		wait(answers[index+1])
		p, _ := state.aiCtrl().currentProposal()
		if p.Start != initial.Start || p.End != initial.End || p.BaseHash != initial.BaseHash || p.OriginalText != initial.OriginalText || document.Text() != original || document.Dirty() {
			t.Fatal("refinement changed the original baseline or committed an unaccepted draft")
		}
	}
	mu.Lock()
	last := requests[len(requests)-1]
	mu.Unlock()
	for _, expected := range []string{"第二份草稿。", "Make it shorter", "Keep the original voice", "旧段落。", "Outline:"} {
		if !strings.Contains(last, expected) {
			t.Fatalf("refinement request lost %q", expected)
		}
	}
	if !state.aiCtrl().applyEditProposal(editproposal.ModeReplace) {
		t.Fatal("final draft was not applied")
	}
	want := strings.Replace(original, "旧段落。", answers[2], 1)
	if document.Text() != want || !document.HasBOM() {
		t.Fatal("final acceptance changed untouched bytes, BOM, or line endings")
	}
	if !document.Editor.Undo() || document.Text() != original || document.Dirty() {
		t.Fatal("one Undo did not restore the original source")
	}
}

func TestAIRefineFailureRestoresUnacceptedParent(t *testing.T) {
	state, driver := testDriver(t)
	t.Cleanup(state.shutdownBackground)
	document := state.session.Current()
	document.Replace("Original paragraph.")
	var mu sync.Mutex
	attempts := 0
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		mu.Lock()
		attempts++
		attempt := attempts
		mu.Unlock()
		if attempt == 1 {
			writeMockSSEContent(writer, "First unaccepted draft.")
			return
		}
		writer.WriteHeader(http.StatusTooManyRequests)
		io.WriteString(writer, `{"error":{"code":"rate_limit_exceeded","message":"Try later"}}`)
	}))
	t.Cleanup(server.Close)
	configureAIAssistantTest(state, server.URL)
	target, _, err := state.aiCtrl().prepareAITarget()
	if err != nil {
		t.Fatal(err)
	}
	target.end = len(document.Text())
	state.aiCtrl().runAI(aiRunParams{Target: target, Instruction: "Polish"})
	pumpAIUntil(t, driver, func() bool { p, _ := state.aiCtrl().currentProposal(); return p.Status == editproposal.StatusPending })
	parent, _ := state.aiCtrl().currentProposal()
	if !state.aiCtrl().refineAIProposal(parent.ID, "Shorter") {
		t.Fatal("refine did not start")
	}
	pumpAIUntil(t, driver, func() bool {
		p, r := state.aiCtrl().currentProposal()
		return p.Status == editproposal.StatusPending && r != nil && r.refineParent == nil
	})
	p, _ := state.aiCtrl().currentProposal()
	if p.ProposedText != parent.ProposedText || p.BaseHash != parent.BaseHash || document.Text() != "Original paragraph." {
		t.Fatal("failed refinement lost its parent draft or edited the source")
	}
}

func TestProposalExpandedPreviewAndAppendStayBoundToBaseline(t *testing.T) {
	state, driver := testDriver(t)
	if err := driver.Resize(1280, 820); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "append.md")
	if err := os.WriteFile(path, []byte("Original\r\nTail\r\n"), 0600); err != nil || !state.openFile(path) {
		t.Fatalf("saved CRLF fixture: %v %s", err, state.message)
	}
	document := state.session.Current()
	proposal := testEditProposal(t, state, "preview-append", 0, len("Original"), "# Heading\n\n**New** paragraph")
	pumpProposal(t, driver)
	_, review := state.aiCtrl().currentProposal()
	beforeWidth := state.proposals.rect.Width
	state.aiCtrl().runProposalAction(proposalExpand, proposal, nil)
	state.aiCtrl().runProposalAction(proposalTogglePreview, proposal, nil)
	pumpProposal(t, driver)
	if state.proposals.rect.Width <= beforeWidth || state.proposals.rect.Right() > 1280 || !strings.Contains(review.preview.view.PlainText(), "New paragraph") || strings.Contains(review.preview.view.PlainText(), "**New**") {
		t.Fatal("wide native preview did not render independently")
	}
	if document.Text() != "Original\r\nTail\r\n" {
		t.Fatal("preview edited the original")
	}
	document.Editor.SetSelection(text.Range{})
	if !state.aiCtrl().appendEditProposal(proposal) {
		t.Fatal("explicit append failed")
	}
	if document.Text() != "Original\r\nTail\r\n# Heading\r\n\r\n**New** paragraph" {
		t.Fatalf("append used the current caret instead of the captured document end: %q", document.Text())
	}
	if !document.Editor.Undo() || document.Text() != "Original\r\nTail\r\n" {
		t.Fatal("append was not one undo step")
	}
	stale := testEditProposal(t, state, "stale-append", 0, len("Original"), "Stale")
	document.Editor.Insert("typed")
	before := document.Text()
	if state.aiCtrl().appendEditProposal(stale) || document.Text() != before {
		t.Fatal("stale append bypassed the baseline guard")
	}
}

func TestProposalNewDraftPreservesOriginalAndHasItsOwnUndo(t *testing.T) {
	state, _ := testDriver(t)
	document := state.session.Current()
	document.Replace("Original source")
	document.Editor.SetSelection(text.Range{Start: 4, End: 1})
	beforeSelection := document.Editor.Selection()
	proposal := testEditProposal(t, state, "new-draft", 0, 8, "# New draft\n\nBody")
	if !state.aiCtrl().newDraftFromProposal(proposal) {
		t.Fatal("new draft was not created")
	}
	created := state.session.Current()
	if created.ID == document.ID || created.Path != "" || created.Text() != "# New draft\n\nBody" || document.Text() != "Original source" || document.Editor.Selection() != beforeSelection {
		t.Fatal("new draft changed the captured source document")
	}
	if !created.Editor.Undo() || created.Text() != "" || document.Text() != "Original source" {
		t.Fatal("new draft Undo affected another document")
	}
}
