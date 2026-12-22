package main

import (
	"context"
	"errors"
	"os"
	"strings"

	"markstack/cmd/markstack/editoradapter"
	"markstack/internal/markdownmedia"
	"markstack/internal/publication"
	"markstack/internal/workspace"
)

type publicationRequest struct {
	publication.Build
	identity documentIdentity
	revision workspace.DiskRevision
}
type publicationResult struct {
	publication.Result
	sheetWidth  float32
	sheetStarts []float32
}

func publicationAnchors(source string) map[string]bool {
	anchors := map[string]bool{}
	for _, entry := range outlineOf(source) {
		anchors[entry.anchor] = true
	}
	return anchors
}

func (r publicationRequest) render(ctx context.Context) (publicationResult, error) {
	r.ResolveAnchors = publicationAnchors
	out, err := r.Render(ctx)
	return publicationResult{Result: out}, err
}

func newPublicationRequest(s *model, opts publication.Settings, selection bool) (publicationRequest, error) {
	d := s.session.Current()
	if d == nil || d.ReadOnly() || (d.Kind != workspace.MarkdownKind && d.Kind != workspace.RichHTMLKind) || (d.Kind == workspace.RichHTMLKind && opts.Channel()) || !opts.Valid() {
		return publicationRequest{}, os.ErrInvalid
	}
	if s.documentComposing(d) || s.hasCardDraftFor(d) || s.sourceLocation != nil && s.sourceLocation.hasDraft() {
		return publicationRequest{}, errors.New(s.local("请先完成输入或应用编辑草稿", "Finish typing or apply the edit draft first"))
	}
	src := d.Editor.CommittedString()
	r := publicationRequest{identity: documentIdentity{d, editoradapter.Native(d.Editor), d.Path}, revision: d.SavedRevision(), Build: publication.Build{
		Access: markdownmedia.Access{Root: s.session.Root, Path: d.Path, Saved: d.SavedLocation(), Roots: append([]string(nil), s.imageHost.cfg.Local.AuthorizedRoots...)},
		Title:  d.Title, Original: src, Source: src, Options: opts, Rich: d.Kind == workspace.RichHTMLKind,
		Prefs: s.preferences, HTML: publication.HTMLOptions(&s.preferences, exportThemeSnapshot(s)), Profile: opts.Template(s.preferences.ExportTemplates), Locale: s.effectiveLocale()}}
	if selection && !r.Rich {
		r.Source = selectedMarkdownForCopy(s, d)
		if r.Source != src {
			r.Offset = strings.Index(src, r.Source)
			if (s.mode == editMode || s.mode == splitMode) && d.Editor.Selection().Start != d.Editor.Selection().End {
				sel := d.Editor.Selection()
				r.Offset = d.Editor.ByteOffset(min(sel.Start, sel.End))
			} else if s.selection.active && s.selection.source == src && strings.HasPrefix(src[min(len(src), max(0, s.selection.start)):], r.Source) {
				r.Offset = s.selection.start
			} else if r.Offset >= 0 && strings.Contains(src[r.Offset+len(r.Source):], r.Source) {
				// A reconstructed table/format selection may not uniquely map to the source.
				r.Offset = -1
			}
		}
	}
	if !opts.Channel() && s.preferences.ExportCachedRemoteImages && strings.Contains(r.Source, "://") {
		owner := ensureRemoteImages(s)
		if owner.err != nil {
			return publicationRequest{}, owner.err
		}
		r.Cached = owner.cache.ReadCached
		r.RemoteMeta = owner.cache.CachedMeta
	}
	return r, nil
}

func (r publicationRequest) matches(s *model) bool {
	if r.Manuscript {
		return r.ManuscriptRoot != "" && s.session.Root == r.ManuscriptRoot
	}
	d := s.session.Current()
	return d != nil && d == r.identity.document && editoradapter.Native(d.Editor) == r.identity.editor && d.Path == r.identity.path &&
		s.session.Root == r.Access.Root && d.SavedRevision().Same(r.revision) && !s.documentComposing(d) && !s.hasCardDraftFor(d) && d.Editor.CommittedString() == r.Original
}
