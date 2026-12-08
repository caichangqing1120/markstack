package main

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/text"

	"markstack/internal/workspace"
)

// WorkspacePrompt represents a user-authored AI prompt skill stored in .markstack/prompts/*.md.
type WorkspacePrompt struct {
	Name   string // Display name
	Mode   string // "chat" or "proposal"
	Prompt string // Markdown prompt template
	File   string
}

func loadWorkspacePrompts(root string) []WorkspacePrompt {
	if strings.TrimSpace(root) == "" {
		return nil
	}
	dir := filepath.Join(root, ".markstack", "prompts")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var prompts []WorkspacePrompt
	for _, entry := range entries {
		if entry.IsDir() || strings.HasPrefix(entry.Name(), ".") || !workspace.IsMarkdown(entry.Name()) {
			continue
		}
		full := filepath.Join(dir, entry.Name())
		info, statErr := os.Stat(full)
		if statErr != nil || !info.Mode().IsRegular() || info.Size() > 256<<10 {
			continue
		}
		raw, readErr := os.ReadFile(full)
		if readErr != nil || !utf8.Valid(raw) {
			continue
		}
		wp := parseWorkspacePromptFile(entry.Name(), string(bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf"))))
		if wp.Prompt != "" {
			prompts = append(prompts, wp)
		}
	}
	slices.SortFunc(prompts, func(a, b WorkspacePrompt) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return prompts
}

func parseWorkspacePromptFile(fileName, content string) WorkspacePrompt {
	name := strings.TrimSuffix(fileName, filepath.Ext(fileName))
	mode := "proposal"
	body := strings.TrimSpace(content)

	norm := strings.ReplaceAll(content, "\r\n", "\n")
	if strings.HasPrefix(norm, "---\n") {
		if end := strings.Index(norm[4:], "\n---"); end >= 0 {
			fm := norm[4 : 4+end]
			rest := strings.TrimSpace(norm[4+end+4:])
			for _, line := range strings.Split(fm, "\n") {
				k, v, ok := strings.Cut(line, ":")
				if !ok {
					continue
				}
				key := strings.ToLower(strings.TrimSpace(k))
				val := strings.Trim(strings.TrimSpace(v), `"'`)
				switch key {
				case "name", "title":
					if val != "" {
						name = val
					}
				case "mode", "action":
					low := strings.ToLower(val)
					if low == "chat" || low == "proposal" {
						mode = low
					}
				}
			}
			body = rest
		}
	}
	return WorkspacePrompt{
		Name:   name,
		Mode:   mode,
		Prompt: body,
		File:   fileName,
	}
}

func (state *model) workspaceCustomPrompts() []WorkspacePrompt {
	return loadWorkspacePrompts(state.session.Root)
}

func (state *model) runWorkspacePrompt(wp WorkspacePrompt) {
	if !state.ai.aiEnabled() {
		msg := state.local("请先在设置中启用并配置 AI 模型", "Enable and configure an AI provider in Settings first")
		state.message = msg
		state.showToast(msg, msg)
		return
	}
	cur := state.session.Current()
	docText := ""
	docTitle := ""
	selectedText := ""
	if cur != nil {
		docText = cur.Text()
		docTitle = cur.Title
		sel := cur.Editor.Selection()
		if sel.Start != sel.End {
			lo, hi := min(sel.Start, sel.End), max(sel.Start, sel.End)
			bStart := byteOffsetOfRune(docText, lo)
			bEnd := byteOffsetOfRune(docText, hi)
			if bStart >= 0 && bEnd <= len(docText) && bStart < bEnd {
				selectedText = docText[bStart:bEnd]
			}
		}
	}
	expanded := wp.Prompt
	expanded = strings.ReplaceAll(expanded, "{{title}}", docTitle)
	expanded = strings.ReplaceAll(expanded, "{{selection}}", selectedText)
	expanded = strings.ReplaceAll(expanded, "{{document}}", docText)

	if wp.Mode == "chat" || cur == nil || cur.Kind != workspace.MarkdownKind || cur.ReadOnly() {
		state.outline = true
		state.aiCtrl().selectRightPane("ai")
		state.aiChat.editor = text.NewEditor("")
		state.aiCtrl().sendAIChat(expanded)
		return
	}

	// Proposal mode: edit selection if non-empty, otherwise full document
	target, committed, err := state.aiCtrl().prepareAITarget()
	if err != nil {
		state.aiCtrl().aiFeedback(err)
		return
	}
	startB, endB := 0, len(committed)
	wholeDoc := true
	if selectedText != "" {
		sel := cur.Editor.Selection()
		lo, hi := min(sel.Start, sel.End), max(sel.Start, sel.End)
		sb := byteOffsetOfRune(committed, lo)
		eb := byteOffsetOfRune(committed, hi)
		if sb >= 0 && eb <= len(committed) && sb < eb {
			startB, endB = sb, eb
			wholeDoc = false
		}
	}
	target.start, target.end = startB, endB
	state.aiCtrl().runAI(aiRunParams{
		Target:      target,
		Instruction: expanded,
		WholeDoc:    wholeDoc,
	})
}
