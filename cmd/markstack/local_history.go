package main

import (
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"

	"markstack/internal/editorcore"
	"markstack/internal/historydiff"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

var (
	localHistoryScope      = controlTree.ID(page, "local-history-scope")
	localHistoryBackdropID = controlTree.ID(page, "local-history-backdrop")
	localHistoryCloseID    = controlTree.ID(page, "local-history-close")
	localHistoryRestoreID  = controlTree.ID(page, "local-history-restore")
	localHistoryItems      = controlTree.Sub(page, controlTree.Name("local-history-item"))
)

type localHistoryModal struct {
	selection    historydiff.Selection
	layout       localHistoryLayout
	open         bool
	filePath     string
	entries      []session.SnapshotEntry
	selected     int
	scroll       float32
	listExtent   float32
	listRect     ui.Rect
	diffRect     ui.Rect
	diffScroll   float32
	diffExtent   float32
	showFull     bool
	previewID    string
	previewDoc   string
	previewText  string
	previewLines []string
	diff         historydiff.DiffResult
}

func (state *persistenceState) recordLocalSnapshot(doc *session.Document) {
	state.recordLocalSnapshotWithReason(doc, session.SnapshotReasonManual)
}

func (state *persistenceState) recordLocalSnapshotWithReason(doc *session.Document, reason string) {
	if doc == nil || doc.Path == "" || state.snapshots.Dir == "" || doc.ReadOnly() {
		return
	}
	raw, err := doc.EncodeCurrent()
	if err != nil {
		return
	}
	_, _ = state.snapshots.RecordWithReason(doc.Path, raw, reason)
}

func (state *model) openLocalHistory() {
	cur := state.session.Current()
	if cur == nil || cur.Path == "" {
		state.message = state.local("仅已保存文档支持本地历史版本", "Local history requires a saved document")
		return
	}
	entries := state.persistence.snapshots.List(cur.Path)
	state.panels.localHistory = localHistoryModal{
		open:     true,
		filePath: cur.Path,
		entries:  entries,
		selected: 0,
	}
	state.syncLocalHistoryPreview()
	state.invalidator.Invalidate()
}

func (state *model) closeLocalHistory() {
	state.panels.localHistory = localHistoryModal{}
	state.invalidator.Invalidate()
}

func (state *model) selectLocalSnapshot(index int) {
	h := &state.panels.localHistory
	if index < 0 || index >= len(h.entries) {
		return
	}
	if h.selected != index {
		h.selected = index
		h.diffScroll = 0
	}
	state.syncLocalHistoryPreview()
	state.invalidator.Invalidate()
}

func (state *model) deleteLocalSnapshot(index int) {
	h := &state.panels.localHistory
	if !h.open || index < 0 || index >= len(h.entries) {
		return
	}
	_ = state.persistence.snapshots.Delete(h.filePath, h.entries[index].ID)
	h.entries = state.persistence.snapshots.List(h.filePath)
	if h.selected >= len(h.entries) {
		h.selected = max(0, len(h.entries)-1)
	}
	h.previewID = ""
	state.syncLocalHistoryPreview()
	state.invalidator.Invalidate()
}

func (state *model) syncLocalHistoryPreview() {
	h := &state.panels.localHistory
	if !h.open || len(h.entries) == 0 || h.selected < 0 || h.selected >= len(h.entries) {
		h.selection, h.layout = historydiff.Selection{}, localHistoryLayout{}
		h.previewID, h.previewDoc, h.previewText, h.previewLines, h.diff = "", "", "", nil, historydiff.DiffResult{}
		return
	}
	entry := h.entries[h.selected]
	curText := ""
	if cur := state.session.Current(); cur != nil {
		curText = strings.TrimPrefix(cur.Text(), "\ufeff")
	}
	if h.previewID == entry.ID && h.previewDoc == curText {
		return
	}
	h.selection, h.layout = historydiff.Selection{}, localHistoryLayout{}
	raw, err := state.persistence.snapshots.Load(h.filePath, entry.ID)
	if err != nil {
		h.previewID, h.previewText, h.previewLines, h.previewDoc, h.diff = entry.ID, "", nil, curText, historydiff.DiffResult{}
		return
	}
	decoded, err := workspace.DecodeText(raw)
	if cur := state.session.Current(); cur != nil && cur.Path == h.filePath && cur.Encoding() != workspace.EncodingUTF8 {
		decoded, err = workspace.DecodeTextAs(raw, cur.Encoding())
	}
	if err != nil {
		h.previewID, h.previewText, h.previewLines, h.previewDoc, h.diff = entry.ID, "", nil, curText, historydiff.DiffResult{}
		state.message = err.Error()
		return
	}
	snapText := decoded.Text
	h.previewID = entry.ID
	h.previewText = snapText
	h.previewLines = nil
	h.previewDoc = curText
	h.diff = historydiff.DiffLines(snapText, curText)
}

func (state *model) restoreLocalSnapshot(index int) bool {
	h := &state.panels.localHistory
	cur := state.session.Current()
	if !h.open || cur == nil || cur.Path != h.filePath || index < 0 || index >= len(h.entries) || cur.ReadOnly() {
		return false
	}
	if state.documentComposing(cur) {
		state.message = session.ErrCompositionPending.Error()
		return false
	}
	raw, err := state.persistence.snapshots.Load(h.filePath, h.entries[index].ID)
	if err != nil {
		state.message = err.Error()
		return false
	}
	// Preserve current state before restoring an older snapshot.
	state.persistence.recordLocalSnapshotWithReason(cur, session.SnapshotReasonBeforeRestore)
	if cur.Encoding() != workspace.EncodingUTF8 {
		if err := cur.RestoreEncodedSnapshot(raw); err != nil {
			state.message = err.Error()
			return false
		}
	} else {
		// Old UTF-8 history omitted BOM metadata; retain its existing document policy.
		decoded, err := workspace.DecodeText(raw)
		if err != nil {
			state.message = err.Error()
			return false
		}
		rawText := decoded.Text
		before := cur.Text()
		start := 0
		if strings.HasPrefix(before, "\ufeff") {
			start = len("\ufeff")
		}
		textValue := editorcore.NormalizeMarkdownNewlines(rawText, cur.Newline())
		beforeRune := utf8.RuneCountInString(before[:start])
		beforeRange := text.Range{Start: beforeRune, End: beforeRune}
		if err := cur.ApplyPatches([]session.Patch{{Start: start, End: len(before), Text: textValue}}, beforeRange, beforeRange); err != nil {
			state.message = err.Error()
			return false
		}
	}
	state.resetDocumentView()
	state.closeLocalHistory()
	state.message = state.local("已恢复选中快照（支持 Cmd/Ctrl+Z 撤销）", "Restored snapshot (Undo available)")
	return true
}
