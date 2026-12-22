package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"

	"markstack/internal/markdownsyntax"
	"markstack/internal/privatefile"
	"markstack/internal/session"
	"markstack/internal/typolint"
	"markstack/internal/workspace"
)

type writingTerm = typolint.Term
type writingFinding = typolint.Finding
type writingProof struct {
	id         int
	generation uint64
	source     string
	finding    writingFinding
}

const writingDictionaryName = typolint.WritingDictionaryName

func writingDictionary(state *model, edit bool) ([]writingTerm, error) {
	store, err := session.DefaultPreferencesStore()
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(filepath.Dir(store.Path), "writing")
	var globalTerms []writingTerm
	root, err := privatefile.OpenRoot(dir, edit)
	if err != nil && (!errors.Is(err, os.ErrNotExist) || edit) {
		return nil, err
	}
	if root != nil {
		defer root.Close()
		data, readErr := privatefile.Read(root, writingDictionaryName, typolint.MaxWritingDictionaryBytes)
		if errors.Is(readErr, os.ErrNotExist) {
			if edit {
				data = []byte(state.local("# 术语词典\n\n# 每行填写：原词 => 推荐词\n# 示例：Github => GitHub\n", "# Terminology dictionary\n\n# Enter one rule per line: original => preferred\n# Example: Github => GitHub\n"))
				readErr = privatefile.WriteNew(root, writingDictionaryName, data)
			} else {
				data, readErr = nil, nil
			}
		}
		if readErr != nil {
			return nil, readErr
		}
		if edit {
			if !state.openFile(filepath.Join(dir, writingDictionaryName)) {
				return nil, fmt.Errorf("%s", state.message)
			}
			return nil, nil
		}
		if len(data) > 0 {
			globalTerms, err = typolint.ParseTerms(data, state.local("术语词典第 %d 行无效", "Invalid dictionary rule on line %d"))
			if err != nil {
				return nil, err
			}
		}
	} else if edit {
		return nil, err
	}

	var workspaceTerms []writingTerm
	if wsData, found, wsErr := typolint.ReadWorkspaceDictionary(state.session.Root); wsErr != nil {
		return nil, wsErr
	} else if found && len(wsData) > 0 {
		workspaceTerms, err = typolint.ParseTerms(wsData, state.local("术语词典第 %d 行无效", "Invalid dictionary rule on line %d"))
		if err != nil {
			return nil, err
		}
	}
	return typolint.MergeTerms(globalTerms, workspaceTerms), nil
}

func runWritingProof(state *model, replace bool) gfx.EventResult {
	result := gfx.EventResult{Handled: true, Repaint: true}
	cur := state.session.Current()
	if cur == nil || cur.Kind != workspace.MarkdownKind || state.documentComposing(cur) || !state.pendingCompositionFocus().IsZero() || !state.flushCardDraft() {
		return result
	}
	state.syncDocumentGenerations()
	generation := state.documentGeneration(cur)
	proof := &state.writing.proof
	source := cur.Text()
	valid := proof.id == cur.ID && proof.source == source && proof.generation == generation
	if replace && (proof.id == 0 || cur.ReadOnly() || state.mode == readMode) {
		return result
	}
	if replace && !valid {
		clearStaleWritingProof(state)
		return result
	}
	terms, err := writingDictionary(state, false)
	if err != nil {
		state.message = err.Error()
		return result
	}
	findings := typolint.FindingsWithOptions(source, markdownsyntax.TypographyLintOptions{
		PanguSpacing: state.preferences.TypographyPanguSpace,
		QuoteStyle:   state.preferences.TypographyQuoteStyle,
		Terms:        typolint.TermsToTypography(terms),
	})
	if replace {
		for _, f := range findings {
			if f == proof.finding {
				if err := cur.EditRange(f.Start, f.End, f.Replacement); err != nil {
					state.message = err.Error()
					return result
				}
				state.resetDocumentView()
				*proof = writingProof{}
				return result
			}
		}
		clearStaleWritingProof(state)
		return result
	}
	if len(findings) == 0 {
		*proof = writingProof{}
		state.message = state.local("未发现术语或标点问题", "No terminology or punctuation issues found")
		return result
	}
	f := findings[0]
	if valid {
		for _, next := range findings {
			if next.Start > proof.finding.Start {
				f = next
				break
			}
		}
	}
	if state.mode == editMode || state.mode == splitMode {
		cur.Editor.SetSelection(text.Range{Start: cur.Editor.RuneIndex(f.Start), End: cur.Editor.RuneIndex(f.End)})
		state.focusRequest = sourceID
	} else if !state.focusMarkdownSource(f.Start, f.End, state.mode != readMode) {
		return result
	}
	*proof = writingProof{cur.ID, generation, source, f}
	state.message = fmt.Sprintf(state.local("校对建议：%s → %s", "Proofreading suggestion: %s → %s"), source[f.Start:f.End], f.Replacement)
	return result
}

func clearStaleWritingProof(state *model) {
	state.writing.proof = writingProof{}
	state.message = state.local("校对建议已失效，请重新定位", "This suggestion is out of date. Run proofreading again.")
}
