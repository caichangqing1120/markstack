package main

import (
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

func (state *model) onPanePointer(event gfx.PointerEvent) gfx.EventResult {
	if state.session.Pending() != nil || state.tree.fileAction == fileActionTrashConfirm {
		state.chrome.paneDragging = gfx.ID{}
		return gfx.EventResult{}
	}
	if event.Kind == gfx.PointerDown && event.Button == gfx.PointerButtonPrimary && (event.Target == sidebarResizeID || event.Target == outlineResizeID || event.Target == refPaneDividerID) {
		if event.DoubleClick() {
			state.chrome.paneDragging = gfx.ID{}
			if event.Target == refPaneDividerID {
				rp := &state.panels.refPane
				rp.layout.Resize(rp.geometry, rp.geometry.Span/2)
				rp.afterLayout(state)
			} else if event.Target == sidebarResizeID {
				state.panes.SidebarWidth = 0
				state.saveSidebarWidth()
			} else if state.aiChat.selected {
				state.panes.ChatWidth = 0
			} else {
				state.panes.OutlineWidth = 0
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
		if state.chrome.paneDragging == refPaneDividerID {
			state.panels.refPane.afterLayout(state)
		} else if state.chrome.paneDragging == sidebarResizeID {
			state.saveSidebarWidth()
		}
		state.chrome.paneDragging = gfx.ID{}
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	if event.Kind != gfx.PointerMove {
		return gfx.EventResult{}
	}
	if state.chrome.paneDragging == refPaneDividerID {
		state.panels.refPane.resize(event.X, event.Y)
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	sidebar, outline := state.panes.Widths(event.Viewport.Width, state.aiChat.selected)
	if state.chrome.paneDragging == sidebarResizeID {
		state.panes.ResizeSidebar(event.Viewport.Width, event.X)
	} else if outline > 0 {
		state.panes.ResizeRight(event.Viewport.Width-sidebar, event.Viewport.Width-event.X, state.aiChat.selected)
	}
	return gfx.EventResult{Handled: true, Repaint: true}
}

func (state *model) onPaneKey(event gfx.KeyEvent) gfx.EventResult {
	if event.Release || state.session.Pending() != nil || state.tree.fileAction == fileActionTrashConfirm || event.Modifiers != 0 {
		return gfx.EventResult{}
	}
	if event.Target == refPaneDividerID && state.panels.refPane.open {
		if event.Key == gfx.KeyEscape {
			state.chrome.paneDragging = gfx.ID{}
			return gfx.EventResult{Handled: true, Repaint: true, Focus: (eventRouter{state: state}).activeEditorFocus()}
		}
		return state.panels.refPane.resizeKey(event)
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
	sidebar, outline := state.panes.Widths(state.chrome.viewport.Width, state.aiChat.selected)
	if event.Target == sidebarResizeID && sidebar > 0 {
		state.panes.ResizeSidebar(state.chrome.viewport.Width, sidebar+direction)
		state.saveSidebarWidth()
	} else if event.Target == outlineResizeID && outline > 0 {
		state.panes.ResizeRight(state.chrome.viewport.Width-sidebar, outline-direction, state.aiChat.selected)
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
