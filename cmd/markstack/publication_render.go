package main

import (
	"bytes"
	"context"
	"errors"
	"maps"
	"os"
	"reflect"
	"slices"
	"strings"

	"github.com/vivaui/viva/gfx"
	"markstack/cmd/markstack/editoradapter"
	"markstack/internal/docir"
	"markstack/internal/editorcore"
	"markstack/internal/exportdocx"
	"markstack/internal/exporthtml"
	"markstack/internal/exportpdf"
	"markstack/internal/exporttemplate"
	"markstack/internal/htmltomd"
	"markstack/internal/i18n"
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
	manuscript              bool
	manuscriptRoot          string
	manuscriptChapters      []workspace.BinderChapter
	options                 publicationSettings
	prefs                   session.Preferences
	html                    exporthtml.Options
	profile                 session.ExportTemplate
	locale                  i18n.Locale
	cached                  func(string) ([]byte, error)
	remoteMeta              func(string) (string, int64, bool)
	irCache                 *publicationIRCache
	receipt                 *uploadReceipt
	repairs                 exportpdf.Repairs
}

type publicationResult struct {
	sheetWidth                 float32
	sheetStarts                []float32
	data                       []byte
	clip                       exporthtml.PublishResult
	issues                     []publication.Issue
	stranded                   map[int]bool // Pagination findings keyed by block, even past the list limit.
	diagrams                   map[int]diagramMeasurement
	verifiedThrough            int // Last complete block before the truncated page.
	omittedPageIssues          int
	proof                      exportpdf.Proof
	images                     map[string]gfx.Bitmap
	source                     string
	starts                     []int
	upload                     uploadPreview
	word                       exportdocx.Preview
	htmlCSS                    string
	rawStart, bodyFrom, bodyTo int
	embeds, citations          workspace.ExpansionMap
	irCache                    *publicationIRCache
}

func newPublicationRequest(s *model, opts publicationSettings, selection bool) (publicationRequest, error) {
	d := s.session.Current()
	if d == nil || d.ReadOnly() || (d.Kind != workspace.MarkdownKind && d.Kind != workspace.RichHTMLKind) || (d.Kind == workspace.RichHTMLKind && opts.Channel()) || !opts.Valid() {
		return publicationRequest{}, os.ErrInvalid
	}
	if s.documentComposing(d) || s.hasCardDraftFor(d) || s.sourceLocation != nil && s.sourceLocation.hasDraft() {
		return publicationRequest{}, errors.New(s.local("请先完成输入或应用编辑草稿", "Finish typing or apply the edit draft first"))
	}
	src := d.Editor.CommittedString()
	r := publicationRequest{identity: documentIdentity{d, editoradapter.Native(d.Editor), d.Path}, revision: d.SavedRevision(),
		access: assetAccess{root: s.session.Root, path: d.Path, saved: d.SavedLocation(), roots: append([]string(nil), s.imageHost.cfg.Local.AuthorizedRoots...)},
		title:  d.Title, original: src, source: src, options: opts, rich: d.Kind == workspace.RichHTMLKind,
		prefs: s.preferences, html: htmlOutputOptions(s), profile: opts.Template(s.preferences.ExportTemplates), locale: s.effectiveLocale()}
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
	if !opts.Channel() && s.preferences.ExportCachedRemoteImages && strings.Contains(r.source, "://") {
		owner := ensureRemoteImages(s)
		if owner.err != nil {
			return publicationRequest{}, owner.err
		}
		r.cached = owner.cache.ReadCached
		r.remoteMeta = owner.cache.CachedMeta
	}
	return r, nil
}

func (r publicationRequest) matches(s *model) bool {
	if r.manuscript {
		return r.manuscriptRoot != "" && s.session.Root == r.manuscriptRoot
	}
	d := s.session.Current()
	return d != nil && d == r.identity.document && editoradapter.Native(d.Editor) == r.identity.editor && d.Path == r.identity.path &&
		s.session.Root == r.access.root && d.SavedRevision().Same(r.revision) && !s.documentComposing(d) && !s.hasCardDraftFor(d) && d.Editor.CommittedString() == r.original
}

// Refresh keeps the reviewed layout. A different paper, template or source
// needs a new proof. Switching single/dual/continuous view is display-only.
func (r publicationRequest) sameLayout(other publicationRequest) bool {
	r.options.Mode = other.options.Mode
	if r.source != other.source || r.offset != other.offset || r.title != other.title || r.rich != other.rich ||
		r.manuscript != other.manuscript || r.manuscriptRoot != other.manuscriptRoot || r.options != other.options ||
		!reflect.DeepEqual(r.html, other.html) ||
		!reflect.DeepEqual(r.profile, other.profile) || !reflect.DeepEqual(r.prefs, other.prefs) {
		return false
	}
	// A fresh request is intentionally empty. start() will carry an accepted
	// candidate into it after this layout check. An explicit new candidate must
	// still match before it can reuse the proof.
	if (r.repairs.CodepointLabels || len(r.repairs.Blocks) > 0 || len(r.repairs.KeyLabels) > 0) && (other.repairs.CodepointLabels || len(other.repairs.Blocks) > 0 || len(other.repairs.KeyLabels) > 0) {
		return reflect.DeepEqual(r.repairs, other.repairs)
	}
	return true
}

func (r publicationRequest) check(ctx context.Context, quick bool) ([]publication.Issue, error) {
	return r.checkWithImageLoader(ctx, quick, func(dest string) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		_, _, _, err := r.access.read(dest)
		return err
	})
}

func (r publicationRequest) checkWithImageLoader(ctx context.Context, quick bool, checkImage func(dest string) error) ([]publication.Issue, error) {
	return r.checkWithLoaders(ctx, quick, checkImage, nil)
}

func (r publicationRequest) checkWithLoaders(ctx context.Context, quick bool, checkImage func(dest string) error, links *publication.LocalLinkChecker) ([]publication.Issue, error) {
	if r.rich {
		return nil, ctx.Err()
	}
	if quick {
		return publication.Check(ctx, []byte(r.source), publication.Options{Quick: true})
	}
	if links == nil {
		links = r.newLinkChecker(false)
		defer links.Close()
	}
	return publication.Check(ctx, []byte(r.source), publication.Options{
		Target: r.options.Target,
		Image: func(dest string) error {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return checkImage(dest)
		},
		Link: links.Exists,
	})
}

func (r publicationRequest) newLinkChecker(record bool) *publication.LocalLinkChecker {
	root, _ := workspace.DocumentReferenceRoot(r.access.root, r.access.path)
	return &publication.LocalLinkChecker{
		Root: root, DocPath: r.access.path, Record: record, Resolve: relativeMarkdownPath, Slug: headingSlug,
		Anchors: func() map[string]bool {
			anchors := map[string]bool{}
			for _, entry := range outlineOf(r.original) {
				anchors[entry.anchor] = true
			}
			return anchors
		},
	}
}

func (r publicationRequest) projectedSource(out *publicationResult) []byte {
	raw := []byte(r.source)
	if r.rich || r.manuscript || r.access.root == "" {
		return raw
	}
	root, rel := workspace.DocumentReferenceRoot(r.access.root, r.access.path)
	if bytes.Contains(raw, []byte("![[")) {
		raw, out.embeds = workspace.ExpandTransclusionsMapped(root, rel, raw, 3)
	}
	if root == r.access.root && !r.options.Channel() && bytes.Contains(raw, []byte("[@")) {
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
			raw, out.citations = workspace.ExpandCitationsMapped(raw, entries, heading, style)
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
	if err := ctx.Err(); err != nil {
		return out, err
	}
	expanded := r.projectedSource(&out)
	checked := r
	checked.source = string(expanded)
	if r.source == r.original {
		checked.original = checked.source
	}
	irKind := publication.TargetIRKind(r.options.Target)
	var key publicationIRKey
	if irKind != "" {
		key = newPublicationIRKey(r, expanded)
		if r.verifyIRCache(r.irCache, key) {
			return r.renderIRCacheHit(ctx, &out, expanded, checked, r.irCache)
		}
	}
	preLocal := make(map[string]localImageDep)
	preRemote := make(map[string]remoteImageDep)
	preUncacheable := false
	if irKind != "" {
		staticLocal, staticRemote := publication.CollectImageRefs(expanded, r.rich, nil)
		// The image loader can fall back to a decoded spelling after a
		// read or decode error. Snapshot both candidates before any reads.
		for _, dest := range staticLocal {
			if alias, ok := markdownmedia.LocalImageDecodeAlias(markdownmedia.LocalImageKey(dest)); ok {
				staticLocal = append(staticLocal, alias)
			}
		}
		for _, dest := range staticLocal {
			key := markdownmedia.LocalImageKey(dest)
			if _, seen := preLocal[key]; seen {
				continue
			}
			dep, ok := r.sampleLocalImage(key)
			if !ok {
				preUncacheable = true
				break
			}
			preLocal[key] = dep
		}
		for _, url := range staticRemote {
			dep, ok := r.sampleRemoteImage(url)
			if !ok {
				preUncacheable = true
				break
			}
			preRemote[url] = dep
		}
	}
	budget := newPublicationImageBudget()
	buildImages := make(map[string]loadedBuildImage)
	buildRemote := make(map[string]loadedRemoteImage)
	actualRemote := make(map[string]struct {
		size   int64
		digest string
	})
	loadedBytes := make(map[string][]byte)
	observed := make([]string, 0, 4)
	loaders := r.newBuildLoaders(budget, buildImages, buildRemote, actualRemote, loadedBytes, &observed)
	var linkDeps []publication.LocalLinkDep
	if irKind != "" {
		links := checked.newLinkChecker(true)
		out.issues, err = checked.checkWithLoaders(ctx, false, loaders.check, links)
		linkDeps = links.Deps
		links.Close()
	} else {
		out.issues, err = checked.check(ctx, false)
	}
	out.mapFindings(r.source, checked.source)
	if err != nil {
		return out, err
	}
	if irKind != "" && testAfterCheckImageHook != nil {
		testAfterCheckImageHook()
	}
	var prep preparedMarkdownMedia
	if irKind != "" {
		readLocal := func(dest string) ([]byte, string, error) {
			img := loaders.local(dest)
			return img.data, img.resolved, img.contentErr()
		}
		var cached func(string) ([]byte, error)
		if r.cached != nil {
			cached = loaders.remote
		}
		prep, err = r.access.prepareWithLoader(expanded, readLocal, cached, budget)
	} else {
		var src []byte
		var load func(string) ([]byte, error)
		src, load, err = r.access.prepare(expanded, r.cached)
		prep = preparedMarkdownMedia{Source: src, Load: load, AliasToDest: map[string]string{}}
	}
	if err != nil {
		return out, err
	}
	if err = ctx.Err(); err != nil {
		return out, err
	}
	src := prep.Source
	load := prep.Load
	if irKind != "" {
		retain := func(name string, data []byte) {
			if budget.charge(data) {
				loadedBytes[name] = data
			}
		}
		load = func(name string) ([]byte, error) {
			if orig, ok := prep.AliasToDest[name]; ok {
				data, loadErr := prep.Load(name)
				if loadErr == nil {
					retain(name, data)
					retain(orig, data)
				}
				observed = append(observed, orig)
				return data, loadErr
			}
			data, loadErr := prep.Load(name)
			if loadErr == nil {
				retain(name, data)
			}
			observed = append(observed, name)
			return data, loadErr
		}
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
		out.rawStart = len(expanded) - len(body)
		out.source = string(body)
		out.bodyTo = len(out.source)
	}
	var masterDoc *docir.Document
	var baseIssues []publication.Issue
	switch r.options.Target {
	case publication.PDF:
		var font []byte
		var tpl exportpdf.PageTemplate
		if font, err = loadPDFFont(); err != nil {
			out.issues = append(out.issues, publication.Issue{Kind: "font", Start: -1, Severity: publication.Error, ZH: "PDF 字体不可用，请检查字体文件", EN: "PDF font unavailable. Check the font file."})
			return out, err
		}
		if tpl, err = exporttemplate.LoadPDFTemplate(r.profile); err != nil {
			return out, err
		}
		opts, _ := buildPDFExportOptions(r.prefs, r.title, !r.prefs.HidePDFTOC, r.prefs.PDFHeader, r.prefs.PDFFooter, r.options.Preset)
		opts.Paper, opts.MarginMM, opts.BodyPt = r.options.Paper, float64(r.options.Margin), float64(r.options.BodyPt)
		opts.Theme, opts.Template, opts.Proof = r.html.Theme, tpl, &out.proof
		opts.Repairs = r.repairs
		if irKind != "" {
			if r.rich {
				masterDoc, err = exporthtml.CompileRichHTMLForPDF(src, load, exporthtml.CompileOptions{ImageBudget: budget})
			} else {
				masterDoc, err = exporthtml.CompileMarkdownForPDF(src, load, true, exporthtml.CompileOptions{ImageBudget: budget})
			}
			if err == nil {
				out.data, err = exportpdf.RenderIR(masterDoc, font, opts)
			}
		} else {
			render := exportpdf.RenderMarkdownWithOptions
			if r.rich {
				render = exportpdf.RenderRichHTMLWithOptions
			}
			out.data, err = render(src, load, font, opts)
		}
		if err == nil {
			if irKind != "" {
				baseIssues = slices.Clone(out.issues)
			}
			if !r.rich {
				out.starts = proofSourceOffsets(out.proof.Starts, src, checked.source)
				out.locateProofIssues(r.source)
				for i, at := range out.starts {
					out.starts[i], _ = out.sourceOffset(at)
				}
			}
			out.pageFindings(r.source)
			out.diagramFindings(r.source)
			out.glyphFindings(ctx, r.source, font, opts.SerifFont, opts.BoldFont)
		}
	case publication.DOCX:
		var ref []byte
		if ref, err = exporttemplate.LoadWordTemplate(r.profile); err != nil {
			return out, err
		}
		opts := exportdocx.Options{Theme: r.html.Theme, Reference: ref, Preview: &out.word, FooterPageNumbers: true}
		if irKind != "" {
			if r.rich {
				masterDoc, err = exporthtml.CompileRichHTMLFragmentIR(src)
			} else {
				masterDoc, err = exporthtml.CompileFragmentIR(src, true)
			}
			if err == nil {
				out.data, err = exportdocx.RenderIR(masterDoc, load, opts)
			}
			if err == nil {
				baseIssues = slices.Clone(out.issues)
			}
		} else {
			render := exportdocx.RenderMarkdownWithOptions
			if r.rich {
				render = exportdocx.RenderRichHTMLWithOptions
			}
			out.data, err = render(src, load, opts)
		}
	case publication.HTML:
		opts := r.html
		opts.BodyFont = r.options.BodyFont
		if opts.BodyFont != r.prefs.BodyFont {
			opts.BodyFontFamily = ""
		}
		if opts.Template, err = exporttemplate.LoadHTMLTemplate(r.profile); err != nil {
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
			out.upload.mapReferences(checked.source)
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
			if data, loadErr := load(ref.Destination); loadErr == nil {
				remember(ref.Destination, data)
			}
		}
	}
	if irKind != "" {
		out.irCache = r.freezeIRCache(key, expanded, prep, masterDoc, baseIssues, maps.Clone(out.images), preLocal, preRemote, observed, actualRemote, preUncacheable, loadedBytes, buildImages, linkDeps, budget)
	}
	return out, nil
}

func (r publicationRequest) renderIRCacheHit(ctx context.Context, out *publicationResult, expanded []byte, checked publicationRequest, cache *publicationIRCache) (publicationResult, error) {
	out.issues = slices.Clone(cache.baseCheckIssues)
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
		out.rawStart = len(expanded) - len(body)
		out.source = string(body)
		out.bodyTo = len(out.source)
	}
	cachedLoad := func(name string) ([]byte, error) {
		if data, ok := cache.loadBytes[name]; ok {
			return data, nil
		}
		return nil, os.ErrNotExist
	}
	var err error
	switch r.options.Target {
	case publication.PDF:
		var font []byte
		var tpl exportpdf.PageTemplate
		if font, err = loadPDFFont(); err != nil {
			out.issues = append(out.issues, publication.Issue{Kind: "font", Start: -1, Severity: publication.Error, ZH: "PDF 字体不可用，请检查字体文件", EN: "PDF font unavailable. Check the font file."})
			return *out, err
		}
		if tpl, err = exporttemplate.LoadPDFTemplate(r.profile); err != nil {
			return *out, err
		}
		opts, _ := buildPDFExportOptions(r.prefs, r.title, !r.prefs.HidePDFTOC, r.prefs.PDFHeader, r.prefs.PDFFooter, r.options.Preset)
		opts.Paper, opts.MarginMM, opts.BodyPt = r.options.Paper, float64(r.options.Margin), float64(r.options.BodyPt)
		opts.Theme, opts.Template, opts.Proof = r.html.Theme, tpl, &out.proof
		opts.Repairs = r.repairs
		out.data, err = exportpdf.RenderIR(cache.masterDoc.CloneDOM(), font, opts)
		if err == nil {
			if !r.rich {
				out.starts = proofSourceOffsets(out.proof.Starts, cache.preparedSrc, checked.source)
				out.locateProofIssues(r.source)
				for i, at := range out.starts {
					out.starts[i], _ = out.sourceOffset(at)
				}
			}
			out.pageFindings(r.source)
			out.diagramFindings(r.source)
			out.glyphFindings(ctx, r.source, font, opts.SerifFont, opts.BoldFont)
		}
	case publication.DOCX:
		var ref []byte
		if ref, err = exporttemplate.LoadWordTemplate(r.profile); err != nil {
			return *out, err
		}
		opts := exportdocx.Options{Theme: r.html.Theme, Reference: ref, Preview: &out.word, FooterPageNumbers: true}
		out.data, err = exportdocx.RenderIR(cache.masterDoc.CloneDOM(), cachedLoad, opts)
	default:
		return *out, os.ErrInvalid
	}
	if err != nil {
		return *out, err
	}
	if err = ctx.Err(); err != nil {
		return *out, err
	}
	out.images = maps.Clone(cache.previewImages)
	out.proof.Images = nil
	out.irCache = cache
	return *out, nil
}
