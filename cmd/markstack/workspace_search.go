package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
	"markstack/cmd/markstack/vivaapp"

	"markstack/internal/session"
	"markstack/internal/workspace"
)

type workspaceSearchEvent struct {
	generation uint64
	hit        workspace.SearchHit
	summary    workspace.SearchSummary
	err        error
	done       bool
}

type workspaceSearchState struct {
	worker           func(context.Context, string, workspace.SearchOptions, func(workspace.SearchHit) bool) (workspace.SearchSummary, error)
	events           chan workspaceSearchEvent
	cancel           context.CancelFunc
	generation       uint64
	results          []workspace.SearchHit
	query            workspace.SearchOptions
	searching        bool
	truncated        bool
	error            string
	open             bool
	queryEditor      *text.Editor
	savedQueryEditor *text.Editor
	replaceEditor    *text.Editor
	replaceOpen      bool
	replaceScan      panelScan[workspace.ReplacePlan]
	replaceRoot      string
	replaceOptions   workspace.ReplaceOptions
	editingReplace   bool
	input            vivaapp.TextInput
	rect             ui.Rect
	scroll           float32
	resultsHeight    float32
	resultsRect      ui.Rect
}

func (search *workspaceSearchState) ensureReplaceEditor() *text.Editor {
	if search.editingReplace {
		if search.queryEditor == nil {
			search.queryEditor = text.NewEditor("")
		}
		return search.queryEditor
	}
	if search.replaceEditor == nil {
		search.replaceEditor = text.NewEditor("")
	}
	return search.replaceEditor
}

func (search *workspaceSearchState) currentQueryText() string {
	if search.editingReplace {
		if search.savedQueryEditor != nil {
			return search.savedQueryEditor.String()
		}
		return ""
	}
	if search.queryEditor != nil {
		return search.queryEditor.String()
	}
	return ""
}

func (search *workspaceSearchState) currentReplaceText() string {
	if search.editingReplace {
		if search.queryEditor != nil {
			return search.queryEditor.String()
		}
		return ""
	}
	if search.replaceEditor != nil {
		return search.replaceEditor.String()
	}
	return ""
}

func (search *workspaceSearchState) setEditingReplace(active bool) {
	if active == search.editingReplace {
		return
	}
	if active {
		if search.replaceEditor == nil {
			search.replaceEditor = text.NewEditor("")
		}
		search.savedQueryEditor = search.queryEditor
		search.queryEditor = search.replaceEditor
		search.editingReplace = true
		return
	}
	search.replaceEditor = search.queryEditor
	if search.savedQueryEditor == nil {
		search.savedQueryEditor = text.NewEditor("")
	}
	search.queryEditor = search.savedQueryEditor
	search.savedQueryEditor = nil
	search.editingReplace = false
}

func collectWorkspaceOpenBuffers(tabs []*session.Document) map[string]workspace.OpenBufferSnapshot {
	var buffers map[string]workspace.OpenBufferSnapshot
	for _, tab := range tabs {
		if tab == nil || tab.Path == "" || !tab.Dirty() {
			continue
		}
		committed := tab.Editor.CommittedString()
		snap := workspace.OpenBufferSnapshot{
			Text:        committed,
			Fingerprint: sha256.Sum256([]byte(committed)),
		}
		if buffers == nil {
			buffers = make(map[string]workspace.OpenBufferSnapshot)
		}
		buffers[tab.Path] = snap
	}
	return buffers
}

func (search *workspaceSearchState) replacementOptions() workspace.ReplaceOptions {
	return workspace.ReplaceOptions{
		Query: search.currentQueryText(), Replacement: search.currentReplaceText(),
		CaseSensitive: search.query.CaseSensitive, Regex: search.query.Regex, MarkdownOnly: search.query.MarkdownOnly,
	}
}

func (search *workspaceSearchState) startReplace(state *model) {
	search.cancelWorkspaceSearch()
	root, options := state.session.Root, search.replacementOptions()
	switch {
	case root == "":
		search.error = state.local("请先打开工作区", "Open a workspace folder first")
	case options.Query == "":
		search.error = state.local("输入关键词开始搜索", "Type to search workspace")
	default:
		if _, composing := search.queryEditor.Composition(); composing {
			search.error = session.ErrCompositionPending.Error()
			break
		}
		search.replaceRoot, search.replaceOptions = root, options
		options.OpenBuffers = collectWorkspaceOpenBuffers(state.session.Tabs)
		search.searching = true
		search.replaceScan.start(state.invalidator.Invalidate, func(ctx context.Context) (workspace.ReplacePlan, error) {
			return workspace.PlanWorkspaceReplace(ctx, root, options)
		})
	}
	state.invalidator.Invalidate()
}

func (search *workspaceSearchState) drainReplace(state *model) {
	options := search.replaceOptions
	if !search.open || !search.replaceOpen || state.session.Root != search.replaceRoot ||
		search.currentQueryText() != options.Query || search.currentReplaceText() != options.Replacement ||
		search.query.Regex != options.Regex || search.query.CaseSensitive != options.CaseSensitive || search.query.MarkdownOnly != options.MarkdownOnly {
		search.cancelWorkspaceSearch()
		return
	}
	result, ok := search.replaceScan.receive()
	if !ok {
		return
	}
	search.searching = false
	search.replaceRoot, search.replaceOptions = "", workspace.ReplaceOptions{}
	if state.session.Pending() != nil || hasBlockingOverlay(state) {
		return
	}
	err := result.err
	if err == nil {
		err = search.showReplacement(state, result.data, options.Query, options.Replacement)
	}
	if err != nil {
		search.error = err.Error()
		state.message = search.error
		state.showToast(search.error, search.error)
	}
	state.invalidator.Invalidate()
}

func (search *workspaceSearchState) showReplacement(state *model, plan workspace.ReplacePlan, query, replacement string) error {
	local := state.local
	for _, file := range plan.Files {
		for _, tab := range state.session.Tabs {
			if tab != nil && tab.Path != "" && session.SameDocumentLocation(tab.Path, file.AbsPath) {
				if state.documentComposing(tab) {
					return session.ErrCompositionPending
				}
				if state.hasCommittedProjectionFor(tab) || tab.CommittedText() != file.Original {
					return workspace.ErrConflict
				}
			}
		}
	}
	if len(plan.Files) == 0 {
		var notice string
		if plan.SkippedRichHTML > 0 {
			notice = fmt.Sprintf(local("无匹配结果（已跳过 %d 个 .mh 富文本文档）", "No matches (skipped %d .mh rich HTML files)"), plan.SkippedRichHTML)
		} else {
			notice = local("无匹配结果", "No matches")
		}
		search.error, state.message = notice, notice
		state.showToast(notice, notice)
		return nil
	}
	items := make([]changesetFileItem, len(plan.Files))
	for i, f := range plan.Files {
		items[i] = changesetFileItem{
			RelSlash:          f.RelSlash,
			AbsPath:           f.AbsPath,
			OriginalText:      f.Original,
			ProposedText:      f.Proposed,
			fromOpenTab:       f.FromBuffer,
			keepUnsaved:       f.FromBuffer,
			sourcePatches:     f.Patches,
			sourceFingerprint: f.Fingerprint,
		}
	}
	title := fmt.Sprintf(local("工作区替换：%s → %s（%d 处）", "Workspace Replace: %s → %s (%d matches)"), query, replacement, plan.TotalMatches)
	if plan.SkippedRichHTML > 0 {
		title += fmt.Sprintf(local("，已跳过 %d 个 .mh", ", skipped %d .mh"), plan.SkippedRichHTML)
	}
	if plan.Truncated {
		title += local("（已达上限截断）", " (truncated at limit)")
	}
	id := fmt.Sprintf("workspace-replace-%d", time.Now().UnixNano())
	return state.enqueueWorkspaceChangeset(id, title, items)
}

func (state *model) openWorkspaceSearch() {
	state.sidebar = true
	state.workspaceSearch.open = true
	state.workspaceSearch.setEditingReplace(false)
	state.focusRequest, state.focusReset = workspaceQueryID, true
	state.invalidator.Invalidate()
}

func (state *model) closeWorkspaceSearch() {
	state.workspaceSearch.cancelWorkspaceSearch()
	state.workspaceSearch.setEditingReplace(false)
	state.workspaceSearch.open = false
	state.workspaceSearch.rect = ui.Rect{}
	state.workspaceSearch.resultsRect = ui.Rect{}
	state.focusRequest, state.focusReset = searchID, true
	state.invalidator.Invalidate()
}

func (state *model) runWorkspaceSearch() {
	if state.workspaceSearch.editingReplace && state.workspaceSearch.replaceOpen {
		state.workspaceSearch.startReplace(state)
		return
	}
	options := state.workspaceSearch.query
	options.Query = state.workspaceSearch.currentQueryText()
	options.OpenBuffers = nil
	state.startWorkspaceSearch(state.session.Root, options)
	state.workspaceSearch.scroll = 0
	state.invalidator.Invalidate()
}

func (state *model) openWorkspaceResult(hit workspace.SearchHit) {
	kind := workspace.KindOf(hit.Path)
	if kind == workspace.UnsupportedKind {
		return
	}
	root, err := filepath.EvalSymlinks(state.session.Root)
	if err != nil {
		state.message = err.Error()
		return
	}
	relative, err := filepath.Rel(root, hit.Path)
	if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		state.message = state.local("搜索结果不在当前工作区", "Search result is outside the current workspace")
		return
	}
	location, err := workspace.CanonicalLocation(hit.Path)
	if err != nil {
		state.message = err.Error()
		return
	}
	openIdx := -1
	for idx, document := range state.session.Tabs {
		if document.Path == hit.Path || document.SavedLocation() == location {
			openIdx = idx
			break
		}
	}
	if hit.FromBuffer {
		if openIdx < 0 {
			state.message = state.local("搜索结果已过期，请重新搜索", "Search result is stale; please search again")
			return
		}
		target := state.session.Tabs[openIdx]
		if sha256.Sum256([]byte(target.Editor.CommittedString())) != hit.Fingerprint {
			state.message = state.local("搜索结果已过期，请重新搜索", "Search result is stale; please search again")
			return
		}
		if openIdx != state.session.Active {
			if focus := state.pendingCompositionFocus(); !focus.IsZero() {
				state.focusRequest = focus
				state.invalidator.Invalidate()
				return
			}
			if !state.prepareDocumentNavigation() {
				return
			}
			state.session.Active = openIdx
			state.resetDocumentView()
			state.chrome.fileMenuOpen = false
		}
		current := state.session.Current()
		if current != target || sha256.Sum256([]byte(current.Editor.CommittedString())) != hit.Fingerprint {
			state.message = state.local("搜索结果已过期，请重新搜索", "Search result is stale; please search again")
			return
		}
		if kind == workspace.RichHTMLKind {
			state.mode = renderedMode
			if !hit.FileName {
				state.html.sync(current)
				if !hit.Rich || hit.RichBlock < 0 || hit.RichBlock >= len(state.html.parsed.Blocks) || hit.RichStart < 0 || hit.RichEnd < hit.RichStart || hit.RichEnd > len(state.html.parsed.Blocks[hit.RichBlock].Visible) {
					state.message = state.local("搜索结果已过期，请重新搜索", "Search result is stale; please search again")
					return
				}
				state.html.workspaceMatch = &renderedMatch{block: hit.RichBlock, start: hit.RichStart, end: hit.RichEnd}
				state.html.scrollBlock, state.html.scrollPending = hit.RichBlock, true
			}
			state.invalidator.Invalidate()
			return
		}
		start, end := hit.ByteOffset, hit.ByteOffset+hit.MatchBytes
		if hit.FileName {
			start, end = 0, 0
		}
		value := current.Text()
		if start < 0 || end > len(value) || !utf8.ValidString(value[:start]) || !utf8.ValidString(value[:end]) {
			state.message = state.local("搜索结果已过期，请重新搜索", "Search result is stale; please search again")
			return
		}
		if kind == workspace.MarkdownKind && (state.mode == renderedMode || state.mode == readMode) {
			state.focusMarkdownSource(start, end, state.mode == renderedMode)
			state.invalidator.Invalidate()
			return
		}
		current.Editor.SetSelection(text.Range{Start: utf8.RuneCountInString(value[:start]), End: utf8.RuneCountInString(value[:end])})
		if state.mode != splitMode {
			state.mode = editMode
		}
		state.deferEditingFocus()
		return
	}
	if openIdx >= 0 && state.session.Tabs[openIdx].Dirty() {
		state.message = state.local("此文件有未保存修改，请在文内查找", "This file has unsaved edits; use Find in Document")
		return
	}
	snapshot, err := workspace.Load(hit.Path)
	if err != nil || sha256.Sum256(snapshot.Bytes) != hit.Fingerprint {
		state.message = state.local("搜索结果已过期，请重新搜索", "Search result is stale; please search again")
		return
	}
	for _, document := range state.session.Tabs {
		if (document.Path == hit.Path || document.SavedLocation() == snapshot.Location()) && !document.MatchesSavedRevision(snapshot) {
			state.message = workspace.ErrConflict.Error()
			return
		}
	}
	if !state.openFile(hit.Path) {
		return
	}
	current := state.session.Current()
	if current == nil || !current.MatchesSavedRevision(snapshot) {
		state.message = state.local("搜索结果已过期，请重新搜索", "Search result is stale; please search again")
		return
	}
	if kind == workspace.RichHTMLKind {
		state.mode = renderedMode
		if !hit.FileName {
			state.html.sync(current)
			if !hit.Rich || hit.RichBlock < 0 || hit.RichBlock >= len(state.html.parsed.Blocks) || hit.RichStart < 0 || hit.RichEnd < hit.RichStart || hit.RichEnd > len(state.html.parsed.Blocks[hit.RichBlock].Visible) {
				state.message = state.local("搜索结果已过期，请重新搜索", "Search result is stale; please search again")
				return
			}
			state.html.workspaceMatch = &renderedMatch{block: hit.RichBlock, start: hit.RichStart, end: hit.RichEnd}
			state.html.scrollBlock, state.html.scrollPending = hit.RichBlock, true
		}
		state.invalidator.Invalidate()
		return
	}
	start, end := hit.ByteOffset, hit.ByteOffset+hit.MatchBytes
	if hit.FileName {
		start, end = 0, 0
	}
	value := current.Text()
	if start < 0 || end > len(value) || !utf8.ValidString(value[:start]) || !utf8.ValidString(value[:end]) {
		state.message = state.local("搜索结果已过期，请重新搜索", "Search result is stale; please search again")
		return
	}
	if kind == workspace.MarkdownKind && (state.mode == renderedMode || state.mode == readMode) {
		state.focusMarkdownSource(start, end, state.mode == renderedMode)
		state.invalidator.Invalidate()
		return
	}

	current.Editor.SetSelection(text.Range{Start: utf8.RuneCountInString(value[:start]), End: utf8.RuneCountInString(value[:end])})
	if state.mode != splitMode {
		state.mode = editMode
	}
	state.deferEditingFocus()
}

func (state *model) focusRenderedWorkspaceHit(source string, start, end int) bool {
	return state.focusMarkdownSource(start, end, true)
}

func (state *model) startWorkspaceSearch(root string, options workspace.SearchOptions) {
	state.workspaceSearch.cancelWorkspaceSearch()
	search := &state.workspaceSearch
	if options.OpenBuffers == nil {
		options.OpenBuffers = collectWorkspaceOpenBuffers(state.session.Tabs)
	}
	search.query = options
	search.query.OpenBuffers = nil
	if root == "" {
		search.error = state.local("请先打开工作区", "Open a workspace folder first")
		return
	}
	if search.events == nil {
		search.events = make(chan workspaceSearchEvent, 64)
	}
	ctx, cancel := context.WithCancel(context.Background())
	search.cancel = cancel
	search.searching = true
	generation, events := search.generation, search.events
	worker := search.worker
	if worker == nil {
		worker = workspace.Search
	}
	go func() {
		publish := func(hit workspace.SearchHit) bool {
			select {
			case <-ctx.Done():
				return false
			case events <- workspaceSearchEvent{generation: generation, hit: hit}:
				state.invalidator.Invalidate()
				return true
			}
		}
		summary, err := worker(ctx, root, options, publish)
		select {
		case <-ctx.Done():
			return
		case events <- workspaceSearchEvent{generation: generation, summary: summary, err: err, done: true}:
			state.invalidator.Invalidate()
		}
	}()
}

func (state *workspaceSearchState) cancelWorkspaceSearch() {
	search := state
	if search.cancel != nil {
		search.cancel()
		search.cancel = nil
	}
	search.replaceScan.stop()
	search.replaceRoot, search.replaceOptions = "", workspace.ReplaceOptions{}
	search.generation++
	search.searching = false
	search.truncated = false
	search.error = ""
	search.results = search.results[:0]
}

func (state *model) drainWorkspaceSearch() {
	search := &state.workspaceSearch
	if search.replaceScan.ready != nil {
		search.drainReplace(state)
	}
	if search.events == nil {
		return
	}
	for range 128 {
		select {
		case event := <-search.events:
			if event.generation != search.generation {
				continue
			}
			if event.done {
				search.searching = false
				search.cancel = nil
				search.truncated = event.summary.Truncated
				if event.err != nil && !errors.Is(event.err, context.Canceled) {
					search.error = event.err.Error()
				}
				continue
			}
			if len(search.results) < 500 {
				search.results = append(search.results, event.hit)
			}
		default:
			return
		}
	}
	state.invalidator.Invalidate()
}
