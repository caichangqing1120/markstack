package main

import (
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

func (state *model) paneWidths(viewport float32) (sidebar, outline float32) {
	if state.sidebar {
		preferred := state.chrome.sidebarWidth
		if preferred == 0 {
			preferred = min(280, max(224, viewport*0.18))
		}
		sidebar = min(max(190, preferred), min(420, max(190, viewport-500)))
	}
	remaining := viewport - sidebar
	if state.outline && state.aiChat.selected && remaining > 620 {
		preferred := state.ai.chatWidth
		if preferred == 0 {
			preferred = 320
		}
		outline = aiChatPaneWidth(remaining, preferred)
	} else if state.outline && !state.aiChat.selected && remaining > 770 {
		preferred := state.chrome.outlineWidth
		if preferred == 0 {
			preferred = 184
		}
		outline = min(max(160, preferred), min(360, remaining-500))
	}
	return sidebar, outline
}

func aiChatPaneWidth(remaining, preferred float32) float32 {
	return min(max(260, preferred), min(480, remaining-300))
}

func (state *model) resizeRightPane(remaining, preferred float32) {
	if state.aiChat.selected {
		state.ai.chatWidth = aiChatPaneWidth(remaining, preferred)
	} else {
		state.chrome.outlineWidth = min(max(160, preferred), min(360, remaining-500))
	}
}

func (state *model) onPanePointer(event gfx.PointerEvent) gfx.EventResult {
	if state.session.Pending() != nil || state.tree.fileAction == fileActionTrashConfirm {
		state.chrome.paneDragging = gfx.ID{}
		return gfx.EventResult{}
	}
	if event.Kind == gfx.PointerDown && event.Button == gfx.PointerButtonPrimary && (event.Target == sidebarResizeID || event.Target == outlineResizeID) {
		if event.DoubleClick() {
			state.chrome.paneDragging = gfx.ID{}
			if event.Target == sidebarResizeID {
				state.chrome.sidebarWidth = 0
				state.saveSidebarWidth()
			} else if state.aiChat.selected {
				state.ai.chatWidth = 0
			} else {
				state.chrome.outlineWidth = 0
			}
			return gfx.EventResult{Handled: true, Repaint: true}
		}
		state.chrome.paneDragging = event.Target
		return gfx.EventResult{Handled: true}
	}
	if state.chrome.paneDragging.IsZero() {
		return gfx.EventResult{}
	}
	if event.Kind == gfx.PointerUp {
		if state.chrome.paneDragging == sidebarResizeID {
			state.saveSidebarWidth()
		}
		state.chrome.paneDragging = gfx.ID{}
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	if event.Kind != gfx.PointerMove {
		return gfx.EventResult{}
	}
	sidebar, outline := state.paneWidths(event.Viewport.Width)
	if state.chrome.paneDragging == sidebarResizeID {
		state.chrome.sidebarWidth = min(max(190, event.X), min(420, max(190, event.Viewport.Width-500)))
	} else if outline > 0 {
		state.resizeRightPane(event.Viewport.Width-sidebar, event.Viewport.Width-event.X)
	}
	return gfx.EventResult{Handled: true, Repaint: true}
}

func (state *model) onPaneKey(event gfx.KeyEvent) gfx.EventResult {
	if event.Release || state.session.Pending() != nil || state.tree.fileAction == fileActionTrashConfirm || event.Modifiers != 0 {
		return gfx.EventResult{}
	}
	if event.Target != sidebarResizeID && event.Target != outlineResizeID {
		return gfx.EventResult{}
	}
	direction := float32(0)
	switch event.Key {
	case gfx.KeyLeft:
		direction = -16
	case gfx.KeyRight:
		direction = 16
	default:
		return gfx.EventResult{}
	}
	sidebar, outline := state.paneWidths(state.chrome.paneViewport)
	if event.Target == sidebarResizeID && sidebar > 0 {
		state.chrome.sidebarWidth = min(max(190, sidebar+direction), min(420, max(190, state.chrome.paneViewport-500)))
		state.saveSidebarWidth()
	} else if event.Target == outlineResizeID && outline > 0 {
		state.resizeRightPane(state.chrome.paneViewport-sidebar, outline-direction)
	} else {
		return gfx.EventResult{}
	}
	return gfx.EventResult{Handled: true, Repaint: true}
}

func (state *model) paintPaneResize(canvas *gfx.Canvas, size ui.Size, sidebar, outline, statusHeight, top float32) {
	height := max(0, size.Height-top-statusHeight)
	if sidebar > 0 {
		label := state.local("调整文件侧栏宽度", "Resize file sidebar")
		canvas.HitWithOptions(sidebarResizeID, ui.Rect{X: sidebar - 4, Y: top, Width: 8, Height: height}, label, gfx.HitOptions{
			Role: gfx.RoleSlider, Cursor: gfx.PointerCursorResizeHorizontal, Hint: state.local("拖动调整文件侧栏宽度", "Drag to resize file sidebar"),
		})
	}
	if outline > 0 {
		label, hint := state.local("调整大纲宽度", "Resize outline pane"), state.local("拖动调整大纲宽度", "Drag to resize outline pane")
		if state.aiChat.selected {
			label = state.local("调整 AI 助手宽度", "Resize AI assistant")
			hint = label
		}
		canvas.HitWithOptions(outlineResizeID, ui.Rect{X: size.Width - outline - 4, Y: top, Width: 8, Height: height}, label, gfx.HitOptions{
			Role: gfx.RoleSlider, Cursor: gfx.PointerCursorResizeHorizontal, Hint: hint,
		})
	}
}
