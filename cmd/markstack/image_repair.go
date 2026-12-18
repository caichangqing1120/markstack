package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"markstack/internal/imagecodec"
	"markstack/internal/markdownmedia"
	"markstack/internal/workspace"
)

type imageRepairPlan struct {
	access             assetAccess
	changes            []assetChange
	verified           map[string][]byte
	unique             map[[32]byte]assetChange
	totalBytes         int
	limited            bool
	ambiguous, skipped int
}

func (a *documentAssets) startImageRepair(s *model, confirm bool) error {
	if s.mode == readMode || a.document.ReadOnly() {
		return workspace.ErrReadOnlyPreview
	}
	if err := a.check(s); err != nil {
		return err
	}
	if a.path == "" {
		return errors.New(s.local("请先保存文档", "Save the document first"))
	}
	access := a.currentAccess(s)
	var links []assetChange
	if confirm {
		for _, c := range a.changes {
			if !c.excluded {
				links = append(links, c)
			}
		}
	} else {
		a.changes = nil
		a.previewIndex = 0
		seen := map[string]bool{}
		for _, r := range a.refs {
			if !seen[r.Destination] && !isRemoteImage(r.Destination) {
				seen[r.Destination] = true
				links = append(links, assetChange{from: r.Destination})
			}
		}
	}
	a.status = s.local("正在核对本地图片…", "Checking local images…")
	a.repairScan.start(s.invalidator.Invalidate, func(ctx context.Context) (imageRepairPlan, error) {
		return access.imageRepairs(ctx, links, confirm)
	})
	return nil
}

func missingImageName(dest string) string {
	if workspace.IsFileURI(dest) {
		if p, err := workspace.FileImagePath(dest); err == nil {
			return filepath.Base(p)
		}
		return ""
	}
	name := path.Base(markdownmedia.NormalizeImageSeparators(dest))
	if decoded, err := url.PathUnescape(name); err == nil {
		name = decoded
	}
	if workspace.ValidateName(name) != nil || !workspace.IsImageExtension(name) {
		return ""
	}
	return name
}

// Search once per batch. At confirmation repeat the lookup, including the
// original broken link, to catch restored files, new duplicates and revocations.
func (access assetAccess) imageRepairs(ctx context.Context, links []assetChange, confirm bool) (imageRepairPlan, error) {
	plan := imageRepairPlan{access: access, unique: make(map[[32]byte]assetChange)}
	if confirm {
		plan.verified = map[string][]byte{}
	}
	names := map[string]bool{}
	missing := map[string]string{}
	var broken, portable []assetChange
	for _, link := range links {
		if err := ctx.Err(); err != nil {
			return plan, err
		}
		_, _, err := access.resolveImage(link.from, true)
		if err == nil {
			if workspace.IsFileURI(link.from) {
				portable = append(portable, link)
			}
			continue
		}
		name := missingImageName(link.from)
		if !errors.Is(err, os.ErrNotExist) || name == "" {
			plan.skipped++
			continue
		}
		missing[link.from] = name
		names[name] = true
		broken = append(broken, link)
	}
	var matches map[string]string
	if len(names) > 0 {
		var err error
		matches, err = workspace.UniqueImagePaths(ctx, access.path, access.saved, access.roots, names)
		if err != nil {
			return plan, err
		}
	}
	// Restore missing images before offering optional portability conversions.
	for _, link := range append(broken, portable...) {
		if err := ctx.Err(); err != nil {
			return plan, err
		}
		uri := link.from
		if name, ok := missing[link.from]; ok {
			file, found := matches[name]
			if !found {
				plan.skipped++
				continue
			}
			if file == "" {
				plan.ambiguous++
				continue
			}
			p := filepath.ToSlash(file)
			if !strings.HasPrefix(p, "/") {
				p = "/" + p
			}
			uri = (&url.URL{Scheme: "file", Path: p}).String()
		}
		data, resolved, err := workspace.ReadFileImage(access.path, access.saved, uri, access.roots)
		if err != nil {
			plan.skipped++
			continue
		}
		if err := plan.offer(link, resolved, data); err != nil {
			if !confirm && errors.Is(err, workspace.ErrAssetTooLarge) {
				plan.limited = true
				break
			}
			return plan, err
		}
	}
	if confirm && (len(links) == 0 || len(plan.changes) != len(links)) {
		return plan, workspace.ErrConflict
	}
	// Check every destination before the first copy. The exclusive writer
	// checks again to handle a competing change after this snapshot.
	for target, data := range plan.verified {
		if err := ctx.Err(); err != nil {
			return plan, err
		}
		existing, err := workspace.ReadAsset("", access.path, access.saved, target)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return plan, err
		}
		if !bytes.Equal(existing, data) {
			return plan, workspace.ErrAssetContentConflict
		}
	}
	return plan, nil
}

func (p *imageRepairPlan) offer(link assetChange, resolved string, data []byte) error {
	const maxCandidates = 256
	if len(p.changes) >= maxCandidates {
		return workspace.ErrAssetTooLarge
	}
	// Keep one thumbnail and count one copy per distinct image. Every
	// reference still has to resolve to its own approved path and content.
	digest := sha256.Sum256(data)
	asset, known := p.unique[digest]
	if !known {
		if p.totalBytes+len(data) > 128<<20 {
			return workspace.ErrAssetTooLarge
		}
		if p.verified == nil {
			pixels, format, err := imagecodec.DecodePixels(data)
			if err != nil {
				p.skipped++
				return nil
			}
			asset.thumbnail = downsampleMediaThumb(imageBitmap(data, pixels), 148)
			asset.target = localImageAssetPath(data, "."+format)
		} else {
			asset.target = localImageAssetPath(data, filepath.Ext(link.target))
		}
		p.unique[digest] = asset
		p.totalBytes += len(data)
	}
	if p.verified != nil {
		if link.candidate != resolved || link.target != asset.target {
			return workspace.ErrConflict
		}
		p.verified[link.target] = data
	} else {
		link.candidate, link.target, link.thumbnail = resolved, asset.target, asset.thumbnail
		if link.from == link.target {
			p.skipped++
			return nil
		}
	}
	p.changes = append(p.changes, link)
	return nil
}

func (a *documentAssets) drainImageRepair(s *model) {
	result, ready := a.repairScan.receive()
	if !ready {
		return
	}
	plan, err := result.data, result.err
	if err == nil {
		err = a.check(s)
	}
	if err == nil && (plan.access.root != s.session.Root || !slices.Equal(plan.access.roots, s.imageHost.cfg.Local.AuthorizedRoots)) {
		err = workspace.ErrConflict
	}
	if err == nil && plan.verified != nil {
		err = a.writeChanges(s, plan.changes, plan.verified)
		if err == nil {
			s.media.manager.documentAssets.status = fmt.Sprintf(s.local("已修复 %d 个图片路径，可撤销", "Repaired %d image path(s). Undo available."), len(plan.changes))
			return
		}
	}
	if err != nil {
		a.status = assetErrorText(s, err)
		if !errors.Is(err, workspace.ErrAssetContentConflict) {
			a.changes = nil
			a.previewIndex = 0
		}
		return
	}
	a.previewIndex = 0
	a.changes = plan.changes
	a.status = fmt.Sprintf(s.local("可修复 %d 项 · 同名冲突 %d 项 · 其他未匹配 %d 项", "Ready %d · Ambiguous %d · Other unmatched %d"), len(plan.changes), plan.ambiguous, plan.skipped)
	if plan.limited {
		a.status = fmt.Sprintf(s.local("本批 %d 项，修复后可继续扫描剩余图片", "Batch of %d. Scan again after applying for remaining images."), len(plan.changes))
	}
}
