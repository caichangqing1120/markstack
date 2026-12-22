package main

import (
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"markstack/internal/workspace"
)

func (state *model) paintSource(canvas *gfx.Canvas, theme ui.Theme, palette colors, bounds ui.Rect) {
	if bounds.Width < 40 || bounds.Height < 64 {
		return
	}
	state.sourceRect = bounds
	sourceTheme := theme
	sourceTheme.Border = palette.background
	sourceTheme.Ring = palette.background
	sourceTheme.Input = ui.Color{}
	sourceTheme.Metrics.FontSizeM = float32(state.preferences.SourceSize)
	current := state.session.Current()
	if current.Kind == workspace.CodeKind && state.preferences.CodeSize != 0 {
		sourceTheme.Metrics.FontSizeM = state.preferences.CodeFontSize()
	}
	value := current.Text()
	focused := canvas.Focused() == sourceID
	selection := current.Editor.Selection()
	byteAt := current.Editor.ByteOffset
	if current.Kind == workspace.MarkdownKind && !current.ReadOnly() && !current.Composing() {
		state.stats.Update(value)
		if state.stats.OffsetsValid {
			byteAt = state.stats.ByteAt
		}
	}
	label := state.local("Markdown 源码编辑器", "Markdown source editor")
	switch current.Kind {
	case workspace.RichHTMLKind:
		label = state.local("HTML 原文编辑器", "HTML source editor")
	case workspace.CodeKind:
		label = state.local("代码编辑器", "Code editor")
	case workspace.PlainKind:
		label = state.local("纯文本编辑器", "Plain text editor")
	}
	snapshot := components.CodeEditorSnapshot{
		ID: sourceID, Label: label, Value: value,
		TabWidth:    state.preferences.TabWidth(),
		ScrollbarID: sourceScrollbarID,
		Placeholder: state.local("开始写作…", "Start writing…"), Focused: focused, ShowCaret: focused,
		SelectionStart: byteAt(selection.Start),
		SelectionEnd:   byteAt(selection.End),
		Caret:          byteAt(current.Editor.Caret()),
	}
	snapshot.MonoFace = state.codeFace()
	if current.ReadOnly() {
		snapshot.Label = largeFilePreviewLabel(state.local)
		snapshot.ReadOnly = true
		snapshot.ShowCaret = false
		snapshot.Wrap = true
		snapshot.FontSize = sourceTheme.Metrics.FontSizeM
		state.source.Paint(canvas, sourceTheme, bounds, snapshot)
		return
	}
	if marked, composing := current.Editor.Composition(); composing {
		snapshot.CompositionStart = byteOffsetOfRune(value, marked.Start)
		snapshot.CompositionEnd = byteOffsetOfRune(value, marked.End)
	}
	canvas.Clip(bounds.Inset(gfx.All(4)))
	snapshot.FontSize, snapshot.Wrap, snapshot.Language = float32(state.preferences.SourceSize), true, "markdown"
	if current.Kind == workspace.RichHTMLKind {
		snapshot.Language, snapshot.LineNumbers = "html", true
	} else if current.Kind == workspace.CodeKind {
		snapshot.HorizontalScrollbarID = sourceHorizontalScrollbarID
		language := codeLanguage(current.Path)
		if language == "" {
			language = codeLanguage(current.Title)
		}
		state.codeHighlight.Prepare(current.ID, value, language, palette, state.dark)
		snapshot.Language, snapshot.LineNumbers, snapshot.CurrentLine, snapshot.MatchBrackets, snapshot.Wrap = language, true, true, true, false
		if len(state.codeHighlight.lines) > 0 {
			snapshot.HighlightLine = func(_ string, lineIndex int, line string, runs []components.CodeEditorRun) []components.CodeEditorRun {
				return state.codeHighlight.Runs(lineIndex, line, runs)
			}
		}
	} else if current.Kind == workspace.PlainKind {
		snapshot.Language = ""
	} else if current.Kind == workspace.MarkdownKind {
		applySourceFolds(state, &snapshot)
		snapshot.Decorations = buildSourceSpellDecorations(state, value)
		if state.writing.sentence && !current.Composing() {
			state.stats.Update(value)
			row := state.stats.LineAt(snapshot.Caret)
			lineStart, lineEnd := state.stats.LineStarts[row], len(value)
			if row+1 < len(state.stats.LineStarts) {
				lineEnd = state.stats.LineStarts[row+1]
			}
			start, end := sentenceRange(value[lineStart:lineEnd], snapshot.Caret-lineStart)
			start, end = start+lineStart, end+lineStart
			snapshot.HighlightLine = func(_ string, index int, line string, runs []components.CodeEditorRun) []components.CodeEditorRun {
				if index < 0 || index >= len(state.stats.LineStarts) {
					return markdownSourceRuns(line, palette, runs)
				}
				at := state.stats.LineStarts[index]
				return state.writing.sentenceSourceRuns(line, palette, runs, start-at, end-at)
			}
		} else if state.preferences.FocusMode && !current.Composing() {
			first, last := state.sourceFocusLines(snapshot.Caret)
			snapshot.HighlightLine = func(_ string, index int, line string, runs []components.CodeEditorRun) []components.CodeEditorRun {
				return state.writing.sourceFocusRuns(line, palette, runs, index < first || index > last)
			}
		} else {
			snapshot.Highlight = func(_ string, line string, runs []components.CodeEditorRun) []components.CodeEditorRun {
				return markdownSourceRuns(line, palette, runs)
			}
		}
	}
	composingConfirmation := state.confirmationCompositionFocus() == sourceID
	if composingConfirmation {
		canvas.PushFocusScope(confirmScope)
	}
	frame := bounds
	if current.Kind == workspace.MarkdownKind && state.preferences.TypewriterMode {
		frame.Y += state.sourceShift
	}
	state.source.Paint(canvas, sourceTheme, frame, snapshot)
	if len(snapshot.FoldMarkers) > 0 {
		checkSourceFoldClick(state, canvas)
	}
	if view := state.navHistory.views[current]; view != nil && view.restoreScroll {
		view.restoreScroll = false
		if state.viewport.PendingSourceAnchor < 0 && snapshot.SelectionStart == snapshot.SelectionEnd && snapshot.Caret == view.position.Offset {
			state.source.SetScrollY(view.position.SourceScroll)
			canvas.RequestFrame()
		}
	}
	if maxScroll := state.source.MaxScrollY(); maxScroll > 0 {
		height := max(0, bounds.Height-16)
		if !snapshot.HorizontalScrollbarID.IsZero() {
			height = max(0, height-12)
		}
		track := ui.Rect{X: frame.X + frame.Width - 13, Y: frame.Y + 8, Width: 10, Height: height}
		geometry := components.BeginScrollArea(nil, sourceTheme, track, ui.Size{Width: 10, Height: height + maxScroll}).Offset(0, state.source.ScrollY()).Geometry()
		thumb := palette.muted
		thumb.Alpha *= 0.65
		canvas.Rounded(geometry.VerticalThumb, 5, thumb)
		track.X -= 10
		paintNavigationMarks(state, canvas, palette, track, true)
	}
	if current.Kind == workspace.MarkdownKind && !state.paintSourceAnchor(canvas, snapshot.Caret) && focused && state.preferences.TypewriterMode {
		key := writingCaret{document: current.ID, mode: state.mode, offset: snapshot.Caret, viewport: bounds, source: value}
		if caret, ok := state.source.CaretBounds(); ok {
			previous := state.sourceWritingScroll()
			target := previous + caret.Y + caret.Height/2 - (bounds.Y + bounds.Height/2)
			state.setSourceWritingScroll(state.writing.followCaret(canvas, key, previous, target))
			if previous != state.sourceWritingScroll() {
				canvas.RequestFrame()
			}
		}
	}
	if composingConfirmation {
		canvas.PopFocusScope()
	}
	canvas.Unclip()
}
