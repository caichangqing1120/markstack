package markdownedit

import (
	"bytes"
	"strings"
)

// InlineDraft is the in-place source editor for a single inline math, link,
// or code span. The document itself is untouched until Enter, leaving the
// span, or an explicit FlushDraft commits the edited raw syntax atomically.
type InlineDraft struct {
	DocumentID   int
	BaseSource   string
	BlockIndex   int
	BlockStart   int
	BlockEnd     int
	BlockKind    Kind
	Span         InlineSpan
	ViewPrefix   int
	ViewSuffix   int
	Dirty        bool
	WarnUnclosed bool
	CaretVisible int
	RawOriginal  string
	LinkAddress  string
	LabelFrom    int
	LabelTo      int
}

func (in InlineSpan) contiguousWithin(source string) bool {
	return in.Span.Start >= 0 && in.Span.End <= len(source) &&
		in.Span.Start == in.MarkerOpen.Start && in.MarkerOpen.Start <= in.MarkerOpen.End &&
		in.MarkerOpen.End == in.Content.Start && in.Content.Start <= in.Content.End &&
		in.Content.End == in.MarkerClose.Start && in.MarkerClose.Start <= in.MarkerClose.End &&
		in.MarkerClose.End == in.Span.End
}

func CanRevealInline(block Block, source string, in InlineSpan) bool {
	if !block.Editable || block.IsCard() {
		return false
	}
	switch block.Kind {
	case Paragraph, Heading, ListItem, Quote:
	default:
		return false
	}
	if in.Span.Start < block.Start || in.Span.End > block.End || !in.contiguousWithin(source) {
		return false
	}
	raw := source[in.Span.Start:in.Span.End]
	if raw == "" || strings.ContainsAny(raw, "\r\n") || in.Content.End <= in.Content.Start {
		return false
	}
	content := source[in.Content.Start:in.Content.End]
	switch in.Kind {
	case "math":
		open := source[in.MarkerOpen.Start:in.MarkerOpen.End]
		close := source[in.MarkerClose.Start:in.MarkerClose.End]
		return (open == "$" || open == "$$") && open == close && strings.TrimSpace(content) != ""
	case "link":
		open := source[in.MarkerOpen.Start:in.MarkerOpen.End]
		close := source[in.MarkerClose.Start:in.MarkerClose.End]
		return open == "[" && strings.HasPrefix(close, "](")
	case "code":
		open := source[in.MarkerOpen.Start:in.MarkerOpen.End]
		close := source[in.MarkerClose.Start:in.MarkerClose.End]
		return open == "`" && close == "`" && !strings.ContainsRune(content, '`') && strings.TrimSpace(content) == content
	}
	return false
}

func (draft *InlineDraft) CommitSnapshot(snap *Snapshot, source, raw string) *Snapshot {
	if snap == nil || !bytesEqualStr(snap.Source, draft.BaseSource) {
		snap = ParseSnapshot([]byte(draft.BaseSource))
	}
	if next, err := snap.Reparse(draft.Span.Span.Start, draft.Span.Span.End, raw, true); err == nil && next != nil && bytesEqualStr(next.Source, source) {
		return next
	}
	return ParseSnapshot([]byte(source))
}

// CommittedCaret maps the edited span's visible end onto the committed block.
// The visible prefix and suffix around the span stay unchanged in both the
// raw-visible (math) and label-visible (link/code) projections.
func (draft *InlineDraft) CommittedCaret(oldVisible, newVisible string) int {
	if _, ok := draft.Extract(oldVisible, newVisible); ok {
		return len(newVisible) - draft.ViewSuffix
	}
	return len(newVisible)
}

// Extract returns only the edited syntax when both surrounding regions still
// match the visible block. Save, recovery, and IME commit use the same check.
func (draft *InlineDraft) Extract(visible, value string) (string, bool) {
	prefix, suffix := draft.ViewPrefix, draft.ViewSuffix
	if prefix < 0 || suffix < 0 || prefix > len(visible) || suffix > len(visible)-prefix ||
		len(value) < prefix+suffix || !strings.HasPrefix(value, visible[:prefix]) ||
		!strings.HasSuffix(value, visible[len(visible)-suffix:]) {
		return "", false
	}
	return value[prefix : len(value)-suffix], true
}

// Track updates the pending edit without committing a marked IME value.
func (draft *InlineDraft) Track(visible, value string) bool {
	raw, ok := draft.Extract(visible, value)
	if ok {
		draft.Dirty = raw != draft.RawOriginal
		if draft.Dirty {
			draft.WarnUnclosed = false
		}
	}
	return ok
}

func (draft *InlineDraft) ValidSource(raw string) bool {
	span, baseSource := draft.Span, draft.BaseSource
	if raw == "" || strings.ContainsAny(raw, "\r\n") {
		return false
	}
	switch span.Kind {
	case "math":
		if !span.contiguousWithin(baseSource) {
			return false
		}
		open := baseSource[span.MarkerOpen.Start:span.MarkerOpen.End]
		close := baseSource[span.MarkerClose.Start:span.MarkerClose.End]
		if !strings.HasPrefix(raw, open) || !strings.HasSuffix(raw, close) || len(raw) <= len(open)+len(close) {
			return false
		}
		return strings.TrimSpace(raw[len(open):len(raw)-len(close)]) != ""
	case "link":
		if !strings.HasPrefix(raw, "[") || !strings.HasSuffix(raw, ")") {
			return false
		}
		at := strings.Index(raw, "](")
		if at < 0 {
			return false
		}
		url := raw[at+2 : len(raw)-1]
		return url != "" && !strings.ContainsAny(url, " \t\r\n")
	case "code":
		width := 0
		for width < len(raw) && raw[width] == '`' {
			width++
		}
		if width == 0 || len(raw) <= 2*width {
			return false
		}
		marker := strings.Repeat("`", width)
		if !strings.HasSuffix(raw, marker) {
			return false
		}
		content := raw[width : len(raw)-width]
		if strings.ContainsAny(content, "\r\n") {
			return false
		}
		if width == 1 {
			if strings.ContainsRune(content, '`') || !bytes.Equal(bytes.TrimSpace([]byte(content)), []byte(content)) {
				return false
			}
		} else if strings.Contains(content, marker) || strings.HasPrefix(content, "`") || strings.HasSuffix(content, "`") {
			return false
		}
		return true
	}
	return false
}

// CandidateSnapshot validates a draft edit through the incremental snapshot
// instead of reparsing the whole document. It confirms the block structure and
// kinds are unchanged, and when requireKind is set that the edited raw span is
// still recognized as the same inline kind at the same source offsets.
func (draft *InlineDraft) CandidateSnapshot(snap *Snapshot, raw, candidate string, requireKind bool) (*Snapshot, bool) {
	if strings.ContainsAny(raw, "\r\n") {
		return nil, false
	}

	if snap == nil || !bytesEqualStr(snap.Source, draft.BaseSource) {
		snap = ParseSnapshot([]byte(draft.BaseSource))
	}
	if draft.BlockIndex < 0 || draft.BlockIndex >= len(snap.Blocks) ||
		snap.Blocks[draft.BlockIndex].Start != draft.BlockStart || snap.Blocks[draft.BlockIndex].End != draft.BlockEnd {
		return nil, false
	}
	next, err := snap.Reparse(draft.Span.Span.Start, draft.Span.Span.End, raw, true)
	if err != nil || next == nil || !bytesEqualStr(next.Source, candidate) || len(next.Blocks) != len(snap.Blocks) {
		return nil, false
	}
	for index := range next.Blocks {
		if next.Blocks[index].Kind != snap.Blocks[index].Kind {
			return nil, false
		}
	}
	block := next.Blocks[draft.BlockIndex]
	// A committed span may deliberately upgrade to syntax the visible editor
	// keeps atomic (for example ``code ` x``); structural safety is checked by
	// the block count, kinds, and the delimiter validation of the raw span.
	if block.Start != draft.BlockStart || block.Kind != draft.BlockKind || block.IsCard() || block.End > len(candidate) {
		return nil, false
	}
	if !requireKind {
		return next, true
	}
	_, found := EditedInlineSpan(block, candidate, draft, raw)
	return next, found
}

func EditedInlineSpan(block Block, candidate string, draft *InlineDraft, raw string) (InlineSpan, bool) {
	if draft == nil || block.Start < 0 || block.Start > block.End || block.End > len(candidate) {
		return InlineSpan{}, false
	}
	wantStart := draft.Span.Span.Start - block.Start
	wantEnd := wantStart + len(raw)
	for _, in := range ParseInlines([]byte(candidate[block.Start:block.End])) {
		if in.Kind == draft.Span.Kind && in.Span.Start == wantStart && in.Span.End == wantEnd {
			for _, r := range []*Span{&in.Span, &in.MarkerOpen, &in.Content, &in.MarkerClose} {
				r.Start += block.Start
				r.End += block.Start
			}
			return in, true
		}
	}
	return InlineSpan{}, false
}
