package main

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"

	"markstack/internal/editproposal"
	"markstack/internal/historydiff"
	"markstack/internal/icons"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

var (
	changesetScope       = controlTree.ID(page, "changeset-scope")
	changesetBackdropID  = controlTree.ID(page, "changeset-backdrop")
	changesetCloseID     = controlTree.ID(page, "changeset-close")
	changesetRejectAllID = controlTree.ID(page, "changeset-reject-all")
	changesetAcceptOneID = controlTree.ID(page, "changeset-accept-one")
	changesetAcceptAllID = controlTree.ID(page, "changeset-accept-all")
	changesetRowIDs      = controlTree.Sub(page, controlTree.Name("changeset-rows"))
)

type changesetFileItem struct {
	RelSlash          string
	AbsPath           string
	OriginalText      string
	ProposedText      string
	CreateIfMissing   bool
	fromOpenTab       bool
	keepUnsaved       bool
	sourcePatches     []workspace.TextPatch
	sourceFingerprint [sha256.Size]byte
}

type changesetModalState struct {
	open       bool
	id         string
	title      string
	items      []changesetFileItem
	selected   int
	listScroll float32
	listExtent float32
	listRect   ui.Rect
	diffScroll float32
	diffExtent float32
	diffRect   ui.Rect
	cachedIdx  int
	cachedDiff historydiff.DiffResult
	history    map[string]editproposal.Status
}

func (state *studioPanelsState) recordChangesetStatus(id string, status editproposal.Status) {
	if id == "" {
		return
	}
	if state.changeset.history == nil {
		state.changeset.history = make(map[string]editproposal.Status)
	}
	if len(state.changeset.history) >= 64 {
		clear(state.changeset.history)
	}
	state.changeset.history[id] = status
}

func (state *studioPanelsState) changesetStatus(id string) (editproposal.Status, bool) {
	if state.changeset.open && state.changeset.id == id {
		return editproposal.StatusPending, true
	}
	if state.changeset.history != nil {
		if st, ok := state.changeset.history[id]; ok {
			return st, true
		}
	}
	return "", false
}

func (state *model) enqueueWorkspaceChangeset(id, title string, items []changesetFileItem) error {
	if len(items) == 0 {
		return editproposal.ErrInvalidRange
	}
	if state.panels.changeset.open && len(state.panels.changeset.items) > 0 {
		return editproposal.ErrQueueFull
	}
	state.settingsOpen = false
	cs := &state.panels.changeset
	cs.open = true
	cs.id = id
	cs.title = title
	cs.items = items
	cs.selected = 0
	cs.listScroll = 0
	cs.diffScroll = 0
	cs.cachedIdx = -1
	state.panels.recordChangesetStatus(id, editproposal.StatusPending)
	state.focusRequest = changesetAcceptAllID
	state.invalidator.Invalidate()
	return nil
}

func (state *model) rejectAllChangeset() {
	cs := &state.panels.changeset
	if !cs.open {
		return
	}
	state.panels.recordChangesetStatus(cs.id, editproposal.StatusRejected)
	cs.open = false
	cs.items = nil
	cs.cachedIdx = -1
	msg := state.local("已拒绝多文档变更集", "Rejected workspace changeset")
	state.message = msg
	state.showToast(msg, msg)
	state.invalidator.Invalidate()
}

func (state *model) applySingleChangesetFile(item changesetFileItem) error {
	if state.session.Root == "" {
		return os.ErrNotExist
	}
	clean := filepath.Clean(filepath.FromSlash(item.RelSlash))
	if !filepath.IsLocal(clean) {
		return os.ErrPermission
	}
	root, _, err := openMCPExportRoot(state.session.Root)
	if err != nil {
		return workspace.ErrOutsideWorkspace
	}
	defer root.Close()
	if err := changesetSafePath(root, clean); err != nil {
		return err
	}

	cleanOriginal := strings.TrimPrefix(item.OriginalText, "\xef\xbb\xbf")
	cleanProposed := strings.TrimPrefix(item.ProposedText, "\xef\xbb\xbf")
	fullDest := filepath.Join(state.session.Root, clean)

	windowGroupMu.Lock()
	var otherWindows []*model
	for candidate := range windowGroups {
		if candidate != state && !modelIsClosed(candidate) {
			otherWindows = append(otherWindows, candidate)
		}
	}
	windowGroupMu.Unlock()
	for _, candidate := range otherWindows {
		for _, tab := range candidate.session.Tabs {
			if tab.Path != "" && session.SameDocumentLocation(tab.Path, fullDest) {
				return workspace.ErrConflict
			}
		}
	}
	// Validate open tab state BEFORE touching disk or creating directories.
	openIdx := -1
	for idx, tab := range state.session.Tabs {
		if tab.Path != "" && session.SameDocumentLocation(tab.Path, fullDest) {
			openIdx = idx
			break
		}
	}
	if openIdx >= 0 {
		tab := state.session.Tabs[openIdx]
		if state.documentComposing(tab) {
			return session.ErrCompositionPending
		}
		if tab.ReadOnly() {
			return errors.New(state.local("无法修改只读标签页", "Cannot apply changeset to read-only tab"))
		}
		if tab.Dirty() && !item.fromOpenTab {
			return errors.New(state.local("请先保存已修改的标签页后再采纳变更集", "Save modified tab before applying changeset"))
		}
		before := tab.Editor.CommittedString()
		if before != cleanOriginal {
			return workspace.ErrConflict
		}
		if item.fromOpenTab && item.keepUnsaved && tab.Dirty() {
			if item.sourceFingerprint != ([sha256.Size]byte{}) && sha256.Sum256([]byte(before)) != item.sourceFingerprint {
				return workspace.ErrConflict
			}
			beforeSel := tab.Editor.Selection()
			var patches []session.Patch
			if len(item.sourcePatches) != 0 {
				patches = make([]session.Patch, len(item.sourcePatches))
				for i, patch := range item.sourcePatches {
					patches[i] = session.Patch{Start: patch.Start, End: patch.End, Text: normalizeMarkdownNewlines(patch.Text, tab.Newline())}
				}
			} else {
				normalizedProposed := normalizeMarkdownNewlines(cleanProposed, tab.Newline())
				patches = []session.Patch{{Start: 0, End: len(before), Text: normalizedProposed}}
			}
			if patchErr := tab.ApplyPatches(patches, beforeSel, text.Range{}); patchErr != nil {
				return patchErr
			}
			if openIdx == state.session.Active {
				state.resetDocumentView()
			}
			return nil
		}
		if len(item.sourcePatches) != 0 {
			if item.keepUnsaved {
				if item.sourceFingerprint != ([sha256.Size]byte{}) && sha256.Sum256([]byte(before)) != item.sourceFingerprint {
					return workspace.ErrConflict
				}
			} else if tab.SnapshotSHA256() != item.sourceFingerprint {
				return workspace.ErrConflict
			}
			if err := tab.VerifyDisk(); err != nil {
				return err
			}
		}
		if info, statErr := root.Lstat(clean); statErr == nil {
			if prevBytes, readErr := readWorkspaceFileVersion(root, clean, info); readErr == nil {
				_, _ = state.persistence.snapshots.RecordWithReason(fullDest, prevBytes, session.SnapshotReasonBeforeRestore)
			}
		}
		normalizedProposed := normalizeMarkdownNewlines(cleanProposed, tab.Newline())
		beforeSel := tab.Editor.Selection()
		patches := []session.Patch{{Start: 0, End: len(before), Text: normalizedProposed}}
		if len(item.sourcePatches) != 0 {
			patches = make([]session.Patch, len(item.sourcePatches))
			for i, patch := range item.sourcePatches {
				patches[i] = session.Patch{Start: patch.Start, End: patch.End, Text: normalizeMarkdownNewlines(patch.Text, tab.Newline())}
			}
		}
		if saveErr := state.session.ApplyPatchesAndSave(openIdx, patches, beforeSel, text.Range{}); saveErr != nil {
			return saveErr
		}
		if openIdx == state.session.Active {
			state.resetDocumentView()
		}
		return nil
	}
	if item.keepUnsaved {
		return workspace.ErrConflict
	}

	if _, statErr := root.Lstat(clean); statErr != nil {
		if !errors.Is(statErr, os.ErrNotExist) {
			return statErr
		}
		if !item.CreateIfMissing {
			return os.ErrNotExist
		}
		if workspace.IsMarkdown(clean) {
			if !workspace.ValidTrashPath(clean) {
				return workspace.ErrOutsideWorkspace
			}
			if len(item.ProposedText) > workspace.MaxDocumentSize || !utf8.ValidString(item.ProposedText) || strings.ContainsRune(item.ProposedText, '\x00') {
				return workspace.ErrReadOnlyEncoding
			}
		}
		if dir := filepath.Dir(clean); dir != "." {
			if err := root.MkdirAll(dir, 0o755); err != nil {
				return err
			}
		}

		return writeAtomicChangesetNewFile(root, clean, []byte(item.ProposedText))
	}
	snap, loadErr := workspace.LoadWorkspaceDocument(state.session.Root, clean)
	if loadErr != nil {
		return loadErr
	}
	if snap.Text != cleanOriginal {
		return workspace.ErrConflict
	}
	if len(item.sourcePatches) != 0 && sha256.Sum256(snap.Bytes) != item.sourceFingerprint {
		return workspace.ErrConflict
	}
	_, _ = state.persistence.snapshots.RecordWithReason(fullDest, snap.Bytes, session.SnapshotReasonBeforeRestore)
	normalizedProposed := normalizeMarkdownNewlines(cleanProposed, snap.Newline)
	patches := item.sourcePatches
	if len(patches) == 0 {
		patches = []workspace.TextPatch{{Start: 0, End: len(snap.Text), Text: normalizedProposed}}
	}
	encoded, err := snap.EncodePatches(patches)
	if err != nil {
		return err
	}
	if _, wErr := workspace.Write(snap, encoded); wErr != nil {
		return wErr
	}
	return nil
}

func writeAtomicChangesetNewFile(root *os.Root, relative string, data []byte) error {
	temporary := filepath.Join(filepath.Dir(relative), ".markstack-cs-"+newMCPRequestID())
	file, err := root.OpenFile(temporary, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer root.Remove(temporary)
	if _, err := file.Write(data); err != nil {
		file.Close()
		return err
	}
	if err := file.Sync(); err != nil {
		file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return root.Link(temporary, relative)
}

func (state *model) acceptSelectedChangesetItem() {
	cs := &state.panels.changeset
	if !cs.open || cs.selected < 0 || cs.selected >= len(cs.items) {
		return
	}
	item := cs.items[cs.selected]
	if err := state.applySingleChangesetFile(item); err != nil {
		state.message = err.Error()
		state.showToast(err.Error(), err.Error())
		return
	}
	state.refresh()
	cs.items = append(cs.items[:cs.selected], cs.items[cs.selected+1:]...)
	cs.cachedIdx = -1
	cs.diffScroll = 0
	if len(cs.items) == 0 {
		state.panels.recordChangesetStatus(cs.id, editproposal.StatusAccepted)
		cs.open = false
		msg := state.local("已采纳全部变更集文件", "Accepted all changeset files")
		state.message = msg
		state.showToast(msg, msg)
	} else if cs.selected >= len(cs.items) {
		cs.selected = len(cs.items) - 1
	}
	state.invalidator.Invalidate()
}

func (state *model) acceptAllChangeset() {
	cs := &state.panels.changeset
	if !cs.open || len(cs.items) == 0 {
		return
	}
	applied := 0
	for _, item := range cs.items {
		if err := state.applySingleChangesetFile(item); err != nil {
			if applied > 0 {
				cs.items = cs.items[applied:]
				cs.selected = min(cs.selected, len(cs.items)-1)
				cs.cachedIdx = -1
				state.refresh()
			}
			state.message = err.Error()
			state.showToast(err.Error(), err.Error())
			state.invalidator.Invalidate()
			return
		}
		applied++
	}
	state.refresh()
	state.panels.recordChangesetStatus(cs.id, editproposal.StatusAccepted)
	cs.open = false
	cs.items = nil
	cs.cachedIdx = -1
	msg := fmt.Sprintf(state.local("已审阅并采纳 %d 个文件的变更（原版已备份至本地历史）", "Accepted changes across %d files (originals backed up)"), applied)
	state.message = msg
	state.showToast(msg, msg)
	state.invalidator.Invalidate()
}

func (state *model) onChangesetKey(event gfx.KeyEvent) (gfx.EventResult, bool) {
	cs := &state.panels.changeset
	if !cs.open || event.Release {
		return gfx.EventResult{}, false
	}
	switch event.Key {
	case gfx.KeyEscape:
		state.rejectAllChangeset()
		return gfx.EventResult{Handled: true, Repaint: true}, true
	case gfx.KeyUp, gfx.KeyDown:
		if len(cs.items) == 0 {
			return gfx.EventResult{Handled: true}, true
		}
		delta := 1
		if event.Key == gfx.KeyUp {
			delta = -1
		}
		cs.selected = (cs.selected + delta + len(cs.items)) % len(cs.items)
		cs.diffScroll = 0
		cs.cachedIdx = -1
		return gfx.EventResult{Handled: true, Repaint: true}, true
	}
	return gfx.EventResult{}, false
}

func (state *studioPanelsState) onChangesetScroll(event gfx.ScrollEvent) gfx.EventResult {
	cs := &state.changeset
	if !cs.open {
		return gfx.EventResult{}
	}
	pt := ui.Point{X: event.X, Y: event.Y}
	switch {
	case contains(cs.diffRect, pt) && cs.diffExtent > 0:
		next := max(0, min(cs.diffExtent, cs.diffScroll+event.StepY(20)))
		changed := next != cs.diffScroll
		cs.diffScroll = next
		return gfx.EventResult{Handled: true, Repaint: changed}
	case contains(cs.listRect, pt) && cs.listExtent > 0:
		next := max(0, min(cs.listExtent, cs.listScroll+event.StepY(44)))
		changed := next != cs.listScroll
		cs.listScroll = next
		return gfx.EventResult{Handled: true, Repaint: changed}
	}
	return gfx.EventResult{Handled: true}
}

func (state *model) paintChangesetModal(canvas *gfx.Canvas, palette colors, viewport ui.Rect) {
	cs := &state.panels.changeset
	if !cs.open || len(cs.items) == 0 {
		cs.listRect, cs.diffRect = ui.Rect{}, ui.Rect{}
		return
	}
	local := state.local
	canvas.PushLayer(layerChangesetModal)
	canvas.PushFocusScope(changesetScope)
	defer func() {
		canvas.SetEscapeTarget(changesetCloseID)
		canvas.TrapFocus(changesetScope)
		canvas.PopFocusScope()
		canvas.PopLayer()
	}()

	panelW := min(float32(840), max(480, viewport.Width-48))
	panelH := min(float32(540), max(360, viewport.Height-48))
	panel, clickedBackdrop := paintModalSurface(canvas, palette, viewport, changesetBackdropID, local("关闭变更集审阅窗口", "Close changeset review"), false, panelW, panelH, palette.elevated)
	_ = clickedBackdrop

	headerH := float32(52)
	heading := fmt.Sprintf(local("多文档变更集审阅 (%d 个文件)", "Review Multi-File Changeset (%d files)"), len(cs.items))
	if cs.title != "" {
		heading = cs.title + fmt.Sprintf(" (%d)", len(cs.items))
	}
	canvas.Label(ellipsizeWeight(canvas, heading, panel.Width-68, palette.textSize(15), gfx.WeightSemibold), ui.Rect{
		X: panel.X + 20, Y: panel.Y + 14, Width: panel.Width - 68, Height: 24,
	}, gfx.TextStyle{Size: palette.textSize(15), Weight: gfx.WeightSemibold, Color: palette.ink})
	iconButton(canvas, changesetCloseID, icons.X, "", local("拒绝并关闭", "Reject and close"), ui.Rect{
		X: panel.Right() - 40, Y: panel.Y + 13, Width: 26, Height: 26,
	}, false, false, palette, state.rejectAllChangeset)
	canvas.Fill(ui.Rect{X: panel.X, Y: panel.Y + headerH, Width: panel.Width, Height: 1}, palette.border)

	footerH := float32(56)
	bodyTop := panel.Y + headerH + 1
	bodyH := max(0, panel.Height-headerH-footerH-2)
	listW := min(float32(236), panel.Width*0.32)

	cs.listRect = ui.Rect{X: panel.X + 8, Y: bodyTop + 8, Width: listW - 16, Height: max(0, bodyH-16)}
	const rowH = float32(48)
	totalListH := float32(len(cs.items)) * rowH
	cs.listExtent = max(0, totalListH-cs.listRect.Height)
	cs.listScroll = min(cs.listScroll, cs.listExtent)
	canvas.Clip(cs.listRect)
	startRow := max(0, int(cs.listScroll/rowH))
	for i := startRow; i < len(cs.items); i++ {
		item := cs.items[i]
		ry := cs.listRect.Y + float32(i)*rowH - cs.listScroll
		if ry+rowH < cs.listRect.Y {
			continue
		}
		if ry > cs.listRect.Bottom() {
			break
		}
		row := ui.Rect{X: cs.listRect.X, Y: ry, Width: cs.listRect.Width, Height: rowH - 2}
		id := changesetRowIDs.At(i)
		if i == cs.selected {
			canvas.Rounded(row, radiusMD, palette.selected)
		} else if canvas.Hovered() == id {
			canvas.Rounded(row, radiusMD, palette.hover)
		}
		canvas.Label(ellipsizeWeight(canvas, item.RelSlash, row.Width-16, palette.textSize(12), gfx.WeightMedium), ui.Rect{
			X: row.X + 8, Y: row.Y + 5, Width: row.Width - 16, Height: 18,
		}, gfx.TextStyle{Size: palette.textSize(12), Weight: gfx.WeightMedium, Color: palette.ink})
		kindBadge := local("~ 修改文档", "~ Modify")
		if item.OriginalText == "" && item.CreateIfMissing {
			kindBadge = local("+ 新建文档", "+ Create")
		} else if item.fromOpenTab {
			kindBadge = local("~ 修改文档", "~ Modify") + " · " + local("未保存", "Unsaved")
		}
		canvas.Label(kindBadge, ui.Rect{X: row.X + 8, Y: row.Y + 24, Width: row.Width - 16, Height: 16}, gfx.TextStyle{
			Size: palette.textSize(10.5), Color: palette.muted,
		})
		canvas.HitWithOptions(id, row, item.RelSlash, gfx.HitOptions{Role: gfx.RoleButton, Selected: i == cs.selected})
		if canvas.Clicked(id) {
			cs.selected = i
			cs.diffScroll = 0
			cs.cachedIdx = -1
		}
	}
	canvas.Unclip()
	canvas.Fill(ui.Rect{X: panel.X + listW, Y: bodyTop, Width: 1, Height: bodyH}, palette.border)

	cs.selected = min(cs.selected, len(cs.items)-1)
	active := cs.items[cs.selected]
	if cs.cachedIdx != cs.selected {
		cs.cachedDiff = historydiff.DiffLines(
			strings.TrimPrefix(active.OriginalText, "\xef\xbb\xbf"),
			strings.TrimPrefix(active.ProposedText, "\xef\xbb\xbf"),
		)
		cs.cachedIdx = cs.selected
	}
	diffHeader := ui.Rect{X: panel.X + listW + 16, Y: bodyTop + 8, Width: max(0, panel.Width-listW-32), Height: 22}
	legend := fmt.Sprintf(local("文件：%s   （− 原文  /  + 提议修改，采纳前自动备份本地历史）", "File: %s   (− Original  /  + Proposed)"), active.RelSlash)
	canvas.Label(ellipsize(canvas, legend, diffHeader.Width, palette.textSize(11)), diffHeader, gfx.TextStyle{
		Size: palette.textSize(11), Weight: gfx.WeightMedium, Color: palette.inkSecondary,
	})

	cs.diffRect = ui.Rect{X: panel.X + listW + 12, Y: bodyTop + 34, Width: max(0, panel.Width-listW-24), Height: max(0, bodyH-42)}
	const lineH = float32(20)
	totalDiffH := float32(max(1, len(cs.cachedDiff.Lines))) * lineH
	cs.diffExtent = max(0, totalDiffH-cs.diffRect.Height)
	cs.diffScroll = min(cs.diffScroll, cs.diffExtent)
	canvas.Rounded(cs.diffRect, radiusMD, palette.bar)
	canvas.Clip(cs.diffRect)
	startLine := max(0, int(cs.diffScroll/lineH))
	for idx := startLine; idx < len(cs.cachedDiff.Lines); idx++ {
		dl := cs.cachedDiff.Lines[idx]
		ly := cs.diffRect.Y + float32(idx)*lineH - cs.diffScroll
		if ly+lineH < cs.diffRect.Y {
			continue
		}
		if ly > cs.diffRect.Bottom() {
			break
		}
		lRect := ui.Rect{X: cs.diffRect.X + 4, Y: ly, Width: cs.diffRect.Width - 8, Height: lineH}
		prefix := "  "
		fg := palette.inkSecondary
		switch dl.Kind {
		case historydiff.Added:
			prefix = "+ "
			fg = palette.success
			canvas.Fill(lRect, palette.successBg)
		case historydiff.Removed:
			prefix = "− "
			fg = palette.danger
			canvas.Fill(lRect, palette.dangerBg)
		}
		canvas.Label(ellipsize(canvas, prefix+dl.Text, lRect.Width-8, palette.textSize(11.5)), ui.Rect{
			X: lRect.X + 6, Y: lRect.Y + 1, Width: lRect.Width - 12, Height: lineH - 2,
		}, gfx.TextStyle{Size: palette.textSize(11.5), Mono: true, Color: fg})
	}
	canvas.Unclip()

	footerY := panel.Bottom() - footerH
	canvas.Fill(ui.Rect{X: panel.X, Y: footerY, Width: panel.Width, Height: 1}, palette.border)
	btnY := footerY + (footerH-32)/2

	paintStyledButton(canvas, changesetRejectAllID, local("全部拒绝", "Reject All"), local("拒绝整批变更，不修改任何文件", "Reject all changes"), gfx.Icon{}, ui.Rect{
		X: panel.Right() - 348, Y: btnY, Width: 96, Height: 32,
	}, btnSecondary, false, false, palette, state.rejectAllChangeset)
	paintStyledButton(canvas, changesetAcceptOneID, local("采纳此文件", "Accept File"), local("仅采纳当前选中文件的修改", "Accept selected file"), gfx.Icon{}, ui.Rect{
		X: panel.Right() - 244, Y: btnY, Width: 104, Height: 32,
	}, btnSecondary, false, false, palette, state.acceptSelectedChangesetItem)
	acceptAllLabel := fmt.Sprintf(local("全部采纳 (%d)", "Accept All (%d)"), len(cs.items))
	paintStyledButton(canvas, changesetAcceptAllID, acceptAllLabel, local("采纳整批文件变更并自动创建历史快照", "Accept all files with automatic history snapshot"), gfx.Icon{}, ui.Rect{
		X: panel.Right() - 132, Y: btnY, Width: 112, Height: 32,
	}, btnPrimary, false, false, palette, state.acceptAllChangeset)
}

// Reject symlink components before reading open buffers or creating parents.
func changesetSafePath(root *os.Root, relative string) error {
	if !filepath.IsLocal(relative) {
		return os.ErrPermission
	}
	path := "."
	for _, component := range strings.Split(filepath.ToSlash(relative), "/") {
		path = filepath.Join(path, component)
		info, err := root.Lstat(path)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return os.ErrPermission
		}
	}
	return nil
}
