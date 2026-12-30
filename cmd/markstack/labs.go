package main

import (
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"markstack/internal/icons"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

type labFeature uint8

const (
	labGraph labFeature = iota
	labDocumentMap
	labGhostText
	labMCPServer
	labCSVGrid
	labFocusTimer
	labManuscriptAudit
)

var (
	labDocumentMapToggleID     = controlTree.ID(page, "lab-document-map-toggle")
	settingsLabsID             = controlTree.ID(page, "settings-labs")
	labGraphToggleID           = controlTree.ID(page, "lab-graph-toggle")
	labGhostTextToggleID       = controlTree.ID(page, "lab-ghost-text-toggle")
	labMCPServerToggleID       = controlTree.ID(page, "lab-mcp-server-toggle")
	labCSVGridToggleID         = controlTree.ID(page, "lab-csv-grid-toggle")
	labFocusTimerToggleID      = controlTree.ID(page, "lab-focus-timer-toggle")
	labManuscriptAuditToggleID = controlTree.ID(page, "lab-manuscript-audit-toggle")
)

// labEnabled is the single gating entry point for all experimental Labs features.
func (state *model) labEnabled(feature labFeature) bool {
	if state == nil {
		return false
	}
	labs := state.preferences.Labs
	switch feature {
	case labDocumentMap:
		return labs.DocumentMap
	case labGraph:
		return labs.Graph
	case labGhostText:
		return labs.GhostText || state.preferences.AIGhostText
	case labMCPServer:
		return labs.MCPServer
	case labCSVGrid:
		return labs.CSVGrid
	case labFocusTimer:
		return labs.FocusTimer
	case labManuscriptAudit:
		return labs.ManuscriptAudit
	default:
		return false
	}
}

func (state *model) syncLabsLifecycle(prev session.LabsFlags, prevGhost bool) {
	if !state.labEnabled(labDocumentMap) && state.panels.refPane.chart != nil {
		state.closeReferencePane()
	}
	if !state.labEnabled(labGraph) {
		state.panels.vaultGraph.open = false
		state.panels.vaultGraph.localMode = false
		state.panels.vaultGraph.globalGraph = workspace.VaultGraph{}
		state.panels.vaultGraph.localGraph = workspace.VaultGraph{}
	}
	if !state.labEnabled(labGhostText) && (prev.GhostText || prevGhost) {
		state.aiCtrl().clearAIGhost()
	}
	if !state.labEnabled(labMCPServer) {
		if state.mcp.runtime.Server != nil {
			state.mcp.stopMCPServer()
		}
		if state.settings.section == settingsMCP {
			state.settings.section = settingsLabs
		}
	} else if !prev.MCPServer && state.mcp.runtime.Started {
		state.mcpCoord().applyServer(0, true)
	}
	if !state.labEnabled(labFocusTimer) {
		state.panels.focusTimer.running = false
	}
	if !state.labEnabled(labManuscriptAudit) {
		state.panels.manuscriptBinder.stopAudit()
	}
	if prev.CSVGrid && !state.labEnabled(labCSVGrid) {
		if _, bound := state.cards.csvGridTabs[state.session.Current().ID]; bound {
			state.resetDocumentView()
			state.mode = editMode
		}
		state.cards.csvGridTabs = nil
	}
}

func (view settingsView) labsSectionContentHeight() float32 {
	const noticeH = float32(44)
	return noticeH + view.groupGap() + view.groupHeight(0, 7)
}

func (view settingsView) paintLabs(bounds ui.Rect) {
	local := view.state.local
	prefs := view.state.preferences

	notice := ui.Rect{X: bounds.X, Y: bounds.Y, Width: bounds.Width, Height: 44}
	view.canvas.RoundedBorder(notice, radiusCard, 1, view.palette.border, view.palette.elevated)
	view.canvas.DrawIcon(icons.Info, ui.Rect{X: notice.X + 12, Y: notice.Y + 15, Width: 14, Height: 14}, view.palette.accent)
	view.label(
		local("实验功能默认关闭，可能随版本调整或下线；关闭后不展示入口且不运行后台任务。", "Experimental features are off by default and may change or be removed. When off, menus, shortcuts, and background work stay disabled."),
		ui.Rect{X: notice.X + 34, Y: notice.Y + 6, Width: max(40, notice.Width-46), Height: 32},
		11.5, gfx.WeightRegular, view.palette.inkSecondary,
	)

	bounds.Y += notice.Height + view.groupGap()
	subH := view.subRowH()
	card := view.groupSized(bounds, local("实验室功能", "Experimental Features"), 7*subH)
	rows := [...]struct {
		id      gfx.ID
		title   string
		sub     string
		checked bool
		toggle  func(*session.Preferences)
	}{
		{
			id:      labDocumentMapToggleID,
			title:   local("文档结构图", "Document Map"),
			sub:     local("按标题和列表生成导航图，从视图菜单或大纲打开", "Navigate headings and lists from View or Outline"),
			checked: prefs.Labs.DocumentMap,
			toggle:  func(next *session.Preferences) { next.Labs.DocumentMap = !next.Labs.DocumentMap },
		}, {id: labGraphToggleID,
			title:   local("知识图谱", "Knowledge Graph"),
			sub:     local("基于 [[双链]] 与 #标签 自动生成；开启后在右侧「反链 → 图谱」或命令面板查看", "Built from [[wikilinks]] & #tags; open via Backlinks → Graph or Command Palette"),
			checked: prefs.Labs.Graph,
			toggle:  func(next *session.Preferences) { next.Labs.Graph = !next.Labs.Graph },
		},
		{
			id:      labGhostTextToggleID,
			title:   local("AI 行内幽灵续写", "Inline AI Ghost Completion"),
			sub:     local("行尾停顿触发单句续写提示（Tab 采纳）", "Suggest a single-line continuation after pausing (Tab to accept)"),
			checked: prefs.Labs.GhostText || prefs.AIGhostText,
			toggle: func(next *session.Preferences) {
				enabled := !(next.Labs.GhostText || next.AIGhostText)
				next.Labs.GhostText = enabled
				next.AIGhostText = false
			},
		},
		{
			id:      labMCPServerToggleID,
			title:   local("MCP 服务与外部资料源", "MCP HTTP Server & Sources"),
			sub:     local("开启设置中的 MCP 页与本地 HTTP 服务（--mcp-stdio 命令行不受限）", "Enable MCP settings and local HTTP server (--mcp-stdio CLI always available)"),
			checked: prefs.Labs.MCPServer,
			toggle:  func(next *session.Preferences) { next.Labs.MCPServer = !next.Labs.MCPServer },
		},
		{
			id:      labCSVGridToggleID,
			title:   local("CSV / TSV 网格编辑", "CSV / TSV Table Grid"),
			sub:     local("用网格编辑 .csv/.tsv 并保留原文；关闭时按纯文本打开", "Edit .csv/.tsv in a grid while preserving source text; opens as plain text when off"),
			checked: prefs.Labs.CSVGrid,
			toggle:  func(next *session.Preferences) { next.Labs.CSVGrid = !next.Labs.CSVGrid },
		},
		{
			id:      labFocusTimerToggleID,
			title:   local("专注计时器", "Focus Timer"),
			sub:     local("在文档统计浮层中显示 25 分钟静默倒计时", "Show a quiet 25-minute countdown inside the statistics popover"),
			checked: prefs.Labs.FocusTimer,
			toggle:  func(next *session.Preferences) { next.Labs.FocusTimer = !next.Labs.FocusTimer },
		},
		{
			id:      labManuscriptAuditToggleID,
			title:   local("书稿跨章一致性审计", "Manuscript Consistency Audit"),
			sub:     local("在合订成书与命令面板中检查跨章断链、重复标题锚点、术语与大小写漂移", "Check cross-chapter broken links, duplicate heading anchors, terminology, and casing drift in Manuscript Binder and Command Palette"),
			checked: prefs.Labs.ManuscriptAudit,
			toggle:  func(next *session.Preferences) { next.Labs.ManuscriptAudit = !next.Labs.ManuscriptAudit },
		},
	}
	y := card.Y
	for i, item := range rows {
		ctrl := view.rowAt(card, y, subH, i > 0, item.title, item.sub, 48)
		view.toggle(item.id, ctrl, item.title, item.checked, item.toggle)
		y += subH
	}
}
