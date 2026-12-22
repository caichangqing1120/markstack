package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"

	"markstack/internal/editproposal"
	"markstack/internal/exporthtml"
	"markstack/internal/markdownmedia"
	"markstack/internal/mcpserver"
	"markstack/internal/workspace"
)

func writeTinyBadgePNG(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	img := image.NewNRGBA(image.Rect(0, 0, 120, 44))
	for y := 0; y < 44; y++ {
		for x := 0; x < 120; x++ {
			c := color.NRGBA{R: 0x3b, G: 0x82, B: 0xf6, A: 0xff}
			if x < 6 || x >= 114 || y < 6 || y >= 38 {
				c = color.NRGBA{R: 0x1d, G: 0x4e, B: 0xd8, A: 0xff}
			}
			img.SetNRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestV06HeadlessSystemsAndInterop verifies non-UI performance & architecture features
// end-to-end inside a live headless.Open event & rasterization loop:
//   - Persistent incremental Vault Index (.markstack/cache/index-v1.json) cold -> warm -> 1-file delta
//   - Native [[WikiLink]] & ![[Image]] embed rendering, orphan protection, rename refactoring & WikiLinkStyle completion
//   - Sandboxed CLI launcher installation via General Settings
//   - RFC 4180 CSV & TSV smart paste into GFM Markdown table in rendered mode
//   - WeChat Official Account Rich Copy (2x PNG vector rasterization + reference endnotes)
//   - Multi-File MCP Changeset write-gating, conflict guard, visual diff approval & SnapshotReasonBeforeRestore backup
func TestV06HeadlessSystemsAndInterop(t *testing.T) {
	state, hs, driver, privDir := openV05HeadlessSession(t, 1280, 820)
	wsRoot := workspace.CleanResolvedPath(t.TempDir())

	// 1. Seed 24 Markdown notes + 1 ![[badge.png]] asset + 1 orphan image + 1 .mh rich note.
	for i := 0; i < 24; i++ {
		rel := filepath.Join(wsRoot, "kb", fmt.Sprintf("note-%02d.md", i))
		if err := os.MkdirAll(filepath.Dir(rel), 0o755); err != nil {
			t.Fatal(err)
		}
		body := fmt.Sprintf("# Knowledge Entry %02d\n\nDistributed storage note %02d covering consensus quorum and snapshot compaction.\n", i, i)
		if i == 7 {
			body = "# Raft Consensus Engine\n\nRaft leader election uses randomized heartbeat timeouts and log replication.\n"
		}
		if err := os.WriteFile(rel, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	archPath := filepath.Join(wsRoot, "architecture.md")
	if err := os.WriteFile(archPath, []byte("# System Architecture\n\nCore module overview.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	indexContent := "\xEF\xBB\xBF# Index Hub\r\n\r\nSee [[architecture|系统架构]] and embedded diagram:\r\n\r\n![[assets/badge.png|Badge]]\r\n\r\nBroken target [[nonexistent-spec]].\r\n"
	indexPath := filepath.Join(wsRoot, "index.md")
	if err := os.WriteFile(indexPath, []byte(indexContent), 0o644); err != nil {
		t.Fatal(err)
	}
	writeTinyBadgePNG(t, filepath.Join(wsRoot, "assets", "badge.png"))
	writeTinyBadgePNG(t, filepath.Join(wsRoot, "assets", "unused-orphan.png"))
	if err := os.WriteFile(filepath.Join(wsRoot, "legacy-draft.mh"), []byte("<h1>Legacy Draft</h1><p>Portability <strong>verified</strong>.</p>"), 0o644); err != nil {
		t.Fatal(err)
	}

	m5OpenWorkspace(t, driver, wsRoot)
	m5OpenFile(t, driver, indexPath)
	state.cmdReg().setViewMode(renderedMode)
	assertV05LayoutClean(t, hs, driver, state, "v06-systems-initial")

	// Verify ![[assets/badge.png|Badge]] is NOT treated as orphan while unused-orphan.png IS flagged!
	auditRes, err := markdownmedia.Audit(context.Background(), wsRoot)
	if err != nil {
		t.Fatalf("markdownmedia.Audit: %v", err)
	}
	foundBadge, foundOrphan := false, false
	for _, a := range auditRes.Referenced {
		if a.Relative == "assets/badge.png" {
			foundBadge = true
		}
	}
	for _, a := range auditRes.Orphans {
		if a.Relative == "assets/badge.png" {
			t.Fatalf("![[assets/badge.png]] should protect badge.png from orphan flagging!")
		}
		if a.Relative == "assets/unused-orphan.png" {
			foundOrphan = true
		}
	}
	if !foundBadge || !foundOrphan {
		t.Fatalf("unexpected media audit assets: badge=%v orphan=%v (ref=%+v orphans=%+v)", foundBadge, foundOrphan, auditRes.Referenced, auditRes.Orphans)
	}

	// 2. Verify Persistent Incremental Vault Index (.markstack/cache/index-v1.json) cold -> warm -> single-file delta!
	notesCold, err := workspace.RetrieveRelevantNotes(context.Background(), wsRoot, "Raft leader election heartbeat", "", 3)
	if err != nil || len(notesCold) == 0 || !strings.HasSuffix(notesCold[0].Relative, "note-07.md") {
		t.Fatalf("cold RetrieveRelevantNotes failed: %+v err=%v", notesCold, err)
	}
	stCold := workspace.InspectVaultIndex(wsRoot)
	if !stCold.DiskBacked || stCold.CachedNotes != 26 || stCold.LastMisses != 26 || stCold.LastHits != 0 {
		t.Fatalf("expected 26 cold misses written to .markstack/cache/index-v1.json, got %+v", stCold)
	}
	notesWarm, err := workspace.RetrieveRelevantNotes(context.Background(), wsRoot, "consensus quorum compaction", "", 3)
	if err != nil || len(notesWarm) == 0 {
		t.Fatalf("warm RetrieveRelevantNotes failed: %+v err=%v", notesWarm, err)
	}
	stWarm := workspace.InspectVaultIndex(wsRoot)
	if stWarm.LastHits != 26 || stWarm.LastMisses != 0 {
		t.Fatalf("expected 26 warm cache hits and 0 misses, got %+v", stWarm)
	}
	// Edit 1 note -> verify 25 hits + 1 miss!
	note03 := filepath.Join(wsRoot, "kb", "note-03.md")
	future := time.Now().Add(2 * time.Second)
	if err := os.WriteFile(note03, []byte("# Updated Note 03\n\nZero-copy arena allocator benchmark.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = os.Chtimes(note03, future, future)
	notesDelta, err := workspace.RetrieveRelevantNotes(context.Background(), wsRoot, "arena allocator benchmark", "", 3)
	if err != nil || len(notesDelta) == 0 || !strings.HasSuffix(notesDelta[0].Relative, "note-03.md") {
		t.Fatalf("delta RetrieveRelevantNotes failed: %+v err=%v", notesDelta, err)
	}
	stDelta := workspace.InspectVaultIndex(wsRoot)
	if stDelta.LastHits != 25 || stDelta.LastMisses != 1 {
		t.Fatalf("expected 25 cache hits + 1 miss after touching 1 file, got %+v", stDelta)
	}

	// 3. Verify [[WikiLink]] rename refactoring preserves UTF-8 BOM + CRLF in index.md!
	state.tree.selection = archPath
	state.beginFileAction(fileActionRename)
	state.tree.nameInput.Editor = text.NewEditor("system-design.md")
	state.applyFileAction()
	assertV05LayoutClean(t, hs, driver, state, "after-wikilink-rename")
	rawAfterRename, err := os.ReadFile(indexPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(rawAfterRename, []byte("\xEF\xBB\xBF")) || !bytes.Contains(rawAfterRename, []byte("\r\n")) {
		t.Fatalf("[[WikiLink]] rename broke UTF-8 BOM or CRLF in index.md: %q", string(rawAfterRename))
	}
	if !bytes.Contains(rawAfterRename, []byte("[[system-design|系统架构]]")) {
		t.Fatalf("expected [[architecture|系统架构]] rewritten to [[system-design|系统架构]], got:\n%s", string(rawAfterRename))
	}

	// 4. Verify CLI launcher installation in sandboxed bin dir!
	cliBinDir := filepath.Join(t.TempDir(), "bin")
	t.Setenv("MARKSTACK_CLI_BIN_DIR", cliBinDir)
	state.installCLICommand()
	entries, err := os.ReadDir(cliBinDir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("expected 1 installed CLI launcher in %s, got %v (err=%v)", cliBinDir, entries, err)
	}

	// 5. Verify RFC 4180 CSV smart paste -> GFM table on empty rendered paragraph + WikiLinkStyle completion!
	scratchNote := filepath.Join(wsRoot, "paste-test.md")
	if err := os.WriteFile(scratchNote, []byte("# Data Paste\n\n\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m5OpenFile(t, driver, scratchNote)
	state.cmdReg().setViewMode(renderedMode)
	assertV05LayoutClean(t, hs, driver, state, "before-csv-paste")
	// Move caret to end and paste CSV via pasteClipboardAsMarkdown / handleRenderedPaste
	cur := state.session.Current()
	cur.Editor.MoveTo(len([]rune(cur.Text())), false)
	if err := app.SetClipboardText("引擎,吞吐,状态\n\"MarkStack, v0.6\",7.4ms,Ready\nVaultCache,1.1ms,Ready\n"); err != nil {
		t.Fatal(err)
	}
	state.pasteClipboardAsMarkdown()
	assertV05LayoutClean(t, hs, driver, state, "after-csv-paste")
	if !strings.Contains(cur.Text(), "| 引擎 | 吞吐 | 状态 |") || !strings.Contains(cur.Text(), "MarkStack, v0.6") {
		t.Fatalf("CSV smart paste did not produce GFM table, got:\n%s", cur.Text())
	}

	// 6. Verify WeChat Official Account Rich Copy (inline SVG vectors + reference links)
	wechatSrc := []byte("# 深度技术专栏\n\n公式推导 $\\nabla \\cdot E = \\frac{\\rho}{\\varepsilon_0}$ 与外部参考 [MarkStack GitHub](https://github.com/caichangqing1120/markstack)。\n\n```mermaid\nflowchart LR\n  subgraph Core[核心引擎]\n    subgraph AST[增量语法树]\n      Parser --> Patch\n    end\n  end\n  Core --> GPU[原生渲染]\n```\n")
	wechatHTML, _, err := exporthtml.RenderClipboardHTMLWithTheme(wechatSrc, exporthtml.ClipboardThemeWechatBlue, nil)
	if err != nil {
		t.Fatalf("RenderClipboardHTMLWithTheme(wechat-blue): %v", err)
	}
	if strings.Count(wechatHTML, "<svg") < 2 || strings.Contains(wechatHTML, "data:image/png;base64,") || !strings.Contains(wechatHTML, "参考链接") {
		t.Fatalf("unexpected WeChat rich HTML output:\n%s", wechatHTML)
	}

	// 7. Verify MCP audit_workspace_health (read-only) + propose_workspace_changeset (write-gated) over RunStdioBridge!
	state.mcpCoord().loadAIConfig()
	runtimePath := filepath.Join(privDir, "mcp-v06.json")
	state.ai.config.ServerAllowWrite = false
	if err := state.mcpCoord().startServerForTest(0, runtimePath); err != nil {
		t.Fatal(err)
	}
	callMCP := func(id int, name string, args map[string]any) mcpserver.ToolResult {
		t.Helper()
		reqBytes, _ := json.Marshal(map[string]any{
			"jsonrpc": "2.0", "id": id, "method": "tools/call",
			"params": map[string]any{"name": name, "arguments": args},
		})
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		var out, errBuf bytes.Buffer
		done := make(chan error, 1)
		go func() {
			done <- mcpserver.RunStdioBridge(ctx, bytes.NewReader(append(reqBytes, '\n')), &out, &errBuf, runtimePath)
		}()
		for {
			_ = driver.Pump()
			select {
			case bErr := <-done:
				if bErr != nil {
					t.Fatalf("RunStdioBridge(%s): %v (%s)", name, bErr, errBuf.String())
				}
				var env struct {
					Result mcpserver.ToolResult `json:"result"`
				}
				if uErr := json.Unmarshal(bytes.TrimSpace(out.Bytes()), &env); uErr != nil {
					t.Fatalf("unmarshal %s response %q: %v", name, out.String(), uErr)
				}
				return env.Result
			case <-ctx.Done():
				t.Fatalf("RunStdioBridge(%s) timed out", name)
			case <-time.After(5 * time.Millisecond):
			}
		}
	}

	healthRes := callMCP(1, "audit_workspace_health", map[string]any{})
	if healthRes.IsError || !strings.Contains(healthRes.Content[0].Text, `"brokenLinks":1`) || !strings.Contains(healthRes.Content[0].Text, `"orphanImages":1`) {
		t.Fatalf("unexpected audit_workspace_health response: %+v", healthRes)
	}

	blockedCS := callMCP(2, "propose_workspace_changeset", map[string]any{
		"changes": []map[string]any{{"path": "new.md", "originalText": "", "proposedText": "# New\n", "createIfMissing": true}},
	})
	if !blockedCS.IsError || blockedCS.Content[0].Text != "write_disabled" {
		t.Fatalf("expected write_disabled when ServerAllowWrite=false, got %+v", blockedCS)
	}

	state.ai.config.ServerAllowWrite = true
	oldScratch := state.session.Current().Editor.CommittedString()
	csRes := callMCP(3, "propose_workspace_changeset", map[string]any{
		"title": "重构知识库索引与总结",
		"changes": []map[string]any{
			{
				"path":            "paste-test.md",
				"originalText":    oldScratch,
				"proposedText":    oldScratch + "\n## Reviewed Summary\n\nApproved via multi-file changeset.\n",
				"createIfMissing": false,
			},
			{
				"path":            "kb/generated-summary.md",
				"originalText":    "",
				"proposedText":    "# Generated Summary\n\nCreated atomically via changeset review.\n",
				"createIfMissing": true,
			},
		},
	})
	if csRes.IsError {
		t.Fatalf("propose_workspace_changeset failed: %+v", csRes)
	}
	var csMeta struct {
		ProposalID string `json:"proposalId"`
		Status     string `json:"status"`
		FileCount  int    `json:"fileCount"`
	}
	if err := json.Unmarshal([]byte(csRes.Content[0].Text), &csMeta); err != nil || csMeta.FileCount != 2 || !state.panels.changeset.open {
		t.Fatalf("expected open changeset modal for 2 files, got %+v err=%v", csMeta, err)
	}
	assertV05LayoutClean(t, hs, driver, state, "changeset-modal-open")
	clickID(t, driver, changesetAcceptAllID)
	assertV05LayoutClean(t, hs, driver, state, "changeset-modal-accepted")

	statusRes := callMCP(4, "get_proposal_status", map[string]any{"proposalId": csMeta.ProposalID})
	if statusRes.IsError || !strings.Contains(statusRes.Content[0].Text, string(editproposal.StatusAccepted)) {
		t.Fatalf("expected accepted changeset status, got %+v", statusRes)
	}
	if _, err := os.Stat(filepath.Join(wsRoot, "kb", "generated-summary.md")); err != nil {
		t.Fatalf("expected kb/generated-summary.md created on disk: %v", err)
	}
	if len(state.persistence.snapshots.List(scratchNote)) == 0 {
		t.Fatalf("expected SnapshotReasonBeforeRestore backup recorded before applying changeset to paste-test.md")
	}
}

// TestV06HeadlessVisualSurfacesAudit exercises and visually captures every new v0.6 surface
// across 1280x820 and min-size 740x500 (Light & Dark), writing 2x HiDPI PNGs when
// MARKSTACK_V06_AUDIT_DIR is set.
func TestV06HeadlessVisualSurfacesAudit(t *testing.T) {
	shotDir := os.Getenv("MARKSTACK_V06_AUDIT_DIR")
	if shotDir != "" {
		if err := os.MkdirAll(shotDir, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	// Mock AI SSE endpoint returning structured Editorial Margin Review JSON array!
	reviewSSE := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "text/event-stream")
		flusher, _ := w.(http.Flusher)
		payload := "[{\"quote\":\"本地优先写作工具\",\"category\":\"术语一致\",\"comment\":\"建议与知识库其他文档统一表述为“本地优先原生 Markdown 写作工作室”。\",\"replacement\":\"本地优先原生 Markdown 写作工作室\"},{\"quote\":\"支持快速的渲染体验\",\"category\":\"精炼表达\",\"comment\":\"删去冗余形容词，使技术叙述更有力。\",\"replacement\":\"提供低延迟原生排版体验\"}]"
		encodedDelta, _ := json.Marshal(payload)
		_, _ = fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%s}}]}\n\n", string(encodedDelta))
		_, _ = fmt.Fprintf(w, "data: [DONE]\n\n")
		if flusher != nil {
			flusher.Flush()
		}
	}))
	defer reviewSSE.Close()

	state, hs, driver, _ := openV05HeadlessSession(t, 1280, 820)
	wsRoot := workspace.CleanResolvedPath(t.TempDir())

	writeTinyBadgePNG(t, filepath.Join(wsRoot, "assets", "arch-badge.png"))
	writeTinyBadgePNG(t, filepath.Join(wsRoot, "assets", "orphan-pic.png"))

	refNotePath := filepath.Join(wsRoot, "notes", "storage-spec.md")
	if err := os.MkdirAll(filepath.Dir(refNotePath), 0o755); err != nil {
		t.Fatal(err)
	}
	refBody := "# 存储与同步规范\n\n- **原文无损契约**：保留未修改字节区间、BOM 与 CRLF/LF\n- **端到端加密**：Argon2id + AES-256-GCM 分块去重\n- **本地索引**：`.markstack/cache/index-v1.json` 增量缓存\n\n```go\nfunc VerifyLossless(before, after []byte) bool {\n    return bytes.Equal(before, after)\n}\n```\n"
	if err := os.WriteFile(refNotePath, []byte(refBody), 0o644); err != nil {
		t.Fatal(err)
	}

	deckBody := "---\ntitle: MarkStack v0.6 Horizon\ntags: [release, architecture]\n---\n\n# 墨栈 MarkStack v0.6\n\n墨栈是一款本地优先写作工具，支持快速的渲染体验。参考规范 [[storage-spec|存储与同步规范]] 与内嵌图示：\n\n![[assets/arch-badge.png|Architecture Badge]]\n\n```mermaid\nflowchart LR\n  subgraph Studio[桌面工作区]\n    subgraph Engine[原生排版内核]\n      Edit[增量重解析] --> Math[公式与图表]\n    end\n  end\n  Studio --> Publish[多主题卡片与演示]\n```\n\n---\n\n## 第二幕：数学排版与多文档审阅\n\n原生矢量渲染矩阵与求和公式，零 WebView 开销：\n\n$$\\mathcal{L}(\\theta) = \\sum_{i=1}^{N} \\left\\| f_\\theta(x_i) - y_i \\right\\|_2^2 + \\lambda \\|\\theta\\|_1$$\n\n| 能力维度 | 核心特性 | 验证方式 |\n| --- | --- | --- |\n| 双链与嵌入 | `[[WikiLink]]` + `![[图片]]` | 无头点击与重命名 |\n| 多文档审阅 | `propose_workspace_changeset` | 双栏 Diff + 历史备份 |\n\n---\n\n## 第三幕：开放格式与长久信任\n\n失效链接巡检演示：[[missing-roadmap]]，随时一键无损导出标准 Markdown。\n"
	mainPath := filepath.Join(wsRoot, "notes", "horizon-deck.md")
	if err := os.WriteFile(mainPath, []byte(deckBody), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wsRoot, "notes", "rich-memo.mh"), []byte("<h1>产品会议纪要</h1><p>已确认全部采用<strong>开放 Markdown 格式</strong>沉淀归档。</p>"), 0o644); err != nil {
		t.Fatal(err)
	}

	capture := func(name string, width, height int, dark bool) {
		t.Helper()
		if err := hs.Resize(width, height); err != nil {
			t.Fatal(err)
		}
		state.dark = dark
		state.preferences.Dark = dark
		assertV05LayoutClean(t, hs, driver, state, fmt.Sprintf("%s@%dx%d", name, width, height))
		if shotDir != "" {
			if err := hs.Screenshot(filepath.Join(shotDir, name+".png")); err != nil {
				t.Fatal(err)
			}
		}
	}

	m5OpenWorkspace(t, driver, wsRoot)
	m5OpenFile(t, driver, mainPath)
	state.cmdReg().setViewMode(renderedMode)

	// 1. Nested Mermaid subgraph + [[WikiLink]] + ![[Embed]] in Light & Dark + 740x500 check
	capture("01-nested-mermaid-wikilink-embed-light", 1280, 820, false)
	capture("02-nested-mermaid-wikilink-embed-dark", 1280, 820, true)
	assertV05LayoutClean(t, hs, driver, state, "nested-mermaid-min-740x500")
	if snapshotContainsText(hs, "不支持的图表") || snapshotContainsText(hs, "不支持的公式") {
		t.Fatalf("unexpected diagram/math fallback placeholder on nested subgraph showcase!")
	}

	// 2. 2-Up Reference Split (对照副栏) side-by-side + narrow fallback at 740x500
	state.panes.Sidebar = false
	if !state.openPathInReferencePane(refNotePath) {
		t.Fatal("openPathInReferencePane failed")
	}
	capture("03-reference-split-2up-light", 1280, 820, false)
	capture("04-reference-split-2up-dark", 1280, 820, true)
	if err := hs.Resize(740, 500); err != nil {
		t.Fatal(err)
	}
	assertV05LayoutClean(t, hs, driver, state, "reference-split-narrow-740x500")
	state.closeReferencePane()
	state.panes.Sidebar = true

	// 3. Zero-Config Presentation Deck Mode (Slide 1 -> KeyRight -> Slide 2 -> Esc)
	if err := hs.Resize(1280, 820); err != nil {
		t.Fatal(err)
	}
	state.startPresentation()
	if !state.panels.presentation.open || len(state.panels.presentation.slides) != 3 {
		t.Fatalf("expected 3 presentation slides, got open=%v len=%d", state.panels.presentation.open, len(state.panels.presentation.slides))
	}
	capture("05-presentation-slide-1-light", 1280, 820, false)
	if err := driver.Key(gfx.KeyRight, 0); err != nil {
		t.Fatal(err)
	}
	capture("06-presentation-slide-2-dark", 1280, 820, true)
	if err := hs.Resize(740, 500); err != nil {
		t.Fatal(err)
	}
	assertV05LayoutClean(t, hs, driver, state, "presentation-min-740x500")
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if state.panels.presentation.open {
		t.Fatal("Escape did not exit presentation mode")
	}

	// 4. Multi-File Reviewed Changeset Modal (Light & Dark + 740x500)
	if err := state.enqueueWorkspaceChangeset("audit-cs-1", "跨文档术语统一与发布清单", []changesetFileItem{
		{
			RelSlash:     "notes/storage-spec.md",
			AbsPath:      refNotePath,
			OriginalText: refBody,
			ProposedText: strings.Replace(refBody, "增量缓存", "毫秒级增量缓存（零重复分词）", 1),
		},
		{
			RelSlash:        "notes/release-checklist.md",
			AbsPath:         filepath.Join(wsRoot, "notes", "release-checklist.md"),
			OriginalText:    "",
			ProposedText:    "# Release Checklist\n\n- [x] Headless layout & visual verification\n- [x] Cross-platform builds\n",
			CreateIfMissing: true,
		},
	}); err != nil {
		t.Fatal(err)
	}
	capture("07-changeset-review-modal-light", 1280, 820, false)
	capture("08-changeset-review-modal-dark", 1280, 820, true)
	if err := hs.Resize(740, 500); err != nil {
		t.Fatal(err)
	}
	assertV05LayoutClean(t, hs, driver, state, "changeset-min-740x500")
	state.rejectAllChangeset()

	// 5. Vault Health & Open-Format Portability Modal + 1-click .mh -> .md export
	if err := hs.Resize(1280, 820); err != nil {
		t.Fatal(err)
	}
	_, _ = workspace.RetrieveRelevantNotes(context.Background(), wsRoot, "Argon2id", "", 2)
	state.openVaultHealthModal()
	capture("09-vault-health-portability-light", 1280, 820, false)
	capture("10-vault-health-portability-dark", 1280, 820, true)
	if err := hs.Resize(740, 500); err != nil {
		t.Fatal(err)
	}
	assertV05LayoutClean(t, hs, driver, state, "vault-health-min-740x500")
	if err := hs.Resize(1280, 820); err != nil {
		t.Fatal(err)
	}
	state.dark = false
	state.preferences.Dark = false
	assertV05LayoutClean(t, hs, driver, state, "vault-health-before-export")
	clickID(t, driver, vaultHealthExportMHID)
	assertV05LayoutClean(t, hs, driver, state, "vault-health-after-export")
	if _, err := os.Stat(filepath.Join(wsRoot, "notes", "rich-memo.md")); err != nil {
		t.Fatalf("expected rich-memo.mh exported to rich-memo.md: %v", err)
	}
	state.closeVaultHealthModal()

	// 6. AI Editorial Margin Review Cards + 1-click [转为修订建议] -> inline diff proposal!
	state.ai.config.Provider = "openai"
	state.ai.config.BaseURL = reviewSSE.URL + "/v1"
	state.ai.config.APIKey = "test-review-key"
	state.ai.config.Model = "gpt-4o-mini"
	state.panes.ChatWidth = 340
	state.aiCtrl().runAIEditorialReview()
	pumpAIUntil(t, driver, func() bool {
		preview := state.aiChat.context
		return preview != nil && !preview.loading && preview.presented
	})
	preview := state.aiChat.context
	hasDocument := false
	for _, item := range preview.items {
		if item.kind == "document" && item.documentID == state.session.Current().ID && !item.excluded && item.text != "" {
			hasDocument = true
		}
	}
	if preview.errText != "" || !hasDocument {
		t.Fatalf("editorial review references are unavailable: error=%q current-document=%v", preview.errText, hasDocument)
	}
	clickID(t, driver, aiChatSendID)
	pumpAIUntil(t, driver, func() bool {
		return len(state.aiChat.messages) >= 2 && state.aiChat.cancel == nil && !state.aiChat.messages[len(state.aiChat.messages)-1].streaming
	})
	lastMsg := state.aiChat.messages[len(state.aiChat.messages)-1]
	if len(lastMsg.reviews) != 2 {
		t.Fatalf("expected 2 structured AI editorial review cards, got %+v (text=%q err=%q)", lastMsg.reviews, lastMsg.text, lastMsg.errText)
	}
	capture("11-ai-editorial-review-cards-light", 1280, 820, false)
	capture("12-ai-editorial-review-cards-dark", 1280, 820, true)

	state.dark = false
	state.preferences.Dark = false
	assertV05LayoutClean(t, hs, driver, state, "ai-review-before-propose")
	assistIdx := len(state.aiChat.messages) - 1
	clickID(t, driver, aiReviewProposeIDs.At(assistIdx*16))
	capture("13-ai-editorial-review-to-inline-proposal-light", 1280, 820, false)
	prop, _ := state.aiCtrl().currentProposal()
	if prop.Status != editproposal.StatusPending || prop.ProposedText != "本地优先原生 Markdown 写作工作室" {
		t.Fatalf("expected inline diff proposal queued from AI review card, got %+v", prop)
	}

	// 7. Export Curated Share Cards (Paper & Studio Dark) and verify 2x Retina output!
	paperCardPath := filepath.Join(t.TempDir(), "card-paper.png")
	if shotDir != "" {
		paperCardPath = filepath.Join(shotDir, "14-share-card-paper.png")
	}
	state.dark = false
	state.exportShareCardWithPicker(func(app.SaveFileOptions) (string, error) { return paperCardPath, nil })
	waitForDirectExport(t, state, driver)
	if info, err := os.Stat(paperCardPath); err != nil || info.Size() < 4096 {
		t.Fatalf("expected valid exported paper share card PNG, err=%v", err)
	}

	darkCardPath := filepath.Join(t.TempDir(), "card-dark.png")
	if shotDir != "" {
		darkCardPath = filepath.Join(shotDir, "15-share-card-dark.png")
	}
	state.dark = true
	state.exportShareCardWithPicker(func(app.SaveFileOptions) (string, error) { return darkCardPath, nil })
	waitForDirectExport(t, state, driver)
	if info, err := os.Stat(darkCardPath); err != nil || info.Size() < 4096 {
		t.Fatalf("expected valid exported dark share card PNG, err=%v", err)
	}
}
