package main

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"

	"markstack/cmd/markstack/editoradapter"
	"markstack/internal/imagecodec"
	"markstack/internal/markdownmedia"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

// A manual picker grants access to picked. Automatic candidates always use
// the confined image reader, including at confirmation.
type assetChange struct {
	from, picked, target string
	candidate            string
	thumbnail            gfx.Bitmap
	excluded             bool
}
type documentAssets struct {
	editor                   *text.Editor
	revision                 workspace.DiskRevision
	priorPath, priorLocation string
	bundleScan               panelScan[[]byte]
	repairScan               panelScan[imageRepairPlan]
	bundleTarget             string

	document            *session.Document
	source, path        string
	refs                []markdownmedia.ImageReference
	index, previewIndex int
	changes             []assetChange
	status, resolved    string
}

func openDocumentAssets(state *model) {
	d := state.session.Current()
	if d == nil || state.documentComposing(d) {
		return
	}
	p := &state.media.manager
	if p.documentAssets != nil {
		p.documentAssets.bundleScan.stop()
		p.documentAssets.repairScan.stop()
	}
	p.scan.stop()
	p.confirming, p.rechecking = false, false
	p.open = true
	p.root = state.session.Root
	a := &documentAssets{document: d, editor: editoradapter.Native(d.Editor), revision: d.SavedRevision(), path: d.Path, source: d.Editor.CommittedString()}
	p.documentAssets = a
	a.refs = markdownmedia.ImageReferences([]byte(a.source))
	a.inspect(state)
}

func (a *documentAssets) check(state *model) error {
	d := state.session.Current()
	if d != a.document || editoradapter.Native(d.Editor) != a.editor || !a.revision.Same(d.SavedRevision()) || d.Path != a.path || state.documentComposing(d) || d.Editor.CommittedString() != a.source {
		return workspace.ErrConflict
	}
	return d.VerifyDisk()
}

func (a *documentAssets) inspect(state *model) {
	a.resolved = ""
	a.status = ""
	if len(a.refs) == 0 {
		return
	}
	r := a.refs[a.index]
	if isRemoteImage(r.Destination) {
		a.status = state.local("远程图片，包中保留网址", "Remote image; URL retained in package")
		return
	}
	_, p, _, err := a.currentAccess(state).read(r.Destination)
	if err != nil {
		a.status = assetErrorText(state, err)
		return
	}
	a.resolved = p
	a.status = p
}

type assetAccess struct {
	root, path, saved string
	roots             []string
}

func (a *documentAssets) currentAccess(state *model) assetAccess {
	return assetAccess{state.session.Root, a.path, a.document.SavedLocation(), append([]string(nil), state.imageHost.cfg.Local.AuthorizedRoots...)}
}

func (a *documentAssets) loadRepair(state *model, from, picked string) ([]byte, string, error) {
	access := a.currentAccess(state)
	data, target, err := access.load(from, picked)
	// A Save As can leave relative references pointing to missing assets.
	// Prefer the same bytes as the current preview, even on a name collision.
	if err == nil || picked != "" || a.priorPath == "" || !errors.Is(err, os.ErrNotExist) {
		return data, target, err
	}
	access.path, access.saved = a.priorPath, a.priorLocation
	return access.load(from, "")
}

func (access assetAccess) read(destination string) (data []byte, resolved, ext string, err error) {
	data, resolved, err = readDocumentImageAt(access.root, access.path, access.saved, destination, access.roots)
	if err != nil {
		return nil, "", "", err
	}
	_, format, err := imagecodec.Decode(data)
	if err != nil {
		return nil, "", "", err
	}
	return data, resolved, "." + format, nil
}

func (access assetAccess) load(from, picked string) ([]byte, string, error) {
	var data []byte
	var ext string
	var err error
	if picked != "" {
		data, _, ext, err = readMarkdownImageAsset(picked)
	} else {
		data, _, ext, err = access.read(from)
	}
	if err != nil {
		return nil, "", fmt.Errorf("%s: %w", from, err)
	}
	return data, localImageAssetPath(data, ext), nil
}

func (a *documentAssets) prepare(state *model, picks map[string]string, all bool) error {
	a.changes = nil
	a.previewIndex = 0
	if state.mode == readMode || a.document.ReadOnly() {
		return workspace.ErrReadOnlyPreview
	}
	if err := a.check(state); err != nil {
		return err
	}
	seen := map[string]bool{}
	var changes []assetChange
	for _, r := range a.refs {
		from := r.Destination
		picked, chosen := picks[from]
		if seen[from] || isRemoteImage(from) || !all && !chosen {
			continue
		}
		seen[from] = true
		data, target, err := a.loadRepair(state, from, picked)
		if err != nil {
			return err
		}
		if from == target {
			existing, err := workspace.ReadAsset("", a.path, a.document.SavedLocation(), target)
			if err == nil && bytes.Equal(existing, data) {
				continue
			}
		}
		changes = append(changes, assetChange{from: from, picked: picked, target: target})
	}
	if len(changes) == 0 {
		return errors.New(state.local("没有需要修改的引用", "No references need updating"))
	}
	a.status = ""
	a.changes = changes
	return nil
}

func (a *documentAssets) patches(links map[string]string) ([]workspace.TextPatch, error) {
	var result []workspace.TextPatch
	for _, r := range a.refs {
		if target, ok := links[r.Destination]; ok && target != r.Destination {
			p, err := markdownmedia.AssetReferencePatch(r, target)
			if err != nil {
				return nil, err
			}
			result = append(result, p)
		}
	}
	if err := markdownmedia.OrderAssetPatches(result, len(a.source)); err != nil {
		return nil, err
	}
	return result, nil
}

func (a *documentAssets) apply(state *model) error {
	if len(a.changes) > 0 && a.changes[0].candidate != "" {
		return a.startImageRepair(state, true)
	}
	return a.writeChanges(state, a.changes, nil)
}

func (a *documentAssets) writeChanges(state *model, changes []assetChange, verified map[string][]byte) error {
	if err := a.check(state); err != nil {
		return err
	}
	if state.mode == readMode || a.document.ReadOnly() {
		return workspace.ErrReadOnlyPreview
	}
	links := map[string]string{}
	for _, c := range changes {
		links[c.from] = c.target
	}
	edits, err := a.patches(links)
	if err != nil {
		return err
	}
	for _, c := range changes {
		data, written := verified[c.target]
		if written && data == nil {
			continue
		}
		if c.candidate == "" {
			var target string
			data, target, err = a.loadRepair(state, c.from, c.picked)
			if err != nil {
				return err
			}
			if target != c.target {
				return workspace.ErrConflict
			}
		} else if len(data) == 0 {
			return workspace.ErrConflict
		}
		link, err := writeLocalImageAsset(a.path, a.document.SavedLocation(), data, filepath.Ext(c.target))
		if err != nil {
			return err
		}
		if link != c.target {
			return workspace.ErrAssetContentConflict
		}
		if written {
			verified[c.target] = nil
		}
	}
	if err := a.check(state); err != nil {
		return err
	}
	var patches []session.Patch
	for _, p := range edits {
		patches = append(patches, session.Patch(p))
	}
	before := a.document.Editor.Selection()
	if a.document.Editor.Caret() == before.Start {
		before.Start, before.End = before.End, before.Start
	}
	after := before
	after.Start = markdownmedia.AssetCaretAfter(a.source, edits, before.Start)
	after.End = markdownmedia.AssetCaretAfter(a.source, edits, before.End)
	if len(patches) > 0 {
		if err := a.document.ApplyPatches(patches, before, after); err != nil {
			return err
		}
	}
	state.rich.syncInactiveViewSource(a.document, a.source)
	clearPreviewImageTargetCache(&state.media)
	state.media.markdownBlocks = nil
	openDocumentAssets(state)
	return nil
}

func (a *documentAssets) bundleWork(state *model, target string) (func(context.Context) ([]byte, error), error) {
	if !strings.EqualFold(filepath.Ext(target), ".zip") {
		return nil, errors.New(state.local("请选择 .zip 文件", "Choose a .zip file"))
	}
	if err := a.check(state); err != nil {
		return nil, err
	}
	raw, err := a.document.EncodeCurrent()
	if err != nil {
		return nil, err
	}
	snapshot := workspace.Snapshot{Bytes: raw, Text: a.source, BOM: a.document.HasBOM(), Encoding: a.document.Encoding()}
	access := a.currentAccess(state)
	return func(ctx context.Context) ([]byte, error) {
		files := map[string][]byte{}
		links := map[string]string{}
		total := len(raw)
		for _, r := range a.refs {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if _, ok := links[r.Destination]; ok || isRemoteImage(r.Destination) {
				continue
			}
			data, name, err := access.load(r.Destination, "")
			if err != nil {
				return nil, err
			}
			if _, ok := files[name]; !ok {
				total += len(data)
				if total > 128<<20 {
					return nil, workspace.ErrAssetTooLarge
				}
				files[name] = data
			}
			links[r.Destination] = name
		}
		edits, err := a.patches(links)
		if err != nil {
			return nil, err
		}
		body, err := snapshot.EncodePatches(edits)
		if err != nil {
			return nil, err
		}
		// Fixed portable entry names avoid volume-specific reserved filenames.
		name := "article.md"
		if workspace.KindOf(a.path) == workspace.RichHTMLKind {
			name = "article.mh"
		}
		files[name] = body
		keys := make([]string, 0, len(files))
		for k := range files {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		var out bytes.Buffer
		writer := zip.NewWriter(&out)
		for _, k := range keys {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			f, err := writer.Create(k)
			if err != nil {
				return nil, err
			}
			if _, err = f.Write(files[k]); err != nil {
				return nil, err
			}
		}
		if err := writer.Close(); err != nil {
			return nil, err
		}
		return out.Bytes(), ctx.Err()
	}, nil
}

func (a *documentAssets) startBundle(state *model, target string) error {
	work, err := a.bundleWork(state, target)
	if err != nil {
		return err
	}
	a.bundleTarget = target
	a.status = state.local("正在生成便携包…", "Building package…")
	a.bundleScan.start(state.invalidator.Invalidate, work)
	return nil
}

func (a *documentAssets) publishBundle(state *model, target string, data []byte) error {
	if err := a.check(state); err != nil {
		return err
	}
	return workspace.WriteNewAssetBundle(target, data)
}

func (a *documentAssets) drainBundle(state *model) {
	result, ready := a.bundleScan.receive()
	if !ready {
		return
	}
	err := result.err
	if err == nil {
		err = a.publishBundle(state, a.bundleTarget, result.data)
	}
	if err != nil {
		a.status = assetErrorText(state, err)
		return
	}
	remote := 0
	for _, ref := range a.refs {
		if isRemoteImage(ref.Destination) {
			remote++
		}
	}
	a.status = fmt.Sprintf(state.local("已保存便携包 · %d 个远图保留网址 · %s", "Saved package · %d remote URL(s) retained · %s"), remote, a.bundleTarget)
}

// Only a directory change can break relative links. The old location is a
// fallback for missing images when Save As left the original file in place.
func offerMovedArticleAssets(state *model, document *session.Document, priorPath, priorLocation string) {
	if document == nil || document != state.session.Current() || document.Kind != workspace.MarkdownKind || priorPath == "" || filepath.Dir(priorPath) == filepath.Dir(document.Path) || state.documentComposing(document) {
		return
	}
	source := document.Editor.CommittedString()
	if !markdownmedia.ContainsImageSyntax(source) {
		return
	}
	refs := markdownmedia.ImageReferences([]byte(source))
	for _, ref := range refs {
		if !isRemoteImage(ref.Destination) {
			openDocumentAssets(state)
			a := state.media.manager.documentAssets
			if priorLocation != "" {
				a.priorPath = priorPath
				a.priorLocation = priorLocation
			}
			a.status = state.local("文档路径已变更；可预览并复制归集图片", "Article path changed. Review and collect image copies.")
			return
		}
	}
}

func assetErrorText(state *model, err error) string {
	switch {
	case errors.Is(err, workspace.ErrImageSearchIncomplete):
		return state.local("部分目录无法查完，请手动重连图片", "Search incomplete. Reconnect images manually.")
	case errors.Is(err, workspace.ErrConflict):
		return state.local("文档或图片已变化，请重新检查", "Article or images changed. Check again.")
	case errors.Is(err, os.ErrNotExist):
		return state.local("找不到图片，可重选或批量重连", "Image missing. Choose a replacement or reconnect a folder.")
	case errors.Is(err, workspace.ErrOutsideWorkspace):
		return state.local("路径受保护或超出已授权目录", "Path protected or outside an authorized folder.")
	case errors.Is(err, image.ErrFormat):
		return state.local("文件格式无效或不受支持", "Invalid or unsupported image format.")
	case errors.Is(err, workspace.ErrAssetTooLarge), errors.Is(err, imagecodec.ErrTooLarge):
		return state.local("图片或便携包超出大小限制", "Image or package exceeds the size limit.")
	case errors.Is(err, imagecodec.ErrUnsafeSVG):
		return state.local("SVG 含活动内容或外部引用", "SVG contains active content or external references.")
	case errors.Is(err, workspace.ErrAssetContentConflict):
		return state.local("目标图片已存在且内容不同", "A different image already exists at the destination.")
	}
	return err.Error()
}
