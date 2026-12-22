package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"

	"markstack/cmd/markstack/vivaapp"
	"markstack/internal/exporthtml"
	"markstack/internal/exporttemplate"
	"markstack/internal/imagehost"
	"markstack/internal/markdownmedia"
	"markstack/internal/publication"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

var (
	publicationOpenID   = controlTree.ID(page, "publication-open")
	publicationStatusID = controlTree.ID(page, "publication-status")
	publicationScope    = controlTree.ID(page, "publication-scope")
	publicationBackdrop = controlTree.ID(page, "publication-backdrop")
	publicationClose    = controlTree.ID(page, "publication-close")
	publicationSave     = controlTree.ID(page, "publication-save")
	publicationTargets  = controlTree.Sub(page, controlTree.Name("publication-targets"))
	publicationTools    = controlTree.Sub(page, controlTree.Name("publication-tools"))
	publicationRows     = controlTree.Sub(page, controlTree.Name("publication-rows"))
	publicationFix      = controlTree.Sub(page, controlTree.Name("publication-fix"))
	publicationBlocks   = controlTree.Sub(page, controlTree.Name("publication-blocks"))
)

type publicationPanel struct {
	expanded                                 string
	open, selection, returning               bool
	saving                                   bool
	options                                  publication.Settings
	request                                  publicationRequest
	scan                                     panelScan[publication.Result]
	result                                   publication.Result
	sheetWidth                               float32
	sheetStarts                              []float32
	err                                      error
	message                                  string
	receipt                                  *publication.UploadReceipt
	uploading                                panelScan[exporthtml.PublishResult]
	page, previousPage                       int
	wheel                                    float32
	scroll, extent, issueScroll, issueExtent float32
	viewport, issueBounds                    ui.Rect
	proofView                                previewView
	parsed                                   markdown.Document
	width                                    float32
	status                                   publicationStatus
	repair                                   *publicationRepair
	applied                                  *appliedRepair
	irCache                                  *publication.IRCache
}

type publicationStatus struct {
	source, path string
	documentID   int
	scan         panelScan[[]publication.Issue]
	issues       []publication.Issue
}

func (p *publicationPanel) stop() {
	p.stopRepair()
	p.applied = nil
	p.scan.stop()
	p.uploading.stop()
	p.status.scan.stop()
}

func openPublication(s *model) {
	d := s.session.Current()
	if d == nil || !s.pendingCompositionFocus().IsZero() {
		return
	}
	p := &s.panels.publication
	if p.open {
		return
	}
	resume := p.returning && !p.request.Manuscript && p.request.identity.document == d
	if !resume {
		p.options = publication.LoadProfile(s.settingsStore, s.preferences, d)
		p.receipt = nil
		p.page, p.scroll, p.issueScroll = 0, 0, 0
	}
	p.selection = !resume && d.Kind == workspace.MarkdownKind && selectedMarkdownForCopy(s, d) != d.CommittedText()
	req, err := newPublicationRequest(s, p.options, p.selection)
	if err != nil {
		s.message = err.Error()
		s.showToast(s.message, s.message)
		return
	}
	s.chrome.fileMenuOpen = false
	s.chrome.clearFileSubmenu()
	p.status.scan.stop()
	p.open, p.returning = true, false
	p.start(s, req)
	s.focusRequest = publicationClose
	s.invalidator.Invalidate()
}

func (p *publicationPanel) start(s *model, r publicationRequest) {
	p.stopRepair()
	// Refreshing the same proof retains approved choices. A new document,
	// layout or preview session must opt in to compatibility labels again.
	if p.applied != nil && p.request.matches(s) && p.request.SameLayout(r.Build) {
		r.Repairs = p.request.Repairs
	} else {
		p.applied = nil
	}
	p.expanded = ""
	p.uploading.stop()
	if r.Options.Target == publication.WeChat {
		if !p.receipt.Matches(s.imageHost.cfg) {
			p.receipt = publication.NewUploadReceipt(s.imageHost.cfg, s.imageHost.upload)
		}
		r.Receipt = p.receipt
	}
	r.IRCache = p.irCache
	p.request = r
	p.err, p.wheel = nil, 0
	p.setResult(publication.Result{})
	p.width = 0
	p.message = ""
	p.scan.start(s.invalidator.Invalidate, func(ctx context.Context) (publication.Result, error) {
		// Coalesce rapid preset changes before starting font and image decoding.
		select {
		case <-ctx.Done():
			return publication.Result{}, ctx.Err()
		case <-time.After(75 * time.Millisecond):
		}
		return r.Render(ctx)
	})
}

func (p *publicationPanel) buildManuscriptRequest(s *model, root, bookTitle string, chapters []workspace.BinderChapter, opts publication.Settings) (publicationRequest, error) {
	if strings.TrimSpace(root) == "" || !opts.Valid() {
		return publicationRequest{}, os.ErrInvalid
	}
	openBuffers := s.panels.manuscriptBinder.collectOpenBuffers(s)
	compiled, err := workspace.CompileManuscriptWithOptions(root, chapters, workspace.CompileManuscriptOptions{
		BookTitle:   bookTitle,
		Preset:      opts.Preset,
		OpenBuffers: openBuffers,
	})
	if err != nil {
		return publicationRequest{}, err
	}
	anchor := filepath.Join(root, "_binder_anchor.md")
	src := string(compiled)
	r := publicationRequest{Build: publication.Build{

		Access: markdownmedia.Access{
			Root:  root,
			Path:  anchor,
			Saved: anchor,
			Roots: append([]string(nil), s.imageHost.cfg.Local.AuthorizedRoots...),
		},
		Title:              bookTitle,
		Original:           src,
		Source:             src,
		Offset:             -1,
		Manuscript:         true,
		ManuscriptRoot:     root,
		ManuscriptChapters: slices.Clone(chapters),
		Options:            opts,
		Prefs:              s.preferences,
		HTML:               publication.HTMLOptions(&s.preferences, exportThemeSnapshot(s)),
		Profile:            opts.Template(s.preferences.ExportTemplates),
		Locale:             s.effectiveLocale(),
	}}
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

func (p *publicationPanel) openManuscript(s *model, root, bookTitle string, chapters []workspace.BinderChapter) error {
	opts := publication.DefaultSettings(s.preferences)
	req, err := p.buildManuscriptRequest(s, root, bookTitle, chapters, opts)
	if err != nil {
		return err
	}
	s.closeManuscriptBinderModal()
	s.chrome.fileMenuOpen = false
	s.chrome.clearFileSubmenu()
	p.stop()
	p.options = opts
	p.receipt = nil
	p.selection = false
	p.returning = false
	p.page, p.scroll, p.issueScroll = 0, 0, 0
	p.open = true
	p.start(s, req)
	s.focusRequest = publicationClose
	s.invalidator.Invalidate()
	return nil
}

func (p *publicationPanel) refresh(s *model) {
	var (
		req publicationRequest
		err error
	)
	if p.request.Manuscript {
		req, err = p.buildManuscriptRequest(s, p.request.ManuscriptRoot, p.request.Title, p.request.ManuscriptChapters, p.options)
	} else {
		req, err = newPublicationRequest(s, p.options, p.selection)
	}
	if err != nil {
		p.stop()
		p.err = err
		return
	}
	p.start(s, req)
	s.invalidator.Invalidate()
}

func (p *publicationPanel) close(s *model, back bool) {
	p.stop()
	if p.request.Manuscript {
		back = false
	} else if p.request.identity.document != nil && p.request.identity.document == s.session.Current() {
		if err := publication.SaveProfile(s.settingsStore, p.request.identity.document, p.options); err != nil {
			s.message = err.Error()
		}
	}
	p.open, p.returning = false, back
	p.setResult(publication.Result{})
	p.proofView = previewView{}
	p.parsed = markdown.Document{}
	if back {
		p.request = publicationRequest{identity: p.request.identity}
	} else {
		p.request = publicationRequest{}
		p.receipt = nil
		p.irCache = nil
	}
	p.status = publicationStatus{}
	s.deferEditingFocus()
	s.invalidator.Invalidate()
}

func (p *publicationPanel) setResult(result publication.Result) {
	p.result = result
	p.sheetStarts = nil
}

func (p *publicationPanel) drain(s *model) {
	if !p.open {
		return
	}
	if !p.request.Manuscript && p.request.identity.document != s.session.Current() {
		p.close(s, false)
		return
	}
	if !p.request.matches(s) {
		p.stop()
		p.err = workspace.ErrConflict
		p.setResult(publication.Result{})
		return
	}
	if p.repair != nil {
		p.repair.drain(s, p)
	}
	if r, ok := p.scan.receive(); ok {
		p.setResult(r.data)
		p.err = r.err
		if r.err == nil {
			p.irCache = r.data.IRCache
		}
		p.width = 0
		p.page = min(p.page, max(0, len(p.result.Proof.Pages)-1))
		if p.options.Mode == 1 {
			p.page -= p.page % 2
		}
	}
	if r, ok := p.uploading.receive(); ok {
		if r.data.HTML == "" {
			p.message = imagehost.ErrorText(s.local, r.err)
			return
		}
		p.result.Clip = r.data
		p.message = fmt.Sprintf(s.local("上传成功 %d 张，待处理 %d 张", "%d uploaded, %d pending"), r.data.UploadedCount, len(r.data.LocalImagesPending))
		if r.err != nil {
			p.message = imagehost.ErrorText(s.local, r.err) + " · " + p.message
		}
		p.result.UpdatePending()
	}
}

func (p *publicationPanel) verify(s *model) error {
	if p.err != nil {
		return workspace.ErrConflict
	}
	return p.verifySource(s)
}

// A preview refresh may fail while the reviewed source is still safe to undo.
func (p *publicationPanel) verifySource(s *model) error {
	if !p.open || p.scan.ready != nil || p.uploading.ready != nil || !p.request.matches(s) {
		return workspace.ErrConflict
	}
	if p.request.identity.path != "" {
		return p.request.identity.document.VerifyDisk()
	}
	return nil
}

func (p *publicationPanel) save(s *model, pick func(vivaapp.SaveFileOptions) (string, error)) error {
	if p.saving {
		return vivaapp.ErrCanceled
	}
	p.saving = true
	defer func() {
		p.saving = false
		s.invalidator.Invalidate()
	}()
	if p.repair != nil {
		return workspace.ErrConflict
	}
	if err := p.verify(s); err != nil {
		return err
	}
	if p.options.Channel() {
		if !finishPublishCopy(s, exporthtml.PublishPreset(p.options.Target), p.result.Clip, nil) {
			return errors.New(s.message)
		}
		return nil
	}
	ext := string(p.options.Target)
	title := p.request.Title
	path, err := pick(vivaapp.SaveFileOptions{Title: s.local("保存预览结果", "Save preview output"), SuggestedName: strings.TrimSuffix(title, filepath.Ext(title)) + "." + ext, DefaultExtension: ext})
	if err != nil {
		return err
	}
	if err = p.verify(s); err != nil {
		return err
	}
	if err = publication.ProtectTemplates(s.preferences.ExportTemplates, s.effectiveLocale()).Check(path); err != nil {
		return err
	}
	if path == "" {
		return vivaapp.ErrCanceled
	}
	dest, _ := os.Stat(path)
	for _, tab := range s.session.Tabs {
		if tab.Path != "" && (filepath.Clean(tab.Path) == filepath.Clean(path) || dest != nil && exporttemplate.SameTemplateFile(dest, tab.Path)) {
			return workspace.ErrConflict
		}
	}
	switch p.options.Target {
	case publication.PDF:
		err = workspace.WriteExportPDF(path, p.result.Data)
	case publication.DOCX:
		err = workspace.WriteExportDOCX(path, p.result.Data)
	case publication.HTML:
		err = workspace.WriteExportHTML(path, p.result.Data)
	default:
		return os.ErrInvalid
	}
	if err == nil {
		s.message = s.local("已导出 ", "Exported ") + filepath.Base(path)
		if s.aux.diag != nil {
			switch p.options.Target {
			case publication.PDF:
				s.aux.diag.IncExportPDF()
			case publication.HTML:
				s.aux.diag.IncExportHTML()
			case publication.DOCX:
				s.aux.diag.IncExportDOCX()
			}
		}
	}
	return err
}

func (p *publicationPanel) upload(s *model) {
	if p.uploading.ready != nil {
		p.uploading.stop()
		p.message = s.local("上传已取消", "Upload canceled")
		return
	}
	if err := p.verify(s); err != nil {
		p.message = err.Error()
		return
	}
	if !p.receipt.Matches(s.imageHost.cfg) {
		p.refresh(s)
		return
	}
	r, receipt, preview := p.request, p.receipt, p.result.Upload
	p.uploading.start(s.invalidator.Invalidate, func(ctx context.Context) (exporthtml.PublishResult, error) {
		return r.UploadImages(ctx, receipt, preview)
	})
}

func (p *publicationPanel) jump(s *model, at int) {
	r := p.request
	if r.Manuscript || !r.matches(s) || r.Offset < 0 || at < 0 || at > len(r.Source) || r.Rich {
		return
	}
	offset := at + r.Offset
	if offset > len(r.Original) {
		return
	}
	p.close(s, true)
	revealExperienceOffset(s, offset)
}

func (p *publicationPanel) fix(s *model, issue publication.Issue) {
	r := p.request
	if r.Manuscript || issue.Replacement == "" || r.Offset < 0 || p.verify(s) != nil || s.mode == readMode || r.Rich {
		return
	}
	start, end := r.Offset+issue.Start, r.Offset+issue.End
	if start < 0 || end > len(r.Original) || start >= end || r.Original[start:end] != issue.Replacement+issue.Replacement {
		return
	}
	d := s.session.Current()
	caret := d.Editor.RuneIndex(start) + 1
	if err := d.EditRange(start, end, issue.Replacement, session.RangeEditSelection{Before: d.Editor.Selection(), After: text.Range{Start: caret, End: caret}}); err != nil {
		p.message = err.Error()
		return
	}
	s.resetDocumentView()
	p.selection = false
	p.refresh(s)
}

func (p *publicationPanel) turnPage(direction int) {
	step := 1
	if p.options.Mode == 1 {
		step = 2
	}
	next := p.page + direction*step
	if next >= 0 && next < len(p.result.Proof.Pages) {
		p.page, p.scroll, p.wheel = next, 0, 0
	}
}

func (p *publicationPanel) moveViewport(delta float32) {
	if p.options.Target == publication.PDF && p.options.Mode != 2 {
		if delta > 0 {
			p.turnPage(1)
		} else if delta < 0 {
			p.turnPage(-1)
		}
		return
	}
	p.scroll = max(0, min(p.extent, p.scroll+delta))
}

func (p *publicationPanel) scrollBy(event gfx.ScrollEvent) gfx.EventResult {
	if !p.open {
		return gfx.EventResult{}
	}
	if p.repair != nil {
		if p.repair.detail {
			if contains(p.viewport, ui.Point{X: event.X, Y: event.Y}) {
				p.repair.scrollDetail(event.StepY(45))
			}
			return gfx.EventResult{Handled: true, Repaint: true}
		}
		if !contains(p.issueBounds, ui.Point{X: event.X, Y: event.Y}) {
			return gfx.EventResult{Handled: true}
		}
		p.repair.scroll = max(0, min(p.issueExtent, p.repair.scroll+event.StepY(45)))
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	if contains(p.issueBounds, ui.Point{X: event.X, Y: event.Y}) {
		p.issueScroll = max(0, min(p.issueExtent, p.issueScroll+event.StepY(36)))
	} else if contains(p.viewport, ui.Point{X: event.X, Y: event.Y}) {
		delta := event.StepY(42)
		if event.Precise && p.options.Target == publication.PDF && p.options.Mode != 2 {
			if p.wheel*delta < 0 {
				p.wheel = 0
			}
			p.wheel += delta
			if p.wheel > -100 && p.wheel < 100 {
				return gfx.EventResult{Handled: true}
			}
			p.wheel = 0
		}
		p.moveViewport(delta)
	}
	return gfx.EventResult{Handled: true, Repaint: true}
}

func (d overlayDispatcher) handlePublicationKey(event gfx.KeyEvent) (gfx.EventResult, bool) {
	s := d.state
	p := &s.panels.publication
	if !p.open {
		return gfx.EventResult{}, false
	}
	if event.Release {
		return gfx.EventResult{}, true
	}
	if p.repair != nil {
		return p.repairKey(s, event), true
	}
	switch event.Key {
	case gfx.KeyEscape:
		p.close(s, false)
	case gfx.KeyPageDown:
		p.moveViewport(p.viewport.Height * .86)
	case gfx.KeyPageUp:
		p.moveViewport(-p.viewport.Height * .86)
	default:
		return gfx.EventResult{}, true
	}
	return gfx.EventResult{Handled: true, Repaint: true}, true
}

// Checks only start after an idle interval. The event loop never reads
// attachments, parses the article or waits on a worker during typing.
func (p *publicationPanel) updateStatus(s *model) {
	d := s.session.Current()
	if p.open || d == nil || d.Kind != workspace.MarkdownKind || d.ReadOnly() || s.documentComposing(d) {
		return
	}
	st := &p.status
	source := d.CommittedText()
	if st.documentID != d.ID || st.source != source || st.path != d.Path {
		st.scan.stop()
		*st = publicationStatus{documentID: d.ID, source: source, path: d.Path}
		if source == "" || len(source) > 1<<20 {
			return
		}
		req := publication.Build{Access: markdownmedia.Access{Root: s.session.Root, Path: d.Path, Saved: d.SavedLocation(), Roots: append([]string(nil), s.imageHost.cfg.Local.AuthorizedRoots...)}, Original: source, Source: source}
		st.scan.start(s.invalidator.Invalidate, func(ctx context.Context) ([]publication.Issue, error) {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(950 * time.Millisecond):
				return req.Check(ctx, true)
			}
		})
	}
	if result, ok := st.scan.receive(); ok && result.err == nil {
		st.issues = result.data
	}
}

func (p *publicationPanel) statusButton(s *model, c *gfx.Canvas, palette colors, bar ui.Rect) float32 {
	if p.open || bar.Width < 74 {
		return 0
	}
	d := s.session.Current()
	if d == nil || d.Kind != workspace.MarkdownKind || d.ReadOnly() {
		return 0
	}
	label := s.local("发布检查", "Preflight")
	if len(p.status.issues) > 0 {
		label += fmt.Sprintf(" · %d", len(p.status.issues))
	}
	if p.returning && p.request.identity.document == d {
		label = s.local("返回预览", "Back to preview")
	}
	w := min(bar.Width, c.TextWidth(label, palette.textSize(12))+20)
	bar.Width = w
	labeledButton(c, publicationStatusID, label, label, bar, false, palette, func() { openPublication(s) })
	return w + 6
}
