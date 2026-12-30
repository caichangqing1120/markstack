package session

import (
	"crypto/sha256"
	"errors"
	"slices"
	"strings"
	"unicode/utf8"

	"markstack/internal/liststyle"
	"markstack/internal/markdownedit"
	"markstack/internal/workspace"
)

// The view journal already knows native undo boundaries. Presentation changes
// attach to those boundaries without inventing a text edit or moving the caret.
type listBoundary struct {
	revision int
	digest   [32]byte
}
type listChange struct {
	before, after listBoundary
	group         int
	old, next     liststyle.Choice
}
type listJournal struct {
	saveWarning     bool
	revision        uint64
	creation        listBoundary
	view            liststyle.Sheet
	store           *PreferencesStore
	prefs           [2]string
	history         []listChange
	pos             int
	loaded, changed bool
}

// BeginListCreation joins a template choice to the ordinary paragraph-to-list
// command. Its native Undo and Redo must restore the marker and style together.
func (d *Document) BeginListCreation() {
	if d.lists != nil {
		d.lists.creation = d.listBoundary()
	}
}

func (d *Document) listBoundary() listBoundary {
	d.syncViewHistory()
	return listBoundary{d.viewHistory.revision, sha256.Sum256([]byte(d.Text()))}
}

func (d *Document) ListView(store *PreferencesStore, prefs Preferences, blocks []markdownedit.Block) *liststyle.Sheet {
	if d.lists == nil {
		d.lists = &listJournal{revision: d.Editor.TrackEdits()}
	}
	j := d.lists
	if store != nil {
		j.store = store
	}
	j.prefs = [2]string{prefs.OrderedListStyle, prefs.UnorderedListStyle}
	d.refreshListView(blocks)
	return &j.view
}

func (d *Document) refreshListView(blocks []markdownedit.Block) {
	j := d.lists
	if j == nil || d.Composing() {
		return
	}
	src := d.Text()
	v := &j.view
	if v.Source != src {
		newDefaults := j.prefs
		if !j.loaded && d.Path != "" && src == d.saved {
			// A new-list preference must not restyle pre-existing files.
			newDefaults = [2]string{}
		}
		edits, latest, ok := d.Editor.EditsSince(j.revision, nil)
		j.revision = latest
		if !ok {
			edits = nil
		}
		v.Refresh(src, blocks, newDefaults[0], newDefaults[1], edits...)
		if newDefaults != ([2]string{}) && len(v.Groups) != 0 {
			j.changed = true
		}
		if len(j.history) > 0 {
			boundary := d.listBoundary()
			// Only a real native history move may replay an attached structural style.
			if j.pos > 0 {
				change := j.history[j.pos-1]
				if change.before != change.after && change.before == boundary {
					j.pos--
					j.restore(change.group, change.old)
				}
			}
			if j.pos < len(j.history) {
				change := j.history[j.pos]
				if change.before != change.after && change.after == boundary {
					j.pos++
					j.restore(change.group, change.next)
				}
			}
		}
	} else {
		j.revision = d.Editor.TrackEdits()
	}
	if !j.loaded && j.store != nil && d.Path != "" && src == d.saved {
		j.loaded = true
		j.load(d.Path)
	}
}

func (j *listJournal) restore(group int, c liststyle.Choice) {
	if group >= 0 && group < len(j.view.Groups) && liststyle.Valid(c.ID, j.view.Groups[group].Ordered) && c.ID != "" {
		j.view.Choices[group] = c
	}
}

func (d *Document) StepListStyle(undo bool) bool {
	j := d.lists
	if j == nil || d.Composing() || d.ReadOnly() || len(j.history) == 0 {
		return false
	}
	d.refreshListView(nil)
	boundary := d.listBoundary()
	index := j.pos
	if undo {
		index--
	}
	if index < 0 || index >= len(j.history) {
		return false
	}
	h := j.history[index]
	if h.before != h.after || h.before != boundary {
		return false
	}
	if undo {
		j.restore(h.group, h.old)
		j.pos--
	} else {
		j.restore(h.group, h.next)
		j.pos++
	}
	d.Editor.BreakUndoGroup()
	j.changed = true
	d.persistLists()
	return true
}

// ChooseList applies one template or the context-sensitive continue/restart
// action. A newly created list attaches its style to the existing creation edit.
func (d *Document) ChooseList(view *liststyle.Sheet, group int, id string, sequence, created bool) error {
	if d.ReadOnly() || d.Kind != workspace.MarkdownKind {
		return workspace.ErrReadOnlyPreview
	}
	if d.Composing() {
		return ErrCompositionPending
	}
	j := d.lists
	if j == nil || view != &j.view || view.Source != d.Text() || group < 0 || group >= len(view.Groups) {
		return markdownedit.ErrStaleBlock
	}
	g, old := view.Groups[group], view.Choices[group]
	if g.Task {
		return markdownedit.ErrReadOnlyBlock
	}
	choice := old
	start := 1
	if sequence {
		next := view.Next(group)
		if next < 0 || !g.Ordered {
			return markdownedit.ErrReadOnlyBlock
		}
		choice.Continue = !old.Continue
		if choice.Continue {
			start = next
			id = view.Style(g.Prior)
		} else {
			id = old.ID
		}
	}
	ordered := liststyle.Valid(id, true)
	if id == "" || !liststyle.Valid(id, ordered) {
		return errors.New("unknown list template")
	}
	choice.ID = id
	if !ordered {
		choice.Continue = false
	}
	structural := g.Ordered != ordered || sequence
	if old == choice && !structural {
		return nil
	}
	before := d.listBoundary()
	d.Editor.BreakUndoGroup()
	if structural {
		edits, err := view.Rewrite(view.Source, group, ordered, start)
		if err != nil {
			return err
		}
		if len(edits) > 0 {
			if err := d.commitListMarkers(edits); err != nil {
				return err
			}
			d.refreshListView(nil)
		}
	}
	if group >= len(view.Groups) || view.Groups[group].Ordered != ordered {
		return markdownedit.ErrStaleBlock
	}
	view.Choices[group] = choice
	j.changed = true
	if created {
		before = j.creation
		old = liststyle.Choice{}
	}
	j.history = append(j.history[:j.pos], listChange{before, d.listBoundary(), group, old, choice})
	if len(j.history) > 128 {
		j.history = slices.Clone(j.history[len(j.history)-128:])
	}
	j.pos = len(j.history)
	d.persistLists()
	return nil
}

func (d *Document) commitListMarkers(edits []markdownedit.SourcePatch) error {
	patches := make([]Patch, len(edits))
	for i, p := range edits {
		patches[i] = Patch(p)
	}
	sel := directedNativeSelection(d.Editor)
	shift := func(n int) int {
		at := d.Editor.ByteOffset(n)
		delta := 0
		for _, p := range edits {
			if p.Start >= at {
				break
			}
			delta += len(p.Text) - (min(at, p.End) - p.Start)
		}
		return n + delta
	}
	return d.ApplyPatches(patches, sel, Range{Start: shift(sel.Start), End: shift(sel.End)})
}

// Follow-up numbering is submitted in the same Undo transaction as the
// structural edit above it. Never rewrite a manually edited start marker.
func (d *Document) connectedPatches(source string, patches []Patch, after Range) ([]Patch, Range, error) {
	j := d.lists
	if j == nil || len(patches) == 0 || !j.view.HasLinks() {
		return patches, after, nil
	}
	d.refreshListView(nil)
	if j.view.Source != source {
		return patches, after, nil
	}
	var out strings.Builder
	from := 0
	for _, p := range patches {
		if p.Start < from || p.End < p.Start || p.End > len(source) || !sourceBoundary(source, p.Start) || !sourceBoundary(source, p.End) || !utf8.ValidString(p.Text) {
			return patches, after, nil
		}
		out.WriteString(source[from:p.Start])
		out.WriteString(p.Text)
		from = p.End
	}
	out.WriteString(source[from:])
	proposed := out.String()
	v := j.view
	v.Refresh(proposed, nil, j.prefs[0], j.prefs[1])
	delta := len(proposed) - len(source)
	var added []Patch
	for i, c := range v.Choices {
		if !c.Continue || v.Start(i) < from+delta {
			continue
		}
		g := v.Groups[i]
		start, now := v.Next(i), v.Items[g.First].Number
		if start < 0 || now == start {
			continue
		}
		edits, err := v.Rewrite(proposed, i, true, start)
		if err != nil {
			return nil, after, err
		}
		for _, p := range edits {
			pos := utf8.RuneCountInString(proposed[:p.Start])
			n := len(p.Text) - (p.End - p.Start)
			if after.Start > pos {
				after.Start += n
			}
			if after.End > pos {
				after.End += n
			}
			added = append(added, Patch{Start: p.Start - delta, End: p.End - delta, Text: p.Text})
		}
		for k := g.First; k < g.Limit; k++ {
			if v.Items[k].Parent < 0 {
				v.Items[k].Number += start - now
			}
		}
	}
	if len(added) > 0 {
		patches = append(slices.Clone(patches), added...)
	}
	return patches, after, nil
}
