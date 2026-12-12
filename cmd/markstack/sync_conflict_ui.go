package main

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"markstack/internal/historydiff"
	"markstack/internal/icons"
	"markstack/internal/session"
	"markstack/internal/syncbackup"
	"markstack/internal/workspace"
)

var (
	syncConflictOpenID         = controlTree.ID(page, "sync-conflict-open")
	syncConflictScope          = controlTree.ID(page, "sync-conflict-scope")
	syncConflictBackdropID     = controlTree.ID(page, "sync-conflict-backdrop")
	syncConflictCloseID        = controlTree.ID(page, "sync-conflict-close")
	syncConflictKeepLocalID    = controlTree.ID(page, "sync-conflict-keep-local")
	syncConflictAcceptRemoteID = controlTree.ID(page, "sync-conflict-accept-remote")
	syncConflictKeepBothID     = controlTree.ID(page, "sync-conflict-keep-both")
	syncConflictRows           = controlTree.Sub(page, controlTree.Name("sync-conflict-rows"))
)

type syncConflictModal struct {
	open       bool
	selected   int
	listScroll float32
	listExtent float32
	listRect   ui.Rect
	diffScroll float32
	diffExtent float32
	diffRect   ui.Rect
	cachedIdx  int
	cachedDiff historydiff.DiffResult
}

func sha256HexLocal(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func sameSyncDocumentLocation(a, b string) bool {
	return session.SameDocumentLocation(a, b)
}

func syncConflictText(raw []byte) string {
	if decoded, err := workspace.DecodeText(raw); err == nil {
		return decoded.Text
	}
	return strings.ToValidUTF8(string(raw), "\uFFFD")
}

func writeAtomicSyncConflictFile(root *os.Root, relDest string, data []byte) error {
	perm := os.FileMode(0o640)
	if info, err := root.Lstat(relDest); err == nil {
		if !info.Mode().IsRegular() {
			return workspace.ErrOutsideWorkspace
		}
		if p := info.Mode().Perm(); p != 0 {
			perm = p
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	var rnd [8]byte
	if _, err := rand.Read(rnd[:]); err != nil {
		return err
	}
	tmpName := ".markstack-sync-" + hex.EncodeToString(rnd[:])
	tmpRel := tmpName
	if dir := filepath.Dir(relDest); dir != "." {
		tmpRel = filepath.Join(dir, tmpName)
	}
	tmp, err := root.OpenFile(tmpRel, os.O_RDWR|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return err
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = root.Remove(tmpRel)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := root.Chmod(tmpRel, perm); err != nil {
		return err
	}
	if err := root.Rename(tmpRel, relDest); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func (state *syncState) appendSyncConflicts(incoming []syncbackup.ConflictRecord) {
	for _, item := range incoming {
		replaced := false
		for i := range state.conflicts {
			if state.conflicts[i].ArchivePath == item.ArchivePath {
				state.conflicts[i] = item
				replaced = true
				break
			}
		}
		if !replaced {
			state.conflicts = append(state.conflicts, item)
		}
	}
	state.conflictModal.cachedIdx = -1
}

func (c syncCoordinator) openConflicts() {
	state := c.state
	if len(state.sync.conflicts) == 0 {
		return
	}
	state.settingsOpen = false
	m := &state.sync.conflictModal
	m.open = true
	m.selected = min(m.selected, len(state.sync.conflicts)-1)
	m.diffScroll = 0
	m.cachedIdx = -1
	state.invalidator.Invalidate()
}

func (c syncCoordinator) closeConflicts() {
	state := c.state
	state.sync.conflictModal.open = false
	state.invalidator.Invalidate()
}

func (c syncCoordinator) resolveConflict(index int, mode string) {
	state := c.state
	if index < 0 || index >= len(state.sync.conflicts) {
		return
	}
	if state.sync.syncStateData.Baseline == nil {
		state.sync.syncStateData.Baseline = make(map[string]string)
	}
	failResolve := func(msg string) {
		state.message = msg
		state.sync.setSyncFeedback(msg, feedbackError)
		state.showToast(msg, msg)
		state.invalidator.Invalidate()
	}
	conflict := state.sync.conflicts[index]
	if state.session.Root != "" {
		root, err := os.OpenRoot(state.session.Root)
		if err != nil {
			failResolve(err.Error())
			return
		}
		wsClean := filepath.Clean(filepath.FromSlash(conflict.WorkspaceRel))
		cfClean := filepath.Clean(filepath.FromSlash(conflict.ConflictRel))
		switch mode {
		case "keep-local":
			if filepath.IsLocal(cfClean) {
				_ = root.Remove(cfClean)
				delete(state.sync.syncStateData.Baseline, "workspace/"+conflict.ConflictRel)
			}
		case "accept-remote":
			decoded, decodeErr := workspace.DecodeText(conflict.RemoteBytes)
			if decodeErr != nil {
				_ = root.Close()
				failResolve(decodeErr.Error())
				return
			}
			if !filepath.IsLocal(wsClean) {
				_ = root.Close()
				failResolve(workspace.ErrOutsideWorkspace.Error())
				return
			}
			if lstatInfo, lstatErr := root.Lstat(wsClean); (lstatErr != nil && !errors.Is(lstatErr, os.ErrNotExist)) || (lstatErr == nil && lstatInfo.Mode()&os.ModeSymlink != 0) {
				_ = root.Close()
				failResolve(workspace.ErrOutsideWorkspace.Error())
				return
			}
			fullDest := filepath.Join(state.session.Root, wsClean)
			diskSnap, diskSnapErr := workspace.LoadView(fullDest)
			openedDocuments := syncDocumentsAt(state, fullDest)
			for _, opened := range openedDocuments {
				raw, encodeErr := opened.doc.EncodeCurrent()
				sameAsDisk := diskSnapErr == nil && encodeErr == nil && bytes.Equal(raw, diskSnap.Bytes)
				if opened.state.session.Pending() != nil || opened.doc.Dirty() && !sameAsDisk || opened.state.documentComposing(opened.doc) || opened.doc.ReadOnly() || opened.state.hasCommittedProjectionFor(opened.doc) {
					_ = root.Close()
					failResolve(state.local(
						"该冲突文档在标签页中有未保存修改或处于只读/输入法组合状态，请先保存后再采用远端版本",
						"Save or finish editing the open tab before accepting the remote version",
					))
					return
				}
				if err := opened.doc.VerifyDisk(); err != nil && !sameAsDisk {
					_ = root.Close()
					failResolve(err.Error())
					return
				}
			}
			openTabIdx := -1
			for tabIdx, tab := range state.session.Tabs {
				if tab != nil && tab.Path != "" && sameSyncDocumentLocation(tab.Path, fullDest) {
					openTabIdx = tabIdx
					break
				}
			}
			if prev, readErr := root.ReadFile(wsClean); readErr == nil {
				_, _ = state.persistence.snapshots.RecordWithReason(fullDest, prev, session.SnapshotReasonBeforeRestore)
			}
			if openTabIdx >= 0 {
				tab := state.session.Tabs[openTabIdx]
				if diskSnapErr == nil && !diskSnap.Preview && tab.Editor.CommittedString() == diskSnap.Text && (tab.Dirty() || !tab.MatchesSavedRevision(diskSnap)) {
					_ = state.session.Reload(tab, diskSnap.Revision(), true)
				}
				var applyErr error
				if tab.Encoding() == decoded.Encoding && tab.HasBOM() == decoded.BOM {
					applyErr = tab.RestoreEncodedSnapshot(conflict.RemoteBytes)
					if applyErr == nil {
						applyErr = state.session.Save(openTabIdx, "")
					}
				} else {
					applyErr = writeAtomicSyncConflictFile(root, wsClean, conflict.RemoteBytes)
					if applyErr == nil {
						applyErr = state.session.ReloadSynced(tab, workspace.ReadDiskRevision(fullDest), true)
					}
				}
				if applyErr != nil {
					_ = root.Close()
					failResolve(applyErr.Error())
					return
				}
				if openTabIdx == state.session.Active {
					state.resetDocumentView()
				}
			} else {
				if dir := filepath.Dir(wsClean); dir != "." {
					if mkErr := root.MkdirAll(dir, 0o750); mkErr != nil {
						_ = root.Close()
						failResolve(mkErr.Error())
						return
					}
				}
				if wErr := writeAtomicSyncConflictFile(root, wsClean, conflict.RemoteBytes); wErr != nil {
					_ = root.Close()
					failResolve(wErr.Error())
					return
				}
			}
			revision := workspace.ReadDiskRevision(fullDest)
			for _, opened := range openedDocuments {
				if opened.state == state && openTabIdx >= 0 && opened.doc == state.session.Tabs[openTabIdx] {
					continue
				}
				if err := opened.state.session.ReloadSynced(opened.doc, revision, true); err != nil {
					_ = root.Close()
					failResolve(err.Error())
					return
				}
				delete(opened.state.persistence.autoSave.pending, opened.doc.ID)
				if opened.state.session.Current() == opened.doc {
					opened.state.resetDocumentView()
				}
				opened.state.syncDiskWatch()
				opened.state.invalidator.Invalidate()
			}
			if diskBytes, readErr := root.ReadFile(wsClean); readErr == nil {
				state.sync.syncStateData.Baseline[conflict.ArchivePath] = sha256HexLocal(diskBytes)
			} else {
				state.sync.syncStateData.Baseline[conflict.ArchivePath] = sha256HexLocal(conflict.RemoteBytes)
			}
			if filepath.IsLocal(cfClean) {
				_ = root.Remove(cfClean)
				delete(state.sync.syncStateData.Baseline, "workspace/"+conflict.ConflictRel)
			}
		case "keep-both":
			// Both files already exist safely on disk and in baseline.
		}
		_ = root.Close()
		state.refresh()
	}
	if state.sync.store != nil {
		_ = state.sync.store.SaveSyncState(state.sync.syncStateData)
	}
	state.sync.conflicts = append(state.sync.conflicts[:index], state.sync.conflicts[index+1:]...)
	m := &state.sync.conflictModal
	m.cachedIdx = -1
	m.diffScroll = 0
	if len(state.sync.conflicts) == 0 {
		m.open = false
		msg := state.local("全部同步冲突已解决", "All sync conflicts resolved")
		state.sync.setSyncFeedback(msg, feedbackSuccess)
		state.showToast(msg, msg)
	} else if m.selected >= len(state.sync.conflicts) {
		m.selected = len(state.sync.conflicts) - 1
	}
	c.scheduleAutoSync()
	state.invalidator.Invalidate()
}

func (state *syncState) onSyncConflictScroll(event gfx.ScrollEvent) gfx.EventResult {
	m := &state.conflictModal
	if !m.open {
		return gfx.EventResult{}
	}
	pt := ui.Point{X: event.X, Y: event.Y}
	switch {
	case contains(m.diffRect, pt) && m.diffExtent > 0:
		next := max(0, min(m.diffExtent, m.diffScroll+event.StepY(20)))
		changed := next != m.diffScroll
		m.diffScroll = next
		return gfx.EventResult{Handled: true, Repaint: changed}
	case contains(m.listRect, pt) && m.listExtent > 0:
		next := max(0, min(m.listExtent, m.listScroll+event.StepY(48)))
		changed := next != m.listScroll
		m.listScroll = next
		return gfx.EventResult{Handled: true, Repaint: changed}
	}
	return gfx.EventResult{Handled: true}
}

func (c syncCoordinator) onConflictKey(event gfx.KeyEvent) (gfx.EventResult, bool) {
	state := c.state
	m := &state.sync.conflictModal
	if !m.open || event.Release {
		return gfx.EventResult{}, false
	}
	switch event.Key {
	case gfx.KeyEscape:
		c.closeConflicts()
		return gfx.EventResult{Handled: true, Repaint: true}, true
	case gfx.KeyUp, gfx.KeyDown:
		if len(state.sync.conflicts) == 0 {
			return gfx.EventResult{Handled: true}, true
		}
		delta := 1
		if event.Key == gfx.KeyUp {
			delta = -1
		}
		m.selected = (m.selected + delta + len(state.sync.conflicts)) % len(state.sync.conflicts)
		m.diffScroll = 0
		m.cachedIdx = -1
		return gfx.EventResult{Handled: true, Repaint: true}, true
	}
	return gfx.EventResult{}, false
}

func (c syncCoordinator) paintConflictModal(canvas *gfx.Canvas, palette colors, viewport ui.Rect) {
	state := c.state
	m := &state.sync.conflictModal
	if !m.open || len(state.sync.conflicts) == 0 {
		m.listRect, m.diffRect = ui.Rect{}, ui.Rect{}
		return
	}
	local := state.local
	canvas.PushLayer(layerModal)
	canvas.PushFocusScope(syncConflictScope)
	defer func() {
		canvas.SetEscapeTarget(syncConflictCloseID)
		canvas.TrapFocus(syncConflictScope)
		canvas.PopFocusScope()
		canvas.PopLayer()
	}()

	panelW := min(float32(820), max(480, viewport.Width-48))
	panelH := min(float32(540), max(360, viewport.Height-48))
	panel, clickedBackdrop := paintModalSurface(canvas, palette, viewport, syncConflictBackdropID, local("关闭冲突合并窗口", "Close sync conflicts"), true, panelW, panelH, palette.elevated)
	if clickedBackdrop {
		c.closeConflicts()
		return
	}

	// Header
	headerH := float32(52)
	title := fmt.Sprintf(local("解决同步冲突 (%d)", "Resolve Sync Conflicts (%d)"), len(state.sync.conflicts))
	canvas.Label(title, ui.Rect{X: panel.X + 20, Y: panel.Y + 14, Width: panel.Width - 68, Height: 24}, gfx.TextStyle{
		Size: palette.textSize(15), Weight: gfx.WeightSemibold, Color: palette.ink,
	})
	iconButton(canvas, syncConflictCloseID, icons.X, "", local("关闭", "Close"), ui.Rect{
		X: panel.Right() - 40, Y: panel.Y + 13, Width: 26, Height: 26,
	}, false, false, palette, c.closeConflicts)
	canvas.Fill(ui.Rect{X: panel.X, Y: panel.Y + headerH, Width: panel.Width, Height: 1}, palette.border)

	footerH := float32(56)
	bodyTop := panel.Y + headerH + 1
	bodyH := max(0, panel.Height-headerH-footerH-2)
	listW := min(float32(236), panel.Width*0.32)

	// Left conflict list
	m.listRect = ui.Rect{X: panel.X + 8, Y: bodyTop + 8, Width: listW - 16, Height: max(0, bodyH-16)}
	const rowH = float32(50)
	totalListH := float32(len(state.sync.conflicts)) * rowH
	m.listExtent = max(0, totalListH-m.listRect.Height)
	m.listScroll = min(m.listScroll, m.listExtent)
	canvas.Clip(m.listRect)
	for i, c := range state.sync.conflicts {
		ry := m.listRect.Y + float32(i)*rowH - m.listScroll
		row := ui.Rect{X: m.listRect.X, Y: ry, Width: m.listRect.Width, Height: rowH - 2}
		id := syncConflictRows.At(i)
		if i == m.selected {
			canvas.Rounded(row, radiusMD, palette.selected)
		} else if canvas.Hovered() == id {
			canvas.Rounded(row, radiusMD, palette.hover)
		}
		canvas.Label(ellipsizeWeight(canvas, c.WorkspaceRel, row.Width-16, palette.textSize(12), gfx.WeightMedium), ui.Rect{
			X: row.X + 8, Y: row.Y + 6, Width: row.Width - 16, Height: 18,
		}, gfx.TextStyle{Size: palette.textSize(12), Weight: gfx.WeightMedium, Color: palette.ink})
		sub := fmt.Sprintf(local("来自 %s", "From %s"), c.RemoteDevice)
		canvas.Label(ellipsize(canvas, sub, row.Width-16, palette.textSize(10.5)), ui.Rect{
			X: row.X + 8, Y: row.Y + 25, Width: row.Width - 16, Height: 16,
		}, gfx.TextStyle{Size: palette.textSize(10.5), Color: palette.muted})
		canvas.HitWithOptions(id, row, c.WorkspaceRel, gfx.HitOptions{Role: gfx.RoleButton, Selected: i == m.selected})
		if canvas.Clicked(id) {
			m.selected = i
			m.diffScroll = 0
			m.cachedIdx = -1
		}
	}
	canvas.Unclip()
	canvas.Fill(ui.Rect{X: panel.X + listW, Y: bodyTop, Width: 1, Height: bodyH}, palette.border)

	// Right diff pane
	m.selected = min(m.selected, len(state.sync.conflicts)-1)
	active := state.sync.conflicts[m.selected]
	if m.cachedIdx != m.selected {
		m.cachedDiff = historydiff.DiffLines(syncConflictText(active.LocalBytes), syncConflictText(active.RemoteBytes))
		m.cachedIdx = m.selected
	}
	diffHeader := ui.Rect{X: panel.X + listW + 16, Y: bodyTop + 8, Width: max(0, panel.Width-listW-32), Height: 22}
	legend := fmt.Sprintf(local("− 本机保留 (%s)    + 远端副本 (%s)", "− Local (%s)    + Remote (%s)"), active.WorkspaceRel, active.ConflictRel)
	canvas.Label(ellipsize(canvas, legend, diffHeader.Width, palette.textSize(11)), diffHeader, gfx.TextStyle{
		Size: palette.textSize(11), Weight: gfx.WeightMedium, Color: palette.inkSecondary,
	})

	m.diffRect = ui.Rect{X: panel.X + listW + 12, Y: bodyTop + 34, Width: max(0, panel.Width-listW-24), Height: max(0, bodyH-42)}
	const lineH = float32(20)
	totalDiffH := float32(max(1, len(m.cachedDiff.Lines))) * lineH
	m.diffExtent = max(0, totalDiffH-m.diffRect.Height)
	m.diffScroll = min(m.diffScroll, m.diffExtent)
	canvas.Rounded(m.diffRect, radiusMD, palette.bar)
	canvas.Clip(m.diffRect)
	if len(m.cachedDiff.Lines) == 0 {
		canvas.LabelCenter(local("文本内容完全一致", "Identical content"), m.diffRect, gfx.TextStyle{Size: palette.textSize(12), Color: palette.muted})
	} else {
		for idx, dl := range m.cachedDiff.Lines {
			ly := m.diffRect.Y + float32(idx)*lineH - m.diffScroll
			if ly+lineH < m.diffRect.Y || ly > m.diffRect.Bottom() {
				continue
			}
			lRect := ui.Rect{X: m.diffRect.X + 4, Y: ly, Width: m.diffRect.Width - 8, Height: lineH}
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
	}
	canvas.Unclip()

	// Footer actions
	footerY := panel.Bottom() - footerH
	canvas.Fill(ui.Rect{X: panel.X, Y: footerY, Width: panel.Width, Height: 1}, palette.border)
	btnY := footerY + (footerH-32)/2
	paintStyledButton(canvas, syncConflictKeepBothID, local("同时保留两份", "Keep Both"), local("同时保留两份文档", "Keep both documents"), gfx.Icon{}, ui.Rect{
		X: panel.Right() - 344, Y: btnY, Width: 108, Height: 32,
	}, btnSecondary, false, false, palette, func() { c.resolveConflict(m.selected, "keep-both") })
	paintStyledButton(canvas, syncConflictAcceptRemoteID, local("采用远端版本", "Accept Remote"), local("采用远端版本（原版自动进本地历史）", "Accept remote version (backs up local to history)"), gfx.Icon{}, ui.Rect{
		X: panel.Right() - 228, Y: btnY, Width: 108, Height: 32,
	}, btnSecondary, false, false, palette, func() { c.resolveConflict(m.selected, "accept-remote") })
	paintStyledButton(canvas, syncConflictKeepLocalID, local("保留本机版本", "Keep Local"), local("保留本机版本并清理冲突副本", "Keep local version and remove conflict copy"), gfx.Icon{}, ui.Rect{
		X: panel.Right() - 112, Y: btnY, Width: 96, Height: 32,
	}, btnPrimary, false, false, palette, func() { c.resolveConflict(m.selected, "keep-local") })
}
