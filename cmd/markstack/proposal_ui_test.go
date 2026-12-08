package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"markstack/internal/editproposal"
	"markstack/internal/workspace"
)

func testEditProposal(t *testing.T, state *model, id string, start, end int, replacement string) editproposal.Proposal {
	t.Helper()
	document := state.session.Current()
	body := document.Editor.CommittedString()
	proposal := editproposal.Proposal{
		ID: id, DocumentID: document.ID, Generation: state.documentGeneration(document), Path: document.Path,
		Source: editproposal.SourceMCP, BaseHash: editproposal.ComputeHash(body), Start: start, End: end,
		OriginalText: body[start:end], ProposedText: replacement, Status: editproposal.StatusPending, Mode: editproposal.ModeReplace,
	}
	if err := state.aiCtrl().enqueueEditProposal(proposal, nil); err != nil {
		t.Fatal(err)
	}
	return proposal
}

func pumpProposal(t *testing.T, driver *app.Driver) {
	t.Helper()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
}

func TestProposalDiffPreservesEditorEnterAndEscape(t *testing.T) {
	state, driver := testDriver(t)
	document := state.session.Current()
	if err := driver.Type("旧🙂"); err != nil {
		t.Fatal(err)
	}
	proposal := testEditProposal(t, state, "enter", 0, len(document.Text()), "新🙂")
	pumpProposal(t, driver)
	if !hasText(driver, "- 旧🙂") || !hasText(driver, "+ 新🙂") || driver.Snapshot().Focused != sourceID {
		t.Fatal("diff card did not render without moving editor focus")
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil || state.aiCtrl().proposalStatus(proposal.ID) != editproposal.StatusPending {
		t.Fatalf("editor Escape dismissed proposal: %v", err)
	}
	if err := driver.Key(gfx.KeyEnter, 0); err != nil || document.Text() != "旧🙂\n" {
		t.Fatalf("editor Enter = %q, %v", document.Text(), err)
	}
	if state.aiCtrl().applyEditProposal(editproposal.ModeReplace) {
		t.Fatal("accepted a proposal after Enter changed the committed text")
	}
	pumpProposal(t, driver)
	if !hasText(driver, "文档已变更") {
		t.Fatal("conflict warning missing")
	}
	clickID(t, driver, state.proposals.reviews[proposal.ID].buttonID(proposalDiscard))
	if status := state.aiCtrl().proposalStatus(proposal.ID); status != editproposal.StatusExpired {
		t.Fatalf("discarded conflict status = %q", status)
	}
}

func TestEditProposalCRLFBOMAndSingleUndo(t *testing.T) {
	state, driver := testDriver(t)
	const original = "头🙂\r\n旧值\r\n尾🙂\r\n"
	const changed = "头🙂\r\n新🙂\r\n第二行\r\n尾🙂\r\n"
	path := filepath.Join(t.TempDir(), "bom.md")
	if err := os.WriteFile(path, []byte("\ufeff"+original), 0600); err != nil {
		t.Fatal(err)
	}
	if !state.openFile(path) {
		t.Fatal(state.message)
	}
	pumpProposal(t, driver)
	document := state.session.Current()
	before := text.Range{Start: 6, End: 4}
	document.Editor.SetSelection(before)
	start := strings.Index(original, "旧值")
	proposal := testEditProposal(t, state, "bom", start, start+len("旧值"), "新🙂\n第二行")
	pumpProposal(t, driver)
	clickID(t, driver, state.proposals.reviews[proposal.ID].buttonID(proposalReplace))
	if document.Text() != changed || document.Editor.Selection() != (text.Range{Start: 11, End: 11}) || state.aiCtrl().proposalStatus(proposal.ID) != editproposal.StatusAccepted {
		t.Fatalf("application = %q, selection %+v, status %s", document.Text(), document.Editor.Selection(), state.aiCtrl().proposalStatus(proposal.ID))
	}
	if err := state.session.Save(state.session.Active, ""); err != nil {
		t.Fatal(err)
	}
	if saved, err := os.ReadFile(path); err != nil || string(saved) != "\ufeff"+changed {
		t.Fatalf("saved bytes = %q, %v", saved, err)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil || document.Text() != original ||
		document.Editor.Selection() != (text.Range{Start: before.End, End: before.Start}) || document.Editor.Caret() != before.End {
		t.Fatalf("one undo = %q, selection %+v, error %v", document.Text(), document.Editor.Selection(), err)
	}
}

func TestEditProposalRejectsCompositionReadOnlyAndSize(t *testing.T) {
	t.Run("composition", func(t *testing.T) {
		state, driver := testDriver(t)
		proposal := testEditProposal(t, state, "compose", 0, 0, "replacement")
		if err := driver.Compose("拼"); err != nil {
			t.Fatal(err)
		}
		document := state.session.Current()
		clickID(t, driver, state.proposals.reviews[proposal.ID].buttonID(proposalReplace))
		if driver.Snapshot().Focused != sourceID || !document.Composing() || document.Editor.CommittedString() != "" {
			t.Fatal("proposal click disturbed the composing editor")
		}
		if state.aiCtrl().applyEditProposal(editproposal.ModeReplace) || !document.Composing() || document.Editor.CommittedString() != "" || state.aiCtrl().proposalStatus(proposal.ID) != editproposal.StatusPending {
			t.Fatal("proposal disturbed IME composition")
		}
	})
	t.Run("readonly", func(t *testing.T) {
		state := newModel()
		path := filepath.Join(t.TempDir(), "oversized.md")
		file, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := file.WriteString(strings.Repeat("行\n", workspace.LargePreviewSize/4)); err != nil {
			file.Close()
			t.Fatal(err)
		}
		if err := file.Truncate(workspace.MaxDocumentSize + 1); err != nil {
			file.Close()
			t.Fatal(err)
		}
		if err := file.Close(); err != nil {
			t.Fatal(err)
		}
		if !state.openFile(path) || !state.session.Current().ReadOnly() {
			t.Fatalf("could not open read-only preview: %s", state.message)
		}
		document := state.session.Current()
		proposal := editproposal.Proposal{ID: "readonly", DocumentID: document.ID, Generation: state.documentGeneration(document), Path: path, Status: editproposal.StatusPending}
		if err := state.aiCtrl().enqueueEditProposal(proposal, nil); !errors.Is(err, workspace.ErrReadOnlyPreview) {
			t.Fatalf("read-only proposal submission returned %v", err)
		}
		if err := state.proposals.queue.Enqueue(proposal); err != nil {
			t.Fatal(err)
		}
		if state.aiCtrl().applyEditProposal(editproposal.ModeReplace) || document.Dirty() {
			t.Fatal("applied proposal to a read-only preview")
		}
	})
	t.Run("normalized size including BOM", func(t *testing.T) {
		state := newModel()
		path := filepath.Join(t.TempDir(), "small.md")
		if err := os.WriteFile(path, []byte("\ufeffA\r\n"), 0600); err != nil || !state.openFile(path) {
			t.Fatalf("open CRLF document: %v %s", err, state.message)
		}
		document := state.session.Current()
		proposal := testEditProposal(t, state, "size", 0, len(document.Text()), strings.Repeat("a\n", workspace.MaxDocumentSize/3))
		if state.aiCtrl().applyEditProposal(editproposal.ModeReplace) || document.Dirty() || document.Text() != "A\r\n" || state.aiCtrl().proposalStatus(proposal.ID) != editproposal.StatusPending {
			t.Fatal("proposal exceeded the saved size limit after newline normalization")
		}
	})
}

func TestEditProposalNoOpAndUnsavableText(t *testing.T) {
	state := newModel()
	document := state.session.Current()
	document.Replace("base")
	same := testEditProposal(t, state, "same", 0, len("base"), "base")
	if !state.aiCtrl().applyEditProposal(editproposal.ModeReplace) || state.aiCtrl().proposalStatus(same.ID) != editproposal.StatusAccepted || strings.Contains(state.toast.label, "撤销") {
		t.Fatal("an unchanged proposal claimed to create an undo step")
	}
	invalid := same
	invalid.ID, invalid.ProposedText = "nul", "before\x00after"
	if err := state.aiCtrl().enqueueEditProposal(invalid, nil); !errors.Is(err, workspace.ErrReadOnlyEncoding) {
		t.Fatalf("accepted NUL: %v", err)
	}
	testEditProposal(t, state, "bom-in-body", 0, len("base"), "\ufeffnew body")
	if state.aiCtrl().applyEditProposal(editproposal.ModeReplace) || document.Editor.CommittedString() != "base" {
		t.Fatal("the proposal added an implicit BOM to a BOM-free document")
	}
}

func TestProposalScopeFollowsTabAndGeneration(t *testing.T) {
	state, driver := testDriver(t)
	first := state.session.Current()
	proposal := testEditProposal(t, state, "first", 0, 0, "one")
	state.newDocument()
	second := state.session.Current()
	pumpProposal(t, driver)
	if hasText(driver, "MCP 提案") || state.aiCtrl().applyEditProposal(editproposal.ModeReplace) || second.Text() != "" {
		t.Fatal("proposal leaked onto another tab")
	}
	clickID(t, driver, tabRows.At(0))
	if !hasText(driver, "MCP 提案") || state.documentGeneration(first) != proposal.Generation {
		t.Fatal("switching tabs lost the original proposal")
	}
	clickID(t, driver, tabClose.At(0))
	if state.documentGeneration(first) <= proposal.Generation || state.aiCtrl().proposalStatus(proposal.ID) != editproposal.StatusExpired || state.session.Current() != second || second.Text() != "" {
		t.Fatal("closing a document did not expire its proposal and invalidate its generation")
	}
}

func TestProposalReloadExpiresSameSourceAndCancelsStream(t *testing.T) {
	state := newModel()
	path := filepath.Join(t.TempDir(), "reload.md")
	if err := os.WriteFile(path, []byte("same\n"), 0600); err != nil || !state.openFile(path) {
		t.Fatalf("open file: %v %s", err, state.message)
	}
	document := state.session.Current()
	body := document.Editor.CommittedString()
	proposal := editproposal.Proposal{
		ID: "reload", DocumentID: document.ID, Generation: state.documentGeneration(document), Path: document.Path,
		Source: editproposal.SourceAI, BaseHash: editproposal.ComputeHash(body), Status: editproposal.StatusStreaming,
	}
	cancelled := 0
	if err := state.aiCtrl().enqueueEditProposal(proposal, func() { cancelled++ }); err != nil {
		t.Fatal(err)
	}
	state.reloadDisk(document, document.SavedRevision(), false)
	if state.documentGeneration(document) <= proposal.Generation || state.aiCtrl().proposalStatus(proposal.ID) != editproposal.StatusExpired ||
		cancelled != 1 || document.Editor.CommittedString() != body || state.aiCtrl().appendProposalDelta(proposal.ID, "late") {
		t.Fatal("reload did not invalidate the proposal for a matching body")
	}
}

func TestEditProposalRechecksAfterFlushingRenderedInput(t *testing.T) {
	state, driver := testDriver(t)
	document := state.session.Current()
	document.Replace("First\n\nSecond\n")
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(0))
	proposal := testEditProposal(t, state, "flush", 0, len("First"), "Proposed")
	state.rich.input.MoveTo(len("First"), false)
	state.rich.input.Insert("!")
	if document.Editor.CommittedString() != "First\n\nSecond\n" {
		t.Fatal("fixture already committed the buffered edit")
	}
	if state.aiCtrl().applyEditProposal(editproposal.ModeReplace) || document.Editor.CommittedString() != "First!\n\nSecond\n" || !state.proposals.reviews[proposal.ID].conflict {
		t.Fatalf("apply did not preserve the flushed text: %q", document.Editor.CommittedString())
	}
}

func focusProposalButton(t *testing.T, state *model, driver *app.Driver, id gfx.ID) {
	t.Helper()
	state.focusRequest = id
	state.invalidator.Invalidate()
	pumpProposal(t, driver)
	if driver.Snapshot().Focused != id {
		t.Fatalf("button lacked keyboard focus: %v", driver.Snapshot().Focused)
	}
}

func TestProposalStreamingPreviewAndKeyboardReview(t *testing.T) {
	state, driver := testDriver(t)
	document := state.session.Current()
	if err := driver.Type("base"); err != nil {
		t.Fatal(err)
	}
	proposal := editproposal.Proposal{
		ID: "stream", DocumentID: document.ID, Generation: state.documentGeneration(document), Path: document.Path,
		Source: editproposal.SourceAI, BaseHash: editproposal.ComputeHash("base"), End: len("base"), OriginalText: "base", Status: editproposal.StatusStreaming,
	}
	stops := 0
	if err := state.aiCtrl().enqueueEditProposal(proposal, func() { stops++ }); err != nil {
		t.Fatal(err)
	}
	state.aiCtrl().appendProposalDelta(proposal.ID, strings.Repeat("draft\n", 12)+"last line")
	pumpProposal(t, driver)
	review := state.proposals.reviews[proposal.ID]
	if !hasText(driver, "draft") || hasText(driver, "+ draft") || review.diff != nil {
		t.Fatal("stream did not show a plain-text preview")
	}
	card := state.proposals.rect
	if err := driver.Scroll(gfx.ScrollEvent{X: card.X + card.Width/2, Y: card.Y + card.Height/2, DeltaY: 200}); err != nil || !hasText(driver, "last line") {
		t.Fatalf("could not scroll the proposal preview: %v", err)
	}
	focusProposalButton(t, state, driver, review.buttonID(proposalStop))
	if err := driver.Key(gfx.KeyEnter, 0); err != nil || stops != 1 || review.diff == nil ||
		state.aiCtrl().proposalStatus(proposal.ID) != editproposal.StatusPending || state.aiCtrl().appendProposalDelta(proposal.ID, "late") ||
		!hasText(driver, "+ draft") || document.Editor.CommittedString() != "base" {
		t.Fatalf("stop did not preserve the partial result for review: stops=%d status=%s err=%v", stops, state.aiCtrl().proposalStatus(proposal.ID), err)
	}
	focusProposalButton(t, state, driver, review.buttonID(proposalReplace))
	if err := driver.Key(gfx.KeyEscape, 0); err != nil || state.aiCtrl().proposalStatus(proposal.ID) != editproposal.StatusRejected || document.Text() != "base" {
		t.Fatalf("focused Escape did not reject the proposal: %v", err)
	}
}

func TestProposalHidesSelectionBarAndPreservesScrollFocus(t *testing.T) {
	state, driver := testDriver(t)
	state.session.Current().Replace("# Heading\n\n**重点**\n\n" + strings.Repeat("More text.\n\n", 60))
	if err := driver.Resize(1200, 780); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, renderedModeID)
	clickID(t, driver, renderedRows.At(1))
	if err := driver.SelectText(0, 2); err != nil || !upgradeHasHit(driver, selectionFormatButtons.At(0)) {
		t.Fatalf("fixture failed to show the selection bar: %v", err)
	}
	testEditProposal(t, state, "focus", 0, 0, "new")
	pumpProposal(t, driver)
	if upgradeHasHit(driver, selectionFormatButtons.At(0)) {
		t.Fatal("selection bar overlaps the review card")
	}
	event := gfx.ScrollEvent{X: state.previewRect.X + 40, Y: state.previewRect.Y + 80, DeltaY: 500, Precise: true}
	if err := driver.Scroll(event); err != nil {
		t.Fatal(err)
	}
	event.DeltaY = -10000
	if err := driver.Scroll(event); err != nil || driver.Snapshot().Focused != richInputID || upgradeHasHit(driver, selectionFormatButtons.At(0)) {
		t.Fatalf("scroll return did not restore editor focus with the toolbar hidden: %v", err)
	}
}

func TestProposalExportRequiresConfirmation(t *testing.T) {
	state, driver := testDriver(t)
	document := state.session.Current()
	request := editproposal.ExportRequest{
		ID: "export", DocumentID: document.ID, Generation: state.documentGeneration(document), Path: document.Path,
		Format: "pdf", RelativePath: "notes/output.pdf", IncludeTOC: true, FooterPageNumbers: true, Preset: "compact",
	}
	var confirmed, cancelled []editproposal.ExportRequest
	confirm := func(request editproposal.ExportRequest) error {
		confirmed = append(confirmed, request)
		return nil
	}
	cancel := func(request editproposal.ExportRequest) { cancelled = append(cancelled, request) }
	if err := state.aiCtrl().queueExportRequest(request, confirm, cancel); err != nil {
		t.Fatal(err)
	}
	pumpProposal(t, driver)
	if len(confirmed) != 0 || !hasText(driver, request.RelativePath) || !hasText(driver, "PDF · 含目录 · 含页码 · compact") || driver.Snapshot().Focused != sourceID {
		t.Fatal("export card did not display the options without exporting or moving focus")
	}
	clickID(t, driver, state.aiCtrl().currentExportReview().buttonID(proposalConfirmExport))
	if len(confirmed) != 1 || len(cancelled) != 0 || confirmed[0].ID != request.ID || state.aiCtrl().currentExportReview() != nil {
		t.Fatal("explicit confirmation did not run exactly one export")
	}
	if err := state.aiCtrl().queueExportRequest(request, confirm, cancel); err != nil {
		t.Fatal(err)
	}
	pumpProposal(t, driver)
	clickID(t, driver, state.aiCtrl().currentExportReview().buttonID(proposalCancelExport))
	if len(confirmed) != 1 || len(cancelled) != 1 || cancelled[0].Status != editproposal.StatusCancelled {
		t.Fatal("cancelling the request ran the export or skipped its cancel callback")
	}
}

func TestProposalDispatchAndShutdown(t *testing.T) {
	state := newModel()
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	result := make(chan error, 1)
	go func() {
		result <- state.dispatchUI(ctx, func() {
			state.message = "outer"
			if err := state.dispatchUI(ctx, func() { state.message += " inner" }); err != nil {
				t.Error(err)
			}
		})
	}()
	waitProposalTask(t, state)
	state.drainAsync()
	if err := <-result; err != nil || state.message != "outer inner" {
		t.Fatalf("dispatch = %q, %v", state.message, err)
	}
	finish := make(chan struct{})
	go func() {
		defer close(finish)
		_ = state.dispatchUI(t.Context(), func() {
			go func() { result <- state.dispatchUI(t.Context(), func() { state.message += " worker" }) }()
			waitProposalTask(t, state)
			if state.message != "outer inner" {
				t.Error("foreign goroutine entered the UI callback directly")
			}
		})
	}()
	waitProposalTask(t, state)
	state.drainAsync()
	<-finish
	if err := <-result; err != nil || state.message != "outer inner worker" {
		t.Fatalf("worker dispatch = %q, %v", state.message, err)
	}
	go func() { result <- state.dispatchUI(t.Context(), func() { t.Error("shutdown ran a queued callback") }) }()
	waitProposalTask(t, state)
	state.runtime.shutdownHooks = []func(){func() { state.message = "closed" }}
	state.shutdownBackground()
	state.shutdownBackground()
	state.drainAsync()
	if err := <-result; !errors.Is(err, errUIUnavailable) || state.message != "closed" {
		t.Fatalf("shutdown dispatch = %q, %v", state.message, err)
	}
}

func waitProposalTask(t *testing.T, state *model) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for len(state.runtime.uiQueue) == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if len(state.runtime.uiQueue) == 0 {
		t.Error("UI task was not queued")
	}
}

func TestProposalDispatchTimeoutAndCancellation(t *testing.T) {
	state := newModel()
	start := time.Now()
	if err := state.dispatchUI(t.Context(), func() { t.Error("timed-out task ran") }); !errors.Is(err, errUIUnavailable) || time.Since(start) < 5*time.Second {
		t.Fatalf("unavailable dispatch: %v after %v", err, time.Since(start))
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	if err := state.dispatchUI(ctx, func() { t.Error("cancelled task ran") }); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("cancelled dispatch: %v", err)
	}
	state.drainAsync()
}

func TestProposalDispatchCancellationAfterStart(t *testing.T) {
	state := newModel()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	started, release, drained := make(chan struct{}), make(chan struct{}), make(chan struct{})
	result := make(chan error, 1)
	go func() {
		result <- state.dispatchUI(ctx, func() {
			close(started)
			<-release
		})
	}()
	waitProposalTask(t, state)
	go func() {
		state.drainUIQueue()
		close(drained)
	}()
	<-started
	cancel()
	err := <-result
	close(release)
	<-drained
	if !errors.Is(err, context.Canceled) || !errors.Is(err, errUIInFlight) {
		t.Fatalf("running callback cancellation = %v", err)
	}
}
