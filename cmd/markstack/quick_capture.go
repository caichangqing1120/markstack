package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
	"markstack/cmd/markstack/vivaapp"
	"markstack/internal/editorcore"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

var (
	quickCaptureScope       = controlTree.ID(page, "quick-capture-scope")
	quickCaptureBackdropID  = controlTree.ID(page, "quick-capture-backdrop")
	quickCaptureInputID     = controlTree.ID(page, "quick-capture-input")
	quickCaptureSaveID      = controlTree.ID(page, "quick-capture-save")
	quickCaptureOpenDailyID = controlTree.ID(page, "quick-capture-open-daily")
	quickCaptureCancelID    = controlTree.ID(page, "quick-capture-cancel")
)

var quickCaptureGlobalShortcut = vivaapp.GlobalShortcut{
	Modifiers: gfx.ModifierAlt | gfx.ModifierShift,
	Key:       "SPACE",
}

type quickCaptureState struct {
	open              bool
	editor            *text.Editor
	input             vivaapp.TextInput
	returnFocus       gfx.ID
	rect              ui.Rect
	shortcutInstalled bool
}

func (state *model) installGlobalQuickCapture() {
	if state.runtime.isDetachedWindow || state.quickCapture.shortcutInstalled {
		return
	}
	stop, err := vivaapp.RegisterGlobalShortcut(quickCaptureGlobalShortcut, func() {
		_ = state.dispatchUIAsync(context.Background(), func() {
			state.toggleQuickCapture()
		})
	})
	if err != nil {
		// Wayland and unsupported environments gracefully fall back to in-app shortcut.
		return
	}
	state.quickCapture.shortcutInstalled = true
	if stop != nil {
		state.runtime.shutdownHooks = append(state.runtime.shutdownHooks, stop)
	}
}

func (state *quickCaptureState) ensureQuickCaptureEditor() *text.Editor {
	if state.editor == nil {
		state.editor = text.NewEditor("")
	}
	return state.editor
}

func (state *model) toggleQuickCapture() {
	if state.quickCapture.open {
		state.closeQuickCapture()
		return
	}
	state.openQuickCaptureModal()
}

func (state *model) openQuickCaptureModal() {
	if !state.pendingCompositionFocus().IsZero() {
		return
	}
	state.quickCapture.ensureQuickCaptureEditor()
	state.quickCapture.open = true
	state.quickCapture.returnFocus = state.aiCtrl().aiDocumentFocus()
	state.focusRequest = quickCaptureInputID
	state.invalidator.Invalidate()
}

func (state *model) closeQuickCapture() gfx.ID {
	if !state.quickCapture.open {
		return gfx.ID{}
	}
	state.quickCapture.open = false
	state.quickCapture.rect = ui.Rect{}
	focus := state.quickCapture.returnFocus
	if focus.IsZero() {
		focus = state.aiCtrl().aiDocumentFocus()
	}
	state.focusRequest = focus
	state.invalidator.Invalidate()
	return focus
}

func (state *model) commitQuickCapture(openAfter bool) bool {
	if !state.quickCapture.open || state.quickCapture.editor == nil {
		return false
	}
	if _, composing := state.quickCapture.editor.Composition(); composing {
		return false
	}
	raw := strings.TrimSpace(state.quickCapture.editor.CommittedString())
	if raw == "" {
		if openAfter {
			state.closeQuickCapture()
			state.openDailyNote()
		}
		return false
	}
	now := state.aux.currentDailyClock()
	stamp := now.Format("15:04")
	normalizedRaw := strings.ReplaceAll(strings.ReplaceAll(raw, "\r\n", " "), "\n", " ")
	entryLine := "- " + stamp + " " + normalizedRaw

	if state.session.Root != "" {
		rel := session.DailyNoteRelativePath(now)
		fullPath := filepath.Join(state.session.Root, rel)
		if openIdx, openDoc := state.findOpenTabByPath(fullPath); openDoc != nil && !openDoc.ReadOnly() {
			wasClean := !openDoc.Dirty()
			committed := openDoc.Editor.CommittedString()
			nl := openDoc.Newline()
			prefix := ""
			if len(committed) > 0 && !strings.HasSuffix(committed, "\n") {
				prefix = nl
			}
			appendText := prefix + entryLine + nl
			endRunes := utf8.RuneCountInString(committed)
			afterRunes := endRunes + utf8.RuneCountInString(appendText)
			if err := openDoc.EditRange(len(committed), len(committed), appendText, session.RangeEditSelection{
				Before: openDoc.Editor.Selection(),
				After:  text.Range{Start: afterRunes, End: afterRunes},
			}); err != nil {
				showFeedback(state, feedbackError, err.Error(), err.Error())
				return false
			}
			state.deactivateRenderedView(openDoc)
			if wasClean {
				_ = state.session.Save(openIdx, openDoc.Path)
			}
		} else {
			created := false
			snapshot, readErr := workspace.Load(fullPath)
			if errors.Is(readErr, os.ErrNotExist) {
				if wsRoot, rootErr := os.OpenRoot(state.session.Root); rootErr == nil {
					_ = wsRoot.Mkdir(session.DailyNotesDir, 0755)
					_ = wsRoot.Close()
				}
				initial := state.renderDailyNoteInitialBody(now)
				if !strings.HasSuffix(initial, "\n") {
					initial += "\n"
				}
				initial += entryLine + "\n"
				initial = editorcore.NormalizeMarkdownNewlines(initial, state.preferences.NewlineForNewFiles())
				if _, createErr := workspace.CreateMarkdown(state.session.Root, rel, []byte(initial)); createErr != nil {
					showFeedback(state, feedbackError, createErr.Error(), createErr.Error())
					return false
				}
				created = true
			} else if readErr == nil {
				content, nl := snapshot.Text, snapshot.Newline
				appendText := ""
				if len(content) > 0 && !strings.HasSuffix(content, "\n") {
					appendText = nl
				}
				appendText += entryLine + nl
				encoded, encodeErr := snapshot.EncodePatches([]workspace.TextPatch{{Start: len(content), End: len(content), Text: appendText}})
				if encodeErr != nil {
					showFeedback(state, feedbackError, encodeErr.Error(), encodeErr.Error())
					return false
				}
				if _, saveErr := workspace.Write(snapshot, encoded); saveErr != nil {
					showFeedback(state, feedbackError, saveErr.Error(), saveErr.Error())
					return false
				}
			} else {
				showFeedback(state, feedbackError, readErr.Error(), readErr.Error())
				return false
			}
			if daemon := workspace.PeekVaultDaemon(state.session.Root); daemon != nil {
				daemon.MarkDirty("")
			}
			if created {
				state.refresh()
			}
		}
	} else {
		state.openDailyNote()
		if cur := state.session.Current(); cur != nil && !cur.ReadOnly() {
			committed := cur.Editor.CommittedString()
			nl := cur.Newline()
			prefix := ""
			if len(committed) > 0 && !strings.HasSuffix(committed, "\n") {
				prefix = nl
			}
			appendText := prefix + entryLine + nl
			endRunes := utf8.RuneCountInString(committed)
			afterRunes := endRunes + utf8.RuneCountInString(appendText)
			_ = cur.EditRange(len(committed), len(committed), appendText, session.RangeEditSelection{
				Before: cur.Editor.Selection(),
				After:  text.Range{Start: afterRunes, End: afterRunes},
			})
			state.deactivateRenderedView(cur)
		}
	}

	state.quickCapture.editor = text.NewEditor("")
	state.closeQuickCapture()
	if openAfter && state.session.Root != "" {
		state.openDailyNote()
	}
	message := fmt.Sprintf(state.local("已记入今日笔记 · %s", "Captured to Daily Note · %s"), stamp)
	state.message = message
	state.showToast(message, message)
	return true
}

func (state *model) findOpenTabByPath(fullPath string) (int, *session.Document) {
	clean := filepath.Clean(fullPath)
	for i, doc := range state.session.Tabs {
		if doc.Path != "" && filepath.Clean(doc.Path) == clean {
			return i, doc
		}
	}
	return -1, nil
}

func (state *model) onQuickCaptureKey(event gfx.KeyEvent) gfx.EventResult {
	if !state.quickCapture.open || event.Release {
		return gfx.EventResult{}
	}
	if state.quickCapture.editor != nil {
		if _, composing := state.quickCapture.editor.Composition(); composing {
			return gfx.EventResult{}
		}
	}
	if event.Key == gfx.KeyEscape && event.Modifiers == 0 {
		return gfx.EventResult{Handled: true, Repaint: true, Focus: state.closeQuickCapture()}
	}
	if event.Key == gfx.KeyEnter && (event.Modifiers == 0 || event.Modifiers == primaryModifier()) {
		openDaily := event.Modifiers == primaryModifier()
		state.commitQuickCapture(openDaily)
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	return gfx.EventResult{}
}

func (state *model) paintQuickCaptureModal(canvas *gfx.Canvas, theme ui.Theme, palette colors, viewport ui.Rect) {
	if !state.quickCapture.open || viewport.Width < 260 || viewport.Height < 160 {
		state.quickCapture.rect = ui.Rect{}
		return
	}
	editor := state.quickCapture.ensureQuickCaptureEditor()
	local := state.local
	boxW := min(float32(520), viewport.Width-28)
	boxH := float32(138)
	box := ui.Rect{
		X:      viewport.X + (viewport.Width-boxW)/2,
		Y:      max(topBarHeight+16, viewport.Height*0.22),
		Width:  boxW,
		Height: boxH,
	}
	state.quickCapture.rect = box

	canvas.PushLayer(layerQuickCapture)
	defer canvas.PopLayer()
	canvas.PushFocusScope(quickCaptureScope)
	defer canvas.PopFocusScope()

	canvas.Fill(viewport, gfx.RGBA(0, 0, 0, 0.24))
	canvas.HitWithOptions(quickCaptureBackdropID, viewport, local("关闭灵感速记窗", "Close Quick Capture"), gfx.HitOptions{
		Role:      gfx.RoleButton,
		Backdrop:  true,
		SkipFocus: true,
	})
	if canvas.Clicked(quickCaptureBackdropID) {
		state.closeQuickCapture()
		return
	}
	paintPopoverSurface(canvas, palette, box)
	canvas.SetEscapeTarget(quickCaptureBackdropID)

	pad := float32(14)
	inner := box.Inset(gfx.All(pad))
	now := state.aux.currentDailyClock()
	title := local("⚡ 灵感速记 · Daily Capture", "⚡ Quick Capture · Daily Note")
	sub := now.Format("2006-01-02 15:04")
	subW := canvas.TextWidth(sub, palette.textSize(11)) + 4
	canvas.Label(title, ui.Rect{X: inner.X, Y: inner.Y, Width: max(40, inner.Width-subW-8), Height: 20}, gfx.TextStyle{
		Size: palette.textSize(12.5), Weight: gfx.WeightSemibold, Color: palette.ink,
	})
	canvas.Label(sub, ui.Rect{X: inner.X + inner.Width - subW, Y: inner.Y + 1, Width: subW, Height: 20}, gfx.TextStyle{
		Size: palette.textSize(11), Color: palette.muted,
	})

	field := ui.Rect{X: inner.X, Y: inner.Y + 28, Width: inner.Width, Height: 34}
	value := editor.String()
	focused := canvas.Focused() == quickCaptureInputID
	components.PaintInput(canvas, theme, field, components.InputSnapshot{
		ID:              quickCaptureInputID,
		Label:           local("灵感速记输入", "Quick capture thought"),
		Placeholder:     local("记录闪念，回车即刻归档至今日日记…", "Capture a thought — Enter appends to today's Daily Note…"),
		Value:           value,
		Focused:         focused,
		PlatformEditing: focused && value != "",
		ShowCaret:       focused,
		NavigationKeys:  true,
	})
	if state.focusRequest == quickCaptureInputID {
		if _, eventPass := canvas.ClickTarget(); !eventPass {
			canvas.RequestFocus(quickCaptureInputID)
			state.focusRequest = gfx.ID{}
		}
	}

	btnY := inner.Y + inner.Height - 28
	saveLabel := local("记入今日笔记 ↵", "Save to Daily ↵")
	openLabel := local("打开今日日记", "Open Daily Note")
	cancelLabel := local("取消", "Cancel")

	saveW := max(116, canvas.TextWidthWeight(saveLabel, palette.textSize(11.5), gfx.WeightSemibold)+22)
	cancelW := max(62, canvas.TextWidthWeight(cancelLabel, palette.textSize(11.5), gfx.WeightSemibold)+18)
	openW := max(96, canvas.TextWidthWeight(openLabel, palette.textSize(11.5), gfx.WeightSemibold)+18)

	paintStyledButton(canvas, quickCaptureSaveID, saveLabel, saveLabel, gfx.Icon{}, ui.Rect{
		X: inner.X + inner.Width - saveW, Y: btnY, Width: saveW, Height: 28,
	}, btnPrimary, false, strings.TrimSpace(value) == "", palette, func() {
		state.commitQuickCapture(false)
	})
	paintStyledButton(canvas, quickCaptureCancelID, cancelLabel, cancelLabel, gfx.Icon{}, ui.Rect{
		X: inner.X + inner.Width - saveW - cancelW - 6, Y: btnY, Width: cancelW, Height: 28,
	}, btnGhost, false, false, palette, func() {
		state.closeQuickCapture()
	})
	if inner.Width >= saveW+cancelW+openW+18 {
		paintStyledButton(canvas, quickCaptureOpenDailyID, openLabel, openLabel, gfx.Icon{}, ui.Rect{
			X: inner.X, Y: btnY, Width: openW, Height: 28,
		}, btnSecondary, false, false, palette, func() {
			if strings.TrimSpace(value) != "" {
				state.commitQuickCapture(true)
			} else {
				state.closeQuickCapture()
				state.openDailyNote()
			}
		})
	}
}
