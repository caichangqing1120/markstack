package aicontext

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"markstack/internal/workspace"
)

type WorkspacePrompt struct {
	Name   string // Display name
	Mode   string // "chat" or "proposal"
	Prompt string // Markdown prompt template
	File   string
}

func LoadWorkspacePrompts(root string) []WorkspacePrompt {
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
		wp := ParseWorkspacePromptFile(entry.Name(), string(bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf"))))
		if wp.Prompt != "" {
			prompts = append(prompts, wp)
		}
	}
	slices.SortFunc(prompts, func(a, b WorkspacePrompt) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return prompts
}

func ParseWorkspacePromptFile(fileName, content string) WorkspacePrompt {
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
