package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/vivaui/viva/text"

	"markstack/cmd/markstack/editoradapter"
	"markstack/internal/assetledger"
	"markstack/internal/markdownmedia"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

type documentAssets struct {
	editor                   *text.Editor
	revision                 workspace.DiskRevision
	priorPath, priorLocation string
	bundleScan               panelScan[[]byte]
	repairScan               panelScan[assetledger.RepairPlan]
	bundleTarget             string

	document            *session.Document
	source, path        string
	refs                []markdownmedia.ImageReference
	index, previewIndex int
	changes             []assetledger.Change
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
	if markdownmedia.IsRemoteImage(r.Destination) {
		a.status = state.local("远程图片，包中保留网址", "Remote image; URL retained in package")
		return
	}
	_, p, _, err := a.currentAccess(state).Read(r.Destination)
	if err != nil {
		a.status = markdownmedia.AssetErrorText(state.effectiveLocale(), err)
		return
	}
	a.resolved = p
	a.status = p
}

func (a *documentAssets) currentAccess(state *model) markdownmedia.Access {
	return markdownmedia.Access{Root: state.session.Root, Path: a.path, Saved: a.document.SavedLocation(), Roots: append([]string(nil), state.imageHost.cfg.Local.AuthorizedRoots...)}
}

func (a *documentAssets) article(state *model) assetledger.Article {
	return assetledger.Article{Access: a.currentAccess(state), Refs: a.refs, PriorPath: a.priorPath, PriorLocation: a.priorLocation}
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
	changes, err := a.article(state).Collect(picks, all)
	if err != nil {
		return err
	}
	if len(changes) == 0 {
		return errors.New(state.local("没有需要修改的引用", "No references need updating"))
	}
	a.status = ""
	a.changes = changes
	return nil
}

func (a *documentAssets) apply(state *model) error {
	if len(a.changes) > 0 && a.changes[0].Candidate != "" {
		return a.startImageRepair(state, true)
	}
	return a.writeChanges(state, a.changes, nil)
}

func (a *documentAssets) writeChanges(state *model, changes []assetledger.Change, verified map[string][]byte) error {
	if err := a.check(state); err != nil {
		return err
	}
	if state.mode == readMode || a.document.ReadOnly() {
		return workspace.ErrReadOnlyPreview
	}
	edits, err := a.article(state).WriteChanges(len(a.source), changes, verified)
	if err != nil {
		return err
	}
	if err := a.check(state); err != nil {
		return err
	}
	before := a.document.Editor.Selection()
	if a.document.Editor.Caret() == before.Start {
		before.Start, before.End = before.End, before.Start
	}
	after := before
	after.Start = markdownmedia.AssetCaretAfter(a.source, edits, before.Start)
	after.End = markdownmedia.AssetCaretAfter(a.source, edits, before.End)
	if len(edits) > 0 {
		if err := a.document.ApplyPatches(edits, before, after); err != nil {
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
	refs := slices.Clone(a.refs)
	return func(ctx context.Context) ([]byte, error) {
		return assetledger.Bundle(ctx, snapshot, access, refs)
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
		a.status = markdownmedia.AssetErrorText(state.effectiveLocale(), err)
		return
	}
	remote := 0
	for _, ref := range a.refs {
		if markdownmedia.IsRemoteImage(ref.Destination) {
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
		if !markdownmedia.IsRemoteImage(ref.Destination) {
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
