package main

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"markstack/internal/assetledger"
	"markstack/internal/markdownmedia"
	"markstack/internal/workspace"
)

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
	var links []assetledger.Change
	if confirm {
		for _, c := range a.changes {
			if !c.Excluded {
				links = append(links, c)
			}
		}
	} else {
		a.changes = nil
		a.previewIndex = 0
		seen := map[string]bool{}
		for _, r := range a.refs {
			if !seen[r.Destination] && !markdownmedia.IsRemoteImage(r.Destination) {
				seen[r.Destination] = true
				links = append(links, assetledger.Change{From: r.Destination})
			}
		}
	}
	a.status = s.local("正在核对本地图片…", "Checking local images…")
	a.repairScan.start(s.invalidator.Invalidate, func(ctx context.Context) (assetledger.RepairPlan, error) {
		return assetledger.PlanRepairs(ctx, access, links, confirm)
	})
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
	if err == nil && (plan.Access.Root != s.session.Root || !slices.Equal(plan.Access.Roots, s.imageHost.cfg.Local.AuthorizedRoots)) {
		err = workspace.ErrConflict
	}
	if err == nil && plan.Verified != nil {
		err = a.writeChanges(s, plan.Changes, plan.Verified)
		if err == nil {
			s.media.manager.documentAssets.status = fmt.Sprintf(s.local("已修复 %d 个图片路径，可撤销", "Repaired %d image path(s). Undo available."), len(plan.Changes))
			return
		}
	}
	if err != nil {
		a.status = markdownmedia.AssetErrorText(s.effectiveLocale(), err)
		if !errors.Is(err, workspace.ErrAssetContentConflict) {
			a.changes = nil
			a.previewIndex = 0
		}
		return
	}
	a.previewIndex = 0
	a.changes = plan.Changes
	a.status = fmt.Sprintf(s.local("可修复 %d 项 · 同名冲突 %d 项 · 其他未匹配 %d 项", "Ready %d · Ambiguous %d · Other unmatched %d"), len(plan.Changes), plan.Ambiguous, plan.Skipped)
	if plan.Limited {
		a.status = fmt.Sprintf(s.local("本批 %d 项，修复后可继续扫描剩余图片", "Batch of %d. Scan again after applying for remaining images."), len(plan.Changes))
	}
}
