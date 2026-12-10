package main

import (
	"fmt"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"markstack/internal/editproposal"
	"strings"
	"time"
	"unicode/utf8"
)

func (state *model) paintProposalCard(canvas *gfx.Canvas, palette colors, editor, viewport ui.Rect) {
	state.proposals.rect = ui.Rect{}
	state.proposals.maxScroll = 0
	if editor.Width < 120 || editor.Height < 108 || !state.aiCtrl().proposalCardVisible() {
		return
	}
	proposal, review := state.aiCtrl().currentProposal()
	export := state.aiCtrl().currentExportReview()
	var title, summary, detail string
	var buttons []proposalButton
	var lines []editproposal.DiffLine
	var streamText string
	var truncated bool
	height := palette.scaled(195)
	if review == nil {
		review = &export.proposalReview
		title = state.local("导出确认", "Confirm export")
		summary = export.request.RelativePath
		detail = state.exportProposalSummary(export.request)
		buttons = state.aiCtrl().exportProposalButtons()
		height = palette.scaled(108)
	} else {
		title = state.local("MCP 提案", "MCP proposal")
		switch proposal.Source {
		case editproposal.SourceAI:
			title = state.local("AI 建议", "AI suggestion")
		case editproposal.SourceMCPResource:
			title = state.local("MCP 资源", "MCP resource")
		}
		summary = proposal.Summary
		waiting := state.proposals.queue.Waiting(proposal.DocumentID)
		if waiting > 0 {
			detail = fmt.Sprintf(state.local("排队 %d 条", "%d queued"), waiting)
		}
		if review.conflict {
			summary = state.local("文档已变更，无法安全应用这条提案", "The document changed. This proposal cannot be applied safely.")
		}
		buttons = state.aiCtrl().editProposalButtons(proposal, review)
		switch {
		case proposal.Status == editproposal.StatusStreaming:
			title = state.local("AI 生成中", "AI generating")
			elapsed := time.Duration(0)
			if !review.startedAt.IsZero() {
				elapsed = time.Since(review.startedAt)
			}
			summary = state.aiCtrl().aiStreamStatus(review.stage, review.providerLabel, proposal.ProposedText, elapsed)
			if review.customStageText != "" {
				summary = review.customStageText
			}
			lines, truncated = streamingPreview(proposal.ProposedText)
			if len(lines) == 0 {
				streamText = strings.TrimSpace(review.reasoning)
				if streamText == "" {
					streamText = state.aiCtrl().aiStreamPhase(review.stage)
					if !canvas.ReduceMotion() {
						streamText += strings.Repeat(".", 1+int(elapsed/(250*time.Millisecond))%3)
					}
				}
				review.followDelta = true
			}
		case review.unchanged(proposal):
			summary = state.local("AI 未对原文作修改", "AI made no changes")
			height = palette.scaled(126)
			lines = []editproposal.DiffLine{{Kind: editproposal.DiffContext, Text: state.local("返回结果与原文一致", "The result matches the original")}}
			if proposal.OriginalText != "" {
				lines = append(lines, editproposal.DiffLine{Kind: editproposal.DiffContext, Text: boundedProposalLabel(strings.SplitN(proposal.OriginalText, "\n", 2)[0])})
			}
		default:
			lines, truncated = review.diff, review.truncated
			if len(review.hunks) > 1 {
				height = palette.scaled(242)
			}
		}
	}
	width := min(palette.scaled(590), editor.Width-16)
	if proposal.ID != "" {
		height += palette.scaled(30)
		if review.expanded {
			editor = ui.Rect{X: 12, Y: editor.Y, Width: max(0, viewport.Width-24), Height: max(0, viewport.Height-editor.Y-32)}
			width = min(palette.scaled(980), editor.Width-16)
			height = palette.scaled(540)
		}
	}
	height = min(height, editor.Height-12)
	card := ui.Rect{X: editor.X + (editor.Width-width)/2, Y: editor.Y + editor.Height - height - 8, Width: width, Height: height}
	state.proposals.rect = card
	if focus := canvas.Focused(); focus == sourceID || focus == richInputID || focus == codeInputID || focus == tableInputID {
		review.returnTo = focus
	}
	canvas.PushLayer(layerInlinePopover)
	defer canvas.PopLayer()
	canvas.Block(card)
	canvas.Elevate(card, radiusLG, gfx.ShadowMD)
	canvas.RoundedBorder(card, radiusLG, 1, palette.borderControl, palette.elevated)
	padding, row := palette.scaled(12), palette.scaled(20)
	inner := card.Inset(gfx.Insets{Top: padding, Right: padding, Bottom: padding, Left: padding})
	badge := ui.Rect{X: inner.X, Y: inner.Y, Width: min(inner.Width, canvas.TextWidthWeight(title, palette.textSize(11), gfx.WeightSemibold)+16), Height: row}
	canvas.Rounded(badge, radiusPill, palette.selected)
	canvas.LabelCenter(title, badge, gfx.TextStyle{Size: palette.textSize(11), Weight: gfx.WeightSemibold, Color: palette.accent})
	label := ui.Rect{X: badge.X + badge.Width + 8, Y: inner.Y, Width: max(0, inner.Width-badge.Width-8), Height: row}
	ink := palette.ink
	if review.conflict || review.validationWarning != "" {
		ink = palette.warning
	}
	if review.validationWarning != "" && proposal.Status == editproposal.StatusPending && !review.conflict {
		summary = review.validationWarning
	}
	if proposal.ID != "" {
		if truncated {
			if detail != "" {
				detail += " · "
			}
			detail += state.local("预览已截断", "preview truncated")
		}
		detailWidth := min(label.Width, canvas.TextWidth(detail, palette.textSize(11)))
		detailRect := ui.Rect{X: label.X + label.Width - detailWidth, Y: label.Y, Width: detailWidth, Height: row}
		proposalLabel(canvas, palette, detailRect, detail, palette.muted, 11)
		label.Width = max(0, label.Width-detailWidth-8)
		proposalLabel(canvas, palette, label, summary, ink, 12)
	} else if label.Width > 0 {
		size := palette.textSize(12)
		canvas.Label(canvas.FitLineMiddle(summary, size, gfx.WeightRegular, label.Width), label, gfx.TextStyle{Size: size, Color: ink})
		canvas.HitWithOptions(exportPathID, label, summary, gfx.HitOptions{Hint: summary, SkipFocus: true})
	}
	buttonHeight := palette.scaled(28)
	buttonY := inner.Y + inner.Height - buttonHeight
	if proposal.ID == "" {
		proposalLabel(canvas, palette, ui.Rect{X: inner.X, Y: inner.Y + row + 2, Width: inner.Width, Height: row}, detail, palette.inkSecondary, 12)
	} else {
		controls := state.aiCtrl().proposalReviewControls(proposal, review)
		controlY := inner.Y + row + 4
		controlWidth := (inner.Width - float32(len(controls)-1)*4) / float32(len(controls))
		for index, control := range controls {
			bounds := ui.Rect{X: inner.X + float32(index)*(controlWidth+4), Y: controlY, Width: controlWidth, Height: palette.scaled(24)}
			paintStyledButton(canvas, review.buttonID(control.action), control.label, control.label, gfx.Icon{}, bounds, control.variant, false, control.disabled, palette, func() { state.aiCtrl().runProposalAction(control.action, proposal, nil) })
		}
		preview := ui.Rect{X: inner.X, Y: controlY + palette.scaled(30), Width: inner.Width, Height: max(0, buttonY-controlY-palette.scaled(36))}
		if streamText != "" && preview.Width > 18 {
			rows := canvas.WrapRows(nil, streamText, palette.textSize(11), gfx.WeightRegular, preview.Width-18)
			for _, row := range rows {
				lines = append(lines, editproposal.DiffLine{Kind: editproposal.DiffContext, Text: streamText[row.Start:row.End]})
			}
		}
		if review.showPreview && proposal.ProposedText != "" {
			state.aiCtrl().paintProposalPreview(canvas, palette, preview, review, proposal)
		} else {
			state.paintProposalDiff(canvas, palette, preview, review, proposal, lines)
		}
	}
	gap := palette.scaled(6)
	available := max(0, inner.Width-gap*float32(len(buttons)-1))
	x := inner.X + inner.Width
	for index := len(buttons) - 1; index >= 0; index-- {
		button := buttons[index]
		buttonWidth := min(available/float32(len(buttons)), max(palette.scaled(58), canvas.TextWidthWeight(button.label, palette.textSize(12), gfx.WeightSemibold)+palette.scaled(20)))
		x -= buttonWidth
		bounds := ui.Rect{X: x, Y: buttonY, Width: buttonWidth, Height: buttonHeight}
		paintStyledButton(canvas, review.buttonID(button.action), button.label, button.label, gfx.Icon{}, bounds, button.variant, false, button.disabled, palette, func() {
			if button.disabled {
				return
			}
			if state.aiCtrl().runProposalAction(button.action, proposal, export) {
				state.focusRequest = state.aiCtrl().proposalReturnFocus(review)
				state.invalidator.Invalidate()
			}
		})
		x -= gap
	}
}

func (state *model) exportProposalSummary(request editproposal.ExportRequest) string {
	parts := []string{strings.ToUpper(request.Format)}
	if request.IncludeTOC {
		parts = append(parts, state.local("含目录", "TOC"))
	}
	if request.ShowHeader {
		parts = append(parts, state.local("含页眉", "header"))
	}
	if request.FooterPageNumbers {
		parts = append(parts, state.local("含页码", "page numbers"))
	}
	if request.Preset != "" {
		parts = append(parts, request.Preset)
	}
	return strings.Join(parts, " · ")
}

func streamingPreview(value string) ([]editproposal.DiffLine, bool) {
	if value == "" {
		return nil, false
	}
	start := len(value)
	truncated := true
	for range proposalPreviewLines {
		start = strings.LastIndexByte(value[:start], '\n')
		if start < 0 {
			truncated = false
			break
		}
	}
	var lines []editproposal.DiffLine
	for line := range strings.SplitSeq(value[start+1:], "\n") {
		lines = append(lines, editproposal.DiffLine{Kind: editproposal.DiffContext, Text: strings.TrimSuffix(line, "\r")})
	}
	return lines, truncated
}

type proposalDiffDisplayRow struct {
	line      editproposal.DiffLine
	spans     []editproposal.DiffSpan
	hunkIndex int
	isHeader  bool
	dimmed    bool
}

func buildProposalDiffDisplayRows(review *proposalReview, status editproposal.Status, lines []editproposal.DiffLine) []proposalDiffDisplayRow {
	if status == editproposal.StatusPending && review != nil && len(review.hunks) > 1 {
		rows := make([]proposalDiffDisplayRow, 0, len(review.hunks)*4)
		for hi := range review.hunks {
			h := &review.hunks[hi]
			dimmed := h.Decision == editproposal.HunkRejected
			rows = append(rows, proposalDiffDisplayRow{hunkIndex: hi, isHeader: true, dimmed: dimmed})
			inlineMap := pairHunkInlineSpans(h.Lines)
			for li, line := range h.Lines {
				rows = append(rows, proposalDiffDisplayRow{
					line:      line,
					spans:     inlineMap[li],
					hunkIndex: hi,
					dimmed:    dimmed,
				})
			}
		}
		return rows
	}
	inlineMap := pairHunkInlineSpans(lines)
	rows := make([]proposalDiffDisplayRow, len(lines))
	for i, line := range lines {
		rows[i] = proposalDiffDisplayRow{line: line, spans: inlineMap[i], hunkIndex: -1}
	}
	return rows
}

func pairHunkInlineSpans(lines []editproposal.DiffLine) [][]editproposal.DiffSpan {
	out := make([][]editproposal.DiffSpan, len(lines))
	for i := 0; i < len(lines); {
		if lines[i].Kind != editproposal.DiffRemoved {
			i++
			continue
		}
		remStart := i
		for i < len(lines) && lines[i].Kind == editproposal.DiffRemoved {
			i++
		}
		remEnd := i
		addStart := i
		for i < len(lines) && lines[i].Kind == editproposal.DiffAdded {
			i++
		}
		addEnd := i
		pairs := min(remEnd-remStart, addEnd-addStart)
		for k := 0; k < pairs; k++ {
			bSpans, aSpans := editproposal.ComputeInlineDiffSpans(lines[remStart+k].Text, lines[addStart+k].Text)
			out[remStart+k] = bSpans
			out[addStart+k] = aSpans
		}
	}
	return out
}

func (state *model) paintProposalDiff(canvas *gfx.Canvas, palette colors, preview ui.Rect, review *proposalReview, proposal editproposal.Proposal, lines []editproposal.DiffLine) {
	status := proposal.Status
	if preview.Height <= 0 {
		return
	}
	canvas.Rounded(preview, radiusSM, palette.well)
	canvas.Clip(preview)
	defer canvas.Unclip()
	lineHeight := palette.scaled(18)
	rows := buildProposalDiffDisplayRows(review, status, lines)
	state.proposals.maxScroll = max(0, float32(len(rows))*lineHeight-preview.Height)
	if status == editproposal.StatusStreaming && review.followDelta {
		review.scroll = state.proposals.maxScroll
		review.followDelta = false
	}
	review.scroll = min(review.scroll, state.proposals.maxScroll)
	if len(rows) == 0 {
		message := state.local("没有文本差异", "No text changes")
		if status == editproposal.StatusStreaming {
			message = state.local("正在生成…", "Generating…")
		}
		proposalLabel(canvas, palette, ui.Rect{X: preview.X + 8, Y: preview.Y, Width: preview.Width - 16, Height: lineHeight}, message, palette.muted, 11)
	}
	fontSize := palette.textSize(11)
	for index := int(review.scroll / lineHeight); index < len(rows); index++ {
		y := preview.Y + float32(index)*lineHeight - review.scroll
		if y >= preview.Y+preview.Height {
			break
		}
		entry := rows[index]
		if entry.isHeader {
			h := &review.hunks[entry.hunkIndex]
			headerRect := ui.Rect{X: preview.X, Y: y, Width: preview.Width, Height: lineHeight}
			canvas.Fill(headerRect, palette.hover)
			title := fmt.Sprintf(state.local("变更 #%d", "Change #%d"), h.ID)
			if h.SentenceMode {
				title = fmt.Sprintf(state.local("句段 #%d", "Clause #%d"), h.ID)
			}
			titleInk := palette.inkSecondary
			if entry.dimmed {
				titleInk = palette.muted
			}
			toggleLabel := state.local("✓ 已选", "✓ Keep")
			toggleFill, toggleInk := palette.selected, palette.accent
			if h.Decision == editproposal.HunkRejected {
				toggleLabel = state.local("已跳过", "Skipped")
				toggleFill, toggleInk = palette.elevated, palette.muted
			}
			pillWidth := min(palette.scaled(74), max(palette.scaled(52), canvas.TextWidthWeight(toggleLabel, palette.textSize(10), gfx.WeightSemibold)+palette.scaled(14)))
			rightEdge := preview.X + preview.Width - 10
			pillBounds := ui.Rect{X: rightEdge - pillWidth, Y: y + 1, Width: pillWidth, Height: max(14, lineHeight-2)}
			headerFullyVisible := y >= preview.Y-1 && y+lineHeight <= preview.Y+preview.Height+2
			id := proposalHunkButtons.At(entry.hunkIndex)
			canvas.Rounded(pillBounds, radiusPill, toggleFill)
			canvas.LabelCenter(toggleLabel, pillBounds, gfx.TextStyle{Size: palette.textSize(10), Weight: gfx.WeightSemibold, Color: toggleInk})
			if headerFullyVisible {
				canvas.HitWithOptions(id, pillBounds, title+" "+toggleLabel, gfx.HitOptions{Role: gfx.RoleCheckbox, Checked: h.Decision == editproposal.HunkAccepted, SkipFocus: true})
				if canvas.Clicked(id) {
					if h.Decision == editproposal.HunkAccepted {
						h.Decision = editproposal.HunkRejected
					} else {
						h.Decision = editproposal.HunkAccepted
					}
					state.invalidator.Invalidate()
				}
			}
			controlsLeft := pillBounds.X
			if preview.Width >= 260 && proposal.Mode == editproposal.ModeReplace {
				rejLabel := state.local("✕ 驳回", "✕ Reject")
				accLabel := state.local("✓ 采纳", "✓ Accept")
				actH := max(14, lineHeight-2)
				rejW := max(palette.scaled(46), canvas.TextWidthWeight(rejLabel, palette.textSize(9.5), gfx.WeightSemibold)+palette.scaled(10))
				accW := max(palette.scaled(46), canvas.TextWidthWeight(accLabel, palette.textSize(9.5), gfx.WeightSemibold)+palette.scaled(10))
				rejRect := ui.Rect{X: controlsLeft - rejW - 4, Y: y + 1, Width: rejW, Height: actH}
				accRect := ui.Rect{X: rejRect.X - accW - 4, Y: y + 1, Width: accW, Height: actH}
				controlsLeft = accRect.X
				hi := entry.hunkIndex

				accID := proposalHunkAcceptNowIDs.At(hi)
				canvas.Rounded(accRect, radiusPill, palette.successBg)
				canvas.LabelCenter(accLabel, accRect, gfx.TextStyle{Size: palette.textSize(9.5), Weight: gfx.WeightSemibold, Color: palette.success})
				if headerFullyVisible {
					canvas.HitWithOptions(accID, accRect, title+" "+accLabel, gfx.HitOptions{Role: gfx.RoleButton, SkipFocus: true})
					if canvas.Clicked(accID) {
						canvas.AfterPaint(func() { state.aiCtrl().stageProposalHunkImmediate(hi, true) })
					}
				}

				rejID := proposalHunkRejectNowIDs.At(hi)
				canvas.Rounded(rejRect, radiusPill, palette.dangerBg)
				canvas.LabelCenter(rejLabel, rejRect, gfx.TextStyle{Size: palette.textSize(9.5), Weight: gfx.WeightSemibold, Color: palette.danger})
				if headerFullyVisible {
					canvas.HitWithOptions(rejID, rejRect, title+" "+rejLabel, gfx.HitOptions{Role: gfx.RoleButton, SkipFocus: true})
					if canvas.Clicked(rejID) {
						canvas.AfterPaint(func() { state.aiCtrl().stageProposalHunkImmediate(hi, false) })
					}
				}
			}
			proposalLabel(canvas, palette, ui.Rect{X: preview.X + 8, Y: y, Width: max(40, controlsLeft-preview.X-14), Height: lineHeight}, title, titleInk, 10.5)
			continue
		}
		line := entry.line
		prefix, ink := "", palette.inkSecondary
		var bg, spanHighlight gfx.Color
		switch line.Kind {
		case editproposal.DiffAdded:
			prefix, ink = "+ ", palette.success
			bg = palette.successBg
			spanHighlight = palette.success.WithAlpha(0.24)
		case editproposal.DiffRemoved:
			prefix, ink = "- ", palette.danger
			bg = palette.dangerBg
			spanHighlight = palette.danger.WithAlpha(0.24)
		}
		if entry.dimmed {
			bg.Alpha *= 0.35
			spanHighlight.Alpha *= 0.35
			ink.Alpha *= 0.45
		}
		if bg.Alpha > 0 {
			canvas.Fill(ui.Rect{X: preview.X, Y: y, Width: preview.Width, Height: lineHeight}, bg)
		}
		displayText := boundedProposalLabel(line.Text)
		if len(entry.spans) > 0 && spanHighlight.Alpha > 0 && len(displayText) == len(line.Text) {
			prefixWidth := canvas.TextWidth(prefix, fontSize)
			textLeft := preview.X + 8 + prefixWidth
			maxRight := preview.X + preview.Width - 10
			for _, sp := range entry.spans {
				if !sp.Changed || sp.Start >= sp.End || sp.End > len(line.Text) {
					continue
				}
				beforeWidth := canvas.TextWidth(line.Text[:sp.Start], fontSize)
				spanWidth := canvas.TextWidth(line.Text[sp.Start:sp.End], fontSize)
				rectX := textLeft + beforeWidth
				if rectX >= maxRight || spanWidth <= 0 {
					continue
				}
				rectW := min(spanWidth, maxRight-rectX)
				canvas.Rounded(ui.Rect{X: rectX, Y: y + 1, Width: rectW, Height: max(12, lineHeight-2)}, 2, spanHighlight)
			}
		}
		proposalLabel(canvas, palette, ui.Rect{X: preview.X + 8, Y: y, Width: preview.Width - 18, Height: lineHeight}, prefix+displayText, ink, 11)
	}
	if state.proposals.maxScroll > 0 {
		height := min(preview.Height, max(12, preview.Height*preview.Height/(state.proposals.maxScroll+preview.Height)))
		top := preview.Y + (preview.Height-height)*review.scroll/state.proposals.maxScroll
		canvas.Rounded(ui.Rect{X: preview.X + preview.Width - 5, Y: top, Width: 3, Height: height}, radiusPill, palette.scrollbar)
	}
}

func proposalLabel(canvas *gfx.Canvas, palette colors, bounds ui.Rect, value string, ink ui.Color, size float32) {
	if bounds.Width > 0 {
		size = palette.textSize(size)
		canvas.Label(ellipsize(canvas, boundedProposalLabel(value), bounds.Width, size), bounds, gfx.TextStyle{Size: size, Color: ink})
	}
}

func boundedProposalLabel(value string) string {
	const limit = 512
	if len(value) <= limit {
		return value
	}
	cut := limit
	for cut > 0 && !utf8.RuneStart(value[cut]) {
		cut--
	}
	return value[:cut] + "…"
}
