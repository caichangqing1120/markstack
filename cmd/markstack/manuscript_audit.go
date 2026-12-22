package main

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"

	"github.com/vivaui/viva/ui"

	"markstack/internal/markdownsyntax"
	"markstack/internal/typolint"
	"markstack/internal/workspace"
)

func (mb *manuscriptBinderState) stopAudit() {
	mb.auditScan.stop()
	mb.auditRunning = false
	mb.auditHasReport = false
	mb.auditReport = workspace.ManuscriptAuditReport{}
	mb.auditErr = ""
	mb.auditScroll = 0
	mb.auditExtent = 0
	mb.auditRect = ui.Rect{}
}

func (mb *manuscriptBinderState) drainAudit(state *model) bool {
	if state == nil || !state.labEnabled(labManuscriptAudit) {
		if mb.auditRunning || mb.auditHasReport || mb.auditErr != "" {
			mb.stopAudit()
		}
		return false
	}
	res, ok := mb.auditScan.receive()
	if !ok {
		return false
	}
	mb.auditRunning = false
	if res.err != nil {
		mb.auditErr = res.err.Error()
		mb.auditHasReport = false
		mb.status = mb.auditErr
		return true
	}
	mb.auditErr = ""
	mb.auditReport = res.data
	mb.auditHasReport = true
	mb.auditScroll = 0
	if len(res.data.Findings) == 0 {
		mb.status = fmt.Sprintf(state.local("书稿一致性审计通过：已检 %d 章，未发现异常", "Manuscript audit passed: %d chapters clean"), res.data.ChaptersScanned)
	} else {
		mb.status = fmt.Sprintf(
			state.local("审计发现 %d 项（断链 %d · 锚点 %d · 术语 %d · 大小写 %d）", "Audit found %d issues (%d links · %d anchors · %d terms · %d casing)"),
			len(res.data.Findings),
			res.data.BrokenLinks,
			res.data.DuplicateAnchors,
			res.data.TerminologyIssues,
			res.data.CasingDrifts,
		)
	}
	return true
}

func (mb *manuscriptBinderState) startAudit(state *model) bool {
	if state == nil || !state.labEnabled(labManuscriptAudit) || state.session.Root == "" {
		return false
	}
	if state.panels.includedBinderCount() == 0 {
		msg := state.local("请至少勾选一个章节再导出", "Select at least one chapter to export")
		mb.status = msg
		state.message = msg
		state.invalidator.Invalidate()
		return false
	}
	root := state.session.Root
	chapters := slices.Clone(mb.chapters)
	openBuffers := mb.collectOpenBuffers(state)
	var topoTerms []markdownsyntax.TypographyTerm
	if terms, err := writingDictionary(state, false); err == nil && len(terms) > 0 {
		topoTerms = typolint.TermsToTypography(terms)
	}
	mb.auditRunning = true
	mb.auditErr = ""
	mb.status = state.local("正在执行书稿跨章一致性审计…", "Running manuscript consistency audit…")
	mb.auditScan.start(state.invalidator.Invalidate, func(ctx context.Context) (workspace.ManuscriptAuditReport, error) {
		return workspace.AuditManuscriptConsistencyWithOptions(
			ctx,
			root,
			chapters,
			topoTerms,
			workspace.ManuscriptAuditOptions{OpenBuffers: openBuffers},
		)
	})
	state.invalidator.Invalidate()
	return true
}

func (mb *manuscriptBinderState) openWithAudit(state *model) {
	if state == nil || !state.labEnabled(labManuscriptAudit) {
		return
	}
	state.openManuscriptBinderModal()
	if mb.open {
		_ = mb.startAudit(state)
	}
}

func (mb *manuscriptBinderState) openAuditFinding(state *model, finding workspace.ManuscriptAuditFinding) {
	if state == nil || state.session.Root == "" || finding.Chapter == "" {
		return
	}
	absPath := filepath.Join(state.session.Root, filepath.FromSlash(finding.Chapter))
	state.closeManuscriptBinderModal()
	if state.prepareDocumentNavigation() && state.openFile(absPath) {
		if cur := state.session.Current(); cur != nil && finding.Line > 1 {
			runePos := runeOffsetForLine(cur.Text(), finding.Line)
			cur.Editor.MoveTo(runePos, false)
			state.resetDocumentView()
		}
		state.deferEditingFocus()
	}
}

func manuscriptAuditKindLabel(local func(string, string) string, kind workspace.ManuscriptAuditKind) string {
	switch kind {
	case workspace.AuditBrokenLink:
		return local("跨章断链", "Broken Link")
	case workspace.AuditDuplicateAnchor:
		return local("重复锚点", "Duplicate Anchor")
	case workspace.AuditTerminology:
		return local("术语规范", "Terminology")
	case workspace.AuditCasingDrift:
		return local("大小写漂移", "Casing Drift")
	default:
		return string(kind)
	}
}
