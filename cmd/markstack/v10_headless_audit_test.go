package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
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
	"github.com/vivaui/viva/ui"

	"markstack/internal/aiclient"
	"markstack/internal/aicontext"
	"markstack/internal/editproposal"
	"markstack/internal/exporthtml"
	"markstack/internal/markdownedit"
	"markstack/internal/markdownsyntax"
	"markstack/internal/portablemode"
	"markstack/internal/updater"
	"markstack/internal/workspace"
)

// TestV10HeadlessEnginesAndWorkflows verifies all Post-v0.6 engines & workflows end-to-end
// inside a live headless.Open session:
//   - Portable mode (portable-data/) directory resolution
//   - Section Transclusion ![[note#Section]] in Read Mode & HTML export without mutating source bytes
//   - Direct .csv open -> GFM Markdown table + ColumnSortAsc/Desc + SUM/AVG summary rows
//   - Extract Section to Note refactoring + lossless link replacement
//   - Workspace-wide #tag rename -> two-pane Changeset Modal diff -> atomic disk write + backup
//   - Hybrid BM25 + 128-d Semantic Vector retrieval (.markstack/cache/vectors-v1.json)
//   - Workspace Custom AI Skills (.markstack/prompts/*.md) + Custom Theme Packs (.markstack/themes/*.json)
//   - Multi-window process launcher tear-off
func TestV10HeadlessEnginesAndWorkflows(t *testing.T) {
	// 1. Portable mode resolution check
	fakeBinDir := t.TempDir()
	fakePortable := filepath.Join(fakeBinDir, "portable-data")
	if err := os.MkdirAll(fakePortable, 0o755); err != nil {
		t.Fatal(err)
	}
	resolvedPortable, okPortable := portablemode.ResolveDataDir(filepath.Join(fakeBinDir, "markstack"))
	if !okPortable || resolvedPortable != fakePortable {
		t.Fatalf("resolvePortableDataDir = (%q, %v), want (%q, true)", resolvedPortable, okPortable, fakePortable)
	}

	// Mock AI SSE endpoint for custom workspace prompt skill
	promptSSE := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if !bytes.Contains(body, []byte("MS_SKILL_MARKER")) {
			http.Error(w, "missing custom prompt marker", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":\"# 润色后标题\\n\\n精炼后的技术说明。\\n\"}}]}\n\n")
		_, _ = fmt.Fprintf(w, "data: [DONE]\n\n")
	}))
	defer promptSSE.Close()

	state, hs, driver, _ := openV05HeadlessSession(t, 1280, 820)
	wsRoot := workspace.CleanResolvedPath(t.TempDir())

	// Seed notes, .bib, .csv, .markstack/prompts, .markstack/themes
	sysSpec := "---\ntags: [draft, architecture]\n---\n\n# 系统架构总览\n\n导语说明。\n\n## 核心数据流\n\n输入事件经增量解析器直达 GPU 矢量场景树。\n\n## 附录说明\n\n其他参考。\n"
	if err := os.WriteFile(filepath.Join(wsRoot, "system-design.md"), []byte(sysSpec), 0o644); err != nil {
		t.Fatal(err)
	}
	crashNote := "\xef\xbb\xbf---\r\ntags:\r\n  - draft\r\n---\r\n# Write-Ahead Journal\r\n\r\nCrash recovery snapshot durability on power loss #draft.\r\n"
	crashPath := filepath.Join(wsRoot, "wal-journal.md")
	if err := os.WriteFile(crashPath, []byte(crashNote), 0o644); err != nil {
		t.Fatal(err)
	}
	hubRaw := "# 架构白皮书\n\n内联引用核心章节：\n\n![[system-design#核心数据流]]\n\n## 待独立拆分章节\n\n本段内容将被无损拆分为独立笔记文件。\n"
	hubPath := filepath.Join(wsRoot, "hub.md")
	if err := os.WriteFile(hubPath, []byte(hubRaw), 0o644); err != nil {
		t.Fatal(err)
	}
	csvPath := filepath.Join(wsRoot, "benchmarks.csv")
	csvRaw := "引擎,帧率,内存MB\nWebView,58,420\nMarkStack,120,38\nLegacy,45,310\n"
	if err := os.WriteFile(csvPath, []byte(csvRaw), 0o644); err != nil {
		t.Fatal(err)
	}

	// Custom prompt & custom theme
	if err := os.MkdirAll(filepath.Join(wsRoot, ".markstack", "prompts"), 0o755); err != nil {
		t.Fatal(err)
	}
	promptFile := "---\nname: 技术规格润色\nmode: proposal\n---\nMS_SKILL_MARKER 请润色以下内容：{{title}}\n"
	if err := os.WriteFile(filepath.Join(wsRoot, ".markstack", "prompts", "polish.md"), []byte(promptFile), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(wsRoot, ".markstack", "themes"), 0o755); err != nil {
		t.Fatal(err)
	}
	themeJSON := `{
  "name": "琥珀书房",
  "light": {"paper": "#fbf6ec", "ink": "#2d241b", "muted": "#6e5d4f", "accent": "#b45309", "border": "#dfd3be", "code": "#f3ead8"},
  "dark":  {"paper": "#1e1a16", "ink": "#f3e9dc", "muted": "#b09e8c", "accent": "#f59e0b", "border": "#3b3229", "code": "#29231d"}
}`
	if err := os.WriteFile(filepath.Join(wsRoot, ".markstack", "themes", "amber.json"), []byte(themeJSON), 0o644); err != nil {
		t.Fatal(err)
	}

	state.preferences.Labs.Graph = true
	state.preferences.Labs.FocusTimer = true
	state.preferences.Labs.CSVGrid = true
	m5OpenWorkspace(t, driver, wsRoot)
	m5OpenFile(t, driver, hubPath)

	// 2. Verify Section Transclusion in Read Mode + HTML export without touching hub.md bytes!
	state.cmdReg().setViewMode(readMode)
	assertV05LayoutClean(t, hs, driver, state, "transclusion-readmode")
	if !snapshotContainsText(hs, "输入事件经增量解析器直达 GPU 矢量场景树") {
		t.Fatal("expected ![[system-design#核心数据流]] expanded in readMode")
	}
	diskHubAfterRead, _ := os.ReadFile(hubPath)
	if string(diskHubAfterRead) != hubRaw {
		t.Fatal("transclusion rendering must never mutate underlying .md file on disk")
	}
	exportedHTML, err := exporthtml.RenderMarkdownWithOptions(state.session.ExpandDocumentBytesForExport(state.session.Current(), []byte(hubRaw)), nil, exporthtml.Options{})
	if err != nil || !bytes.Contains(exportedHTML, []byte("输入事件经增量解析器直达 GPU 矢量场景树")) {
		t.Fatalf("expected HTML export to include transcluded section, err=%v", err)
	}

	// 3. Extract Section to Note refactoring
	state.cmdReg().setViewMode(editMode)
	cur := state.session.Current()
	idxSplit := strings.Index(cur.Text(), "## 待独立拆分章节")
	cur.Editor.MoveTo(markdownsyntax.ByteOffsetToRune(cur.Text(), idxSplit+4), false)
	state.extractCurrentSectionToNote()
	assertV05LayoutClean(t, hs, driver, state, "after-extract-section")
	extractedPath := filepath.Join(wsRoot, "待独立拆分章节.md")
	extractedBytes, err := os.ReadFile(extractedPath)
	if err != nil || !strings.Contains(string(extractedBytes), "本段内容将被无损拆分为独立笔记文件") {
		t.Fatalf("expected extracted note written to %s, err=%v", extractedPath, err)
	}
	if !strings.Contains(cur.Text(), "待独立拆分章节.md") && !strings.Contains(cur.Text(), "[[待独立拆分章节]]") {
		t.Fatalf("expected active document section replaced by link, got:\n%s", cur.Text())
	}
	state.saveActive(false)

	// 4. Direct .csv open -> banner 1-click [转为表格视图编辑] -> GFM Markdown table + ColumnSortDesc + SUM row!
	if !state.openFile(csvPath) {
		t.Fatal("openFile(.csv) failed")
	}
	assertV05LayoutClean(t, hs, driver, state, "csv-plain-with-table-banner")
	clickID(t, driver, csvOpenTableViewBtnID)
	assertV05LayoutClean(t, hs, driver, state, "csv-opened-as-table")
	clickID(t, driver, renderedTableCells.At(4)) // row 1, col 1 (帧率)
	applyTableAction(state, markdownedit.ColumnSortDesc, false)
	applyTableAction(state, markdownedit.TableAppendSumRow, false)
	tableText := state.session.Current().Text()
	if !strings.Contains(tableText, "合计,223,768") {
		t.Fatalf("expected sorted table with SUM row, got:\n%s", tableText)
	}
	// Verify MarkStack (120) sorted above WebView (58) and Legacy (45)
	posMS := strings.Index(tableText, "MarkStack")
	posWV := strings.Index(tableText, "WebView")
	posLG := strings.Index(tableText, "Legacy")
	if !(posMS > 0 && posWV > posMS && posLG > posWV) {
		t.Fatalf("expected descending numeric sort order MarkStack -> WebView -> Legacy, got:\n%s", tableText)
	}
	if err := state.session.Save(state.session.Active, ""); err != nil {
		t.Fatal(err)
	}

	// 5. Workspace-wide #tag rename -> Changeset Modal review -> Accept All!
	state.applyTagRenameToChangeset("draft", "released")
	assertV05LayoutClean(t, hs, driver, state, "tag-rename-changeset-modal")
	if !state.panels.changeset.open || len(state.panels.changeset.items) != 2 {
		t.Fatalf("expected 2 files in tag rename changeset modal, got open=%v len=%d", state.panels.changeset.open, len(state.panels.changeset.items))
	}
	state.acceptAllChangeset()
	assertV05LayoutClean(t, hs, driver, state, "after-tag-rename-accept")
	updatedWAL, err := os.ReadFile(crashPath)
	if err != nil || !bytes.HasPrefix(updatedWAL, []byte("\xef\xbb\xbf")) || !bytes.Contains(updatedWAL, []byte("\r\n")) ||
		!bytes.Contains(updatedWAL, []byte("- released\r\n")) || !bytes.Contains(updatedWAL, []byte("#released.")) {
		t.Fatalf("tag rename failed to preserve BOM/CRLF or update tags:\n%q", string(updatedWAL))
	}

	// 6. Hybrid BM25 + Real Neural Embedding HTTP Provider search
	embedSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Input []string `json:"input"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		vecs := make([][]float32, len(req.Input))
		for i, txt := range req.Input {
			low := strings.ToLower(txt)
			if strings.Contains(low, "crash") || strings.Contains(low, "崩溃") || strings.Contains(low, "断电") {
				vecs[i] = []float32{0.96, 0.18, 0.05, 0.02}
			} else {
				vecs[i] = []float32{0.04, 0.92, 0.22, 0.08}
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"embeddings": vecs})
	}))
	defer embedSrv.Close()
	workspace.SetEmbeddingProvider(func(ctx context.Context, texts []string) (string, [][]float32, error) {
		vecs, eErr := aiclient.EmbedTexts(ctx, aiclient.EmbeddingConfig{Provider: "ollama", Endpoint: embedSrv.URL + "/api/embed", Model: "bge-m3"}, texts)
		return "bge-m3", vecs, eErr
	})
	defer workspace.SetEmbeddingProvider(nil)
	hybridHits, err := workspace.HybridRetrieveRelevantNotes(context.Background(), wsRoot, "断电崩溃恢复快照", "", 2)
	if err != nil || len(hybridHits) == 0 || hybridHits[0].Relative != "wal-journal.md" {
		t.Fatalf("expected wal-journal.md ranked #1 via hybrid vector RRF, got %+v err=%v", hybridHits, err)
	}

	// 7. Custom Theme Pack (.markstack/themes/amber.json) + Custom AI Skill (.markstack/prompts/polish.md)
	themes := state.chrome.workspaceThemes(state.session.Root, state.settingsStore)
	if len(themes) != 1 || themes[0].Key != "custom:amber" {
		t.Fatalf("expected custom:amber theme pack, got %+v", themes)
	}
	nextPrefs := state.preferences
	nextPrefs.ReadingTheme = "custom:amber"
	state.changeSettings(nextPrefs)
	appLight := state.markdownAppearance(colors{})
	if appLight.palette.background != ui.RGB(0xfb, 0xf6, 0xec) {
		t.Fatalf("custom theme paper color not applied: %+v", appLight.palette.background)
	}

	m5OpenFile(t, driver, hubPath)
	state.ai.config.Provider = "openai"
	state.ai.config.BaseURL = promptSSE.URL + "/v1"
	state.ai.config.APIKey = "test-skill-key"
	state.ai.config.Model = "gpt-4o-mini"
	prompts := aicontext.LoadWorkspacePrompts(state.session.Root)
	if len(prompts) != 1 || prompts[0].Name != "技术规格润色" {
		t.Fatalf("expected custom workspace prompt, got %+v", prompts)
	}
	state.runWorkspacePrompt(prompts[0])
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		_ = driver.Pump()
		if p, rev := state.aiCtrl().currentProposal(); rev != nil && p.Status == editproposal.StatusPending {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	prop, revProp := state.aiCtrl().currentProposal()
	if revProp == nil || !strings.Contains(prop.ProposedText, "润色后标题") {
		t.Fatalf("expected pending proposal from custom workspace prompt, got %+v", prop)
	}
	state.aiCtrl().finishEditProposal(prop, editproposal.StatusRejected)

	// 8. Multi-window process tear-off
	var spawnedExe string
	var spawnedArgs []string
	state.runtime.spawnWindowProcess = func(exe string, args []string) error {
		spawnedExe = exe
		spawnedArgs = append([]string(nil), args...)
		return nil
	}
	state.openActiveTabInNewWindow()
	if spawnedExe == "" || len(spawnedArgs) != 1 || workspace.CleanResolvedPath(spawnedArgs[0]) != workspace.CleanResolvedPath(hubPath) {
		t.Fatalf("unexpected multi-window spawn: exe=%q args=%v want=%q", spawnedExe, spawnedArgs, hubPath)
	}
}

// TestV10HeadlessVisualSurfacesAudit exercises and visually captures every new Post-v0.6 UI surface
// across 1280x820 and 740x500 (Light & Dark), writing 2x HiDPI PNG screenshots when
// MARKSTACK_V10_AUDIT_DIR is set.
func TestV10HeadlessVisualSurfacesAudit(t *testing.T) {
	shotDir := os.Getenv("MARKSTACK_V10_AUDIT_DIR")
	if shotDir != "" {
		if err := os.MkdirAll(shotDir, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	state, hs, driver, _ := openV05HeadlessSession(t, 1280, 820)
	wsRoot := workspace.CleanResolvedPath(t.TempDir())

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

	// Seed rich interconnected knowledge vault + SUMMARY.md + refs.bib
	notes := map[string]string{
		"SUMMARY.md": "# 墨栈架构全书\n- [第一章：核心引擎](01-engine.md)\n- [第二章：知识网络](02-graph.md)\n",
		"refs.bib": `@book{knuth1984,
  title = {The TeXbook},
  author = {Donald E. Knuth},
  publisher = {Addison-Wesley},
  year = {1984}
}
`,
		"01-engine.md":   "---\ntags: [engine, gpu]\n---\n\n# 第一章：核心引擎\n\n排版算法致敬经典文献 [@knuth1984]，并与 [[02-graph|知识网络]] 深度协同[^1]。\n\n## 渲染管线参数\n\n核心公式：$E = mc^2 + \\alpha_0$。\n\n```go\nfunc RenderScene() bool { return true }\n```\n\n[^1]: 脚注预览：零 WebView 原生矢量合成管线，内存常驻低于 40MB。\n",
		"02-graph.md":    "---\ntags: [graph, gpu]\n---\n\n# 第二章：知识网络\n\n双向链接回指 [[01-engine]] 与 [[03-publish]]。\n\n![[01-engine#渲染管线参数]]\n",
		"03-publish.md":  "---\ntags: [publish]\n---\n\n# 第三章：多章出版\n\n关联 [[01-engine]]。\n",
		"04-orphan.md":   "# 独立随笔\n\n尚未建立双链的孤立灵感笔记。\n",
		"05-diagrams.md": "# 全家族 Mermaid 技术图表总览\n\n```mermaid\nmindmap\n  root((墨栈 v1.0))\n    知识网络\n      局部图谱\n      悬停预览\n    技术出版\n      甘特排期\n      多章合订\n```\n\n```mermaid\ngantt\n  title 旗舰研发里程碑\n  dateFormat YYYY-MM-DD\n  section 核心交付\n  更新体验与图谱 :done, m1, 2026-01-01, 5d\n  图表与多章成书 :active, m2, after m1, 5d\n  全量无头验收 :crit, m3, after m2, 3d\n```\n\n```mermaid\nstateDiagram-v2\n  [*] --> 编辑态\n  编辑态 --> 审阅态 : 生成提案\n  审阅态 --> 已落盘 : 确认采纳\n```\n",
		"06-typolint.md": "# 中英排版精修演示\n\n在Go1.26中使用Viva渲染桌面UI,响应速度极快!这是的的一个 the the 真实示例。\n",
	}
	for rel, content := range notes {
		full := filepath.Join(wsRoot, filepath.FromSlash(rel))
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	state.preferences.Labs.Graph = true
	state.preferences.Labs.FocusTimer = true
	m5OpenWorkspace(t, driver, wsRoot)
	m5OpenFile(t, driver, filepath.Join(wsRoot, "01-engine.md"))
	state.cmdReg().setViewMode(renderedMode)

	// 1. Updater "更新已准备好" Modal + Settings "关于与更新": MUST show release notes & delta size ONLY (NO 全量包!)
	releaseNotes := "• 新增交互式全库/局部知识图谱与 Cmd+悬停即时预览\n• 新增 Mermaid 思维导图、甘特图与表格智能排序/求和\n• 新增多章合订 PDF/DOCX 成书导出与中英排版精修\n• 精简增量更新体积徽章展示"
	state.openSettingsSection(settingsAbout)
	state.updates.Phase = updateReady
	state.updates.Offer = &updater.Offer{
		Version:   "1.0.0",
		PatchSize: 1258291,  // 1.2 MiB
		FullSize:  16357785, // 15.6 MiB — MUST NOT be shown!
		Notes:     releaseNotes,
		NotesURL:  "https://github.com/caichangqing1120/markstack/releases/tag/v1.0.0",
	}
	state.updates.Prepared = &updater.Prepared{}
	capture("01-settings-about-release-notes-delta-only-light", 1280, 820, false)
	if snapshotContainsText(hs, "全量包") || snapshotContainsText(hs, "15.6 MiB") {
		t.Fatal("About update card must NOT display full package size!")
	}
	if !snapshotContainsText(hs, "增量补丁 1.2 MiB") || !snapshotContainsText(hs, "新增交互式全库/局部知识图谱") {
		t.Fatal("About update card missing delta size badge or release notes preview!")
	}

	state.updates.Prompt = true
	capture("02-update-ready-modal-with-notes-light", 1280, 820, false)
	capture("03-update-ready-modal-with-notes-dark", 1280, 820, true)
	if snapshotContainsText(hs, "全量包") || snapshotContainsText(hs, "15.6 MiB") {
		t.Fatal("Update Ready modal must NOT display full package size!")
	}
	if !snapshotContainsText(hs, "本次更新内容") || !snapshotContainsText(hs, "增量补丁 1.2 MiB") {
		t.Fatal("Update Ready modal missing release notes box or delta pill!")
	}
	assertV05LayoutClean(t, hs, driver, state, "update-ready-modal-740x500")
	state.updates.dismissUpdatePrompt()
	state.dismissSettings()

	// 2. Local Graph in Right Backlinks Pane + Global Vault Knowledge Graph Modal
	state.dark = false
	state.preferences.Dark = false
	state.panes.Outline = true
	state.aiCtrl().selectRightPane("backlinks")
	state.panels.vaultGraph.localMode = true
	capture("04-local-graph-right-pane-light", 1280, 820, false)

	state.openVaultGraphModal()
	state.panels.vaultGraph.includeTags = true
	state.rebuildGlobalGraph()
	capture("05-global-vault-graph-modal-light", 1280, 820, false)
	capture("06-global-vault-graph-modal-dark", 1280, 820, true)
	if err := hs.Resize(740, 500); err != nil {
		t.Fatal(err)
	}
	assertV05LayoutClean(t, hs, driver, state, "global-vault-graph-740x500")
	state.closeVaultGraphModal()

	// 3. Hover Page Preview Card (Cmd+Hover on [[02-graph]] and [^1] footnote)
	if err := hs.Resize(1280, 820); err != nil {
		t.Fatal(err)
	}
	state.panes.Outline = false
	state.dark = false
	state.preferences.Dark = false
	if !state.showHoverPreviewForLink(workspace.WikiLinkDestination("01-engine", "渲染管线参数"), ui.Rect{X: 360, Y: 180, Width: 110, Height: 22}) {
		t.Fatal("showHoverPreviewForLink failed for [[01-engine#渲染管线参数]]")
	}
	capture("07-hover-page-preview-card-light", 1280, 820, false)
	state.closeHoverPreview()

	// 4. Full Mermaid Suite Showcase (mindmap + gantt + stateDiagram-v2)
	m5OpenFile(t, driver, filepath.Join(wsRoot, "05-diagrams.md"))
	state.cmdReg().setViewMode(renderedMode)
	capture("08-mermaid-mindmap-gantt-suite-light", 1280, 820, false)
	capture("09-mermaid-mindmap-gantt-suite-dark", 1280, 820, true)
	if snapshotContainsText(hs, "不支持的图表") {
		t.Fatal("Mermaid showcase triggered unsupported diagram fallback!")
	}
	if err := hs.Resize(740, 500); err != nil {
		t.Fatal(err)
	}
	assertV05LayoutClean(t, hs, driver, state, "mermaid-suite-740x500")

	// 5. Multi-Chapter Manuscript Binder Modal + PDF & DOCX Book Compilation (with SUMMARY.md + BibTeX [@knuth1984])
	if err := hs.Resize(1280, 820); err != nil {
		t.Fatal(err)
	}
	state.openManuscriptBinderModal()
	capture("10-manuscript-binder-modal-light", 1280, 820, false)
	capture("11-manuscript-binder-modal-dark", 1280, 820, true)
	if err := hs.Resize(740, 500); err != nil {
		t.Fatal(err)
	}
	assertV05LayoutClean(t, hs, driver, state, "manuscript-binder-740x500")
	if err := hs.Resize(1280, 820); err != nil {
		t.Fatal(err)
	}

	bookPDF := filepath.Join(t.TempDir(), "markstack-book.pdf")
	if err := state.exportManuscriptWithPicker(false, func(app.SaveFileOptions) (string, error) { return bookPDF, nil }); err != nil {
		t.Fatalf("exportManuscriptWithPicker(PDF) failed: %v", err)
	}
	if info, err := os.Stat(bookPDF); err != nil || info.Size() < 1024 {
		t.Fatalf("expected compiled multi-chapter PDF >1KB, err=%v", err)
	}
	bookDOCX := filepath.Join(t.TempDir(), "markstack-book.docx")
	if err := state.exportManuscriptWithPicker(true, func(app.SaveFileOptions) (string, error) { return bookDOCX, nil }); err != nil {
		t.Fatalf("exportManuscriptWithPicker(DOCX) failed: %v", err)
	}
	if info, err := os.Stat(bookDOCX); err != nil || info.Size() < 1024 {
		t.Fatalf("expected compiled multi-chapter DOCX >1KB, err=%v", err)
	}
	state.closeManuscriptBinderModal()

	// 6. Stats Popover with Writing Goal Progress Bar + Quiet 25:00 Focus Countdown Timer
	state.dark = false
	state.preferences.Dark = false
	nextPrefs := state.preferences
	nextPrefs.WritingGoalWords = 500
	state.changeSettings(nextPrefs)
	state.chrome.statsOpen = true
	state.chrome.statsAnchor = ui.Rect{X: 1080, Y: 790, Width: 120, Height: 24}
	capture("12-stats-writing-goal-focus-timer-light", 1280, 820, false)
	if !snapshotContainsText(hs, "专注计时") {
		t.Fatal("stats popover missing quiet focus countdown timer!")
	}
	state.chrome.statsOpen = false

	// 7. Offline Local CJK/Latin Typography Lint -> Inline Review Proposal Card -> Accept!
	// Default TypographyPanguSpace is false (no physical spaces inserted around Latin/digits).
	m5OpenFile(t, driver, filepath.Join(wsRoot, "06-typolint.md"))
	state.cmdReg().setViewMode(renderedMode)
	state.runLocalTypographyLint()
	capture("13-offline-typography-lint-proposal-light", 1280, 820, false)
	prop, rev := state.aiCtrl().currentProposal()
	if rev == nil || prop.Status != editproposal.StatusPending {
		t.Fatalf("expected pending typography lint proposal, got %+v", prop)
	}
	clickID(t, driver, rev.buttonID(proposalReplace))
	assertV05LayoutClean(t, hs, driver, state, "after-typolint-accept")
	if !strings.Contains(state.session.Current().Text(), "在Go1.26中使用Viva渲染桌面UI，响应速度极快！这是的一个 the 真实示例。") {
		t.Fatalf("unexpected text after accepting default typography lint:\n%s", state.session.Current().Text())
	}
	// Explicitly enabling TypographyPanguSpace inserts Pangu spacing on demand.
	panguPrefs := state.preferences
	panguPrefs.TypographyPanguSpace = true
	state.changeSettings(panguPrefs)
	state.runLocalTypographyLint()
	assertV05LayoutClean(t, hs, driver, state, "before-typolint-pangu-accept")
	prop, rev = state.aiCtrl().currentProposal()
	if rev == nil || prop.Status != editproposal.StatusPending {
		t.Fatalf("expected pending typography lint proposal with PanguSpacing=true, got %+v", prop)
	}
	clickID(t, driver, rev.buttonID(proposalReplace))
	if !strings.Contains(state.session.Current().Text(), "在 Go1.26 中使用 Viva 渲染桌面 UI，响应速度极快！这是的一个 the 真实示例。") {
		t.Fatalf("unexpected text after accepting explicit Pangu typography lint:\n%s", state.session.Current().Text())
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
}
