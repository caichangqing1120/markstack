package publication

import (
	"bytes"
	"context"
	"maps"
	"os"
	"slices"
	"strings"

	"markstack/internal/docir"
	"markstack/internal/exportdocx"
	"markstack/internal/exporthtml"
	"markstack/internal/exportpdf"
	"markstack/internal/exporttemplate"
	"markstack/internal/htmltomd"
	"markstack/internal/imagecodec"
	"markstack/internal/markdownmedia"
	"markstack/internal/markdownsyntax"
)

func (r Build) Render(ctx context.Context) (Result, error) {
	var out Result
	var err error
	if err := ctx.Err(); err != nil {
		return out, err
	}
	expanded := r.projectedSource(&out)
	checked := r
	checked.Source = string(expanded)
	if r.Source == r.Original {
		checked.Original = checked.Source
	}
	irKind := TargetIRKind(r.Options.Target)
	var key publicationIRKey
	if irKind != "" {
		key = newPublicationIRKey(r, expanded)
		if r.verifyIRCache(r.IRCache, key) {
			return r.renderIRCacheHit(ctx, &out, expanded, checked, r.IRCache)
		}
	}
	preLocal := make(map[string]localImageDep)
	preRemote := make(map[string]remoteImageDep)
	preUncacheable := false
	if irKind != "" {
		staticLocal, staticRemote := CollectImageRefs(expanded, r.Rich, nil)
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
	var linkDeps []LocalLinkDep
	if irKind != "" {
		links := checked.newLinkChecker(true)
		out.Issues, err = checked.checkWithLoaders(ctx, false, loaders.check, links)
		linkDeps = links.Deps
		links.Close()
	} else {
		out.Issues, err = checked.Check(ctx, false)
	}
	out.MapFindings(r.Source, checked.Source)
	if err != nil {
		return out, err
	}
	if irKind != "" && testAfterCheckImageHook != nil {
		testAfterCheckImageHook()
	}
	var prep markdownmedia.PreparedMedia
	if irKind != "" {
		readLocal := func(dest string) ([]byte, string, error) {
			img := loaders.local(dest)
			return img.data, img.resolved, img.contentErr()
		}
		var cached func(string) ([]byte, error)
		if r.Cached != nil {
			cached = loaders.remote
		}
		prep, err = r.Access.PrepareWithLoader(expanded, readLocal, cached, budget)
	} else {
		var src []byte
		var load func(string) ([]byte, error)
		src, load, err = r.Access.Prepare(expanded, r.Cached, newPublicationImageBudget())
		prep = markdownmedia.PreparedMedia{Source: src, Load: load, AliasToDest: map[string]string{}}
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
			if budget.Charge(data) {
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
	out.Images = make(map[string]imagecodec.Preview)
	out.Source = string(expanded)
	out.RawStart = -1
	if r.Rich {
		out.Source, _ = htmltomd.Convert(string(expanded))
		if out.Source == "" {
			out.Source = string(expanded)
		}
	} else {
		body := markdownsyntax.StripMetadata(bytes.TrimPrefix(expanded, []byte("\ufeff")))
		body = bytes.TrimLeft(body, "\r\n")
		out.RawStart = len(expanded) - len(body)
		out.Source = string(body)
		out.BodyTo = len(out.Source)
	}
	var masterDoc *docir.Document
	var baseIssues []Issue
	switch r.Options.Target {
	case PDF:
		var font []byte
		var tpl exportpdf.PageTemplate
		if font, err = LoadPDFFont(); err != nil {
			out.Issues = append(out.Issues, Issue{Kind: "font", Start: -1, Severity: Error, ZH: "PDF 字体不可用，请检查字体文件", EN: "PDF font unavailable. Check the font file."})
			return out, err
		}
		if tpl, err = exporttemplate.LoadPDFTemplate(r.Profile); err != nil {
			return out, err
		}
		opts, _ := BuildPDFExportOptions(r.Prefs, r.Title, !r.Prefs.HidePDFTOC, r.Prefs.PDFHeader, r.Prefs.PDFFooter, r.Options.Preset)
		opts.Paper, opts.MarginMM, opts.BodyPt = r.Options.Paper, float64(r.Options.Margin), float64(r.Options.BodyPt)
		opts.Theme, opts.Template, opts.Proof = r.HTML.Theme, tpl, &out.Proof
		opts.Repairs = r.Repairs
		if irKind != "" {
			if r.Rich {
				masterDoc, err = exporthtml.CompileRichHTMLForPDF(src, load, exporthtml.CompileOptions{ImageBudget: budget})
			} else {
				masterDoc, err = exporthtml.CompileMarkdownForPDF(src, load, true, exporthtml.CompileOptions{ImageBudget: budget})
			}
			if err == nil {
				out.Data, err = exportpdf.RenderIR(masterDoc, font, opts)
			}
		} else {
			render := exportpdf.RenderMarkdownWithOptions
			if r.Rich {
				render = exportpdf.RenderRichHTMLWithOptions
			}
			out.Data, err = render(src, load, font, opts)
		}
		if err == nil {
			if irKind != "" {
				baseIssues = slices.Clone(out.Issues)
			}
			if !r.Rich {
				out.Starts = ProofSourceOffsets(out.Proof.Starts, src, checked.Source)
				out.LocateProofIssues(r.Source)
				for i, at := range out.Starts {
					out.Starts[i], _ = out.SourceOffset(at)
				}
			}
			out.PageFindings(r.Source)
			out.DiagramFindings(r.Source)
			out.GlyphFindings(ctx, r.Source, font, opts.SerifFont, opts.BoldFont)
		}
	case DOCX:
		var ref []byte
		if ref, err = exporttemplate.LoadWordTemplate(r.Profile); err != nil {
			return out, err
		}
		opts := exportdocx.Options{Theme: r.HTML.Theme, Reference: ref, Preview: &out.Word, FooterPageNumbers: true}
		if irKind != "" {
			if r.Rich {
				masterDoc, err = exporthtml.CompileRichHTMLFragmentIR(src)
			} else {
				masterDoc, err = exporthtml.CompileFragmentIR(src, true)
			}
			if err == nil {
				out.Data, err = exportdocx.RenderIR(masterDoc, load, opts)
			}
			if err == nil {
				baseIssues = slices.Clone(out.Issues)
			}
		} else {
			render := exportdocx.RenderMarkdownWithOptions
			if r.Rich {
				render = exportdocx.RenderRichHTMLWithOptions
			}
			out.Data, err = render(src, load, opts)
		}
	case HTML:
		opts := r.HTML
		opts.BodyFont = r.Options.BodyFont
		if opts.BodyFont != r.Prefs.BodyFont {
			opts.BodyFontFamily = ""
		}
		if opts.Template, err = exporttemplate.LoadHTMLTemplate(r.Profile); err != nil {
			return out, err
		}
		render := exporthtml.RenderMarkdownWithOptions
		if r.Rich {
			render = exporthtml.RenderRichHTMLWithOptions
		}
		out.Data, err = render(src, load, opts)
		if err == nil {
			out.HTMLCSS = opts.Template.CSS
			if before, ok := htmltomd.ConvertForPaste(opts.Template.Before, true); ok {
				out.BodyFrom = len(before) + 2
				out.BodyTo += out.BodyFrom
				out.Source = before + "\n\n" + out.Source
			}
			if after, ok := htmltomd.ConvertForPaste(opts.Template.After, true); ok {
				out.Source += "\n\n" + after
			}
		}
	case WeChat:
		out.Upload = UploadPreview{source: src, bodies: make(map[string][]byte), names: make(map[int]string)}
		read := load
		total := 0
		load = func(name string) ([]byte, error) {
			if data, ok := out.Upload.bodies[name]; ok {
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
			out.Upload.bodies[name] = data
			return data, nil
		}
		opts := r.clipboardOptions(load)
		if r.Receipt != nil {
			opts.UploadImage = r.Receipt.cached
		}
		out.Clip, err = exporthtml.RenderPublishHTML(src, opts)
		if err == nil {
			out.Upload.mapReferences(checked.Source)
			out.UpdatePending()
			if out.Clip.LinkNotes != "" {
				out.Source += "\n\n---\n\n" + strings.ReplaceAll(out.Clip.LinkNotes, "\n", "\n\n")
			}
		}
	case Zhihu:
		out.Clip, err = exporthtml.RenderPublishHTML(src, r.clipboardOptions(load))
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
		if size >= 48<<20 || out.Images[key].Width > 0 {
			return
		}
		bitmap, decodeErr := imagecodec.DecodePreview(data)
		if decodeErr != nil {
			return
		}
		if bitmap.Width > 1280 || bitmap.Height > 1280 {
			bitmap = imagecodec.Thumbnail(bitmap, 1280)
		}
		size += len(bitmap.Pix)
		out.Images[key] = bitmap
	}
	if r.Options.Target == PDF {
		for name, body := range out.Proof.Images {
			if ctx.Err() != nil {
				return out, ctx.Err()
			}
			remember(name, body)
		}
		out.Proof.Images = nil
	} else {
		for _, ref := range markdownmedia.ImageReferences(expanded) {
			if ctx.Err() != nil {
				return out, ctx.Err()
			}
			if markdownmedia.IsRemoteImage(ref.Destination) || size >= 48<<20 || out.Images[ref.Destination].Width > 0 {
				continue
			}
			if data, loadErr := load(ref.Destination); loadErr == nil {
				remember(ref.Destination, data)
			}
		}
	}
	if irKind != "" {
		out.IRCache = r.freezeIRCache(key, expanded, prep, masterDoc, baseIssues, maps.Clone(out.Images), preLocal, preRemote, observed, actualRemote, preUncacheable, loadedBytes, buildImages, linkDeps, budget)
	}
	return out, nil
}

func (r Build) renderIRCacheHit(ctx context.Context, out *Result, expanded []byte, checked Build, cache *IRCache) (Result, error) {
	out.Issues = slices.Clone(cache.baseCheckIssues)
	out.Source = string(expanded)
	out.RawStart = -1
	if r.Rich {
		out.Source, _ = htmltomd.Convert(string(expanded))
		if out.Source == "" {
			out.Source = string(expanded)
		}
	} else {
		body := markdownsyntax.StripMetadata(bytes.TrimPrefix(expanded, []byte("\ufeff")))
		body = bytes.TrimLeft(body, "\r\n")
		out.RawStart = len(expanded) - len(body)
		out.Source = string(body)
		out.BodyTo = len(out.Source)
	}
	cachedLoad := func(name string) ([]byte, error) {
		if data, ok := cache.loadBytes[name]; ok {
			return data, nil
		}
		return nil, os.ErrNotExist
	}
	var err error
	switch r.Options.Target {
	case PDF:
		var font []byte
		var tpl exportpdf.PageTemplate
		if font, err = LoadPDFFont(); err != nil {
			out.Issues = append(out.Issues, Issue{Kind: "font", Start: -1, Severity: Error, ZH: "PDF 字体不可用，请检查字体文件", EN: "PDF font unavailable. Check the font file."})
			return *out, err
		}
		if tpl, err = exporttemplate.LoadPDFTemplate(r.Profile); err != nil {
			return *out, err
		}
		opts, _ := BuildPDFExportOptions(r.Prefs, r.Title, !r.Prefs.HidePDFTOC, r.Prefs.PDFHeader, r.Prefs.PDFFooter, r.Options.Preset)
		opts.Paper, opts.MarginMM, opts.BodyPt = r.Options.Paper, float64(r.Options.Margin), float64(r.Options.BodyPt)
		opts.Theme, opts.Template, opts.Proof = r.HTML.Theme, tpl, &out.Proof
		opts.Repairs = r.Repairs
		out.Data, err = exportpdf.RenderIR(cache.masterDoc.CloneDOM(), font, opts)
		if err == nil {
			if !r.Rich {
				out.Starts = ProofSourceOffsets(out.Proof.Starts, cache.preparedSrc, checked.Source)
				out.LocateProofIssues(r.Source)
				for i, at := range out.Starts {
					out.Starts[i], _ = out.SourceOffset(at)
				}
			}
			out.PageFindings(r.Source)
			out.DiagramFindings(r.Source)
			out.GlyphFindings(ctx, r.Source, font, opts.SerifFont, opts.BoldFont)
		}
	case DOCX:
		var ref []byte
		if ref, err = exporttemplate.LoadWordTemplate(r.Profile); err != nil {
			return *out, err
		}
		opts := exportdocx.Options{Theme: r.HTML.Theme, Reference: ref, Preview: &out.Word, FooterPageNumbers: true}
		out.Data, err = exportdocx.RenderIR(cache.masterDoc.CloneDOM(), cachedLoad, opts)
	default:
		return *out, os.ErrInvalid
	}
	if err != nil {
		return *out, err
	}
	if err = ctx.Err(); err != nil {
		return *out, err
	}
	out.Images = maps.Clone(cache.previewImages)
	out.Proof.Images = nil
	out.IRCache = cache
	return *out, nil
}
