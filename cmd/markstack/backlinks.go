package main

import (
	"context"
	"crypto/sha256"
	"fmt"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"markstack/internal/icons"
	"markstack/internal/workspace"
)

type panelScanResult[Data any] struct {
	data Data
	err  error
}

type panelScan[Data any] struct {
	cancel context.CancelFunc
	ready  <-chan panelScanResult[Data]
}

func (scan *panelScan[Data]) stop() {
	if scan.cancel != nil {
		scan.cancel()
	}
	scan.cancel, scan.ready = nil, nil
}

func (scan *panelScan[Data]) start(invalidate func(), work func(context.Context) (Data, error)) {
	scan.stop()
	ctx, cancel := context.WithCancel(context.Background())
	ready := make(chan panelScanResult[Data], 1)
	scan.cancel, scan.ready = cancel, ready
	go func() {
		data, err := work(ctx)
		if ctx.Err() == nil {
			ready <- panelScanResult[Data]{data, err}
			invalidate()
		}
	}()
}

func (scan *panelScan[Data]) receive() (panelScanResult[Data], bool) {
	select {
	case result := <-scan.ready:
		scan.stop()
		return result, true
	default:
		return panelScanResult[Data]{}, false
	}
}

var (
	outlineTabID       = controlTree.ID(page, "outline-tab")
	backlinksTabID     = controlTree.ID(page, "backlinks-tab")
	backlinksRefreshID = controlTree.ID(page, "backlinks-refresh")
	backlinkRows       = controlTree.Sub(page, controlTree.Name("backlink-rows"))
	unlinkedButtons    = controlTree.Sub(page, controlTree.Name("unlinked-link"))
)

type backlinksData struct {
	rows               []workspace.Backlink
	unlinked           []workspace.UnlinkedMention
	incomplete         bool
	unlinkedIncomplete bool
}

type backlinksPanel struct {
	selected     bool
	root         string
	target       string
	scan         panelScan[backlinksData]
	data         backlinksData
	err          error
	rows         ui.Rect
	scroll       float32
	vaultSnapSeq uint64
	activePath   string
	activeDocID  int
	activeRev    uint64
}

const backlinkRowHeight = 46

func (state *model) syncBacklinks() {
	panel := &state.panels.backlinks
	current := state.session.Current()
	root, target := state.session.Root, ""
	if state.panes.Outline && panel.selected && !state.aiChat.selected && root != "" && current != nil && current.Kind == workspace.MarkdownKind && current.Path != "" {
		if relative, err := filepath.Rel(root, current.SavedLocation()); err == nil && filepath.IsLocal(relative) {
			target = current.SavedLocation()
		}
	}
	if target == "" {
		root = ""
	}
	activePath, activeDocID, activeRev := "", 0, uint64(0)
	if target != "" && current != nil && current.Editor != nil {
		activePath = current.SavedLocation()
		activeDocID = current.ID
		activeRev = current.Editor.TrackEdits()
	}
	daemon := workspace.PeekVaultDaemon(root)
	snapSeq := uint64(0)
	if daemon != nil {
		snapSeq = daemon.SnapshotSeq()
	}
	if root == panel.root && target == panel.target && panel.vaultSnapSeq == snapSeq &&
		panel.activePath == activePath && panel.activeDocID == activeDocID && panel.activeRev == activeRev {
		return
	}
	panel.scan.stop()
	panel.root, panel.target, panel.vaultSnapSeq = root, target, snapSeq
	panel.activePath, panel.activeDocID, panel.activeRev = activePath, activeDocID, activeRev
	panel.data, panel.err, panel.scroll = backlinksData{}, nil, 0
	if target != "" {
		activeContent := ""
		if current != nil {
			activeContent = current.Text()
		}
		scanActivePath, scanActiveContent := activePath, activeContent
		panel.scan.start(state.invalidator.Invalidate, func(ctx context.Context) (backlinksData, error) {
			var rows []workspace.Backlink
			var unlinked []workspace.UnlinkedMention
			var incomplete, unlinkedInc bool
			var err error
			useSnapshot := false
			if daemon != nil {
				if snap := daemon.Snapshot(); snap != nil && snap.Ready && !snap.ScanIncomplete {
					useSnapshot = true
				}
			}
			if useSnapshot {
				rows, incomplete, err = daemon.SidebarBacklinks(ctx, target, scanActivePath, scanActiveContent)
				if err == nil {
					unlinked, unlinkedInc, _ = daemon.SidebarUnlinked(ctx, target, scanActivePath, scanActiveContent)
				}
			} else {
				rows, incomplete, err = workspace.Backlinks(ctx, root, target)
				if err == nil {
					unlinked, unlinkedInc, _ = workspace.UnlinkedMentions(ctx, root, target)
				}
			}
			return backlinksData{rows: rows, unlinked: unlinked, incomplete: incomplete, unlinkedIncomplete: unlinkedInc}, err
		})
	}
}

func (state *model) refreshBacklinks() {
	state.panels.backlinks.target = ""
	state.panels.vaultGraph.localTarget = ""
	state.syncBacklinks()
	state.invalidator.Invalidate()
}

func (state *model) drainBacklinks() {
	state.syncBacklinks()
	if result, ready := state.panels.backlinks.scan.receive(); ready {
		state.panels.backlinks.data, state.panels.backlinks.err = result.data, result.err
	}
}

func (state *model) paintRightPane(canvas *gfx.Canvas, theme ui.Theme, palette colors, bounds ui.Rect) {
	canvas.Fill(bounds, palette.sidebar)
	canvas.Fill(ui.Rect{X: bounds.X, Y: bounds.Y, Width: 1, Height: bounds.Height}, palette.border)
	selected := "outline"
	if state.aiChat.selected {
		selected = "ai"
	} else if state.panels.backlinks.selected {
		selected = "backlinks"
	} else if state.tags.selected {
		selected = "tags"
	}
	paintSegmentedControl(canvas, ui.Rect{X: bounds.X + 4, Y: bounds.Y + 6, Width: bounds.Width - 8, Height: 28}, selected, []settingOption{
		{outlineTabID, "outline", state.local("大纲", "TOC"), state.local("大纲", "Outline")},
		{backlinksTabID, "backlinks", state.local("反链", "Links"), "反向链接 / Backlinks"},
		{tagsTabID, "tags", state.local("标签", "Tags"), "标签 / Tags"},
		{aiChatTabID, "ai", "AI", state.local("AI 助手", "AI Assistant")},
	}, true, palette, state.aiCtrl().selectRightPane)
	if state.aiChat.selected {
		state.aiCtrl().paintAIChat(canvas, palette, bounds)
		return
	}
	if state.panels.backlinks.selected {
		state.paintBacklinks(canvas, palette, bounds)
		return
	}
	if state.tags.selected {
		state.paintTagsPane(canvas, palette, bounds)
		return
	}
	state.paintOutline(canvas, theme, palette, bounds)
}

func (state *model) paintBacklinks(canvas *gfx.Canvas, palette colors, bounds ui.Rect) {
	panel := &state.panels.backlinks
	status := fmt.Sprintf(state.local("%d 处引用 · %d 处未链接", "%d linked · %d unlinked"), len(panel.data.rows), len(panel.data.unlinked))
	if len(panel.data.unlinked) == 0 {
		status = fmt.Sprintf(state.local("%d 处引用", "%d linked"), len(panel.data.rows))
	}
	switch {
	case panel.target == "":
		status = state.local("请打开工作区内的 Markdown 文档", "Open a workspace Markdown file")
	case panel.scan.ready != nil:
		status = state.local("正在扫描…", "Scanning…")
	case panel.err != nil:
		status = state.local("扫描失败：", "Scan failed: ") + panel.err.Error()
	case panel.data.incomplete || panel.data.unlinkedIncomplete:
		status += state.local(" · 结果不完整", " · Incomplete")
	}
	header := ui.Rect{X: bounds.X + 10, Y: bounds.Y + 37, Width: bounds.Width - 20, Height: 26}
	if panel.target != "" {
		header.Width -= 28
		iconButton(canvas, backlinksRefreshID, icons.RefreshCw, "", state.local("刷新反向链接", "Refresh backlinks"), ui.Rect{X: header.X + header.Width + 4, Y: header.Y + 1, Width: 24, Height: 24}, false, false, palette, state.refreshBacklinks)
	}
	canvas.Label(ellipsize(canvas, status, header.Width, 11), header, gfx.TextStyle{Size: 11, Color: palette.muted})
	listTop := bounds.Y + 67
	if state.session.Root != "" && state.labEnabled(labGraph) {
		bar := ui.Rect{X: bounds.X + 10, Y: bounds.Y + 64, Width: bounds.Width - 20, Height: 24}
		globalW := float32(48)
		globalRect := ui.Rect{X: bar.Right() - globalW, Y: bar.Y + 1, Width: globalW, Height: 22}
		button(canvas, backlinksGlobalGraphID, state.local("全库", "Vault"), globalRect, false, palette, state.openVaultGraphModal)
		modeSegW := max(80, min(float32(118), globalRect.X-bar.X-6))
		modeVal := "list"
		if state.panels.vaultGraph.localMode {
			modeVal = "graph"
		}
		paintSegmentedControl(canvas, ui.Rect{X: bar.X, Y: bar.Y, Width: modeSegW, Height: 24}, modeVal, []settingOption{
			{backlinksListModeID, "list", state.local("列表", "List"), state.local("反向链接列表", "Backlinks list")},
			{backlinksGraphModeID, "graph", state.local("图谱", "Graph"), state.local("局部关系图谱", "Local graph")},
		}, true, palette, func(v string) {
			state.panels.vaultGraph.localMode = v == "graph"
		})
		listTop = bounds.Y + 92
	}
	panel.rows = ui.Rect{X: bounds.X + 7, Y: listTop, Width: bounds.Width - 14, Height: max(0, bounds.Bottom()-listTop)}
	if state.panels.vaultGraph.localMode && state.session.Root != "" && state.labEnabled(labGraph) {
		state.paintLocalGraphPane(canvas, palette, panel.rows)
		return
	}
	const sectionHeaderH = 26
	totalH := float32(len(panel.data.rows) * backlinkRowHeight)
	if len(panel.data.unlinked) > 0 {
		totalH += sectionHeaderH + float32(len(panel.data.unlinked)*backlinkRowHeight)
	}
	panel.scroll = max(0, min(panel.scroll, max(0, totalH-panel.rows.Height)))
	canvas.Clip(panel.rows)
	defer canvas.Unclip()
	y := panel.rows.Y - panel.scroll
	for index, link := range panel.data.rows {
		row := ui.Rect{X: panel.rows.X, Y: y, Width: panel.rows.Width, Height: backlinkRowHeight}
		y += backlinkRowHeight
		if row.Y >= panel.rows.Y+panel.rows.Height {
			break
		}
		if row.Y+row.Height <= panel.rows.Y {
			continue
		}
		id := backlinkRows.At(index)
		if canvas.Hovered() == id || canvas.FocusVisible() == id {
			canvas.Rounded(row, radiusSM, palette.hover)
		}
		label := fmt.Sprintf("%s:%d", link.Relative, link.Line)
		location := ui.Rect{X: row.X + 8, Y: row.Y + 3, Width: row.Width - 16, Height: 20}
		contextRect := location
		contextRect.Y += 19
		canvas.Label(ellipsizeWeight(canvas, label, location.Width, palette.textSize(12), gfx.WeightMedium), location, gfx.TextStyle{Size: palette.textSize(12), Weight: gfx.WeightMedium, Color: palette.ink})
		canvas.Label(ellipsize(canvas, link.Context, contextRect.Width, palette.textSize(11)), contextRect, gfx.TextStyle{Size: palette.textSize(11), Color: palette.muted})
		canvas.HitWithOptions(id, row, label, gfx.HitOptions{Role: gfx.RoleButton, Hint: link.Context})
		if canvas.Clicked(id) {
			state.openBacklink(link)
			return
		}
	}
	if len(panel.data.unlinked) > 0 {
		if y+sectionHeaderH > panel.rows.Y && y < panel.rows.Y+panel.rows.Height {
			if len(panel.data.rows) > 0 {
				canvas.Fill(ui.Rect{X: panel.rows.X + 8, Y: y + 1, Width: panel.rows.Width - 16, Height: 1}, palette.border)
			}
			canvas.Label(state.local("未链接提及", "Unlinked Mentions"), ui.Rect{X: panel.rows.X + 8, Y: y + 5, Width: panel.rows.Width - 16, Height: 18}, gfx.TextStyle{Size: 11, Weight: gfx.WeightSemibold, Color: palette.inkSecondary})
		}
		y += sectionHeaderH
		for index, mention := range panel.data.unlinked {
			row := ui.Rect{X: panel.rows.X, Y: y, Width: panel.rows.Width, Height: backlinkRowHeight}
			y += backlinkRowHeight
			if row.Y >= panel.rows.Y+panel.rows.Height {
				break
			}
			if row.Y+row.Height <= panel.rows.Y {
				continue
			}
			btnW := float32(42)
			textW := max(0, row.Width-btnW-16)
			noteTitle := strings.TrimSuffix(mention.Relative, ".md")
			label := fmt.Sprintf("%s · L%d", noteTitle, mention.Line)
			location := ui.Rect{X: row.X + 8, Y: row.Y + 3, Width: textW, Height: 20}
			ctxRect := ui.Rect{X: row.X + 8, Y: row.Y + 22, Width: textW, Height: 20}
			canvas.Label(ellipsizeWeight(canvas, label, textW, palette.textSize(12), gfx.WeightMedium), location, gfx.TextStyle{Size: palette.textSize(12), Weight: gfx.WeightMedium, Color: palette.ink})
			canvas.Label(ellipsize(canvas, mention.Context, textW, palette.textSize(11)), ctxRect, gfx.TextStyle{Size: palette.textSize(11), Color: palette.muted})
			btnRect := ui.Rect{X: row.X + row.Width - btnW - 4, Y: row.Y + (row.Height-22)/2, Width: btnW, Height: 22}
			mCopy := mention
			button(canvas, unlinkedButtons.At(index), state.local("链接", "Link"), btnRect, false, palette, func() {
				state.linkUnlinkedMention(mCopy)
			})
		}
	}
}

func (state *model) linkUnlinkedMention(mention workspace.UnlinkedMention) {
	if state.session.Root == "" || state.panels.backlinks.target == "" {
		return
	}
	targetFull := filepath.Join(state.session.Root, filepath.FromSlash(mention.Relative))
	for _, doc := range state.session.Tabs {
		if doc.SavedLocation() == targetFull && doc.Dirty() {
			state.message = state.local("引用文档有未保存修改，请先保存后再转链", "Source note has unsaved edits; save before linking")
			return
		}
	}
	if _, err := workspace.ConvertMentionToLink(state.session.Root, state.panels.backlinks.target, mention); err != nil {
		state.message = state.local("转换链接失败：", "Could not create link: ") + err.Error()
		return
	}
	msg := state.local("已将提及转为双向链接", "Converted mention to Markdown link")
	state.message = msg
	state.showToast(msg, msg)
	state.refreshBacklinks()
}

func (state *model) openBacklink(link workspace.Backlink) {
	if !state.prepareDocumentNavigation() {
		return
	}
	state.recordNavPoint()
	root := state.session.Root
	relative := filepath.FromSlash(link.Relative)
	snapshot, err := workspace.LoadWorkspaceMarkdown(root, relative)
	if err != nil || sha256.Sum256(snapshot.Bytes) != link.Fingerprint {
		state.message = state.local("反向链接已变化，请刷新", "Backlinks changed; please refresh")
		return
	}
	for _, document := range state.session.Tabs {
		if document.SavedLocation() == snapshot.Location() && (document.Dirty() || !document.MatchesSavedRevision(snapshot)) {
			state.message = state.local("引用文档有未保存或外部修改，无法定位到旧行号", "Target file has unsaved or external edits; cannot jump to stale line")
			return
		}
	}
	document, err := state.session.OpenWorkspaceMarkdown(relative)
	if err != nil || !document.MatchesSavedRevision(snapshot) || link.ByteOffset < 0 || link.ByteOffset >= len(document.Text()) {
		state.message = state.local("反向链接已变化，请刷新", "Backlinks changed; please refresh")
		return
	}
	state.resetDocumentView()
	state.viewport.PendingSourceAnchor = utf8.RuneCountInString(document.Text()[:link.ByteOffset])
	document.Editor.MoveTo(state.viewport.PendingSourceAnchor, false)
	if state.mode == renderedMode || state.mode == readMode || state.mode == splitMode {
		state.focusMarkdownSource(link.ByteOffset, link.ByteOffset, state.mode == renderedMode)

		if state.mode == renderedMode {
			if !state.rich.active && !state.codeBlock.active && !state.table.active {
				state.focusRequest = renderedModeID
			}
		} else if state.mode == readMode {
			state.focusRequest = readModeID
		} else {
			state.deferEditingFocus()
		}
	} else {
		state.deferEditingFocus()
	}
	state.recordRecentFiles([]string{document.Path})
	state.invalidator.Invalidate()
}
