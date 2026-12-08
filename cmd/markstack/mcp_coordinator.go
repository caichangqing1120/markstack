package main

import (
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// mcpCoordinator encapsulates local MCP server lifecycle, MCP tool/resource
// execution, workspace export approval, and the external MCP resource picker.
// Host interactions flow through state's subsystem fields (mcp, ai, session,
// preferences, runtime, panels, aiChat, and invalidator).
type mcpCoordinator struct {
	state *model
}

// Thin delegating shims retained for callers outside the MCP file partition:
// - main.go, ai_mcp_v4_test.go, settings_redesign_test.go, settings_sync_test.go,
//   v05_headless_audit_test.go, v06_headless_audit_test.go
// - labs.go, labs_gating_test.go, settings_ai_mcp.go
// - ai_at_mentions.go, ai_chat_panel.go, ai_copilot.go, ai_prompt_bar.go, ai_mcp_test.go
// - command_palette.go, ui.go, app_events.go

func (state *model) loadAIConfig() {
	mcpCoordinator{state: state}.loadAIConfig()
}

func (state *model) startConfiguredMCPServer() {
	mcpCoordinator{state: state}.startConfiguredServer()
}

func (state *model) applyMCPServer(previousPort int, preferred bool) {
	mcpCoordinator{state: state}.applyServer(previousPort, preferred)
}

func (state *model) startMCPServerForTest(port int, runtimePath string) error {
	return mcpCoordinator{state: state}.startServerForTest(port, runtimePath)
}

func (state *model) mcpResourcesEnabled() bool {
	return mcpCoordinator{state: state}.resourcesEnabled()
}

func (state *model) syncMCPResources() {
	mcpCoordinator{state: state}.syncResources()
}

func (state *model) openMCPReferencePicker(bar *aiPromptBar) {
	mcpCoordinator{state: state}.openReferencePicker(bar)
}

func (state *model) openAIChatMCPPicker() {
	mcpCoordinator{state: state}.openAIChatPicker()
}

func (state *model) openMCPInsertPicker() {
	mcpCoordinator{state: state}.openInsertPicker()
}

func (state *model) visibleMCPPicker() *mcpResourcePicker {
	return mcpCoordinator{state: state}.visiblePicker()
}

func (state *model) closeMCPPicker() gfx.ID {
	return mcpCoordinator{state: state}.closePicker()
}

func (state *model) onMCPPickerKey(event gfx.KeyEvent) gfx.EventResult {
	return mcpCoordinator{state: state}.onPickerKey(event)
}

func (state *model) scrollMCPPicker(event gfx.ScrollEvent) gfx.EventResult {
	return mcpCoordinator{state: state}.scrollPicker(event)
}

func (state *model) paintMCPPicker(canvas *gfx.Canvas, palette colors, editor ui.Rect) {
	mcpCoordinator{state: state}.paintPicker(canvas, palette, editor)
}
