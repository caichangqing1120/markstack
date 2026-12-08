package main

import (
	"context"
	"errors"
	"fmt"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"markstack/internal/aiclient"
	"markstack/internal/editproposal"
	"markstack/internal/markdownedit"
	"markstack/internal/mcpclient"
	"markstack/internal/workspace"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

var (
	aiInputID            = controlTree.ID(page, "ai-instruction")
	aiSendID             = controlTree.ID(page, "ai-send")
	aiCancelID           = controlTree.ID(page, "ai-cancel")
	aiReferencesID       = controlTree.ID(page, "ai-references")
	aiTemplateIDs        = controlTree.Sub(page, controlTree.Name("ai-templates"))
	aiReferenceChipIDs   = controlTree.Sub(page, controlTree.Name("ai-reference-chips"))
	aiSelectionActionIDs = controlTree.Sub(page, controlTree.Name("ai-selection-actions"))
)

type aiAction struct{ zh, en, instruction string }

var aiSelectionActions = [...]aiAction{
	{"润色", "Polish", "Polish the selected Markdown while preserving its meaning and Markdown structure."},
	{"精简", "Shorten", "Make the selected Markdown more concise without losing essential information."},
	{"中英互译", "Translate Chinese ↔ English", "Translate the selected Chinese text into English or English into Simplified Chinese. Preserve Markdown syntax."},
	{"纠错", "Correct", "Correct spelling, grammar and punctuation in the selected Markdown. Preserve meaning and structure."},
	{"自定义指令", "Custom instruction", ""},
}

var aiTemplates = [...]aiAction{
	{"表格", "Table", "Generate a Markdown pipe table with a header and separator row. Return only the table."},
	{"流程图", "Flowchart", "Return only one complete, fenced mermaid code block using flowchart TD. Keep nodes and edges concise and clearly structured. Close every node label, subgraph, and code fence. Use plain text labels without raw HTML tags."},
	{"时序图", "Sequence", "Return only one complete, fenced mermaid code block using sequenceDiagram. Declare participants and keep messages concise and clearly structured. Close every control block with end and close the code fence. Use plain text labels without raw HTML tags."},
	{"思维导图", "Mindmap", "Return only one complete, fenced mermaid code block using mindmap syntax to organize the topic or concepts as a clear hierarchy. Keep labels concise and plain text without raw HTML tags, and close the code fence."},
	{"公式", "Equation", "Generate a LaTeX display equation between $$ delimiters. Return only the equation block."},
	{"续写", "Continue", "Continue from the preceding Markdown in the same style. Return only the continuation."},
}

var aiDocumentActions = [...]aiAction{
	{"AI：插入文档摘要", "AI: Insert document summary", "Write a concise Markdown summary of the entire document."},
	{"AI：提取待办清单", "AI: Extract to-do list", "Extract actionable tasks from the entire document as a Markdown checklist. Do not invent tasks."},
	{"AI：全文审校", "AI: Proofread document", "Proofread the entire Markdown document and return the complete corrected document, preserving its Markdown structure."},
}

type aiTarget struct {
	documentID int
	generation uint64
	hash       string
	start, end int
}

type aiRunParams struct {
	Target      aiTarget
	Instruction string
	Template    string
	WholeDoc    bool
	MaxTokens   int
	Resources   []mcpResourceRef
	VaultRefs   []aiVaultCapsule
}

type aiPromptBar struct {
	target      aiTarget
	editor      *text.Editor
	input       app.TextInput
	returnFocus gfx.ID
	resources   []mcpResourceRef
	vaultRefs   []aiVaultCapsule
	template    int
}

type aiStreamTicker struct {
	mu         sync.Mutex
	active     int
	stop, done chan struct{}
}

func (state *model) beginAIStream() func() {
	ticker := &state.ai.ticker
	ticker.mu.Lock()
	select {
	case <-state.runtime.uiDone:
		ticker.mu.Unlock()
		return func() {}
	default:
	}
	ticker.active++
	state.ensureAIStreamTickerLocked()
	ticker.mu.Unlock()
	return sync.OnceFunc(func() {
		ticker.mu.Lock()
		defer ticker.mu.Unlock()
		if ticker.active > 0 {
			ticker.active--
		}
		if ticker.active == 0 {
			ticker.stopAndJoin()
		}
	})
}

func (state *model) ensureAIStreamTicker() {
	ticker := &state.ai.ticker
	ticker.mu.Lock()
	defer ticker.mu.Unlock()
	state.ensureAIStreamTickerLocked()
}

func (state *model) ensureAIStreamTickerLocked() {
	ticker := &state.ai.ticker
	select {
	case <-state.runtime.uiDone:
		return
	default:
	}
	if ticker.active <= 0 || ticker.stop != nil {
		return
	}
	stop, done := make(chan struct{}), make(chan struct{})
	ticker.stop, ticker.done = stop, done
	go func() {
		defer close(done)
		heartbeat := time.NewTicker(250 * time.Millisecond)
		defer heartbeat.Stop()
		for {
			select {
			case <-stop:
				return
			case <-state.runtime.uiDone:
				return
			case <-heartbeat.C:
				state.invalidator.Invalidate()
			}
		}
	}()
}

func (ticker *aiStreamTicker) stopAndJoin() {
	if ticker.stop != nil {
		close(ticker.stop)
		<-ticker.done
		ticker.stop, ticker.done = nil, nil
	}
}

func (state *aiWorkspaceState) stopAIStreamTicker() {
	ticker := &state.ticker
	ticker.mu.Lock()
	defer ticker.mu.Unlock()
	ticker.stopAndJoin()
}

type aiStreamUpdate struct {
	text, reasoning string
	stage           aiclient.StreamStage
	done            bool
	err             error
}

func aiTextTail(value string, limit int) string {
	if len(value) <= limit {
		return value
	}
	cut := len(value) - limit
	for cut < len(value) && !utf8.RuneStart(value[cut]) {
		cut++
	}
	return strings.Clone(value[cut:])
}

func (state *model) startAIStream(stream context.Context, cancel context.CancelFunc, cfg aiclient.Config, manager *mcpclient.Manager, refs []mcpResourceRef, req aiclient.ChatRequest, apply func(aiStreamUpdate)) bool {
	return state.startAIMCPWork(func(lifetime context.Context) {
		defer cancel()
		stop := context.AfterFunc(lifetime, cancel)
		defer stop()
		var lock sync.Mutex
		var buffer strings.Builder
		var pending aiStreamUpdate
		var queued bool
		submit := func(update aiStreamUpdate) {
			lock.Lock()
			buffer.WriteString(update.text)
			if update.stage != "" {
				pending.stage = update.stage
			}
			if update.reasoning != "" {
				pending.reasoning = aiTextTail(pending.reasoning+update.reasoning, 2000)
			}
			pending.done, pending.err = update.done, update.err
			alreadyQueued := queued
			queued = true
			lock.Unlock()
			if alreadyQueued {
				return
			}
			if err := state.dispatchUIAsync(stream, func() {
				lock.Lock()
				update := pending
				update.text = buffer.String()
				pending, queued = aiStreamUpdate{}, false
				buffer.Reset()
				lock.Unlock()
				apply(update)
			}); err != nil {
				cancel()
			}
		}
		req.OnProgress = func(progress aiclient.StreamProgress) {
			submit(aiStreamUpdate{stage: progress.Stage, reasoning: progress.Reasoning})
		}
		err := streamAIProposal(stream, cfg, manager, refs, req, func(delta string) {
			submit(aiStreamUpdate{text: delta, stage: aiclient.StageGenerating})
		})
		if stream.Err() == nil {
			submit(aiStreamUpdate{done: true, err: err})
		}
	})
}

func (state *model) aiStreamPhase(stage aiclient.StreamStage) string {
	switch stage {
	case aiclient.StageGenerating:
		return state.local("正在生成", "Generating")
	case aiclient.StageThinking:
		return state.local("正在思考", "Thinking")
	default:
		return state.local("正在连接", "Connecting")
	}
}

func (state *model) aiStreamStatus(stage aiclient.StreamStage, provider, value string, elapsed time.Duration) string {
	status := state.aiStreamPhase(stage)
	if provider != "" {
		status += " · " + provider
	}
	if stage == aiclient.StageGenerating {
		count := utf8.RuneCountInString(value)
		status += state.local(fmt.Sprintf(" · 已输出 %d 字", count), fmt.Sprintf(" · %d characters", count))
	}
	return fmt.Sprintf("%s · %.1fs", status, elapsed.Seconds())
}

func (state *aiWorkspaceState) aiEnabled() bool {
	return state.config.Provider != "" && state.config.Provider != "disabled"
}

func (state *model) activeAIStatusLabel() string {
	name := state.activeAIProviderTitle()
	model := strings.TrimSpace(state.ai.config.Model)
	if model == "" {
		model = state.local("默认", "Default")
	}
	return name + " · " + model
}

func (state *model) openAIQuickPrompt() {
	state.openAIQuickPromptAt(gfx.ID{})
}

func (state *model) openAIQuickPromptAt(focus gfx.ID) {
	if !state.ai.aiEnabled() {
		state.openSettingsSection(settingsAI)
		state.showToast("请先在「设置 → AI 助手」配置服务商", "Configure a provider in Settings → AI Assistant first")
		return
	}
	if bar := state.visibleAIBar(); bar != nil {
		state.focusRequest = aiInputID
		state.invalidator.Invalidate()
		return
	}
	target, value, err := state.prepareAITarget()
	if err != nil {
		state.aiFeedback(err)
		return
	}
	start, end, _ := state.aiDocumentRange(value, focus)
	target.start, target.end = start, end
	state.closeMCPPicker()
	state.ai.selectionMenu = false
	state.slash = slashMenu{}
	state.openAIBar(target, state.aiDocumentFocus())
}

func (state *model) aiDocumentFocus() gfx.ID {
	if state.mode == readMode {
		return readModeID
	}
	if state.mode == renderedMode && state.selection.active {
		return renderedSelectionID
	}
	if focus := state.formatFocus(); !focus.IsZero() {
		return focus
	}
	return renderedModeID
}

func (state *model) aiDocumentRange(value string, focus gfx.ID) (start, end int, selected bool) {
	document := state.session.Current()
	start, end = len(value), len(value)
	switch state.mode {
	case editMode, splitMode:
		if state.mode == splitMode && focus == readModeID && state.readingSelectionValid() {
			return state.aiReadingRange(value)
		}
		if from, to, ok := state.aiSelectionRange(sourceID); ok {
			return from, to, true
		}
		start = byteOffsetOfRune(value, document.Editor.Caret())
	case renderedMode:
		if from, to, ok := state.aiSelectionRange(state.aiDocumentFocus()); ok {
			return from, to, true
		}
		if !focus.IsZero() {
			if from, to, ok := state.aiSelectionRange(focus); ok {
				return from, to, true
			}
		}
		if state.codeBlock.active && state.codeBlock.documentID == document.ID && state.codeBlock.source == value {
			from, to := aiCodeBlockBounds(value, state.codeBlock.block)
			if from < to && editproposal.ValidateRange(value, from, to) == nil {
				return from, to, true
			}
		}
		if state.table.active && state.table.documentID == document.ID && state.table.source == value {
			from, to := state.table.block.Start, state.table.block.End
			if from < to && editproposal.ValidateRange(value, from, to) == nil {
				return from, to, true
			}
		}
		if view := state.captureViewTarget(document); view.Index >= 0 && view.Virtual == nil {
			from, to := min(view.Selection.Anchor, view.Selection.Head), max(view.Selection.Anchor, view.Selection.Head)
			if !state.selection.active && from < to && editproposal.ValidateRange(value, from, to) == nil {
				return from, to, true
			}
			start = view.Selection.Head
		}
	case readMode:
		return state.aiReadingRange(value)
	}
	if editproposal.ValidateRange(value, start, start) != nil {
		start = end
	}
	return start, start, false
}

func (state *model) aiReadingRange(value string) (start, end int, selected bool) {
	if !state.readingSelection.Empty() && state.readingSelectionValid() {
		selection := state.readingHighlight()
		blocks := state.preview.sourceBlocks
		from, to, prefix, suffix, ok := renderedSelectionSourceRange([]byte(value), blocks, renderedMapping(&state.parsed, blocks), selection.first, selection.last, selection.firstOffset, selection.lastOffset)
		if ok && from < to && prefix == "" && suffix == "" && editproposal.ValidateRange(value, from, to) == nil {
			return from, to, true
		}
	}
	return len(value), len(value), false
}

func aiSecrets(cfg aiclient.Config) []string {
	return cfg.Secrets()
}

func (state *model) aiFeedback(err error) {
	message := boundedProposalLabel(aiclient.RedactError(err, aiSecrets(state.ai.config)...))
	state.showToast(message, message)
}

func (state *model) prepareAITarget() (aiTarget, string, error) {
	document := state.session.Current()
	if document == nil {
		return aiTarget{}, "", editproposal.ErrStaleDocument
	}
	target := aiTarget{documentID: document.ID, generation: state.documentGeneration(document)}
	if err := state.proposalDocumentError(document.ID, target.generation, document.Path); err != nil {
		return aiTarget{}, "", err
	}
	if !state.prepareDocumentNavigation() {
		return aiTarget{}, "", errors.New("could not commit the current editor text")
	}
	committed := document.Editor.CommittedString()
	target.hash = editproposal.ComputeHash(committed)
	return target, committed, nil
}

func (state *model) aiSelectionRange(focus gfx.ID) (start, end int, ok bool) {
	document := state.session.Current()
	if document == nil || document.ReadOnly() || document.Kind != workspace.MarkdownKind || !state.pendingCompositionFocus().IsZero() {
		return 0, 0, false
	}
	value := document.Editor.CommittedString()
	switch focus {
	case sourceID:
		selection := document.Editor.Selection()
		start, end = byteOffsetOfRune(value, selection.Start), byteOffsetOfRune(value, selection.End)
	case richInputID:
		selection, valid := state.markdownCommandSelection(app.TextEvent{})
		if !valid {
			return 0, 0, false
		}
		start, end = selection.Anchor, selection.Head
	case renderedSelectionID:
		selection := state.selection
		if !selection.active || !selection.editable || selection.prefix != "" || selection.suffix != "" || selection.source != value || selection.documentID != document.ID {
			return 0, 0, false
		}
		start, end = selection.start, selection.end
	case codeInputID:
		code := &state.codeBlock
		if !code.active || code.documentID != document.ID || code.source != value || code.input == nil {
			return 0, 0, false
		}
		selection := code.input.Selection()
		if selection.Start == selection.End {
			return 0, 0, false
		}
		r := codeSelectionInSource(value, code.block.Code.Start, code.block.Code.Visible, selection)
		start, end = byteOffsetOfRune(value, r.Start), byteOffsetOfRune(value, r.End)
	case tableInputID:
		table := &state.table
		if !table.active || table.documentID != document.ID || table.source != value || table.input == nil {
			return 0, 0, false
		}
		selection := table.input.Selection()
		if selection.Start == selection.End {
			return 0, 0, false
		}
		sourceSel := tableSourceSelection(value, table.cell, selection)
		start, end = sourceSel.Anchor, sourceSel.Head
	default:
		return 0, 0, false
	}
	start, end = min(start, end), max(start, end)
	return start, end, start != end && editproposal.ValidateRange(value, start, end) == nil
}

func (state *model) aiContextRange(menu renderedContextMenu) (start, end int, ok bool) {
	if start, end, ok := state.aiSelectionRange(menu.target); ok {
		return start, end, true
	}
	document := state.session.Current()
	if document == nil || document.ReadOnly() || document.Kind != workspace.MarkdownKind || !state.pendingCompositionFocus().IsZero() {
		return 0, 0, false
	}
	value := document.Editor.CommittedString()
	switch {
	case menu.target == codeInputID && state.codeBlock.active && state.codeBlock.documentID == document.ID && state.codeBlock.source == value:
		start, end = aiCodeBlockBounds(value, state.codeBlock.block)
	case menu.target == tableInputID && state.table.active && state.table.documentID == document.ID && state.table.source == value:
		start, end = state.table.block.Start, state.table.block.End
	default:
		if rowIndex, row := menu.target.In(renderedRows); row && rowIndex >= 0 && rowIndex < len(state.parsed.Blocks) {
			start, end = state.parsed.Blocks[rowIndex].Start, state.parsed.Blocks[rowIndex].End
		} else if techIndex, tech := menu.target.In(technicalPreviewRows); tech && techIndex >= 0 && techIndex < len(state.parsed.Blocks) {
			start, end = state.parsed.Blocks[techIndex].Start, state.parsed.Blocks[techIndex].End
		} else if cellIndex, cell := menu.target.In(renderedTableCells); cell {
			if blockIndex, _, _, found := state.renderedContextCell(cellIndex); found && blockIndex >= 0 && blockIndex < len(state.parsed.Blocks) {
				start, end = state.parsed.Blocks[blockIndex].Start, state.parsed.Blocks[blockIndex].End
			}
		}
	}
	start, end = min(start, end), max(start, end)
	return start, end, start < end && editproposal.ValidateRange(value, start, end) == nil
}

func aiCodeBlockBounds(source string, block markdownedit.Block) (int, int) {
	if block.Kind == markdownedit.FencedCode && !block.Code.Math && block.Code.Start > 0 {
		return formatLineStart(source, block.Code.Start-1), formatLineEnd(source, block.Code.End)
	}
	return block.Start, block.End
}

func (state *model) runAIContextAction(focus gfx.ID, start, end, index int) {
	if !state.ai.aiEnabled() || index < 0 || index >= len(aiSelectionActions) {
		return
	}
	state.ai.selectionMenu = false
	target, _, err := state.prepareAITarget()
	if err != nil {
		state.aiFeedback(err)
		return
	}
	target.start, target.end = start, end
	if instruction := aiSelectionActions[index].instruction; instruction != "" {
		state.runAI(aiRunParams{Target: target, Instruction: instruction})
	} else {
		state.openAIBar(target, focus)
	}
}

func (state *model) runAISelectionAction(focus gfx.ID, index int) {
	if !state.ai.aiEnabled() || index < 0 || index >= len(aiSelectionActions) {
		return
	}
	state.ai.selectionMenu = false
	start, end, ok := state.aiSelectionRange(focus)
	if !ok {
		return
	}
	state.runAIContextAction(focus, start, end, index)
}

func (state *model) runAIDocumentAction(index int) {
	if !state.ai.aiEnabled() || index < 0 || index >= len(aiDocumentActions) {
		return
	}
	target, committed, err := state.prepareAITarget()
	if err != nil {
		state.aiFeedback(err)
		return
	}
	target.end = len(committed)
	maxTokens := 0
	if index == 2 {
		maxTokens = 16384
	} else {
		target.start = target.end
	}
	state.runAI(aiRunParams{Target: target, WholeDoc: true, MaxTokens: maxTokens, Instruction: aiDocumentActions[index].instruction})
}

func runAIGraphLinksAction(state *model) {
	if !state.ai.aiEnabled() || !state.labEnabled(labGraph) {
		return
	}
	target, committed, err := state.prepareAITarget()
	if err != nil {
		state.aiFeedback(err)
		return
	}
	target.end = len(committed)
	target.start = target.end
	instruction := "Analyze the entire Markdown note and output a concise Markdown section titled '## 关联与标签' (or '## Related & Tags' for English notes) containing relevant #tags and [[note]] wikilinks for the Knowledge Graph. Return only that Markdown section."
	if state.session.Root != "" {
		nodes := state.session.Nodes
		if len(nodes) == 0 {
			nodes, _ = workspace.Scan(state.session.Root)
		}
		if len(nodes) > 0 {
			var names []string
			for _, n := range nodes {
				if len(names) >= 40 {
					break
				}
				if !n.Dir && workspace.IsMarkdown(n.Name) {
					names = append(names, strings.TrimSuffix(n.Name, filepath.Ext(n.Name)))
				}
			}
			if len(names) > 0 {
				instruction += " Prefer linking to existing workspace notes when relevant: " + strings.Join(names, ", ") + "."
			}
		}
	}
	state.runAI(aiRunParams{Target: target, WholeDoc: true, Instruction: instruction})
}

func (state *model) newAIProposal(target aiTarget, source editproposal.SourceKind) (editproposal.Proposal, string, error) {
	document := state.session.Current()
	if document == nil {
		return editproposal.Proposal{}, "", editproposal.ErrStaleDocument
	}
	if err := state.proposalDocumentError(target.documentID, target.generation, document.Path); err != nil {
		return editproposal.Proposal{}, "", err
	}
	if !state.prepareDocumentNavigation() {
		return editproposal.Proposal{}, "", errors.New("could not commit the current editor text")
	}
	committed := document.Editor.CommittedString()
	if err := editproposal.ValidateRange(committed, target.start, target.end); err != nil {
		return editproposal.Proposal{}, "", err
	}
	if editproposal.ComputeHash(committed) != target.hash {
		return editproposal.Proposal{}, "", editproposal.ErrStaleDocument
	}
	return editproposal.Proposal{
		ID: newMCPRequestID(), Source: source, DocumentID: document.ID, Generation: target.generation, Path: document.Path,
		BaseHash: target.hash, Start: target.start, End: target.end, OriginalText: committed[target.start:target.end],
		Mode: editproposal.ModeReplace, CreatedAt: time.Now(),
	}, committed, nil
}

func (state *model) startAIMCPWork(run func(context.Context)) bool {
	select {
	case <-state.runtime.uiDone:
		return false
	default:
	}
	if state.ai.background == nil {
		state.ai.background, state.ai.cancelBackground = context.WithCancel(context.Background())
	}
	ctx := state.ai.background
	state.ai.workers.Go(func() { run(ctx) })
	return true
}
