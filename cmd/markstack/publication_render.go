package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"

	"github.com/vivaui/viva/gfx"
	"markstack/internal/editorcore"
	"markstack/internal/exportdocx"
	"markstack/internal/exporthtml"
	"markstack/internal/exportpdf"
	"markstack/internal/htmltomd"
	"markstack/internal/i18n"
	"markstack/internal/imagehost"
	"markstack/internal/markdownmedia"
	"markstack/internal/markdownsyntax"
	"markstack/internal/publication"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

// requests are captured on the UI thread. The worker only reads the immutable
// source and settings, never the editor or its current window.
type publicationRequest struct {
	identity                documentIdentity
	access                  assetAccess
	revision                workspace.DiskRevision
	title, original, source string
	offset                  int
	rich                    bool
	options                 publicationSettings
	prefs                   session.Preferences
	html                    exporthtml.Options
	profile                 session.ExportTemplate
	locale                  i18n.Locale
	cached                  func(string) ([]byte, error)
	receipt                 *uploadReceipt
}

type publicationResult struct {
	data                       []byte
	clip                       exporthtml.PublishResult
	issues                     []publication.Issue
	proof                      exportpdf.Proof
	images                     map[string]gfx.Bitmap
	source                     string
	starts                     []int
	upload                     uploadPreview
	word                       exportdocx.Preview
	htmlCSS                    string
	rawStart, bodyFrom, bodyTo int
}

func newPublicationRequest(s *model, opts publicationSettings, selection bool) (publicationRequest, error) {
	d := s.session.Current()
	if d == nil || d.ReadOnly() || (d.Kind != workspace.MarkdownKind && d.Kind != workspace.RichHTMLKind) || (d.Kind == workspace.RichHTMLKind && opts.channel()) || !opts.valid() {
		return publicationRequest{}, os.ErrInvalid
	}
	if s.documentComposing(d) || s.hasCardDraftFor(d) || s.sourceLocation != nil && s.sourceLocation.hasDraft() {
		return publicationRequest{}, errors.New(s.local("请先完成输入或应用编辑草稿", "Finish typing or apply the edit draft first"))
	}
	src := d.Editor.CommittedString()
	r := publicationRequest{identity: documentIdentity{d, d.Editor, d.Path}, revision: d.SavedRevision(),
		access: assetAccess{root: s.session.Root, path: d.Path, saved: d.SavedLocation(), roots: append([]string(nil), s.imageHost.cfg.Local.AuthorizedRoots...)},
		title:  d.Title, original: src, source: src, options: opts, rich: d.Kind == workspace.RichHTMLKind,
		prefs: s.preferences, html: htmlOutputOptions(s), profile: opts.template(s.preferences.ExportTemplates), locale: s.effectiveLocale()}
	if selection && !r.rich {
		r.source = selectedMarkdownForCopy(s, d)
		if r.source != src {
			r.offset = strings.Index(src, r.source)
			if (s.mode == editMode || s.mode == splitMode) && d.Editor.Selection().Start != d.Editor.Selection().End {
				sel := d.Editor.Selection()
				r.offset = d.Editor.ByteOffset(min(sel.Start, sel.End))
			} else if s.selection.active && s.selection.source == src && strings.HasPrefix(src[min(len(src), max(0, s.selection.start)):], r.source) {
				r.offset = s.selection.start
			} else if r.offset >= 0 && strings.Contains(src[r.offset+len(r.source):], r.source) {
				// A reconstructed table/format selection may not uniquely map to the source.
				r.offset = -1
			}
		}
	}
	if !opts.channel() && s.preferences.ExportCachedRemoteImages && strings.Contains(r.source, "://") {
		owner := ensureRemoteImages(s)
		if owner.err != nil {
			return publicationRequest{}, owner.err
		}
		r.cached = owner.cache.ReadCached
	}
	return r, nil
}

func (r publicationRequest) matches(s *model) bool {
	d := s.session.Current()
	return d != nil && d == r.identity.document && d.Editor == r.identity.editor && d.Path == r.identity.path &&
		s.session.Root == r.access.root && d.SavedRevision().Same(r.revision) && !s.documentComposing(d) && !s.hasCardDraftFor(d) && d.Editor.CommittedString() == r.original
}

func (r publicationRequest) check(ctx context.Context, quick bool) ([]publication.Issue, error) {
	if r.rich {
		return nil, ctx.Err()
	}
	if quick {
		return publication.Check(ctx, []byte(r.source), publication.Options{Quick: true})
	}
	var anchors map[string]bool
	root := r.access.root
	if root == "" && r.access.path != "" {
		root = filepath.Dir(r.access.path)
	}
	var handle *os.Root
	defer func() {
		if handle != nil {
			handle.Close()
		}
	}()
	return publication.Check(ctx, []byte(r.source), publication.Options{
		Target: r.options.Target,
		Image: func(dest string) error {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			_, _, _, err := r.access.read(dest)
			return err
		},
		Link: func(dest string) bool {
			u, err := url.Parse(dest)
			if err != nil {
				return false
			}
			if u.Path == "" {
				if anchors == nil {
					anchors = map[string]bool{}
					for _, entry := range outlineOf(r.original) {
						anchors[entry.anchor] = true
					}
				}
				return u.Fragment == "" || anchors[u.Fragment] || anchors[headingSlug(u.Fragment)]
			}
			rel, err := relativeMarkdownPath(root, r.access.path, u.Path)
			if err != nil {
				return false
			}
			if handle == nil {
				handle, err = os.OpenRoot(root)
				if err != nil {
					return false
				}
			}
			_, err = handle.Stat(rel)
			return err == nil
		},
	})
}

func (r publicationRequest) projectedSource() []byte {
	raw := []byte(r.source)
	if r.rich || r.access.root == "" {
		return raw
	}
	if bytes.Contains(raw, []byte("![[")) {
		rel, err := filepath.Rel(r.access.root, r.access.path)
		if err != nil || !filepath.IsLocal(rel) {
			rel = ""
		}
		raw = workspace.ExpandTransclusions(r.access.root, filepath.ToSlash(rel), raw, 3)
	}
	if !r.options.channel() && bytes.Contains(raw, []byte("[@")) {
		if entries, err := workspace.LoadWorkspaceBibTeX(r.access.root); err == nil && len(entries) > 0 {
			lang := editorcore.DetectDocumentLanguage(string(raw))
			style := "default"
			if r.options.Preset == "academic" {
				style = "apa"
				if lang == "zh" {
					style = "gbt7714"
				}
			}
			heading := i18n.Legacy(r.locale, "参考文献", "References")
			if lang == "en" {
				heading = "References"
			}
			raw = workspace.ExpandCitationsWithStyle(raw, entries, heading, style)
		}
	}
	return raw
}

func (r publicationRequest) clipboardOptions(load func(string) ([]byte, error)) exporthtml.PublishOptions {
	return exporthtml.PublishOptions{Preset: exporthtml.PublishPreset(r.options.Target), Theme: r.options.Theme, CJKVisualSpacing: r.prefs.CJKVisualSpacing, CodeLineNumbers: !r.prefs.HideCodeLineNumbers, LoadImage: load}
}

func (r publicationRequest) render(ctx context.Context) (publicationResult, error) {
	var out publicationResult
	var err error
	out.issues, err = r.check(ctx, false)
	if err != nil {
		return out, err
	}
	expanded := r.projectedSource()
	src, load, err := r.access.prepare(expanded, r.cached)
	if err != nil {
		return out, err
	}
	if err = ctx.Err(); err != nil {
		return out, err
	}
	out.images = make(map[string]gfx.Bitmap)
	out.source = string(expanded)
	out.rawStart = -1
	if r.rich {
		out.source, _ = htmltomd.Convert(string(expanded))
		if out.source == "" {
			out.source = string(expanded)
		}
	} else {
		body := markdownsyntax.StripMetadata(bytes.TrimPrefix(expanded, []byte("\ufeff")))
		body = bytes.TrimLeft(body, "\r\n")
		if out.source == r.source {
			out.rawStart = len(expanded) - len(body)
		}
		out.source = string(body)
		out.bodyTo = len(out.source)
	}
	switch r.options.Target {
	case publication.PDF:
		var font []byte
		var tpl exportpdf.PageTemplate
		if font, err = loadPDFFont(); err != nil {
			out.issues = append(out.issues, publication.Issue{Kind: "font", Start: -1, Severity: publication.Error, ZH: "PDF 字体不可用，请检查字体文件", EN: "PDF font unavailable. Check the font file."})
			return out, err
		}
		if tpl, err = loadPDFTemplate(r.profile); err != nil {
			return out, err
		}
		opts, _ := buildPDFExportOptions(r.prefs, r.title, !r.prefs.HidePDFTOC, r.prefs.PDFHeader, r.prefs.PDFFooter, r.options.Preset)
		opts.Paper, opts.MarginMM, opts.BodyPt = r.options.Paper, float64(r.options.Margin), float64(r.options.BodyPt)
		opts.Theme, opts.Template, opts.Proof = r.html.Theme, tpl, &out.proof
		render := exportpdf.RenderMarkdownWithOptions
		if r.rich {
			render = exportpdf.RenderRichHTMLWithOptions
		}
		out.data, err = render(src, load, font, opts)
		if err == nil {
			if string(expanded) == r.source && !r.rich {
				out.starts = proofSourceOffsets(out.proof.Starts, src, r.source)
			}
			out.pageFindings(r.source)
			out.glyphFindings(ctx, r.source, font, opts.SerifFont)
		}
	case publication.DOCX:
		var ref []byte
		if ref, err = loadWordTemplate(r.profile); err != nil {
			return out, err
		}
		render := exportdocx.RenderMarkdownWithOptions
		if r.rich {
			render = exportdocx.RenderRichHTMLWithOptions
		}
		out.data, err = render(src, load, exportdocx.Options{Theme: r.html.Theme, Reference: ref, Preview: &out.word})
	case publication.HTML:
		opts := r.html
		opts.BodyFont = r.options.BodyFont
		if opts.BodyFont != r.prefs.BodyFont {
			opts.BodyFontFamily = ""
		}
		if opts.Template, err = loadHTMLTemplate(r.profile); err != nil {
			return out, err
		}
		render := exporthtml.RenderMarkdownWithOptions
		if r.rich {
			render = exporthtml.RenderRichHTMLWithOptions
		}
		out.data, err = render(src, load, opts)
		if err == nil {
			out.htmlCSS = opts.Template.CSS
			if before, ok := htmltomd.ConvertForPaste(opts.Template.Before, true); ok {
				out.bodyFrom = len(before) + 2
				out.bodyTo += out.bodyFrom
				out.source = before + "\n\n" + out.source
			}
			if after, ok := htmltomd.ConvertForPaste(opts.Template.After, true); ok {
				out.source += "\n\n" + after
			}
		}
	case publication.WeChat:
		out.upload = uploadPreview{source: src, bodies: make(map[string][]byte), names: make(map[int]string)}
		read := load
		total := 0
		load = func(name string) ([]byte, error) {
			if data, ok := out.upload.bodies[name]; ok {
				return data, nil
			}
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			data, err := read(name)
			if err != nil {
				return nil, err
			}
			if total+len(data) > 64<<20 {
				return nil, exporthtml.ErrTooLarge
			}
			total += len(data)
			out.upload.bodies[name] = data
			return data, nil
		}
		opts := r.clipboardOptions(load)
		if r.receipt != nil {
			opts.UploadImage = r.receipt.cached
		}
		out.clip, err = exporthtml.RenderPublishHTML(src, opts)
		if err == nil {
			out.upload.mapReferences(r.source)
			out.updatePending()
			if out.clip.LinkNotes != "" {
				out.source += "\n\n---\n\n" + strings.ReplaceAll(out.clip.LinkNotes, "\n", "\n\n")
			}
		}
	case publication.Zhihu:
		out.clip, err = exporthtml.RenderPublishHTML(src, r.clipboardOptions(load))
	default:
		return out, os.ErrInvalid
	}
	if err != nil {
		return out, err
	}
	if err = ctx.Err(); err != nil {
		return out, err
	}
	var size int
	remember := func(key string, data []byte) {
		if size >= 48<<20 || out.images[key].Width > 0 {
			return
		}
		bitmap, decodeErr := decodeRichImage(data)
		if decodeErr != nil {
			return
		}
		if bitmap.Width > 1280 || bitmap.Height > 1280 {
			bitmap = downsampleMediaThumb(bitmap, 1280)
		}
		size += len(bitmap.Pix)
		out.images[key] = bitmap
	}
	if r.options.Target == publication.PDF {
		for name, body := range out.proof.Images {
			if ctx.Err() != nil {
				return out, ctx.Err()
			}
			remember(name, body)
		}
		out.proof.Images = nil
	} else {
		for _, ref := range markdownmedia.ImageReferences(expanded) {
			if ctx.Err() != nil {
				return out, ctx.Err()
			}
			if isRemoteImage(ref.Destination) || size >= 48<<20 || out.images[ref.Destination].Width > 0 {
				continue
			}
			if data, err := load(ref.Destination); err == nil {
				remember(ref.Destination, data)
			}
		}
	}
	return out, nil
}

// Image aliases replace destinations inside a line. Walk both versions once
// and translate only verified line starts. Includes and citations are handled
// by the caller because they may insert whole paragraphs.
func proofSourceOffsets(starts []int, prepared []byte, source string) []int {
	if string(prepared) == source {
		return starts
	}
	if bytes.Count(prepared, []byte{'\n'}) != strings.Count(source, "\n") {
		return nil
	}
	mapped := slices.Clone(starts)
	rendered, raw := 0, 0
	for i, pos := range starts {
		if pos < 0 {
			continue
		}
		if pos < rendered || pos >= len(prepared) {
			return nil
		}
		for rendered < pos {
			a := bytes.IndexByte(prepared[rendered:pos], '\n')
			b := strings.IndexByte(source[raw:], '\n')
			if a < 0 || b < 0 {
				return nil
			}
			rendered += a + 1
			raw += b + 1
		}
		mapped[i] = raw
	}
	return mapped
}

func (out *publicationResult) pageFindings(source string) {
	for i, page := range out.proof.Pages {
		var first, last int
		var heading bool
		lines := map[int]map[int]bool{}
		for _, op := range page {
			if op.Block <= 0 || op.Running || op.Text == "" && op.Image == "" && op.Scene == nil {
				continue
			}
			if first == 0 {
				first = op.Block
			}
			last, heading = op.Block, op.Heading
			if lines[op.Block] == nil {
				lines[op.Block] = make(map[int]bool)
			}
			lines[op.Block][int(op.Y*2)] = true
		}
		if first == 0 || i+1 >= len(out.proof.Pages) {
			continue
		}
		var next, count int
		var y float64
		for _, op := range out.proof.Pages[i+1] {
			if op.Running || op.Block <= 0 || (op.Text == "" && op.Image == "" && op.Scene == nil) {
				continue
			}
			if next == 0 {
				next = op.Block
			}
			if next != op.Block {
				break
			}
			if y != op.Y {
				count++
				y = op.Y
			}
		}
		if last > len(out.starts) || next == 0 || len(out.issues) >= publication.MaxIssues {
			continue
		}
		start := out.starts[last-1]
		if start < 0 || start >= len(source) {
			continue
		}
		issue := publication.Issue{Start: start, End: start, Line: 1 + strings.Count(source[:start], "\n"), Severity: publication.Warning, Number: i + 1}
		switch {
		case heading && next != last:
			issue.Kind = "orphan-heading"
			issue.ZH = "第 %d 页末仅有标题"
			issue.EN = "Heading at foot of page %d"
		case last == next && (count == 1 || len(lines[last]) == 1):
			issue.Kind = "orphan-line"
			issue.ZH = "第 %d 页附近有跨页孤行"
			issue.EN = "Isolated line near page %d"
		default:
			continue
		}
		out.issues = append(out.issues, issue)
	}
}

// Only bytes actually loaded for the preview can be sent after confirmation.
// A retry must never reopen a replaced attachment or expand a changed include.
type uploadPreview struct {
	source []byte
	bodies map[string][]byte
	names  map[int]string
}

func (p uploadPreview) load(name string) ([]byte, error) {
	if data, ok := p.bodies[name]; ok {
		return data, nil
	}
	return nil, os.ErrNotExist
}

func (p uploadPreview) mapReferences(source string) {
	original := markdownmedia.ImageReferences([]byte(source))
	prepared := markdownmedia.ImageReferences(p.source)
	if len(original) != len(prepared) {
		return
	}
	for i, ref := range prepared {
		if _, local, err := markdownmedia.ReadLocalImage(ref.Destination, p.load); err == nil {
			p.names[original[i].Start] = local
		}
	}
}

func (out *publicationResult) updatePending() {
	pending := make(map[string]bool)
	for _, name := range out.clip.LocalImagesPending {
		pending[name] = true
	}
	out.issues = slices.DeleteFunc(out.issues, func(issue publication.Issue) bool {
		name, known := out.upload.names[issue.Start]
		return issue.Kind == "pending" && (!known && len(pending) == 0 || known && !pending[name])
	})
}

// Receipts last for the preview and its retries, including offline re-renders.
type uploadReceipt struct {
	cfg     imagehost.Config
	upload  func(context.Context, imagehost.Config, string, []byte, string) (string, error)
	mu      sync.Mutex
	sending sync.Mutex
	urls    map[[32]byte]string
}

func newUploadReceipt(s *model) *uploadReceipt {
	cfg := s.imageHost.cfg
	cfg.HTTP.Headers = maps.Clone(cfg.HTTP.Headers)
	cfg.Local.AuthorizedRoots = slices.Clone(cfg.Local.AuthorizedRoots)
	cfg.CredentialRefs = maps.Clone(cfg.CredentialRefs)
	cfg.CredentialCleanupRefs = maps.Clone(cfg.CredentialCleanupRefs)
	send := s.imageHost.upload
	if send == nil {
		send = imagehost.Upload
	}
	return &uploadReceipt{cfg: cfg, upload: send, urls: map[[32]byte]string{}}
}

func (r *uploadReceipt) matches(cfg imagehost.Config) bool {
	return r != nil && reflect.DeepEqual(r.cfg, cfg)
}

func (r *uploadReceipt) cached(_ string, body []byte) (string, error) {
	key := sha256.Sum256(body)
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.urls[key], nil
}

func (r publicationRequest) uploadImages(ctx context.Context, receipt *uploadReceipt, preview uploadPreview) (exporthtml.PublishResult, error) {
	if r.options.Target != publication.WeChat || receipt == nil || (receipt.cfg.Mode != imagehost.ModeHTTP && receipt.cfg.Mode != imagehost.ModeS3) {
		return exporthtml.PublishResult{}, imagehost.ErrLocal
	}
	if err := ctx.Err(); err != nil {
		return exporthtml.PublishResult{}, err
	}
	opts := r.clipboardOptions(preview.load)
	failed := map[[32]byte]error{}
	opts.UploadImage = func(name string, body []byte) (string, error) {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		key := sha256.Sum256(body)
		receipt.sending.Lock()
		defer receipt.sending.Unlock()
		if value, _ := receipt.cached(name, body); value != "" {
			return value, nil
		}
		if prev := failed[key]; prev != nil {
			return "", prev
		}
		if _, err := decodeRichImage(body); err != nil {
			return "", err
		}
		result, err := uploadPublicationImage(ctx, receipt.cfg, receipt.upload, name, body)
		if err != nil {
			failed[key] = err
			return "", err
		}
		receipt.mu.Lock()
		receipt.urls[key] = result
		receipt.mu.Unlock()
		return result, nil
	}
	clip, err := exporthtml.RenderPublishHTML(preview.source, opts)
	return clip, errors.Join(err, ctx.Err())
}
