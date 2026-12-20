package workspace

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"markstack/internal/markdownsyntax"
)

func TestAuditManuscriptConsistencyDetectsAllFourCategories(t *testing.T) {
	root := t.TempDir()
	ch1 := "# 引言\n\n## 系统架构\n\n本文介绍 GitHub 工作流与 Markdown 排版，参见 [第二章](ch2.md#核心设计) 与 [[ch2]]。\n\n这里引用不存在的 [缺失章节](missing.md) 以及 [[ghost-note]]。\n\n还引用错误的锚点 [错锚点](ch2.md#no-such-anchor)。\n\n术语测试：使用 登陆 系统。\n\n普通句首：System handles requests. Another system handles jobs.\n"
	ch2 := "# 第二章\n\n## 系统架构\n\n## 核心设计\n\n在 Github 上托管仓库，并对比 Json 与 JSON 格式。\n\n```\nGithub javascript 登陆 [[missing-in-code]]\n```\n"

	if err := os.WriteFile(filepath.Join(root, "ch1.md"), []byte(ch1), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "ch2.md"), []byte(ch2), 0o600); err != nil {
		t.Fatal(err)
	}

	chapters := []BinderChapter{
		{RelSlash: "ch1.md", Title: "引言", Included: true},
		{RelSlash: "ch2.md", Title: "第二章", Included: true},
	}
	terms := []markdownsyntax.TypographyTerm{
		{Original: "登陆", Replacement: "登录"},
	}

	report, err := AuditManuscriptConsistency(context.Background(), root, chapters, terms)
	if err != nil {
		t.Fatalf("AuditManuscriptConsistency error: %v", err)
	}
	if report.ChaptersScanned != 2 {
		t.Fatalf("ChaptersScanned = %d, want 2", report.ChaptersScanned)
	}
	if report.BrokenLinks != 3 {
		t.Fatalf("BrokenLinks = %d, want 3; findings=%+v", report.BrokenLinks, report.Findings)
	}
	if report.DuplicateAnchors != 1 {
		t.Fatalf("DuplicateAnchors = %d, want 1; findings=%+v", report.DuplicateAnchors, report.Findings)
	}
	if report.TerminologyIssues != 1 {
		t.Fatalf("TerminologyIssues = %d, want 1; findings=%+v", report.TerminologyIssues, report.Findings)
	}
	if report.CasingDrifts != 2 {
		t.Fatalf("CasingDrifts = %d, want 2 (Github->GitHub, Json->JSON); findings=%+v", report.CasingDrifts, report.Findings)
	}

	var sawGithub, sawJson, sawDupAnchor, sawTerm bool
	for _, f := range report.Findings {
		if f.Kind == AuditCasingDrift && f.Target == "System" || f.Target == "system" {
			t.Fatalf("false positive casing drift on normal sentence-initial word: %+v", f)
		}
		if f.Kind == AuditCasingDrift && f.Target == "Github" && f.Suggestion == "GitHub" {
			sawGithub = true
		}
		if f.Kind == AuditCasingDrift && f.Target == "Json" && f.Suggestion == "JSON" {
			sawJson = true
		}
		if f.Kind == AuditDuplicateAnchor && f.Target == "#系统架构" && f.Chapter == "ch2.md" && f.PeerChapter == "ch1.md" {
			sawDupAnchor = true
		}
		if f.Kind == AuditTerminology && f.Target == "登陆" && f.Suggestion == "登录" {
			sawTerm = true
		}
	}
	if !sawGithub || !sawJson || !sawDupAnchor || !sawTerm {
		t.Fatalf("missing expected findings: github=%v json=%v dupAnchor=%v term=%v findings=%+v",
			sawGithub, sawJson, sawDupAnchor, sawTerm, report.Findings)
	}
}

func TestAuditManuscriptConsistencyOpenBuffersAndCancellation(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a.md"), []byte("# A\n\nClean content.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "b.md"), []byte("# B\n\nClean content.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	chapters := []BinderChapter{
		{RelSlash: "a.md", Title: "A", Included: true},
		{RelSlash: "b.md", Title: "B", Included: false}, // excluded chapter must not be scanned
	}

	report, err := AuditManuscriptConsistencyWithOptions(
		context.Background(),
		root,
		chapters,
		nil,
		ManuscriptAuditOptions{
			OpenBuffers: map[string]string{
				"a.md": "# A\n\nDraft link [[missing-draft]]\n",
			},
		},
	)
	if err != nil {
		t.Fatalf("AuditManuscriptConsistencyWithOptions error: %v", err)
	}
	if report.ChaptersScanned != 1 {
		t.Fatalf("ChaptersScanned = %d, want 1", report.ChaptersScanned)
	}
	if report.BrokenLinks != 1 {
		t.Fatalf("expected open buffer broken link to be detected, got %+v", report)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := AuditManuscriptConsistency(ctx, root, chapters, nil); err == nil {
		t.Fatal("expected canceled context error")
	}
}
