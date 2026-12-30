package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"

	"markstack/cmd/markstack/vivaapp"
	"markstack/internal/aiclient"
	"markstack/internal/aicontext"
	"markstack/internal/editproposal"
	"markstack/internal/markdownedit"
	"markstack/internal/markdownview"
	"markstack/internal/mcpbridge"
	"markstack/internal/mcpclient"
	"markstack/internal/workspace"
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
	{"智能优化", "Improve", "Improve clarity, organization and flow in the selected Markdown. Preserve meaning, factual details, source boundaries and Markdown structure."},
	{"扩写", "Expand", "Develop the selected Markdown with clearer explanations and useful detail. Preserve the author's intent, avoid inventing facts, and return only the selected range's replacement."},
	{"排版", "Format", "Improve the selected Markdown's formatting, spacing and structure without changing its meaning or code behavior. Preserve unknown HTML and source content."},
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
	Target           aiTarget
	Instruction      string
	Template         string
	MermaidRepair    bool
	WholeDoc         bool
	MaxTokens        int
	Resources        []mcpResourceRef
	VaultRefs        []aicontext.VaultCapsule
	PriorInstruction string
	PriorDraft       string
	Refinement       string
}

type aiPromptBar struct {
	refineID        string
	targetHint      string
	selectionAction int
	actionOptions   []int
	target          aiTarget
	editor          *text.Editor
	input           vivaapp.TextInput
	returnFocus     gfx.ID
	resources       []mcpResourceRef
	vaultRefs       []aicontext.VaultCapsule
	template        int
}

type aiStreamTicker struct {
	mu         sync.Mutex
	active     int
	stop, done chan struct{}
}

func (ctrl aiController) beginAIStream() func() {
	ticker := &ctrl.state.ai.ticker
	ticker.mu.Lock()
	select {
	case <-ctrl.state.runtime.uiDone:
		ticker.mu.Unlock()
		return func() {}
	default:
	}
	ticker.active++
	ctrl.ensureAIStreamTickerLocked()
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

func (ctrl aiController) ensureAIStreamTicker() {
	ticker := &ctrl.state.ai.ticker
	ticker.mu.Lock()
	defer ticker.mu.Unlock()
	ctrl.ensureAIStreamTickerLocked()
}

func (ctrl aiController) ensureAIStreamTickerLocked() {
	ticker := &ctrl.state.ai.ticker
	select {
	case <-ctrl.state.runtime.uiDone:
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
			case <-ctrl.state.runtime.uiDone:
				return
			case <-heartbeat.C:
				ctrl.state.invalidator.Invalidate()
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

func (ctrl aiController) startAIStream(stream context.Context, cancel context.CancelFunc, cfg aiclient.Config, manager *mcpclient.Manager, refs []mcpResourceRef, req aiclient.ChatRequest, apply func(aiStreamUpdate)) bool {
	return ctrl.startAIMCPWork(func(lifetime context.Context) {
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
			if err := ctrl.state.dispatchUIAsync(lifetime, func() {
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

func (ctrl aiController) aiStreamPhase(stage aiclient.StreamStage) string {
	switch stage {
	case aiclient.StageGenerating:
		return ctrl.state.local("正在生成", "Generating")
	case aiclient.StageThinking:
		return ctrl.state.local("正在思考", "Thinking")
	default:
		return ctrl.state.local("正在连接", "Connecting")
	}
}

func (ctrl aiController) aiStreamStatus(stage aiclient.StreamStage, provider, value string, elapsed time.Duration) string {
	status := ctrl.aiStreamPhase(stage)
	if provider != "" {
		status += " · " + provider
	}
	if stage == aiclient.StageGenerating {
		count := utf8.RuneCountInString(value)
		status += fmt.Sprintf(ctrl.state.local(" · 已输出 %d 字", " · %d characters"), count)
	}
	return fmt.Sprintf("%s · %.1fs", status, elapsed.Seconds())
}

func (state *aiWorkspaceState) aiEnabled() bool {
	return state.config.Provider != "" && state.config.Provider != "disabled"
}

func (ctrl aiController) activeAIStatusLabel() string {
	name := ctrl.activeAIProviderTitle()
	model := strings.TrimSpace(ctrl.state.ai.config.Model)
	if model == "" {
		model = ctrl.state.local("默认", "Default")
	}
	return name + " · " + model
}

func (ctrl aiController) openAIQuickPrompt() {
	ctrl.openAIQuickPromptAt(gfx.ID{})
}

func (ctrl aiController) openAIQuickPromptAt(focus gfx.ID) {
	ctrl.state.runtime.desktop.ensureCredentialsReady(ctrl.state)
	if !ctrl.state.ai.aiEnabled() {
		ctrl.state.openSettingsSection(settingsAI)
		ctrl.state.showToast("请先在「设置 → AI 助手」配置服务商", "Configure a provider in Settings → AI Assistant first")
		return
	}
	if bar := ctrl.visibleAIBar(); bar != nil {
		ctrl.state.focusRequest = aiInputID
		ctrl.state.invalidator.Invalidate()
		return
	}
	target, value, err := ctrl.prepareAITarget()
	if err != nil {
		ctrl.aiFeedback(err)
		return
	}
	start, end, _ := ctrl.aiDocumentRange(value, focus)
	target.start, target.end = start, end
	ctrl.state.mcpCoord().closePicker()
	ctrl.state.ai.selectionMenu = false
	ctrl.state.slash = slashMenu{}
	ctrl.openAIBar(target, ctrl.aiDocumentFocus())
}

func (ctrl aiController) aiDocumentFocus() gfx.ID {
	if ctrl.state.mode == readMode {
		return readModeID
	}
	if ctrl.state.mode == renderedMode && ctrl.state.selection.active {
		return renderedSelectionID
	}
	if focus := ctrl.state.formatFocus(); !focus.IsZero() {
		return focus
	}
	return renderedModeID
}

func (ctrl aiController) aiDocumentRange(value string, focus gfx.ID) (start, end int, selected bool) {
	document := ctrl.state.session.Current()
	start, end = len(value), len(value)
	switch ctrl.state.mode {
	case editMode, splitMode:
		if ctrl.state.mode == splitMode && focus == readModeID && readingSelectionValid(&ctrl.state.reading, ctrl.state.mode, ctrl.state.session.Current()) {
			return ctrl.aiReadingRange(value)
		}
		if from, to, ok := ctrl.aiSelectionRange(sourceID); ok {
			return from, to, true
		}
		start = byteOffsetOfRune(value, document.Editor.Caret())
	case renderedMode:
		if from, to, ok := ctrl.aiSelectionRange(ctrl.aiDocumentFocus()); ok {
			return from, to, true
		}
		if !focus.IsZero() {
			if from, to, ok := ctrl.aiSelectionRange(focus); ok {
				return from, to, true
			}
		}
		if ctrl.state.codeBlock.active && ctrl.state.codeBlock.documentID == document.ID && ctrl.state.codeBlock.source == value {
			from, to := aiCodeBlockBounds(value, ctrl.state.codeBlock.block)
			if from < to && editproposal.ValidateRange(value, from, to) == nil {
				return from, to, true
			}
		}
		if ctrl.state.table.active && ctrl.state.table.documentID == document.ID && ctrl.state.table.source == value {
			from, to := ctrl.state.table.block.Start, ctrl.state.table.block.End
			if from < to && editproposal.ValidateRange(value, from, to) == nil {
				return from, to, true
			}
		}
		if view := ctrl.state.captureViewTarget(document); view.Index >= 0 && view.Virtual == nil {
			from, to := min(view.Selection.Anchor, view.Selection.Head), max(view.Selection.Anchor, view.Selection.Head)
			if !ctrl.state.selection.active && from < to && editproposal.ValidateRange(value, from, to) == nil {
				return from, to, true
			}
			start = view.Selection.Head
		}
	case readMode:
		return ctrl.aiReadingRange(value)
	}
	if editproposal.ValidateRange(value, start, start) != nil {
		start = end
	}
	return start, start, false
}

func (ctrl aiController) aiReadingRange(value string) (start, end int, selected bool) {
	if !ctrl.state.reading.Selection.Empty() && readingSelectionValid(&ctrl.state.reading, ctrl.state.mode, ctrl.state.session.Current()) {
		selection := readingHighlight(&ctrl.state.reading)
		blocks := ctrl.state.preview.sourceBlocks
		from, to, prefix, suffix, ok := markdownview.SelectionSourceRange([]byte(value), blocks, markdownview.Mapping(&ctrl.state.parsed, blocks), selection.first, selection.last, selection.firstOffset, selection.lastOffset)
		if ok && from < to && prefix == "" && suffix == "" && editproposal.ValidateRange(value, from, to) == nil {
			return from, to, true
		}
	}
	return len(value), len(value), false
}

func aiSecrets(cfg aiclient.Config) []string {
	return cfg.Secrets()
}

func (ctrl aiController) aiFeedback(err error) {
	showAIErrorFeedback(ctrl.state, err)
}

func (ctrl aiController) prepareAITarget() (aiTarget, string, error) {
	document := ctrl.state.session.Current()
	if document == nil {
		return aiTarget{}, "", editproposal.ErrStaleDocument
	}
	target := aiTarget{documentID: document.ID, generation: ctrl.state.documentGeneration(document)}
	if err := ctrl.proposalDocumentError(document.ID, target.generation, document.Path); err != nil {
		return aiTarget{}, "", err
	}
	if !ctrl.state.prepareDocumentNavigation() {
		return aiTarget{}, "", errors.New("could not commit the current editor text")
	}
	committed := document.Editor.CommittedString()
	target.hash = editproposal.ComputeHash(committed)
	return target, committed, nil
}

func (ctrl aiController) aiSelectionRange(focus gfx.ID) (start, end int, ok bool) {
	document := ctrl.state.session.Current()
	if document == nil || document.ReadOnly() || document.Kind != workspace.MarkdownKind || !ctrl.state.pendingCompositionFocus().IsZero() {
		return 0, 0, false
	}
	value := document.Editor.CommittedString()
	switch focus {
	case sourceID:
		selection := document.Editor.Selection()
		start, end = byteOffsetOfRune(value, selection.Start), byteOffsetOfRune(value, selection.End)
	case richInputID:
		selection, valid := ctrl.state.markdownCommandSelection(vivaapp.TextEvent{})
		if !valid {
			return 0, 0, false
		}
		start, end = selection.Anchor, selection.Head
	case renderedSelectionID:
		selection := ctrl.state.selection
		if !selection.active || !selection.editable || selection.prefix != "" || selection.suffix != "" || selection.source != value || selection.documentID != document.ID {
			return 0, 0, false
		}
		start, end = selection.start, selection.end
	case codeInputID:
		code := &ctrl.state.codeBlock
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
		table := &ctrl.state.table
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

func (ctrl aiController) aiContextRange(menu renderedContextMenu) (start, end int, ok bool) {
	if start, end, ok := ctrl.aiSelectionRange(menu.target); ok {
		return start, end, true
	}
	document := ctrl.state.session.Current()
	if document == nil || document.ReadOnly() || document.Kind != workspace.MarkdownKind || !ctrl.state.pendingCompositionFocus().IsZero() {
		return 0, 0, false
	}
	value := document.Editor.CommittedString()
	switch {
	case menu.target == codeInputID && ctrl.state.codeBlock.active && ctrl.state.codeBlock.documentID == document.ID && ctrl.state.codeBlock.source == value:
		start, end = aiCodeBlockBounds(value, ctrl.state.codeBlock.block)
	case menu.target == tableInputID && ctrl.state.table.active && ctrl.state.table.documentID == document.ID && ctrl.state.table.source == value:
		start, end = ctrl.state.table.block.Start, ctrl.state.table.block.End
	default:
		if rowIndex, row := menu.target.In(renderedRows); row && rowIndex >= 0 && rowIndex < len(ctrl.state.parsed.Blocks) {
			start, end = ctrl.state.parsed.Blocks[rowIndex].Start, ctrl.state.parsed.Blocks[rowIndex].End
		} else if techIndex, tech := menu.target.In(technicalPreviewRows); tech && techIndex >= 0 && techIndex < len(ctrl.state.parsed.Blocks) {
			start, end = ctrl.state.parsed.Blocks[techIndex].Start, ctrl.state.parsed.Blocks[techIndex].End
		} else if cellIndex, cell := menu.target.In(renderedTableCells); cell {
			if blockIndex, _, _, found := ctrl.state.renderedContextCell(cellIndex); found && blockIndex >= 0 && blockIndex < len(ctrl.state.parsed.Blocks) {
				start, end = ctrl.state.parsed.Blocks[blockIndex].Start, ctrl.state.parsed.Blocks[blockIndex].End
			}
		}
	}
	start, end = min(start, end), max(start, end)
	return start, end, start < end && editproposal.ValidateRange(value, start, end) == nil
}

func aiCodeBlockBounds(source string, block markdownedit.Block) (int, int) {
	if block.Kind == markdownedit.FencedCode && !block.Code.Math && block.Code.Start > 0 {
		return markdownedit.FormatLineStart(source, block.Code.Start-1), markdownedit.FormatLineEnd(source, block.Code.End)
	}
	return block.Start, block.End
}

func (ctrl aiController) runAIContextAction(focus gfx.ID, start, end, index int) {
	if !ctrl.state.ai.aiEnabled() || index < 0 || index >= len(aiSelectionActions) {
		return
	}
	ctrl.state.ai.selectionMenu = false
	target, _, err := ctrl.prepareAITarget()
	if err != nil {
		ctrl.aiFeedback(err)
		return
	}
	target.start, target.end = start, end
	if instruction := aiSelectionActions[index].instruction; instruction != "" {
		ctrl.runAI(aiRunParams{Target: target, Instruction: instruction})
	} else {
		ctrl.openAIBar(target, focus)
	}
}

func (ctrl aiController) runAISelectionAction(focus gfx.ID, index int) {
	if !ctrl.state.ai.aiEnabled() || index < 0 || index >= len(aiSelectionActions) {
		return
	}
	ctrl.state.ai.selectionMenu = false
	start, end, ok := ctrl.aiSelectionRange(focus)
	if !ok {
		return
	}
	ctrl.runAIContextAction(focus, start, end, index)
}

func (ctrl aiController) runAIDocumentAction(index int) {
	if !ctrl.state.ai.aiEnabled() || index < 0 || index >= len(aiDocumentActions) {
		return
	}
	target, committed, err := ctrl.prepareAITarget()
	if err != nil {
		ctrl.aiFeedback(err)
		return
	}
	target.end = len(committed)
	maxTokens := 0
	if index == 2 {
		maxTokens = 16384
	} else {
		target.start = target.end
	}
	ctrl.runAI(aiRunParams{Target: target, WholeDoc: true, MaxTokens: maxTokens, Instruction: aiDocumentActions[index].instruction})
}

func (ctrl aiController) runAIGraphLinksAction() {
	if !ctrl.state.ai.aiEnabled() || !ctrl.state.labEnabled(labGraph) {
		return
	}
	target, committed, err := ctrl.prepareAITarget()
	if err != nil {
		ctrl.aiFeedback(err)
		return
	}
	target.end = len(committed)
	target.start = target.end
	instruction := "Analyze the entire Markdown note and output a concise Markdown section titled '## 关联与标签' (or '## Related & Tags' for English notes) containing relevant #tags and [[note]] wikilinks for the Knowledge Graph. Return only that Markdown section."
	if ctrl.state.session.Root != "" {
		nodes := ctrl.state.session.Nodes
		if len(nodes) == 0 {
			nodes, _ = workspace.Scan(ctrl.state.session.Root)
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
	ctrl.runAI(aiRunParams{Target: target, WholeDoc: true, Instruction: instruction})
}

func (ctrl aiController) newAIProposal(target aiTarget, source editproposal.SourceKind) (editproposal.Proposal, string, error) {
	document := ctrl.state.session.Current()
	if document == nil {
		return editproposal.Proposal{}, "", editproposal.ErrStaleDocument
	}
	if err := ctrl.proposalDocumentError(target.documentID, target.generation, document.Path); err != nil {
		return editproposal.Proposal{}, "", err
	}
	if !ctrl.state.prepareDocumentNavigation() {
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
		ID: mcpbridge.NewRequestID(), Source: source, DocumentID: document.ID, Generation: target.generation, Path: document.Path,
		BaseHash: target.hash, Start: target.start, End: target.end, OriginalText: committed[target.start:target.end],
		Mode: editproposal.ModeReplace, CreatedAt: time.Now(),
	}, committed, nil
}

func (ctrl aiController) startAIMCPWork(run func(context.Context)) bool {
	select {
	case <-ctrl.state.runtime.uiDone:
		return false
	default:
	}
	if ctrl.state.ai.background == nil {
		ctrl.state.ai.background, ctrl.state.ai.cancelBackground = context.WithCancel(context.Background())
	}
	ctx := ctrl.state.ai.background
	ctrl.state.ai.workers.Go(func() { run(ctx) })
	return true
}
