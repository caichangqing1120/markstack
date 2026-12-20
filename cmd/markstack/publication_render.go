package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"maps"
	"net/url"
	"os"
	"reflect"
	"slices"
	"sort"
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
	manuscript              bool
	manuscriptRoot          string
	manuscriptChapters      []workspace.BinderChapter
	options                 publicationSettings
	prefs                   session.Preferences
	html                    exporthtml.Options
	profile                 session.ExportTemplate
	locale                  i18n.Locale
	cached                  func(string) ([]byte, error)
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
	if r.manuscript {
		return r.manuscriptRoot != "" && s.session.Root == r.manuscriptRoot
	}
	d := s.session.Current()
	return d != nil && d == r.identity.document && d.Editor == r.identity.editor && d.Path == r.identity.path &&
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
	if r.rich {
		return nil, ctx.Err()
	}
	if quick {
		return publication.Check(ctx, []byte(r.source), publication.Options{Quick: true})
	}
	var anchors map[string]bool
	root, _ := workspace.DocumentReferenceRoot(r.access.root, r.access.path)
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

func (r publicationRequest) projectedSource(out *publicationResult) []byte {
	raw := []byte(r.source)
	if r.rich || r.manuscript || r.access.root == "" {
		return raw
	}
	root, rel := workspace.DocumentReferenceRoot(r.access.root, r.access.path)
	if bytes.Contains(raw, []byte("![[")) {
		raw, out.embeds = workspace.ExpandTransclusionsMapped(root, rel, raw, 3)
	}
	if root == r.access.root && !r.options.channel() && bytes.Contains(raw, []byte("[@")) {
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
	out.issues, err = checked.check(ctx, false)
	out.mapFindings(r.source, checked.source)
	if err != nil {
		return out, err
	}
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
		out.rawStart = len(expanded) - len(body)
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
		opts.Repairs = r.repairs
		render := exportpdf.RenderMarkdownWithOptions
		if r.rich {
			render = exportpdf.RenderRichHTMLWithOptions
		}
		out.data, err = render(src, load, font, opts)
		if err == nil {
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
		if ref, err = loadWordTemplate(r.profile); err != nil {
			return out, err
		}
		render := exportdocx.RenderMarkdownWithOptions
		if r.rich {
			render = exportdocx.RenderRichHTMLWithOptions
		}
		out.data, err = render(src, load, exportdocx.Options{Theme: r.html.Theme, Reference: ref, Preview: &out.word, FooterPageNumbers: true})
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
			if data, err := load(ref.Destination); err == nil {
				remember(ref.Destination, data)
			}
		}
	}
	return out, nil
}

func (out *publicationResult) sourceOffset(at int) (int, bool) {
	offset, direct := out.citations.SourceOffset(at)
	offset, original := out.embeds.SourceOffset(offset)
	return offset, direct && original
}

// A generated paragraph can only point to its enclosing reference. A repair
// must match the entire unchanged source range byte for byte.
func (out *publicationResult) mapFindings(source, expanded string) {
	if len(out.embeds) == 0 && len(out.citations) == 0 {
		return
	}
	last, line := 0, 1
	for i := range out.issues {
		issue := &out.issues[i]
		from, to, direct := out.citations.SourceRange(issue.Start, issue.End)
		from, to, exact := out.embeds.SourceRange(from, to)
		if from < 0 || from >= len(source) {
			issue.Start, issue.End, issue.Line = -1, -1, 0
			issue.Generated, issue.Replacement = true, ""
			continue
		}
		if !direct || !exact || to < from || to > len(source) || source[from:to] != expanded[issue.Start:issue.End] {
			to = from
			issue.Generated, issue.Replacement = true, ""
		}
		line += strings.Count(source[last:from], "\n")
		last = from
		issue.Start, issue.End, issue.Line = from, to, line
	}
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

// Map using checked coordinates before converting the block starts back to
// source offsets. Multiple generated blocks may share a single source line.
func (out *publicationResult) locateProofIssues(source string) {
	if len(out.starts) == 0 || !slices.IsSorted(out.starts) || len(out.issues) == 0 && len(out.proof.Tables) == 0 {
		return
	}
	unique := func(i int) bool {
		return out.starts[i] >= 0 &&
			(i == 0 || out.starts[i-1] != out.starts[i]) &&
			(i+1 == len(out.starts) || out.starts[i+1] != out.starts[i])
	}
	pages := make([]int, len(out.starts)+1)
	for i, page := range out.proof.Pages {
		for _, op := range page {
			if !op.Running && op.Block > 0 && op.Block < len(pages) && pages[op.Block] == 0 {
				pages[op.Block] = i + 1
			}
		}
	}
	for i := range out.issues {
		issue := &out.issues[i]
		block := sort.Search(len(out.starts), func(j int) bool { return out.starts[j] > issue.CheckedStart })
		if block > 0 && unique(block-1) {
			issue.Block, issue.Page = block, pages[block]
		}
	}
	// A column count is only a hint before layout. Keep it when we don't
	// have a complete proof, and use measured cell widths when we do.
	reported := make(map[int]bool)
	out.issues = slices.DeleteFunc(out.issues, func(issue publication.Issue) bool {
		if issue.Kind == "wide-table" {
			reported[issue.Block] = true
			// Nested tables share their container's block ID. Its last
			// measurement cannot prove that every table in the block fits.
			return issue.Block > 0 && issue.Block <= len(out.proof.BlockTags) &&
				out.proof.BlockTags[issue.Block-1] == "table" && out.proof.Tables[issue.Block].Fits()
		}
		return issue.Kind == "wide-code" && out.proof.WrappedCode[issue.Block]
	})
	if len(out.proof.Tables) == 0 {
		return
	}
	// Even a short row can overflow on narrow sheets. Walk source blocks
	// in order so line numbers stay linear and repeated titles are harmless.
	initial := len(out.issues)
	last, line := 0, 1
	for i := range out.proof.BlockTags {
		if i >= len(out.starts) || reported[i+1] || !unique(i) {
			continue
		}
		table := out.proof.Tables[i+1]
		if !table.Previewed || table.Fits() {
			continue
		}
		if len(out.issues) >= publication.MaxIssues {
			out.omittedPageIssues++
			continue
		}
		at, direct := out.sourceOffset(out.starts[i])
		if at < last || at >= len(source) {
			continue
		}
		line += strings.Count(source[last:at], "\n")
		last = at
		out.issues = append(out.issues, publication.Issue{
			Kind: "wide-table", Severity: publication.Warning, Block: i + 1, Page: table.FirstPage,
			Start: at, End: at, Line: line, CheckedStart: out.starts[i], Generated: !direct,
			ZH: "表格过宽", EN: "Wide table",
		})
	}
	if len(out.issues) > initial {
		sort.SliceStable(out.issues, func(i, j int) bool { return out.issues[i].CheckedStart < out.issues[j].CheckedStart })
	}
}

func (out *publicationResult) findingCount() int {
	return len(out.issues) + out.omittedPageIssues
}

func (out *publicationResult) pageFindings(source string) {
	line, offset := 1, 0
	for i, page := range out.proof.Pages {
		var last, lastY int
		var heading, singleLine bool
		for _, op := range page {
			if op.Block <= 0 || op.Running || op.Text == "" && op.Image == "" && op.Scene == nil {
				continue
			}
			if op.Block != last {
				lastY, singleLine = int(op.Y*2), true
			} else if int(op.Y*2) != lastY {
				singleLine = false
			}
			last, heading = op.Block, op.Heading
		}
		if last == 0 || last > len(out.starts) || i+1 >= len(out.proof.Pages) {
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
			if count == 0 || y != op.Y {
				count++
				y = op.Y
				if count == 2 {
					break
				}
			}
		}
		if next == 0 {
			continue
		}
		// A block that reaches the last partially recorded sheet may continue
		// beyond the proof. Its absence from the issue list is not a resolution.
		out.verifiedThrough = max(out.verifiedThrough, min(last, next-1))
		// A continued chart or table is a whole graphical unit, not a lone
		// line of prose. In particular it must not trigger another repair.
		if last == next && last <= len(out.proof.BlockTags) {
			tag := out.proof.BlockTags[last-1]
			if tag == "markstack-vector" || tag == "table" && out.proof.Tables[last].RepeatedHeader {
				continue
			}
		}
		start := out.starts[last-1]
		if start < 0 || start >= len(source) {
			continue
		}
		issue := publication.Issue{Start: start, End: start, Severity: publication.Warning, Number: i + 1, Page: i + 1, Block: last}
		switch {
		case heading && next != last:
			issue.Kind = "orphan-heading"
			issue.ZH = "第 %d 页末仅有标题"
			issue.EN = "Heading at foot of page %d"
		case last == next && (singleLine || count == 1 && (!out.proof.Truncated || i+2 < len(out.proof.Pages))):
			issue.Kind = "orphan-line"
			issue.ZH = "第 %d 页附近有跨页孤行"
			issue.EN = "Isolated line near page %d"
		default:
			continue
		}
		if out.stranded == nil {
			out.stranded = make(map[int]bool)
		}
		out.stranded[last] = true
		if len(out.issues) >= publication.MaxIssues {
			out.omittedPageIssues++
			continue
		}
		if start < offset {
			offset, line = 0, 1
		}
		line += strings.Count(source[offset:start], "\n")
		offset = start
		issue.Line = line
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
		name, known := out.upload.names[issue.CheckedStart]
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
	var firstErr error
	opts.UploadImage = func(name string, body []byte) (remote string, err error) {
		defer func() {
			if err != nil && firstErr == nil {
				firstErr = err
			}
		}()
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
	return clip, errors.Join(err, ctx.Err(), firstErr)
}
