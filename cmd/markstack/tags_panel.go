package main

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"

	"markstack/cmd/markstack/vivaapp"

	"markstack/internal/icons"
	"markstack/internal/workspace"
)

var (
	tagsTabID          = controlTree.ID(page, "tags-tab")
	tagsFilterID       = controlTree.ID(page, "tags-filter")
	tagsRefreshID      = controlTree.ID(page, "tags-refresh")
	tagsBackAllID      = controlTree.ID(page, "tags-back-all")
	tagsRenameOpenID   = controlTree.ID(page, "tags-rename-open")
	tagsRenameInputID  = controlTree.ID(page, "tags-rename-input")
	tagsRenameApplyID  = controlTree.ID(page, "tags-rename-apply")
	tagsRenameCancelID = controlTree.ID(page, "tags-rename-cancel")
	tagRows            = controlTree.Sub(page, controlTree.Name("tag-rows"))
	tagFileRows        = controlTree.Sub(page, controlTree.Name("tag-file-rows"))
)

type tagsData struct {
	tags       []workspace.TagSummary
	incomplete bool
	query      string
	matched    []int
}

type tagsPanel struct {
	selected     bool
	root         string
	activeTag    string
	renaming     bool
	renameEditor *text.Editor
	renameInput  vivaapp.TextInput
	filterInput  vivaapp.TextInput
	renameRect   ui.Rect
	scan         panelScan[tagsData]
	data         tagsData
	err          error
	rows         ui.Rect
	scroll       float32
	vaultSnapSeq uint64
	activePath   string
	activeDocID  int
	activeRev    uint64
}

func (panel *tagsPanel) ensureRenameEditor() *text.Editor {
	if panel.renameEditor == nil {
		panel.renameEditor = text.NewEditor("")
	}
	return panel.renameEditor
}

const tagRowHeight = 36

func (state *model) syncTags() {
	panel := &state.tags
	root := ""
	if state.panes.Outline && panel.selected && !state.aiChat.selected && !state.panels.backlinks.selected && state.session.Root != "" {
		root = state.session.Root
	}
	current := state.session.Current()
	activePath, activeDocID, activeRev := "", 0, uint64(0)
	if root != "" && current != nil && current.Kind == workspace.MarkdownKind && current.Path != "" && current.Editor != nil {
		if relative, err := filepath.Rel(root, current.SavedLocation()); err == nil && filepath.IsLocal(relative) {
			activePath = current.SavedLocation()
			activeDocID = current.ID
			activeRev = current.Editor.TrackEdits()
		}
	}
	daemon := workspace.PeekVaultDaemon(root)
	snapSeq := uint64(0)
	if daemon != nil {
		snapSeq = daemon.SnapshotSeq()
	}
	if root == panel.root && panel.vaultSnapSeq == snapSeq &&
		panel.activePath == activePath && panel.activeDocID == activeDocID && panel.activeRev == activeRev {
		return
	}
	sameRoot := root == panel.root
	panel.scan.stop()
	panel.root, panel.vaultSnapSeq = root, snapSeq
	panel.activePath, panel.activeDocID, panel.activeRev = activePath, activeDocID, activeRev
	if !sameRoot {
		panel.filterInput.Editor = nil
		panel.activeTag = ""
		panel.renaming = false
		panel.data, panel.err, panel.scroll = tagsData{}, nil, 0
	} else {
		panel.err = nil
	}
	if root != "" {
		activeContent := ""
		if current != nil {
			activeContent = current.Text()
		}
		scanActivePath, scanActiveContent := activePath, activeContent
		panel.scan.start(state.invalidator.Invalidate, func(ctx context.Context) (tagsData, error) {
			useSnapshot := false
			if daemon != nil {
				if snap := daemon.Snapshot(); snap != nil && snap.Ready && !snap.ScanIncomplete {
					useSnapshot = true
				}
			}
			if useSnapshot {
				tags, incomplete, err := daemon.SidebarTags(ctx, scanActivePath, scanActiveContent)
				return tagsData{tags: tags, incomplete: incomplete}, err
			}
			tags, incomplete, err := workspace.ScanTags(ctx, root)
			return tagsData{tags: tags, incomplete: incomplete}, err
		})
	}
}

func (state *model) refreshTags() {
	activeTag := state.tags.activeTag
	state.tags.root = ""
	state.syncTags()
	state.tags.activeTag = activeTag
	state.invalidator.Invalidate()
}

func (state *model) drainTags() {
	state.syncTags()
	if result, ready := state.tags.scan.receive(); ready {
		state.tags.data, state.tags.err = result.data, result.err
	}
}

func (state *model) paintTagsPane(canvas *gfx.Canvas, palette colors, bounds ui.Rect) {
	panel := &state.tags
	local := state.local
	status := fmt.Sprintf(local("%d 个标签", "%d tags"), len(panel.data.tags))
	switch {
	case state.session.Root == "":
		status = local("请先打开工作区文件夹", "Open a workspace folder first")
	case panel.scan.ready != nil:
		status = local("正在扫描标签…", "Scanning tags…")
	case panel.err != nil:
		status = local("扫描失败：", "Scan failed: ") + panel.err.Error()
	case panel.data.incomplete:
		status += local(" · 结果不完整", " · incomplete")
	}

	var activeSummary *workspace.TagSummary
	if panel.activeTag != "" {
		for index := range panel.data.tags {
			if panel.data.tags[index].Name == panel.activeTag {
				activeSummary = &panel.data.tags[index]
				break
			}
		}
		if activeSummary == nil {
			panel.activeTag = ""
		}
	}

	header := ui.Rect{X: bounds.X + 10, Y: bounds.Y + 37, Width: bounds.Width - 20, Height: 26}
	if state.session.Root != "" {
		header.Width -= 28
		iconButton(canvas, tagsRefreshID, icons.RefreshCw, "", local("刷新标签", "Refresh tags"), ui.Rect{X: header.X + header.Width + 4, Y: header.Y + 1, Width: 24, Height: 24}, false, false, palette, state.refreshTags)
	}
	if activeSummary != nil {
		backSize := float32(24)
		iconButton(canvas, tagsBackAllID, icons.ArrowLeft, "", local("返回全部标签", "Back to all tags"), ui.Rect{X: header.X, Y: header.Y + 1, Width: backSize, Height: backSize}, false, false, palette, func() {
			panel.activeTag = ""
			panel.renaming = false
			panel.scroll = 0
		})
		renBtnW := float32(50)
		renBtnRect := ui.Rect{X: header.Right() - renBtnW, Y: header.Y + 2, Width: renBtnW, Height: 22}
		tagCopy := activeSummary.Name
		button(canvas, tagsRenameOpenID, local("重命名", "Rename"), renBtnRect, panel.renaming, palette, func() {
			panel.renaming = !panel.renaming
			if panel.renaming {
				panel.renameEditor = text.NewEditor(tagCopy)
				state.focusRequest = tagsRenameInputID
			}
		})
		titleRect := ui.Rect{X: header.X + backSize + 6, Y: header.Y, Width: max(0, renBtnRect.X-(header.X+backSize+10)), Height: header.Height}
		canvas.Label(ellipsizeWeight(canvas, "#"+activeSummary.Name, titleRect.Width, 12, gfx.WeightSemibold), titleRect, gfx.TextStyle{Size: 12, Weight: gfx.WeightSemibold, Color: palette.ink})
	} else {
		panel.renaming = false
		canvas.Label(ellipsize(canvas, status, header.Width, 11), header, gfx.TextStyle{Size: 11, Color: palette.muted})
	}

	rowsTop := bounds.Y + 67
	if activeSummary == nil && state.session.Root != "" && len(panel.data.tags) > 0 {
		if panel.filterInput.Editor == nil {
			panel.filterInput.Editor = text.NewEditor("")
		}
		ed := panel.filterInput.Editor
		theme, _ := state.look()
		theme.Metrics.FontSizeM = 12
		search := ui.Rect{X: bounds.X + 10, Y: rowsTop, Width: max(0, bounds.Width-20), Height: 26}
		focused := canvas.Focused() == tagsFilterID
		label := local("搜索", "Search")
		components.PaintInput(canvas, theme, search, components.InputSnapshot{ID: tagsFilterID, Label: local("标签", "Tags") + " · " + label, Placeholder: label, Value: ed.String(), Focused: focused, PlatformEditing: focused, ShowCaret: focused})
		rowsTop = search.Bottom() + 4
		query := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(ed.CommittedString()), "#"))
		if panel.data.query != query {
			panel.data.query, panel.scroll = query, 0
			panel.data.matched = panel.data.matched[:0]
			if query != "" {
				for i, tag := range panel.data.tags {
					if strings.Contains(strings.ToLower(tag.Name), query) || matchPinyin(tag.Name, query) {
						panel.data.matched = append(panel.data.matched, i)
					}
				}
			}
		}
	}
	if activeSummary != nil && panel.renaming {
		barY := bounds.Y + 65
		cancelRect := ui.Rect{X: bounds.Right() - 10 - 24, Y: barY, Width: 24, Height: 25}
		applyRect := ui.Rect{X: cancelRect.X - 4 - 46, Y: barY, Width: 46, Height: 25}
		iconButton(canvas, tagsRenameCancelID, icons.X, "", local("取消重命名", "Cancel rename"), cancelRect, false, false, palette, func() {
			panel.renaming = false
		})
		oldTag := activeSummary.Name
		ed := panel.ensureRenameEditor()
		button(canvas, tagsRenameApplyID, local("预览", "Diff"), applyRect, false, palette, func() {
			state.applyTagRenameToChangeset(oldTag, ed.String())
		})
		panel.renameRect = ui.Rect{X: bounds.X + 10, Y: barY, Width: max(50, applyRect.X-(bounds.X+10)-6), Height: 25}
		theme, _ := state.look()
		theme.Metrics.FontSizeM = 12
		val := ed.String()
		focused := canvas.Focused() == tagsRenameInputID
		components.PaintInput(canvas, theme, panel.renameRect, components.InputSnapshot{
			ID:              tagsRenameInputID,
			Label:           local("新标签名", "New tag name"),
			Value:           val,
			Placeholder:     local("输入新标签名…", "New tag…"),
			Focused:         focused,
			PlatformEditing: focused && val != "",
			ShowCaret:       focused && val == "",
		})
		rowsTop = bounds.Y + 95
	}

	panel.rows = ui.Rect{X: bounds.X + 7, Y: rowsTop, Width: bounds.Width - 14, Height: max(0, bounds.Bottom()-rowsTop)}
	if state.session.Root == "" || (panel.scan.ready == nil && len(panel.data.tags) == 0 && panel.err == nil) {
		empty := local("暂无 #tag 或 Frontmatter tags", "No #tags or frontmatter tags found")
		if state.session.Root == "" {
			empty = local("打开目录后可按 #标签 检索笔记", "Open a folder to browse notes by #tag")
		}
		canvas.Label(ellipsize(canvas, empty, panel.rows.Width-12, 11.5), ui.Rect{X: panel.rows.X + 6, Y: panel.rows.Y + 10, Width: panel.rows.Width - 12, Height: 22}, gfx.TextStyle{Size: 11.5, Color: palette.muted})
		return
	}

	canvas.Clip(panel.rows)
	defer canvas.Unclip()

	if activeSummary != nil {
		totalH := float32(len(activeSummary.Files) * tagRowHeight)
		panel.scroll = max(0, min(panel.scroll, max(0, totalH-panel.rows.Height)))
		for index, rel := range activeSummary.Files {
			row := ui.Rect{X: panel.rows.X, Y: panel.rows.Y + float32(index*tagRowHeight) - panel.scroll, Width: panel.rows.Width, Height: tagRowHeight}
			if row.Y >= panel.rows.Y+panel.rows.Height {
				break
			}
			if row.Y+row.Height <= panel.rows.Y {
				continue
			}
			id := tagFileRows.At(index)
			if canvas.Hovered() == id || canvas.FocusVisible() == id {
				canvas.Rounded(row, radiusSM, palette.hover)
			}
			canvas.DrawIcon(icons.FileText, ui.Rect{X: row.X + 8, Y: row.Y + (row.Height-13)/2, Width: 13, Height: 13}, palette.muted)
			canvas.Label(ellipsizeWeight(canvas, rel, row.Width-32, palette.textSize(12), gfx.WeightMedium), row.Inset(gfx.Insets{Left: 26, Right: 8}), gfx.TextStyle{Size: palette.textSize(12), Weight: gfx.WeightMedium, Color: palette.ink})
			canvas.HitWithOptions(id, row, rel, gfx.HitOptions{Role: gfx.RoleButton, Hint: rel})
			if canvas.Clicked(id) {
				relCopy := rel
				state.openTaggedFile(relCopy)
				break
			}
		}
		return
	}

	count := len(panel.data.tags)
	if panel.data.query != "" {
		count = len(panel.data.matched)
		if count == 0 {
			canvas.LabelCenter(local("无匹配结果", "No matches"), ui.Rect{X: panel.rows.X, Y: panel.rows.Y, Width: panel.rows.Width, Height: tagRowHeight}, gfx.TextStyle{Size: palette.textSize(12), Color: palette.muted})
		}
	}
	totalH := float32(count * tagRowHeight)
	panel.scroll = max(0, min(panel.scroll, max(0, totalH-panel.rows.Height)))
	for visible := int(panel.scroll / tagRowHeight); visible < count; visible++ {
		index := visible
		if panel.data.query != "" {
			index = panel.data.matched[visible]
		}
		tag := panel.data.tags[index]
		row := ui.Rect{X: panel.rows.X, Y: panel.rows.Y + float32(visible*tagRowHeight) - panel.scroll, Width: panel.rows.Width, Height: tagRowHeight}
		if row.Y >= panel.rows.Y+panel.rows.Height {
			break
		}
		if row.Y+row.Height <= panel.rows.Y {
			continue
		}
		id := tagRows.At(index)
		if canvas.Hovered() == id || canvas.FocusVisible() == id {
			canvas.Rounded(row, radiusSM, palette.hover)
		}
		countLabel := fmt.Sprintf("%d", len(tag.Files))
		countW := max(26, canvas.TextWidthWeight(countLabel, palette.textSize(11), gfx.WeightSemibold)+14)
		pillRect := ui.Rect{X: row.X + row.Width - countW - 8, Y: row.Y + (row.Height-20)/2, Width: countW, Height: 20}
		canvas.Rounded(pillRect, radiusPill, palette.bar)
		canvas.LabelCenter(countLabel, pillRect, gfx.TextStyle{Size: palette.textSize(11), Weight: gfx.WeightSemibold, Color: palette.inkSecondary})
		nameRect := ui.Rect{X: row.X + 8, Y: row.Y, Width: max(0, pillRect.X-(row.X+14)), Height: row.Height}
		canvas.Label(ellipsizeWeight(canvas, "#"+tag.Name, nameRect.Width, palette.textSize(12), gfx.WeightMedium), nameRect, gfx.TextStyle{Size: palette.textSize(12), Weight: gfx.WeightMedium, Color: palette.ink})
		canvas.HitWithOptions(id, row, "#"+tag.Name, gfx.HitOptions{Role: gfx.RoleButton, Hint: countLabel})
		if canvas.Clicked(id) {
			panel.activeTag = tag.Name
			panel.scroll = 0
			break
		}
	}
}

func (state *model) openTaggedFile(relative string) {
	if !state.prepareDocumentNavigation() {
		return
	}
	state.recordNavPoint()
	doc, err := state.session.OpenWorkspaceMarkdown(filepath.FromSlash(relative))
	if err != nil {
		state.message = state.local("无法打开文档：", "Couldn't open note: ") + err.Error()
		return
	}
	state.resetDocumentView()
	state.recordRecentFiles([]string{doc.Path})
	state.deferEditingFocus()
	state.invalidator.Invalidate()
}

func (state *model) applyTagRenameToChangeset(oldTag, newTag string) {
	if state.session.Root == "" {
		return
	}
	planned, err := workspace.PlanTagRename(state.session.Root, oldTag, newTag)
	if err != nil {
		state.message = err.Error()
		state.showToast(err.Error(), err.Error())
		return
	}
	if len(planned) == 0 {
		msg := state.local("没有需要修改的标签内容", "No matching tag changes needed")
		state.message = msg
		state.showToast(msg, msg)
		return
	}
	items := make([]changesetFileItem, len(planned))
	for i, p := range planned {
		items[i] = changesetFileItem{
			RelSlash:          p.RelSlash,
			AbsPath:           p.AbsPath,
			OriginalText:      strings.TrimPrefix(p.Original, "\xef\xbb\xbf"),
			ProposedText:      strings.TrimPrefix(p.Proposed, "\xef\xbb\xbf"),
			sourcePatches:     p.Patches,
			sourceFingerprint: p.Fingerprint,
		}
	}
	cleanNew := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(newTag), "#"))
	title := fmt.Sprintf(state.local("全库重命名标签 #%s → #%s", "Rename tag #%s → #%s"), oldTag, cleanNew)
	if cleanNew == "" {
		title = fmt.Sprintf(state.local("全库移除标签 #%s", "Remove tag #%s"), oldTag)
	}
	csID := fmt.Sprintf("tag-rename-%d", time.Now().UnixNano())
	if err := state.enqueueWorkspaceChangeset(csID, title, items); err != nil {
		state.message = err.Error()
		return
	}
	state.tags.renaming = false
	state.invalidator.Invalidate()
}
