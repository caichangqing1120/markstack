package main

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"markstack/cmd/markstack/vivaapp"
	"markstack/internal/exportpdf"
	"markstack/internal/icons"
	"markstack/internal/imagehost"
	"markstack/internal/markdownmedia"
	"markstack/internal/publication"
)

func (p *publicationPanel) paint(s *model, c *gfx.Canvas, theme ui.Theme, pal colors, viewport ui.Rect) {
	if !p.open {
		return
	}
	p.drain(s)
	if !p.open {
		return
	}
	local := s.local
	c.PushLayer(layerManuscriptBinder)
	c.PushFocusScope(publicationScope)
	defer func() {
		if p.repair != nil {
			c.SetEscapeTarget(publicationRepairCancel)
		} else {
			c.SetEscapeTarget(publicationClose)
		}
		c.TrapFocus(publicationScope)
		c.PopFocusScope()
		c.PopLayer()
	}()
	box, dismiss := paintModalSurface(c, pal, viewport, publicationBackdrop, local("关闭出版预览", "Close publication preview"), true, min(1280, viewport.Width-32), min(980, viewport.Height-32), pal.elevated)
	if dismiss {
		if p.repair != nil {
			p.cancelRepair(s)
			return
		}
		p.close(s, false)
		return
	}
	// Window buttons stay above modal layers. Reserve their actual insets
	// whenever the preview header reaches into the title bar.
	header := ui.Rect{X: box.X + 16, Y: box.Y + 10, Width: box.Width - 32, Height: 32}
	if header.Y < topBarHeight {
		leading, trailing := c.TitlebarInsets()
		right := min(header.Right(), viewport.Right()-trailing-8)
		header.X = max(header.X, viewport.X+leading+8)
		header.Width = right - header.X
	}
	if p.repair != nil {
		p.paintRepair(s, c, pal, box, header)
		return
	}
	c.Label(local("出版预览", "Publication preview"), ui.Rect{X: header.X, Y: header.Y, Width: 149, Height: 32}, gfx.TextStyle{Size: pal.textSize(15), Weight: gfx.WeightSemibold, Color: pal.ink})
	targets := publication.Targets
	if p.request.Rich {
		targets = targets[:3]
	}
	tabWidth := min(90, (header.Width-208)/float32(len(targets)))
	for i, t := range targets {
		label := strings.ToUpper(string(t))
		if t == publication.WeChat {
			label = local("公众号", "WeChat")
		} else if t == publication.Zhihu {
			label = local("知乎", "Zhihu")
		}
		r := ui.Rect{X: header.X + 154 + float32(i)*tabWidth, Y: header.Y, Width: tabWidth - 3, Height: 31}
		labeledButton(c, publicationTargets.At(i), label, label, r, t == p.options.Target, pal, func() {
			if p.options.Target != t {
				p.options.Target = t
				p.scroll, p.issueScroll, p.page = 0, 0, 0
				p.refresh(s)
			}
		})
	}
	iconButton(c, publicationClose, icons.X, "", local("关闭", "Close"), ui.Rect{X: header.Right() - 28, Y: header.Y + 2, Width: 28, Height: 28}, false, false, pal, func() { p.close(s, false) })
	if !p.open {
		return
	}
	sideWidth := min(float32(340), max(float32(258), box.Width*.292))
	body := ui.Rect{X: box.X + 1, Y: box.Y + 53, Width: box.Width - sideWidth - 2, Height: box.Height - 107}
	side := ui.Rect{X: body.Right() + 14, Y: body.Y + 11, Width: sideWidth - 28, Height: body.Height - 22}
	p.viewport = body
	c.Fill(body, pal.well)
	c.Fill(ui.Rect{X: box.X, Y: body.Y, Width: box.Width, Height: 1}, pal.border)
	c.Fill(ui.Rect{X: body.Right(), Y: body.Y, Width: 1, Height: body.Height}, pal.border)
	c.Fill(ui.Rect{X: box.X, Y: body.Bottom(), Width: box.Width, Height: 1}, pal.border)
	busy := p.scan.ready != nil
	c.Clip(body)
	var character exportpdf.UnsupportedCharacter
	if !busy && p.options.Target == publication.PDF && !p.request.Repairs.CodepointLabels && errors.As(p.err, &character) {
		p.paintCodepointPreview(s, c, pal, body, rune(character))
	} else if busy || p.err != nil {
		msg := local("正在排版…", "Preparing preview…")
		if p.err != nil {
			msg = p.err.Error()
		}
		c.LabelCenter(ellipsize(c, msg, body.Width-32, pal.textSize(13)), body, gfx.TextStyle{Size: pal.textSize(13), Color: pal.inkSecondary})
	} else if p.options.Target == publication.PDF {
		p.paintPDF(s, c, pal, body)
	} else {
		p.paintArticle(s, c, body)
	}
	c.Unclip()
	if !p.open {
		return
	}
	p.paintOptions(s, c, pal, side)
	if !p.open {
		return
	}
	bottom := ui.Rect{X: box.X + 15, Y: body.Bottom() + 10, Width: box.Width - 30, Height: 32}
	action := local("导出文件", "Export file")
	if p.options.Channel() {
		action = local("复制富文本", "Copy rich text")
	}
	if p.selection {
		action = local("导出选区", "Export selection")
		if p.options.Channel() {
			action = local("复制选区", "Copy selection")
		}
	}
	disabled := p.saving || p.err != nil || p.scan.ready != nil || p.uploading.ready != nil
	paintStyledButton(c, publicationSave, action, "", icons.FileDown, ui.Rect{X: bottom.Right() - 144, Y: bottom.Y, Width: 144, Height: 32}, btnPrimary, false, disabled, pal, func() {
		// Native dialogs may repaint while the current click is still active.
		// Finish this paint pass before opening the save panel.
		c.AfterPaint(func() {
			if err := p.save(s, vivaapp.SaveFile); err != nil {
				if !errors.Is(err, vivaapp.ErrCanceled) {
					p.message = err.Error()
				}
				return
			}
			p.close(s, false)
			s.invalidator.Invalidate()
		})
	})
	if !p.open {
		return
	}
	left := bottom.X
	if p.err == nil && p.options.Target == publication.PDF && len(p.result.Proof.Pages) > 0 {
		count := len(p.result.Proof.Pages)
		step := 1
		if p.options.Mode == 1 {
			step = 2
		}
		paintStyledButton(c, publicationTools.At(20), "‹", local("上一页", "Previous page"), gfx.Icon{}, ui.Rect{X: left, Y: bottom.Y, Width: 32, Height: 32}, btnSecondary, false, p.page <= 0, pal, func() { p.turnPage(-1) })
		c.LabelCenter(fmt.Sprintf("%d / %d", p.page+1, count), ui.Rect{X: left + 32, Y: bottom.Y, Width: 85, Height: 32}, gfx.TextStyle{Size: pal.textSize(12), Color: pal.ink})
		paintStyledButton(c, publicationTools.At(21), "›", local("下一页", "Next page"), gfx.Icon{}, ui.Rect{X: left + 117, Y: bottom.Y, Width: 32, Height: 32}, btnSecondary, false, p.page+step >= count, pal, func() { p.turnPage(1) })
		left += 158
	}
	note := p.message
	if note == "" && p.result.Proof.Truncated {
		note = fmt.Sprintf(local("部分预览 %d/%d 页，导出包含全部页面", "Partial preview · %d/%d pages. All pages are exported."), len(p.result.Proof.Pages), p.result.Proof.TotalPages)
	}
	if note == "" && p.request.Repairs.CodepointLabels {
		note = local("兼容预览 · 特殊字符以 Unicode 编号显示", "Compatibility preview · Unicode labels enabled")
	}
	if note == "" && p.options.Target == publication.DOCX {
		note = local("近似预览，最终分页以 Word 为准", "Approximate preview. Check pagination in Word.")
	}
	if note == "" && p.options.Channel() {
		note = local("渠道模拟，实际样式以粘贴结果为准", "Channel preview. Check the pasted result.")
	}
	if note == "" && p.options.Target == publication.HTML {
		note = local("原生阅读预览，浏览器呈现完整 CSS", "Reading preview. Full CSS is applied in a browser.")
	}
	if note == "" && !p.request.Rich && p.request.Offset >= 0 && len(p.result.Starts) != 0 {
		note = local("点击正文返回编辑", "Click text to return to the editor")
	}
	if p.err != nil && note == "" {
		note = p.err.Error()
		if errors.As(p.err, &character) {
			note = publication.UnsupportedPDFCharacter(s.local, character)
		}
	}
	w := bottom.Right() - left - 154
	c.Label(ellipsize(c, note, w, pal.textSize(11)), ui.Rect{X: left, Y: bottom.Y, Width: w, Height: 32}, gfx.TextStyle{Size: pal.textSize(11), Color: pal.muted})
}

func (p *publicationPanel) paintOptions(s *model, c *gfx.Canvas, pal colors, side ui.Rect) {
	local := s.local
	opts := &p.options
	y := side.Y
	line := func(id int, title, caption string, change func(), render bool) {
		w := min(side.Width*.42, 108)
		c.Label(ellipsize(c, title, w-6, pal.textSize(12)), ui.Rect{X: side.X, Y: y, Width: w, Height: 27}, gfx.TextStyle{Size: pal.textSize(12), Color: pal.inkSecondary})
		r := ui.Rect{X: side.X + w, Y: y, Width: side.Width - w, Height: 27}
		paintStyledButton(c, publicationTools.At(id), caption+"  ›", title+"  "+caption, gfx.Icon{}, r, btnSecondary, false, false, pal, func() {
			change()
			p.width = 0
			if render {
				p.refresh(s)
			}
		})
		y += min(float32(33), max(float32(29), side.Height/11.5))
	}
	defaults := local("跟随模板", "Template default")
	if name := opts.TemplateName(); name != nil {
		title := *name
		if title == "" {
			title = local("内置默认", "Built-in")
		}
		line(0, local("模板", "Template"), title, func() {
			names := []string{""}
			for _, item := range s.preferences.ExportTemplates.Set(string(opts.Target)).Items {
				names = append(names, item.Name)
			}
			*name = publication.CycleChoice(names, *name)
		}, true)
	}
	if opts.Target == publication.PDF {
		presets := map[string]string{"standard": local("标准", "Standard"), "compact": local("紧凑", "Compact"), "tech": local("技术", "Technical"), "academic": local("学术", "Academic"), "official": local("公文", "Official")}
		line(1, local("版式", "Layout"), presets[opts.Preset], func() { opts.Preset = publication.CycleChoice(publication.ProofPresets, opts.Preset) }, true)
		line(2, local("纸张", "Paper"), opts.Paper, func() { opts.Paper = publication.CycleChoice(publication.ProofPapers, opts.Paper) }, true)
		margin, size := defaults, defaults
		if opts.Margin != 0 {
			margin = strconv.Itoa(opts.Margin) + " mm"
		}
		if opts.BodyPt != 0 {
			size = strconv.Itoa(opts.BodyPt) + " pt"
		}
		line(3, local("页边距", "Margins"), margin, func() { opts.Margin = publication.CycleChoice(publication.ProofMargins, opts.Margin) }, true)
		line(4, local("正文字号", "Body size"), size, func() { opts.BodyPt = publication.CycleChoice(publication.ProofSizes, opts.BodyPt) }, true)
		modes := []string{local("单页", "Single page"), local("双页", "Two pages"), local("连续", "Continuous")}
		line(5, local("视图", "View"), modes[opts.Mode], func() {
			opts.Mode = (opts.Mode + 1) % len(modes)
			if opts.Mode == 1 {
				p.page -= p.page % 2
			}
			p.previousPage = -1
			p.scroll = 0
		}, false)
	} else if opts.Target == publication.HTML {
		caption := map[string]string{"": local("无衬线", "Sans serif"), "serif": local("衬线", "Serif"), "mono": local("等宽", "Monospace")}
		line(6, local("正文字体", "Body font"), caption[opts.BodyFont], func() { opts.BodyFont = publication.CycleChoice(publication.ProofFonts, opts.BodyFont) }, true)
	} else if opts.Channel() {
		widths := map[int]string{375: local("手机", "Phone"), 768: local("平板", "Tablet"), 1100: local("桌面", "Desktop")}
		line(7, local("预览宽度", "Width"), fmt.Sprintf("%s · %d", widths[opts.Width], opts.Width), func() {
			opts.Width = publication.CycleChoice(publication.ProofWidths, opts.Width)
			p.width, p.scroll = 0, 0
		}, false)
		if opts.Target == publication.WeChat {
			names := map[string]string{"wechat-blue": local("微信蓝", "WeChat blue"), "classic": local("经典", "Classic"), "editorial": local("杂志", "Editorial"), "dark-code": local("深色代码", "Dark code")}
			line(8, local("复制样式", "Copy style"), names[string(opts.Theme)], func() { opts.Theme = publication.CycleChoice(publication.ProofThemes, opts.Theme) }, true)
		}
	}
	if p.request.Source != p.request.Original || p.selection {
		line(9, local("范围", "Scope"), local("仅选区", "Selection only"), func() { p.selection = false }, true)
	}
	c.Fill(ui.Rect{X: side.X, Y: y + 1, Width: side.Width, Height: 1}, pal.border)
	y += 6
	caption := fmt.Sprintf("%s · %d", local("发布检查", "Preflight"), p.result.FindingCount())
	if p.result.OmittedPageIssues > 0 {
		caption = fmt.Sprintf(local("发布检查 · 前 %d/%d 项", "Preflight · First %d/%d"), len(p.result.Issues), p.result.FindingCount())
	}
	if p.scan.ready != nil {
		caption = local("正在检查…", "Checking…")
	} else if p.err != nil {
		caption = local("检查未完成", "Preflight incomplete")
	}
	c.Label(ellipsize(c, caption, side.Width-78, pal.textSize(12)), ui.Rect{X: side.X, Y: y, Width: side.Width - 78, Height: 28}, gfx.TextStyle{Size: pal.textSize(12), Weight: gfx.WeightSemibold, Color: pal.ink})
	paintStyledButton(c, publicationTools.At(10), local("刷新", "Refresh"), "", gfx.Icon{}, ui.Rect{X: side.Right() - 74, Y: y, Width: 74, Height: 27}, btnGhost, false, false, pal, func() { p.refresh(s) })
	y += 32
	if p.options.Target == publication.WeChat && len(p.result.Clip.LocalImagesPending) > 0 {
		cfg := s.imageHost.cfg
		canUpload := cfg.Mode == imagehost.ModeHTTP || cfg.Mode == imagehost.ModeS3
		label := local("上传待处理图片", "Upload pending images")
		if !canUpload {
			label = local("设置图床", "Configure image host")
		}
		if p.uploading.ready != nil {
			label = local("取消上传", "Cancel upload")
		}
		paintStyledButton(c, publicationTools.At(11), label, "", gfx.Icon{}, ui.Rect{X: side.X, Y: y, Width: side.Width, Height: 28}, btnSecondary, false, false, pal, func() {
			if !canUpload {
				p.close(s, true)
				openSettingsClean(s, settingsImageHost)
				return
			}
			p.upload(s)
		})
		y += 34
	}
	if !p.open {
		return
	}
	y = p.paintRepairEntry(s, c, pal, side, y)
	if !p.open || p.repair != nil {
		return
	}
	p.issueBounds = ui.Rect{X: side.X, Y: y, Width: side.Width, Height: max(0, side.Bottom()-y)}
	p.paintIssues(s, c, pal)
}

func (p *publicationPanel) paintIssues(s *model, c *gfx.Canvas, pal colors) {
	box := p.issueBounds
	if box.Height <= 0 {
		return
	}
	c.Clip(box)
	defer c.Unclip()
	if len(p.result.Issues) == 0 && p.err == nil && p.scan.ready == nil {
		msg := s.local("当前检查未发现问题", "No issues found in these checks")
		if p.result.Proof.Truncated {
			msg = s.local("预览范围内未发现问题", "No issues in the previewed pages")
		}
		if p.request.Rich {
			msg = s.local("此格式仅校验导出结果", "Output validation only for this format")
		}
		c.Label(ellipsize(c, msg, box.Width, pal.textSize(11)), ui.Rect{X: box.X, Y: box.Y, Width: box.Width, Height: 26}, gfx.TextStyle{Size: pal.textSize(11), Color: pal.muted})
	}
	p.paintIssueGroups(s, c, pal, box)
}

func (p *publicationPanel) paintIssueRow(s *model, c *gfx.Canvas, pal colors, row ui.Rect, i int) {
	issue := p.result.Issues[i]
	y := row.Y
	label := s.local(issue.ZH, issue.EN)
	if issue.Number != 0 {
		label = fmt.Sprintf(label, issue.Number)
	}
	if issue.CodeLines > 1 {
		label = fmt.Sprintf(s.local("%d 行代码过长", "%d long code lines"), issue.CodeLines)
	}
	if issue.Kind == "diagram-text" {
		label = fmt.Sprintf(s.local("图表 %s · 建议拆分", "Diagram %s · Split diagram"), publication.DiagramPoints(issue.DiagramPt))
		if p.result.Diagrams[issue.Block].Mode != "" && issue.Start >= 0 && (p.applied == nil || !p.applied.unresolved[issue.Block]) {
			label = fmt.Sprintf(s.local("图表 %s · 可试排", "Diagram %s · Try reflow"), publication.DiagramPoints(issue.DiagramPt))
		}
	}
	name := fmt.Sprintf("L%d  %s", issue.Line, label)
	if issue.Line == 0 {
		name = label
	}
	if p.applied != nil && p.applied.unresolved[issue.Block] && (issue.Kind == "orphan-heading" || issue.Kind == "orphan-line") {
		name = s.local("需手动调整", "Needs review") + " · " + name
	}
	id := publicationRows.At(i)
	ink := pal.inkSecondary
	if issue.Severity == publication.Warning {
		ink = pal.warning
	}
	if issue.Severity == publication.Error {
		ink = pal.danger
	}
	image := isImageFinding(issue)
	if image || issue.Replacement != "" {
		action := s.local("修正", "Fix")
		if image {
			action = s.local("图片", "Images")
			if issue.Kind == "missing" {
				action = s.local("修复", "Repair")
			}
		}
		disabled := p.request.Offset < 0 || s.mode == readMode || p.request.Rich || p.err != nil || p.selection
		if image {
			disabled = !p.canOpenImageFinding(s, issue)
		}
		paintStyledButton(c, publicationFix.At(i), action, "", gfx.Icon{}, ui.Rect{X: row.Right() - 58, Y: y + 3, Width: 58, Height: 26}, btnSecondary, false, disabled, pal, func() {
			if image {
				p.openImageFinding(s, issue)
			} else {
				p.fix(s, issue)
			}
		})
		row.Width -= 62
	}
	if !p.open {
		return
	}
	if c.Hovered() == id || c.FocusVisible() == id {
		c.Rounded(row, radiusSM, pal.hover)
	}
	c.Rounded(ui.Rect{X: row.X + 3, Y: y + 14, Width: 5, Height: 5}, 2.5, ink)
	c.Label(ellipsize(c, name, row.Width-18, pal.textSize(11.5)), ui.Rect{X: row.X + 13, Y: y, Width: row.Width - 16, Height: row.Height}, gfx.TextStyle{Size: pal.textSize(11.5), Color: ink})
	if issue.Start < 0 || p.request.Offset < 0 || p.request.Rich {
		return
	}
	c.HitWithOptions(id, row, name, gfx.HitOptions{Role: gfx.RoleButton, Hint: name})
	if c.Clicked(id) {
		p.jump(s, issue.Start)
		return
	}

}

func isImageFinding(issue publication.Issue) bool {
	return !issue.Generated && (issue.Kind == "image" || issue.Kind == "missing" || issue.Kind == "pending")
}

func (p *publicationPanel) canOpenImageFinding(s *model, issue publication.Issue) bool {
	return isImageFinding(issue) && s.mode != readMode && !p.request.Rich && p.request.Offset >= 0 && issue.Start >= 0 && issue.Start < len(p.request.Source)
}

func (p *publicationPanel) openImageFinding(s *model, issue publication.Issue) {
	if !p.canOpenImageFinding(s, issue) || !p.request.matches(s) {
		return
	}
	offset := issue.Start + p.request.Offset
	p.close(s, true)
	openDocumentAssets(s)
	if a := s.media.manager.documentAssets; a != nil {
		for n, ref := range a.refs {
			if ref.Start == offset {
				a.index = n
				a.inspect(s)
				if issue.Kind == "missing" {
					if err := a.startImageRepair(s, false); err != nil {
						a.status = markdownmedia.AssetErrorText(s.effectiveLocale(), err)
					}
				}
				break
			}
		}
	}
}
