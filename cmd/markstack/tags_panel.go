package main

import (
	"context"
	"fmt"
	"path/filepath"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"markstack/internal/icons"
	"markstack/internal/workspace"
)

var (
	tagsTabID     = controlTree.ID(page, "tags-tab")
	tagsRefreshID = controlTree.ID(page, "tags-refresh")
	tagsBackAllID = controlTree.ID(page, "tags-back-all")
	tagRows       = controlTree.Sub(page, controlTree.Name("tag-rows"))
	tagFileRows   = controlTree.Sub(page, controlTree.Name("tag-file-rows"))
)

type tagsData struct {
	tags       []workspace.TagSummary
	incomplete bool
}

type tagsPanel struct {
	selected  bool
	root      string
	activeTag string
	scan      panelScan[tagsData]
	data      tagsData
	err       error
	rows      ui.Rect
	scroll    float32
}

const tagRowHeight = 36

func (state *model) syncTags() {
	panel := &state.tags
	root := ""
	if state.outline && panel.selected && !state.aiChat.selected && !state.backlinks.selected && state.session.Root != "" {
		root = state.session.Root
	}
	if root == panel.root {
		return
	}
	panel.scan.stop()
	panel.root = root
	panel.activeTag = ""
	panel.data, panel.err, panel.scroll = tagsData{}, nil, 0
	if root != "" {
		panel.scan.start(state.invalidator.Invalidate, func(ctx context.Context) (tagsData, error) {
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
			panel.scroll = 0
		})
		titleRect := ui.Rect{X: header.X + backSize + 6, Y: header.Y, Width: max(0, header.Width-backSize-6), Height: header.Height}
		canvas.Label(ellipsizeWeight(canvas, "#"+activeSummary.Name, titleRect.Width, 12, gfx.WeightSemibold), titleRect, gfx.TextStyle{Size: 12, Weight: gfx.WeightSemibold, Color: palette.ink})
	} else {
		canvas.Label(ellipsize(canvas, status, header.Width, 11), header, gfx.TextStyle{Size: 11, Color: palette.muted})
	}

	panel.rows = ui.Rect{X: bounds.X + 7, Y: bounds.Y + 67, Width: bounds.Width - 14, Height: max(0, bounds.Height-67)}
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

	totalH := float32(len(panel.data.tags) * tagRowHeight)
	panel.scroll = max(0, min(panel.scroll, max(0, totalH-panel.rows.Height)))
	for index, tag := range panel.data.tags {
		row := ui.Rect{X: panel.rows.X, Y: panel.rows.Y + float32(index*tagRowHeight) - panel.scroll, Width: panel.rows.Width, Height: tagRowHeight}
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
	state.recordRecentFile(doc.Path)
	state.deferEditingFocus()
	state.invalidator.Invalidate()
}
