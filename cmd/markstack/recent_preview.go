package main

import (
	"context"
	"slices"
	"strings"
	"unicode"

	"markstack/internal/htmltomd"
	"markstack/internal/markdownsyntax"
	"markstack/internal/workspace"
)

type recentDetails struct {
	preview, modified string
}

type recentPreview struct {
	scan panelScan[recentDetails]
	recentDetails
}

func (p *persistenceState) stopRecentPreviews() {
	for _, item := range p.recentPreviews {
		item.scan.stop()
	}
	p.recentPreviews = nil
}

// Keep snippets in the open panel only. Closing or pruning removes both the
// displayed text and the result channel a late disk read could complete.
func (p *persistenceState) pruneRecentPreviews() {
	for path, item := range p.recentPreviews {
		if !slices.Contains(p.recents.Files, path) {
			item.scan.stop()
			delete(p.recentPreviews, path)
		}
	}
}

func (p *persistenceState) recentDetailsFor(path string, invalidate func()) recentDetails {
	if p.recentPreviews == nil {
		p.recentPreviews = make(map[string]*recentPreview)
	}
	item := p.recentPreviews[path]
	if item == nil {
		item = &recentPreview{}
		p.recentPreviews[path] = item
		item.scan.start(invalidate, func(ctx context.Context) (recentDetails, error) {
			if ctx.Err() != nil {
				return recentDetails{}, ctx.Err()
			}
			body, modified, err := workspace.RecentPreview(path)
			if err != nil {
				return recentDetails{}, err
			}
			if ctx.Err() != nil {
				return recentDetails{}, ctx.Err()
			}
			switch workspace.KindOf(path) {
			case workspace.MarkdownKind:
				body = string(markdownsyntax.StripMetadata([]byte(body)))
			case workspace.RichHTMLKind:
				body, _ = htmltomd.Convert(body)
			}
			line := strings.TrimLeft(strings.TrimSpace(body), "# ")
			line = strings.Join(strings.FieldsFunc(line, func(r rune) bool { return unicode.IsControl(r) || unicode.IsSpace(r) }), " ")
			return recentDetails{preview: line, modified: modified.Local().Format("2006-01-02 15:04")}, nil
		})
	}
	if result, ok := item.scan.receive(); ok && result.err == nil {
		item.recentDetails = result.data
	}
	return item.recentDetails
}
