package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
	"markstack/internal/exporthtml"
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
	open, selection, returning               bool
	options                                  publicationSettings
	request                                  publicationRequest
	scan                                     panelScan[publicationResult]
	result                                   publicationResult
	err                                      error
	message                                  string
	receipt                                  *uploadReceipt
	uploading                                panelScan[exporthtml.PublishResult]
	page, previousPage                       int
	scroll, extent, issueScroll, issueExtent float32
	viewport, issueBounds                    ui.Rect
	proofView                                previewView
	parsed                                   markdown.Document
	width                                    float32
	status                                   publicationStatus
}

type publicationStatus struct {
	source, path string
	documentID   int
	scan         panelScan[[]publication.Issue]
	issues       []publication.Issue
}

func (p *publicationPanel) stop() {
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
	resume := p.returning && p.request.identity.document == d
	if !resume {
		p.options = loadPublicationSettings(s, d)
		p.page, p.scroll, p.issueScroll = 0, 0, 0
	}
	p.selection = !resume && d.Kind == workspace.MarkdownKind && selectedMarkdownForCopy(s, d) != d.Editor.CommittedString()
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
	p.uploading.stop()
	p.request = r
	p.err, p.receipt = nil, nil
	p.result = publicationResult{}
	p.width = 0
	p.message = ""
	p.scan.start(s.invalidator.Invalidate, func(ctx context.Context) (publicationResult, error) {
		// Coalesce rapid preset changes before starting font and image decoding.
		select {
		case <-ctx.Done():
			return publicationResult{}, ctx.Err()
		case <-time.After(75 * time.Millisecond):
		}
		return r.render(ctx)
	})
}

func (p *publicationPanel) refresh(s *model) {
	req, err := newPublicationRequest(s, p.options, p.selection)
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
	if p.request.identity.document != nil && p.request.identity.document == s.session.Current() {
		if err := savePublicationSettings(s, p.request.identity.document, p.options); err != nil {
			s.message = err.Error()
		}
	}
	p.open, p.returning = false, back
	p.result = publicationResult{}
	p.proofView = previewView{}
	p.parsed = markdown.Document{}
	p.receipt = nil
	if back {
		p.request = publicationRequest{identity: p.request.identity}
	} else {
		p.request = publicationRequest{}
	}
	p.status = publicationStatus{}
	s.deferEditingFocus()
	s.invalidator.Invalidate()
}

func (p *publicationPanel) drain(s *model) {
	if !p.open {
		return
	}
	if p.request.identity.document != s.session.Current() {
		p.close(s, false)
		return
	}
	if !p.request.matches(s) {
		p.stop()
		p.err = workspace.ErrConflict
		p.result = publicationResult{}
		return
	}
	if r, ok := p.scan.receive(); ok {
		p.result, p.err = r.data, r.err
		p.width = 0
		p.page = min(p.page, max(0, len(p.result.proof.Pages)-1))
	}
	if r, ok := p.uploading.receive(); ok {
		if r.err != nil {
			p.message = r.err.Error()
			return
		}
		p.result.clip = r.data
		p.message = fmt.Sprintf(s.local("上传成功 %d 张，待处理 %d 张", "%d uploaded, %d pending"), r.data.UploadedCount, len(r.data.LocalImagesPending))
		if len(r.data.LocalImagesPending) == 0 {
			kept := p.result.issues[:0]
			for _, issue := range p.result.issues {
				if issue.Kind != "pending" {
					kept = append(kept, issue)
				}
			}
			p.result.issues = kept
		}
	}
}

func (p *publicationPanel) verify(s *model) error {
	if !p.open || p.scan.ready != nil || p.uploading.ready != nil || p.err != nil || !p.request.matches(s) {
		return workspace.ErrConflict
	}
	if p.request.identity.path != "" {
		return p.request.identity.document.VerifyDisk()
	}
	return nil
}

func (p *publicationPanel) save(s *model, pick func(app.SaveFileOptions) (string, error)) error {
	if err := p.verify(s); err != nil {
		return err
	}
	if p.options.channel() {
		if !finishPublishCopy(s, exporthtml.PublishPreset(p.options.Target), p.result.clip, nil) {
			return errors.New(s.message)
		}
		return nil
	}
	ext := string(p.options.Target)
	title := p.request.title
	path, err := pick(app.SaveFileOptions{Title: s.local("保存预览结果", "Save preview output"), SuggestedName: strings.TrimSuffix(title, filepath.Ext(title)) + "." + ext, DefaultExtension: ext})
	if err != nil {
		return err
	}
	if err = p.verify(s); err != nil {
		return err
	}
	if err = checkTemplateOutput(s, path); err != nil {
		return err
	}
	if path == "" {
		return app.ErrCanceled
	}
	dest, _ := os.Stat(path)
	for _, tab := range s.session.Tabs {
		if tab.Path != "" && (filepath.Clean(tab.Path) == filepath.Clean(path) || dest != nil && sameTemplateFile(dest, tab.Path)) {
			return workspace.ErrConflict
		}
	}
	switch p.options.Target {
	case publication.PDF:
		err = workspace.WriteExportPDF(path, p.result.data)
	case publication.DOCX:
		err = workspace.WriteExportDOCX(path, p.result.data)
	case publication.HTML:
		err = workspace.WriteExportHTML(path, p.result.data)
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
	if p.receipt == nil {
		p.receipt = newUploadReceipt(s)
	}
	r, receipt := p.request, p.receipt
	p.uploading.start(s.invalidator.Invalidate, func(ctx context.Context) (exporthtml.PublishResult, error) { return r.uploadImages(ctx, receipt) })
}

func (p *publicationPanel) jump(s *model, at int) {
	r := p.request
	if !r.matches(s) || r.offset < 0 || at < 0 || at > len(r.source) || r.rich {
		return
	}
	offset := at + r.offset
	if offset > len(r.original) {
		return
	}
	p.close(s, true)
	d := s.session.Current()
	if s.mode == editMode || s.mode == splitMode {
		d.Editor.MoveTo(d.Editor.RuneIndex(offset), false)
		s.focusRequest = sourceID
		s.pendingAnchor = offset
	} else {
		s.focusMarkdownSource(offset, offset, s.mode != readMode)
	}
}

func (p *publicationPanel) fix(s *model, issue publication.Issue) {
	r := p.request
	if issue.Replacement == "" || r.offset < 0 || p.verify(s) != nil || s.mode == readMode || r.rich {
		return
	}
	start, end := r.offset+issue.Start, r.offset+issue.End
	if start < 0 || end > len(r.original) || start >= end || r.original[start:end] != issue.Replacement+issue.Replacement {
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

func (p *publicationPanel) scrollBy(event gfx.ScrollEvent) gfx.EventResult {
	if !p.open {
		return gfx.EventResult{}
	}
	if contains(p.issueBounds, ui.Point{X: event.X, Y: event.Y}) {
		p.issueScroll = max(0, min(p.issueExtent, p.issueScroll+event.StepY(36)))
	} else {
		p.scroll = max(0, min(p.extent, p.scroll+event.StepY(42)))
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
	switch event.Key {
	case gfx.KeyEscape:
		p.close(s, false)
	case gfx.KeyPageDown:
		p.scroll = min(p.extent, p.scroll+p.viewport.Height*.86)
	case gfx.KeyPageUp:
		p.scroll = max(0, p.scroll-p.viewport.Height*.86)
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
	source := d.Editor.CommittedString()
	if st.documentID != d.ID || st.source != source || st.path != d.Path {
		st.scan.stop()
		*st = publicationStatus{documentID: d.ID, source: source, path: d.Path}
		if source == "" || len(source) > 1<<20 {
			return
		}
		req := publicationRequest{access: assetAccess{s.session.Root, d.Path, d.SavedLocation(), append([]string(nil), s.imageHost.cfg.Local.AuthorizedRoots...)}, original: source, source: source}
		st.scan.start(s.invalidator.Invalidate, func(ctx context.Context) ([]publication.Issue, error) {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(950 * time.Millisecond):
				return req.check(ctx)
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
