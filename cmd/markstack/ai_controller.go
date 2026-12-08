package main

import (
	"context"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"markstack/internal/aiclient"
	"markstack/internal/editproposal"
	"markstack/internal/mcpclient"
)

// aiController encapsulates AI assistant workflows (copilot actions, streaming,
// prompt bar, chat panel, @-mentions, ghost text, editorial review, model switcher,
// edit/export proposals, and AI/MCP settings forms & probes) out of *model.
//
// It is a zero-allocation value wrapper around *model obtained via state.aiCtrl().
type aiController struct {
	state *model
}

func (state *model) aiCtrl() aiController {
	return aiController{state: state}
}

// =============================================================================
// Thin external *model compatibility shims
//
// All 136 AI/proposal/settings-AI routine implementations live on aiController
// (134 extracted *model methods + enqueueAIChatReplyWithMode + runAIGraphLinksAction).
// The 1-line delegating shims below preserve call sites in files outside this
// refactor partition; callers can migrate mechanically from state.<fn>(...) to
// state.aiCtrl().<fn>(...) and delete the corresponding shim group.
// =============================================================================

// AI @-mentions (2 shims)
func (state *model) onAIMentionKey(event gfx.KeyEvent) gfx.EventResult {
	return state.aiCtrl().onAIMentionKey(event)
} // app_events.go
func (state *model) paintAIMentionPopup(canvas *gfx.Canvas, palette colors, viewport ui.Rect) {
	state.aiCtrl().paintAIMentionPopup(canvas, palette, viewport)
} // ui.go

// AI chat panel & right-pane routing (11 shims)
func (state *model) aiChatVisible() bool             { return state.aiCtrl().aiChatVisible() }    // app_events.go, app_shortcuts.go, main.go, mcp_resources.go
func (state *model) toggleAIChatPanel()              { state.aiCtrl().toggleAIChatPanel() }       // app_shortcuts.go, command_palette.go, menubar.go, native_menubar.go, ui.go
func (state *model) selectRightPane(tab string)      { state.aiCtrl().selectRightPane(tab) }      // backlinks.go, graph_view.go, workspace_prompts.go
func (state *model) toggleOutlinePane()              { state.aiCtrl().toggleOutlinePane() }       // app_shortcuts.go, command_palette.go, menubar.go, native_menubar.go, ui.go
func (state *model) restoreAIChatFocus()             { state.aiCtrl().restoreAIChatFocus() }      // formatting_toolbar.go
func (state *model) sendAIChat(prompt string) bool   { return state.aiCtrl().sendAIChat(prompt) } // workspace_prompts.go
func (state *model) stopAIChat()                     { state.aiCtrl().stopAIChat() }              // ui_dispatch.go
func (state *model) aiChatTextInput() *app.TextInput { return state.aiCtrl().aiChatTextInput() }  // main.go
func (state *model) onAIChatKey(event gfx.KeyEvent) gfx.EventResult {
	return state.aiCtrl().onAIChatKey(event)
} // app_events.go
func (state *model) onAIChatScroll(event gfx.ScrollEvent) gfx.EventResult {
	return state.aiCtrl().onAIChatScroll(event)
} // app_events.go
func (state *model) paintAIChat(canvas *gfx.Canvas, palette colors, bounds ui.Rect) {
	state.aiCtrl().paintAIChat(canvas, palette, bounds)
} // backlinks.go

// AI copilot, targets, streaming & actions (14 shims)
func (state *model) aiStreamPhase(stage aiclient.StreamStage) string {
	return state.aiCtrl().aiStreamPhase(stage)
} // proposal_card_paint.go
func (state *model) aiStreamStatus(stage aiclient.StreamStage, provider, value string, elapsed time.Duration) string {
	return state.aiCtrl().aiStreamStatus(stage, provider, value, elapsed)
}                                                     // proposal_card_paint.go
func (state *model) openAIQuickPrompt()               { state.aiCtrl().openAIQuickPrompt() }        // command_palette.go, formatting_toolbar.go, menubar.go, native_menubar.go
func (state *model) openAIQuickPromptAt(focus gfx.ID) { state.aiCtrl().openAIQuickPromptAt(focus) } // app_shortcuts.go, code_block_editor.go, table_editor.go
func (state *model) aiDocumentFocus() gfx.ID          { return state.aiCtrl().aiDocumentFocus() }   // quick_capture.go
func (state *model) aiFeedback(err error)             { state.aiCtrl().aiFeedback(err) }            // mcp_resources.go, workspace_prompts.go
func (state *model) prepareAITarget() (aiTarget, string, error) {
	return state.aiCtrl().prepareAITarget()
} // mcp_resources.go, workspace_prompts.go
func (state *model) aiSelectionRange(focus gfx.ID) (start, end int, ok bool) {
	return state.aiCtrl().aiSelectionRange(focus)
} // mcp_resources.go, rendered_context_actions.go, rendered_context_menu.go, selection_format.go
func (state *model) aiContextRange(menu renderedContextMenu) (start, end int, ok bool) {
	return state.aiCtrl().aiContextRange(menu)
} // rendered_context_paint.go
func (state *model) runAIContextAction(focus gfx.ID, start, end, index int) {
	state.aiCtrl().runAIContextAction(focus, start, end, index)
} // rendered_context_paint.go
func (state *model) runAISelectionAction(focus gfx.ID, index int) {
	state.aiCtrl().runAISelectionAction(focus, index)
}                                                  // selection_format.go
func (state *model) runAIDocumentAction(index int) { state.aiCtrl().runAIDocumentAction(index) } // command_palette.go
func (state *model) newAIProposal(target aiTarget, source editproposal.SourceKind) (editproposal.Proposal, string, error) {
	return state.aiCtrl().newAIProposal(target, source)
} // mcp_resources.go
func (state *model) startAIMCPWork(run func(context.Context)) bool {
	return state.aiCtrl().startAIMCPWork(run)
}                                        // mcp_resources.go
func runAIGraphLinksAction(state *model) { state.aiCtrl().runAIGraphLinksAction() } // command_palette.go, track4_editor_ai_regressions_test.go

// AI inline ghost text (6 shims)
func (state *model) clearAIGhost()                    { state.aiCtrl().clearAIGhost() }                 // labs.go, menubar.go, native_menubar.go, ui_dispatch.go
func (state *model) ghostSuggestionValid() bool       { return state.aiCtrl().ghostSuggestionValid() }  // markdown_image_paste.go, rich_editor_composition.go
func (state *model) onEditorTypingForGhost()          { state.aiCtrl().onEditorTypingForGhost() }       // markdown_image_paste.go, rich_editor_composition.go
func (state *model) acceptAIGhost(wordOnly bool) bool { return state.aiCtrl().acceptAIGhost(wordOnly) } // markdown_image_paste.go, rich_editor_composition.go
func (state *model) onAIGhostKey(event gfx.KeyEvent) gfx.EventResult {
	return state.aiCtrl().onAIGhostKey(event)
} // app_events.go
func (state *model) paintAIGhostOverlay(canvas *gfx.Canvas, palette colors, editorBounds ui.Rect) {
	state.aiCtrl().paintAIGhostOverlay(canvas, palette, editorBounds)
} // ui.go

// AI prompt bar (5 shims)
func (state *model) runAI(params aiRunParams) bool { return state.aiCtrl().runAI(params) }  // workspace_prompts.go
func (state *model) openAISlash() gfx.EventResult  { return state.aiCtrl().openAISlash() }  // slash_menu.go
func (state *model) visibleAIBar() *aiPromptBar    { return state.aiCtrl().visibleAIBar() } // code_block_editor.go, formatting_toolbar.go, main.go, mcp_resources.go, rendered_context_paint.go, selection_format.go
func (state *model) onAIBarKey(event gfx.KeyEvent) gfx.EventResult {
	return state.aiCtrl().onAIBarKey(event)
} // app_events.go
func (state *model) paintAIBar(canvas *gfx.Canvas, theme ui.Theme, palette colors, editor ui.Rect) {
	state.aiCtrl().paintAIBar(canvas, theme, palette, editor)
} // ui.go

// AI editorial review (1 shim)
func (state *model) runAIEditorialReview() { state.aiCtrl().runAIEditorialReview() } // command_palette.go

// AI model switcher (4 shims)
func (state *model) closeAISwitcher(restoreFocus bool) { state.aiCtrl().closeAISwitcher(restoreFocus) } // settings.go
func (state *model) onAISwitcherKey(event gfx.KeyEvent) gfx.EventResult {
	return state.aiCtrl().onAISwitcherKey(event)
} // app_events.go
func (state *model) onAISwitcherPointer(event gfx.PointerEvent) gfx.EventResult {
	return state.aiCtrl().onAISwitcherPointer(event)
} // app_events.go
func (state *model) paintAISwitcher(canvas *gfx.Canvas, palette colors, viewport ui.Rect) {
	state.aiCtrl().paintAISwitcher(canvas, palette, viewport)
} // ui.go

// Edit & export proposals (14 shims)
func (state *model) proposalDocumentError(docID int, generation uint64, path string) error {
	return state.aiCtrl().proposalDocumentError(docID, generation, path)
} // mcp_export.go
func (state *model) enqueueEditProposal(proposal editproposal.Proposal, cancel func()) error {
	return state.aiCtrl().enqueueEditProposal(proposal, cancel)
} // mcp_resources.go, mcp_server.go, typolint_ui.go
func (state *model) proposalStatus(id string) editproposal.Status {
	return state.aiCtrl().proposalStatus(id)
} // mcp_server.go
func (state *model) currentProposal() (editproposal.Proposal, *proposalReview) {
	return state.aiCtrl().currentProposal()
} // proposal_card_paint.go
func (state *model) queueExportRequest(request editproposal.ExportRequest, confirm func(editproposal.ExportRequest) error, cancel func(editproposal.ExportRequest)) error {
	return state.aiCtrl().queueExportRequest(request, confirm, cancel)
}                                                       // mcp_export.go
func (state *model) currentExportReview() *exportReview { return state.aiCtrl().currentExportReview() } // proposal_card_paint.go
func (state *model) stageProposalHunkImmediate(hunkIndex int, accept bool) bool {
	return state.aiCtrl().stageProposalHunkImmediate(hunkIndex, accept)
}                                              // proposal_card_paint.go
func (state *model) proposalCardVisible() bool { return state.aiCtrl().proposalCardVisible() } // app_events.go, proposal_card_paint.go, selection_format.go
func (state *model) editProposalButtons(proposal editproposal.Proposal, review *proposalReview) []proposalButton {
	return state.aiCtrl().editProposalButtons(proposal, review)
} // proposal_card_paint.go
func (state *model) exportProposalButtons() []proposalButton {
	return state.aiCtrl().exportProposalButtons()
} // proposal_card_paint.go
func (state *model) runProposalAction(action proposalAction, proposal editproposal.Proposal, export *exportReview) bool {
	return state.aiCtrl().runProposalAction(action, proposal, export)
} // proposal_card_paint.go
func (state *model) proposalReturnFocus(review *proposalReview) gfx.ID {
	return state.aiCtrl().proposalReturnFocus(review)
} // proposal_card_paint.go
func (state *model) onProposalKey(event gfx.KeyEvent) gfx.EventResult {
	return state.aiCtrl().onProposalKey(event)
} // app_events.go
func (state *model) onProposalScroll(event gfx.ScrollEvent) gfx.EventResult {
	return state.aiCtrl().onProposalScroll(event)
} // app_events.go

// AI & MCP settings forms (9 shims)
func (state *model) initAIMCPForm()     { state.aiCtrl().initAIMCPForm() }     // settings.go, sync_engine.go
func (state *model) closeAIMCPSubview() { state.aiCtrl().closeAIMCPSubview() } // settings.go, settings_mcp_view.go
func (state *model) openAIProviderForm(profileID string) {
	state.aiCtrl().openAIProviderForm(profileID)
}                                                     // settings_mcp_view.go
func (state *model) openExternalMCPForm()             { state.aiCtrl().openExternalMCPForm() }      // settings_mcp_view.go
func (state *model) saveLocalMCP()                    { state.aiCtrl().saveLocalMCP() }             // settings_mcp_view.go
func (state *model) setMCPClientTarget(target string) { state.aiCtrl().setMCPClientTarget(target) } // settings_mcp_view.go
func (state *model) saveProviderForm()                { state.aiCtrl().saveProviderForm() }         // settings_mcp_view.go
func (state *model) applyActiveModel(modelID string)  { state.aiCtrl().applyActiveModel(modelID) }  // settings_mcp_view.go
func (state *model) disableAIProvider()               { state.aiCtrl().disableAIProvider() }        // settings_mcp_view.go

// AI & MCP settings probes & profiles (14 shims)
func (state *model) testAIProvider()                 { state.aiCtrl().testAIProvider() }             // settings_mcp_view.go
func (state *model) testExternalMCPSource(index int) { state.aiCtrl().testExternalMCPSource(index) } // settings_mcp_view.go
func (state *model) fetchAIModels(auto bool)         { state.aiCtrl().fetchAIModels(auto) }          // settings_mcp_view.go
func (state *model) useAIProfile(id string)          { state.aiCtrl().useAIProfile(id) }             // settings_mcp_view.go
func (state *model) deleteAIProfile(index int)       { state.aiCtrl().deleteAIProfile(index) }       // settings_mcp_view.go
func (state *model) addExternalMCPSource()           { state.aiCtrl().addExternalMCPSource() }       // settings_mcp_view.go
func (state *model) changeExternalMCPSource(index int, remove bool) {
	state.aiCtrl().changeExternalMCPSource(index, remove)
}                                               // settings_mcp_view.go
func (state *model) copyMCPStdioConfig()        { state.aiCtrl().copyMCPStdioConfig() } // settings_mcp_view.go
func (state *model) copyMCPHTTPAddress()        { state.aiCtrl().copyMCPHTTPAddress() } // settings_mcp_view.go
func (state *model) resetMCPToken()             { state.aiCtrl().resetMCPToken() }      // settings_mcp_view.go
func (state *model) pickAPIPreset(value string) { state.aiCtrl().pickAPIPreset(value) } // settings_mcp_view.go
func (state *model) pickCLI(value string)       { state.aiCtrl().pickCLI(value) }       // settings_mcp_view.go
func (state *model) aiDisplayProviders() []aiclient.AIProviderProfile {
	return state.aiCtrl().aiDisplayProviders()
}                                                  // settings_mcp_view.go
func (state *model) activeAIProviderTitle() string { return state.aiCtrl().activeAIProviderTitle() } // settings_mcp_view.go

// Shims retained solely for unowned *_test.go callers (6 shims)
func (state *model) currentGhostCaretByte() (int, bool) {
	return state.aiCtrl().currentGhostCaretByte()
}                                                   // track4_editor_ai_regressions_test.go
func (state *model) requestAIGhostCompletion() bool { return state.aiCtrl().requestAIGhostCompletion() } // labs_gating_test.go, v20_top_tier_headless_test.go, wave1_integration_wiring_test.go
func (state *model) completeAIProposalAttempt(proposal editproposal.Proposal, params aiRunParams, cfg aiclient.Config, manager *mcpclient.Manager, review *proposalReview, req aiclient.ChatRequest, err error, isMermaid bool, attempt int) {
	state.aiCtrl().completeAIProposalAttempt(proposal, params, cfg, manager, review, req, err, isMermaid, attempt)
}                                                            // track4_editor_ai_regressions_test.go
func (state *model) openAIBar(target aiTarget, focus gfx.ID) { state.aiCtrl().openAIBar(target, focus) } // v20_top_tier_headless_test.go
func (state *model) appendProposalDelta(id, delta string) bool {
	return state.aiCtrl().appendProposalDelta(id, delta)
} // track4_editor_ai_regressions_test.go
func (state *model) finishEditProposal(proposal editproposal.Proposal, status editproposal.Status) {
	state.aiCtrl().finishEditProposal(proposal, status)
} // track4_editor_ai_regressions_test.go, v10_headless_audit_test.go
