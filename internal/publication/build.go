package publication

import (
	"bytes"
	"context"
	"reflect"

	"markstack/internal/editorcore"
	"markstack/internal/exportdocx"
	"markstack/internal/exporthtml"
	"markstack/internal/exportpdf"
	"markstack/internal/i18n"
	"markstack/internal/imagecodec"
	"markstack/internal/markdownedit"
	"markstack/internal/markdownmedia"
	"markstack/internal/markdownsyntax"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

// Build is the immutable input to one export or preview. Callers capture
// settings, source and asset authority before starting the worker.
type Build struct {
	// ResolveAnchors handles host-specific Markdown extensions. It is invoked
	// only if a local fragment actually needs to be checked.
	ResolveAnchors          func(string) map[string]bool
	Access                  markdownmedia.Access
	Title, Original, Source string
	Offset                  int
	Rich                    bool
	Manuscript              bool
	ManuscriptRoot          string
	ManuscriptChapters      []workspace.BinderChapter
	Options                 Settings
	Prefs                   session.Preferences
	HTML                    exporthtml.Options
	Profile                 session.ExportTemplate
	Locale                  i18n.Locale
	Cached                  func(string) ([]byte, error)
	RemoteMeta              func(string) (string, int64, bool)
	IRCache                 *IRCache
	Receipt                 *UploadReceipt
	Repairs                 exportpdf.Repairs
}

type Result struct {
	ProofFindings
	Data                       []byte
	Clip                       exporthtml.PublishResult
	Images                     map[string]imagecodec.Preview
	Source                     string
	Upload                     UploadPreview
	Word                       exportdocx.Preview
	HTMLCSS                    string
	RawStart, BodyFrom, BodyTo int
	IRCache                    *IRCache
}

// Refresh keeps the reviewed layout. A different paper, template or source
// needs a new proof. Switching single/dual/continuous view is display-only.
func (r Build) SameLayout(other Build) bool {
	r.Options.Mode = other.Options.Mode
	if r.Source != other.Source || r.Offset != other.Offset || r.Title != other.Title || r.Rich != other.Rich ||
		r.Manuscript != other.Manuscript || r.ManuscriptRoot != other.ManuscriptRoot || r.Options != other.Options ||
		!reflect.DeepEqual(r.HTML, other.HTML) ||
		!reflect.DeepEqual(r.Profile, other.Profile) || !reflect.DeepEqual(r.Prefs, other.Prefs) {
		return false
	}
	// A fresh request is intentionally empty. start() will carry an accepted
	// candidate into it after this layout check. An explicit new candidate must
	// still match before it can reuse the proof.
	if (r.Repairs.CodepointLabels || len(r.Repairs.Blocks) > 0 || len(r.Repairs.KeyLabels) > 0) && (other.Repairs.CodepointLabels || len(other.Repairs.Blocks) > 0 || len(other.Repairs.KeyLabels) > 0) {
		return reflect.DeepEqual(r.Repairs, other.Repairs)
	}
	return true
}

func (r Build) Check(ctx context.Context, quick bool) ([]Issue, error) {
	return r.checkWithImageLoader(ctx, quick, func(dest string) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		_, _, _, err := r.Access.Read(dest)
		return err
	})
}

func (r Build) checkWithImageLoader(ctx context.Context, quick bool, checkImage func(dest string) error) ([]Issue, error) {
	return r.checkWithLoaders(ctx, quick, checkImage, nil)
}

func (r Build) checkWithLoaders(ctx context.Context, quick bool, checkImage func(dest string) error, links *LocalLinkChecker) ([]Issue, error) {
	if r.Rich {
		return nil, ctx.Err()
	}
	if quick {
		return Check(ctx, []byte(r.Source), Options{Quick: true})
	}
	if links == nil {
		links = r.newLinkChecker(false)
		defer links.Close()
	}
	return Check(ctx, []byte(r.Source), Options{
		Target: r.Options.Target,
		Image: func(dest string) error {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return checkImage(dest)
		},
		Link: links.Exists,
	})
}

func (r Build) newLinkChecker(record bool) *LocalLinkChecker {
	root, _ := workspace.DocumentReferenceRoot(r.Access.Root, r.Access.Path)
	return &LocalLinkChecker{
		Root: root, DocPath: r.Access.Path, Record: record, Resolve: workspace.RelativeMarkdownPath, Slug: markdownsyntax.HeadingSlug,
		Anchors: func() map[string]bool {
			if r.ResolveAnchors != nil {
				return r.ResolveAnchors(r.Original)
			}
			anchors := map[string]bool{}
			used := map[string]int{}
			for _, block := range markdownedit.Parse([]byte(r.Original)) {
				if block.Kind == markdownedit.Heading {
					anchors[markdownsyntax.HeadingAnchor(block.Visible, used)] = true
				}
			}
			return anchors
		},
	}
}

func (r Build) projectedSource(out *Result) []byte {
	raw := []byte(r.Source)
	if r.Rich || r.Manuscript || r.Access.Root == "" {
		return raw
	}
	root, rel := workspace.DocumentReferenceRoot(r.Access.Root, r.Access.Path)
	if bytes.Contains(raw, []byte("![[")) {
		raw, out.Embeds = workspace.ExpandTransclusionsMapped(root, rel, raw, 3)
	}
	if root == r.Access.Root && !r.Options.Channel() && bytes.Contains(raw, []byte("[@")) {
		if entries, err := workspace.LoadWorkspaceBibTeX(r.Access.Root); err == nil && len(entries) > 0 {
			lang := editorcore.DetectDocumentLanguage(string(raw))
			style := "default"
			if r.Options.Preset == "academic" {
				style = "apa"
				if lang == "zh" {
					style = "gbt7714"
				}
			}
			heading := i18n.Legacy(r.Locale, "参考文献", "References")
			if lang == "en" {
				heading = "References"
			}
			raw, out.Citations = workspace.ExpandCitationsMapped(raw, entries, heading, style)
		}
	}
	return raw
}

func (r Build) clipboardOptions(load func(string) ([]byte, error)) exporthtml.PublishOptions {
	return exporthtml.PublishOptions{Preset: exporthtml.PublishPreset(r.Options.Target), Theme: r.Options.Theme, CJKVisualSpacing: r.Prefs.CJKVisualSpacing, CodeLineNumbers: !r.Prefs.HideCodeLineNumbers, LoadImage: load}
}
