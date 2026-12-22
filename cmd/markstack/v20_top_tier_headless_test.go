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
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"

	"markstack/cmd/markstack/editoradapter"
	"markstack/internal/aiclient"
	"markstack/internal/editproposal"
	"markstack/internal/markdownedit"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

func setEditorAllText(ed *text.Editor, s string) {
	ed.SetSelection(text.Range{Start: 0, End: ed.RuneCount()})
	ed.Insert(s)
}

func snapshotHitRect(hs *headless.Session, id gfx.ID) (ui.Rect, bool) {
	for _, h := range hs.Snapshot().Hits {
		if h.ID == id {
			return h.Bounds, true
		}
	}
	return ui.Rect{}, false
}

func snapshotMaxTextRight(hs *headless.Session, needle string) float32 {
	var maxR float32
	for _, txt := range hs.Snapshot().Texts {
		if strings.Contains(txt.Value, needle) {
			if r := txt.Bounds.X + txt.Bounds.Width; r > maxR {
				maxR = r
			}
		}
	}
	return maxR
}

func block1MaxRight(hs *headless.Session, state *model) float32 {
	row1, ok := snapshotHitRect(hs, renderedRows.At(1))
	if !ok {
		return 0
	}
	var maxR float32
	for _, txt := range hs.Snapshot().Texts {
		if txt.Bounds.Y >= row1.Y-4 && txt.Bounds.Y <= row1.Y+row1.Height+4 {
			if r := txt.Bounds.X + txt.Bounds.Width; r > maxR {
				maxR = r
			}
		}
	}
	return maxR
}

func TestV20TopTierFiveBattlesHeadlessSuite(t *testing.T) {
	shotDir := os.Getenv("MARKSTACK_V20_AUDIT_DIR")
	if shotDir != "" {
		if err := os.MkdirAll(shotDir, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	state, hs, driver, _ := openV05HeadlessSession(t, 1280, 820)
	t.Cleanup(state.shutdownBackground)
	state.preferences.Labs.Graph = true
	state.preferences.Labs.CSVGrid = true
	state.preferences.Labs.FocusTimer = true
	state.preferences.Labs.MCPServer = true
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

	// =========================================================================
	// Seed Workspace: Rich HTML-in-Markdown, Transclusion Target, 610+ Notes, CSV
	// =========================================================================
	archDoc := "# 架构设计方案\n\n导言段落。\n\n## 核心引擎契约\n\n零 WebView 纯原生 GPU 场景树直出，严格守护原文 CRLF 与 UTF-8 字节权威。\n\n## 索引守护进程\n\n常驻内存增量 BM25F 与真实稠密向量融合检索。\n"
	archPath := filepath.Join(wsRoot, "架构设计方案.md")
	if err := os.WriteFile(archPath, []byte(archDoc), 0o644); err != nil {
		t.Fatal(err)
	}

	canvasRaw := strings.Join([]string{
		"---",
		"title: 墨栈单画布旗舰验收",
		"published: false",
		"tags: [flagship, craft]",
		"---",
		"",
		"# 单画布与原生 HTML 深度融合",
		"",
		"支持行内 <mark>重点荧光标记</mark>、立体按键 <kbd>Cmd</kbd> + <kbd>Shift</kbd> + <kbd>P</kbd> 以及 <span style=\"color:#dc2626;background:#fee2e2\">安全语义色板</span> 混排。",
		"",
		"<center>— 零模式割裂 · 纯正 Markdown 落盘 —</center>",
		"",
		"<details>",
		"<summary>展开查看跨平台性能基准明细</summary>",
		"冷启动耗时低于 60ms，10,000 篇笔记增量检索低于 12ms。",
		"</details>",
		"",
		"<table><tr><th>桌面平台</th><th>安装包体积</th><th>常驻内存</th></tr><tr><td>macOS / Windows / Linux</td><td>&lt; 16 MB</td><td>36 MB</td></tr></table>",
		"",
		"![[架构设计方案#核心引擎契约]]",
		"",
	}, "\n")
	canvasPath := filepath.Join(wsRoot, "01-canvas-html.md")
	if err := os.WriteFile(canvasPath, []byte(canvasRaw), 0o644); err != nil {
		t.Fatal(err)
	}

	// Seed 605 additional notes to verify zero 400-note truncation cliff in VaultDaemon
	bulkDir := filepath.Join(wsRoot, "archive")
	if err := os.MkdirAll(bulkDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 605; i++ {
		relName := fmt.Sprintf("note-%04d.md", i)
		body := fmt.Sprintf("# 归档笔记 %04d\n\n关联 [[架构设计方案]] 的压测样本条目 %d。\n", i, i)
		if err := os.WriteFile(filepath.Join(bulkDir, relName), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	// Seed UTF-8 BOM + CRLF CSV file for bidirectional grid editing verification
	csvRaw := "\xef\xbb\xbf子系统,延迟ms,内存MB\r\n排版渲染,4,22\r\n全库索引,1,14\r\n图谱物理,2,18\r\n"
	csvPath := filepath.Join(wsRoot, "metrics.csv")
	if err := os.WriteFile(csvPath, []byte(csvRaw), 0o644); err != nil {
		t.Fatal(err)
	}

	m5OpenWorkspace(t, driver, wsRoot)
	m5OpenFile(t, driver, canvasPath)
	state.cmdReg().setViewMode(renderedMode)

	// =========================================================================
	// BATTLE 1: Single-Canvas Switcher, HTML-in-Markdown, Live Transclusion,
	//           Visual Front Matter Properties & In-Place Block Source Drawer
	// =========================================================================
	assertV05LayoutClean(t, hs, driver, state, "battle1-initial")
	if m3HasHit(driver, splitModeID) {
		t.Fatal("splitModeID must be demoted out of top-bar center pill into View menu")
	}
	for _, mustHit := range []gfx.ID{renderedModeID, editModeID, readModeID} {
		if !m3HasHit(driver, mustHit) {
			t.Fatalf("expected Single-Canvas control %v in top bar", mustHit)
		}
	}
	if !snapshotContainsText(hs, "Properties · 文档属性") {
		t.Fatal("expected structured Visual Front Matter Properties card")
	}
	if !snapshotContainsText(hs, "零 WebView 纯原生 GPU 场景树直出") {
		t.Fatal("expected live ![[架构设计方案#核心引擎契约]] Transclusion Card directly in renderedMode")
	}
	if !snapshotContainsText(hs, "36 MB") {
		t.Fatal("expected embedded HTML <table> rendered directly inside .md")
	}
	if diskNow, _ := os.ReadFile(canvasPath); string(diskNow) != canvasRaw {
		t.Fatal("live transclusion or HTML rendering mutated disk bytes")
	}

	capture("v20-01-html-transclusion-properties-light", 1280, 820, false)
	capture("v20-02-html-transclusion-properties-dark", 1280, 820, true)
	if err := hs.Resize(740, 500); err != nil {
		t.Fatal(err)
	}
	assertV05LayoutClean(t, hs, driver, state, "battle1-compact-740x500")
	if err := hs.Resize(1280, 820); err != nil {
		t.Fatal(err)
	}
	state.dark = false
	state.preferences.Dark = false
	assertV05LayoutClean(t, hs, driver, state, "battle1-restore-light")

	// Toggle interactive <details> disclosure card in renderedMode!
	if snapshotContainsText(hs, "冷启动耗时低于 60ms") {
		t.Fatal("<details> without open attribute must start collapsed")
	}
	clickedDetails := false
	for idx := 0; idx < 24; idx++ {
		id := detailsCardToggles.At(idx)
		if m3HasHit(driver, id) {
			clickID(t, driver, id)
			clickedDetails = true
			break
		}
	}
	if !clickedDetails {
		t.Fatal("expected clickable detailsCardToggles hit in renderedMode")
	}
	assertV05LayoutClean(t, hs, driver, state, "battle1-details-expanded")
	if !snapshotContainsText(hs, "冷启动耗时低于 60ms") {
		t.Fatal("clicking <details> summary did not expand inner content")
	}

	// Toggle Front Matter boolean property `published: false` -> `published: true`
	clickedBool := false
	for idx := 0; idx < 16; idx++ {
		id := frontmatterBoolIDs.At(idx)
		if m3HasHit(driver, id) {
			clickID(t, driver, id)
			clickedBool = true
			break
		}
	}
	if !clickedBool {
		t.Fatal("expected clickable frontmatterBoolIDs hit for published: false")
	}
	assertV05LayoutClean(t, hs, driver, state, "battle1-frontmatter-bool-toggle")
	if !strings.Contains(state.session.Current().Text(), "published: true") {
		t.Fatalf("clicking Front Matter boolean pill did not flip published to true:\n%s", state.session.Current().Text())
	}

	// Open In-Place Block Source Drawer and edit raw block without leaving renderedMode!
	curDoc := state.session.Current()
	detailsOffset := strings.Index(curDoc.Text(), "<details>")
	if detailsOffset < 0 {
		t.Fatal("missing <details> block")
	}
	state.revealSourceLocation(detailsOffset, detailsOffset+9, "编辑 HTML 折叠块原文")
	capture("v20-03-inplace-block-drawer-light", 1280, 820, false)
	if state.sourceLocation == nil || state.sourceLocation.editor == nil {
		t.Fatal("expected editable In-Place Block Source Drawer")
	}
	setEditorAllText(state.sourceLocation.editor, strings.Replace(state.sourceLocation.editor.String(), "60ms", "45ms", 1))
	clickID(t, driver, sourceLocationApplyID)
	assertV05LayoutClean(t, hs, driver, state, "battle1-after-drawer-apply")
	if state.mode != renderedMode || !strings.Contains(curDoc.Text(), "45ms") {
		t.Fatalf("block drawer commit should keep renderedMode and apply edit, mode=%v", state.mode)
	}
	state.saveActive(false)

	// Regex capture-group replacement ($1) verification
	regexScratchPath := filepath.Join(wsRoot, "regex-replace.md")
	if err := os.WriteFile(regexScratchPath, []byte("Release v10 and v20 ready.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m5OpenFile(t, driver, regexScratchPath)
	state.cmdReg().setViewMode(editMode)
	openDocumentFind(state)
	state.find.regex = true
	setEditorAllText(state.find.input.Editor, `v([0-9]+)`)
	setEditorAllText(state.find.replaceInput.Editor, `milestone-$1`)
	syncDocumentFind(state)
	replaceDocumentMatches(state, true)
	if got := state.session.Current().Text(); !strings.Contains(got, "milestone-10") || !strings.Contains(got, "milestone-20") {
		t.Fatalf("regex $1 capture-group replace failed, got %q", got)
	}
	state.find.open = false
	state.saveActive(false)

	// =========================================================================
	// BATTLE 2: Zero-Cliff VaultDaemon (600+ notes + Pinyin `[[jgsj`),
	//           Real HTTP Neural Embeddings RRF, & Bidirectional CSV Grid
	// =========================================================================
	// 2A. Pinyin WikiLink autocomplete across >600 notes in editMode (`sourceID`)!
	if d, dErr := workspace.GetVaultDaemon(wsRoot); dErr == nil {
		if err := d.WaitReady(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	curRegexDoc := state.session.Current()
	curRegexDoc.Editor.MoveTo(curRegexDoc.Editor.RuneCount(), false)
	if _, err := state.onMarkdownSourceTextEvent(app.TextEvent{Kind: app.TextInsert, Text: " [[jgsj"}); err != nil {
		t.Fatal(err)
	}
	if !state.wikiLink.open || len(state.wikiLink.matches) == 0 {
		t.Fatalf("expected universal [[jgsj Pinyin autocomplete in editMode across 600+ notes, open=%v matches=%v", state.wikiLink.open, state.wikiLink.matches)
	}
	foundPinyinArch := false
	for _, m := range state.wikiLink.matches {
		if strings.Contains(m.RelPath, "架构设计方案") {
			foundPinyinArch = true
			break
		}
	}
	if !foundPinyinArch {
		t.Fatalf("[[jgsj did not match 架构设计方案.md across 600+ vault notes: %+v", state.wikiLink.matches)
	}
	state.closeWikiLink()
	state.saveActive(false)

	// 2B. Real HTTP Neural Embedding `/api/embed` + BM25F RRF Hybrid Retrieval
	embedCalls := 0
	embedSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/embed" {
			http.NotFound(w, r)
			return
		}
		embedCalls++
		var payload struct {
			Input []string `json:"input"`
		}
		_ = json.NewDecoder(r.Body).Decode(&payload)
		vecs := make([][]float32, len(payload.Input))
		for i, textItem := range payload.Input {
			if strings.Contains(textItem, "GPU") || strings.Contains(textItem, "矢量") || strings.Contains(textItem, "帧率") {
				vecs[i] = []float32{0.95, 0.25, 0.05, 0.0}
			} else {
				vecs[i] = []float32{0.05, 0.10, 0.92, 0.2}
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"embeddings": vecs})
	}))
	defer embedSrv.Close()

	embedCfg := aiclient.EmbeddingConfig{
		Provider: "ollama",
		Endpoint: embedSrv.URL + "/api/embed",
		Model:    "nomic-embed-text",
	}
	workspace.SetEmbeddingProvider(func(ctx context.Context, texts []string) (string, [][]float32, error) {
		vecs, err := aiclient.EmbedTexts(ctx, embedCfg, texts)
		return "ollama:nomic-embed-text", vecs, err
	})
	defer workspace.SetEmbeddingProvider(nil)

	hybridHits, err := workspace.HybridRetrieveRelevantNotes(context.Background(), wsRoot, "提升桌面端矢量渲染帧率", "", 3)
	if err != nil || len(hybridHits) == 0 || embedCalls == 0 {
		t.Fatalf("expected real HTTP neural embedding + BM25F retrieval hits, calls=%d err=%v hits=%+v", embedCalls, err, hybridHits)
	}
	if _, statErr := os.Stat(filepath.Join(wsRoot, ".markstack", "cache", "embeddings-v2.json")); statErr != nil {
		t.Fatalf("expected persistent embeddings-v2.json cache written: %v", statErr)
	}

	// 2C. Bidirectional CSV Grid View: Open .csv -> Click "转为表格视图编辑" -> Sort Ascending -> Save back to .csv preserving BOM + CRLF!
	m5OpenFile(t, driver, csvPath)
	assertV05LayoutClean(t, hs, driver, state, "battle2-csv-banner")
	clickID(t, driver, csvOpenTableViewBtnID)
	_ = driver.Move(12, 12)
	assertV05LayoutClean(t, hs, driver, state, "battle2-csv-grid")
	csvDoc := state.session.Current()
	if _, bound := state.cards.csvGridTabs[csvDoc.ID]; state.mode != renderedMode || !bound {
		t.Fatalf("expected metrics.csv opened directly in bidirectional CSV Table View, mode=%v bound=%v", state.mode, bound)
	}
	capture("v20-04-bidirectional-csv-grid-light", 1280, 820, false)

	clickID(t, driver, renderedTableCells.At(4)) // row 1, col 1 (延迟ms)
	tActive := state.table.active
	applyTableAction(state, markdownedit.ColumnSortAsc, false)
	sortedMD := csvDoc.Text()
	assertV05LayoutClean(t, hs, driver, state, "battle2-csv-sorted")
	state.saveActive(false)

	savedCSVBytes, err := os.ReadFile(csvPath)
	if err != nil {
		t.Fatal(err)
	}
	savedCSV := string(savedCSVBytes)
	if !strings.HasPrefix(savedCSV, "\xef\xbb\xbf") || !strings.Contains(savedCSV, "\r\n") {
		t.Fatalf("bidirectional CSV save must preserve UTF-8 BOM and CRLF, got %q", savedCSV)
	}
	idxFast := strings.Index(savedCSV, "全库索引,1,14")
	idxSlow := strings.Index(savedCSV, "排版渲染,4,22")
	if idxFast < 0 || idxSlow < 0 || idxFast > idxSlow {
		t.Fatalf("expected sorted RFC-4180 CSV rows (tActive=%v msg=%q sortedMD=%q), got:\n%s", tActive, state.message, sortedMD, savedCSV)
	}
	clickID(t, driver, csvSwitchRawBtnID)
	assertV05LayoutClean(t, hs, driver, state, "battle2-csv-raw-mode")
	if _, stillBound := state.cards.csvGridTabs[state.session.Current().ID]; stillBound || state.mode != editMode {
		t.Fatal("expected clicking csvSwitchRawBtnID to switch to raw CSV source mode")
	}

	// =========================================================================
	// BATTLE 3: 120fps Spring Motion, CJK/Latin Visual Micro-Kerning (0 byte diff),
	//           Gutter `⋮⋮` Block Handle Reorder & Graph 1-Hop Spotlight Physics
	// =========================================================================
	// 3A. Spring motion convergence
	var testCanvas gfx.Canvas
	v1 := state.viewport.Motion.Step(time.Now(), testCanvas.ReduceMotion(), testCanvas.RequestFrame, "v20-thumb", 100, 140*time.Millisecond)
	if v1 != 100 {
		t.Fatalf("initial spring step should seed exact target 100, got %v", v1)
	}
	_ = state.viewport.Motion.Step(time.Now(), testCanvas.ReduceMotion(), testCanvas.RequestFrame, "v20-thumb", 240, 600*time.Millisecond) // start transition 100 -> 240
	time.Sleep(25 * time.Millisecond)
	v2 := state.viewport.Motion.Step(time.Now(), testCanvas.ReduceMotion(), testCanvas.RequestFrame, "v20-thumb", 240, 600*time.Millisecond)
	if v2 <= 100 || v2 >= 240 {
		t.Fatalf("expected smooth intermediate spring interpolation, got %v", v2)
	}
	time.Sleep(620 * time.Millisecond)
	vFinal := state.viewport.Motion.Step(time.Now(), testCanvas.ReduceMotion(), testCanvas.RequestFrame, "v20-thumb", 240, 600*time.Millisecond)
	if vFinal != 240 {
		t.Fatalf("spring must settle cleanly to 240, got %v", vFinal)
	}

	// 3B. CJK/Latin 0.12em Visual Micro-Kerning without modifying .md bytes!
	typoRaw := "# 排印微字距验证\n\n在Go1.26引擎中使用Viva渲染Markdown文本。\n\n第二段用于左侧块手柄菜单与拖拽排序验证。\n"
	typoPath := filepath.Join(wsRoot, "03-typography-gutter.md")
	if err := os.WriteFile(typoPath, []byte(typoRaw), 0o644); err != nil {
		t.Fatal(err)
	}
	m5OpenFile(t, driver, typoPath)
	state.cmdReg().setViewMode(renderedMode)
	state.deactivateRenderedView(state.session.Current())

	state.cmdReg().changeFormatPreference(func(next *session.Preferences) { next.CJKVisualSpacing = false })
	assertV05LayoutClean(t, hs, driver, state, "battle3-cjk-off")
	widthOff := block1MaxRight(hs, state)

	state.cmdReg().changeFormatPreference(func(next *session.Preferences) { next.CJKVisualSpacing = true })
	assertV05LayoutClean(t, hs, driver, state, "battle3-cjk-on")
	widthOn := block1MaxRight(hs, state)
	if widthOn <= widthOff+0.5 {
		t.Fatalf("expected CJKVisualSpacing=true to add visual micro-kerning advance (%v <= %v)", widthOn, widthOff)
	}
	if state.session.Current().Text() != typoRaw {
		t.Fatal("CJKVisualSpacing must never modify underlying .md bytes")
	}

	// 3C. Left-Margin `⋮⋮` Gutter Block Handle Popover & Block Reordering
	row1Rect, okRow1 := snapshotHitRect(hs, renderedRows.At(1))
	if !okRow1 {
		t.Fatal("expected renderedRows.At(1) hit box")
	}
	if err := driver.Move(row1Rect.X+16, row1Rect.Y+8); err != nil {
		t.Fatal(err)
	}
	assertV05LayoutClean(t, hs, driver, state, "battle3-gutter-hover")
	if !m3HasHit(driver, gutterHandleIDs.At(1)) {
		t.Fatal("expected gutterHandleIDs.At(1) hit when hovering paragraph block")
	}
	clickID(t, driver, gutterHandleIDs.At(1))
	capture("v20-05-gutter-block-menu-light", 1280, 820, false)
	// Click "下移一块" (action index 1 in gutter menu)
	clickID(t, driver, gutterMenuActionIDs.At(1))
	assertV05LayoutClean(t, hs, driver, state, "battle3-after-gutter-move-down")
	reorderedText := state.session.Current().Text()
	if strings.Index(reorderedText, "第二段用于左侧块手柄") > strings.Index(reorderedText, "在Go1.26引擎中") {
		t.Fatalf("expected gutter Move Block Down to swap paragraphs, got:\n%s", reorderedText)
	}
	state.saveActive(false)

	// 3D. Knowledge Graph 1-Hop Spotlight & Coupled Spring Node Dragging
	state.openVaultGraphModal()
	state.rebuildGlobalGraph()
	graphDeadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(graphDeadline) {
		state.panels.drainVaultGraph()
		if !state.panels.vaultGraph.globalLoading && len(state.panels.vaultGraph.globalGraph.Nodes) >= 500 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	assertV05LayoutClean(t, hs, driver, state, "battle3-graph-open")
	if len(state.panels.vaultGraph.globalGraph.Nodes) < 500 {
		t.Fatalf("expected VaultDaemon global graph to include >500 notes without 400-note cliff, got %d", len(state.panels.vaultGraph.globalGraph.Nodes))
	}
	hubIdx := -1
	var hubRect ui.Rect
	for i, n := range state.panels.vaultGraph.globalGraph.Nodes {
		if strings.Contains(n.Label, "架构设计方案") {
			if r, ok := snapshotHitRect(hs, vaultGraphNodeIDs.At(i)); ok {
				hubIdx = i
				hubRect = r
				break
			}
		}
	}
	if hubIdx < 0 {
		// Pick first visible graph node hit if hub is outside initial viewport cluster
		for i := range state.panels.vaultGraph.globalGraph.Nodes {
			if r, ok := snapshotHitRect(hs, vaultGraphNodeIDs.At(i)); ok {
				hubIdx = i
				hubRect = r
				break
			}
		}
	}
	if hubIdx < 0 {
		t.Fatal("expected visible graph node hit in VaultGraphModal")
	}
	hubBeforeX := state.panels.vaultGraph.globalGraph.Nodes[hubIdx].X
	cx, cy := hubRect.X+hubRect.Width/2, hubRect.Y+hubRect.Height/2
	_ = driver.Move(cx, cy)
	_ = driver.Press(cx, cy, gfx.PointerButtonPrimary)
	_ = driver.Move(cx+48, cy+24)
	capture("v20-06-graph-spotlight-physics-dark", 1280, 820, true)
	_ = driver.Release(cx+48, cy+24, gfx.PointerButtonPrimary)
	if state.panels.vaultGraph.globalGraph.Nodes[hubIdx].X == hubBeforeX {
		t.Fatal("expected interactive graph node drag to move node coordinates")
	}
	state.closeVaultGraphModal()
	state.dark = false
	state.preferences.Dark = false

	// =========================================================================
	// BATTLE 4: Sentence-Level Per-Hunk Immediate Accept/Reject,
	//           `@` Context Capsule Picker, and Opt-In Inline AI Ghost Text
	// =========================================================================
	aiDocRaw := "墨栈是一款原生写作软件。第二句稳定衔接不变。第三句措辞有些重复。第四句保持原貌。最后一句表达略显冗长需要精简。\n"
	aiDocPath := filepath.Join(wsRoot, "04-ai-cowriting.md")
	if err := os.WriteFile(aiDocPath, []byte(aiDocRaw), 0o644); err != nil {
		t.Fatal(err)
	}
	m5OpenFile(t, driver, aiDocPath)
	state.cmdReg().setViewMode(renderedMode)

	// 4A. Sentence-level hunks (3 clauses) + Immediate `[✓ 采纳]` on #1, `[✕ 驳回]` on #2, & `[拒绝]` on #3!
	curAIDoc := state.session.Current()
	origLine := strings.TrimSuffix(aiDocRaw, "\n")
	propLine := "墨栈是一款旗舰级跨平台原生写作应用。第二句稳定衔接不变。第三句已精简无冗余。第四句保持原貌。末句已高度精炼。"
	propID := "v20-sentence-hunks"
	if err := state.aiCtrl().enqueueEditProposal(editproposal.Proposal{
		ID:           propID,
		Source:       editproposal.SourceAI,
		DocumentID:   curAIDoc.ID,
		Generation:   state.documentGeneration(curAIDoc),
		Path:         curAIDoc.Path,
		BaseHash:     editproposal.ComputeHash(curAIDoc.Text()),
		Start:        0,
		End:          len(origLine),
		OriginalText: origLine,
		ProposedText: propLine,
		Mode:         editproposal.ModeReplace,
		Summary:      "分段润色审阅",
		Status:       editproposal.StatusPending,
	}, nil); err != nil {
		t.Fatal(err)
	}
	capture("v20-07-ai-sentence-hunks-light", 1280, 820, false)
	_, rev := state.aiCtrl().currentProposal()
	if rev == nil || len(rev.hunks) != 3 || !rev.hunks[0].SentenceMode {
		t.Fatalf("expected 3 sentence-level hunks in Proposal Card, got %+v", rev)
	}
	// Accept Clause #1 immediately -> 2 hunks remain!
	clickID(t, driver, proposalHunkAcceptNowIDs.At(0))
	assertV05LayoutClean(t, hs, driver, state, "battle4-after-hunk0-accept")
	_, revAfter1 := state.aiCtrl().currentProposal()
	if revAfter1 == nil || len(revAfter1.hunks) != 2 {
		t.Fatalf("expected 2 remaining hunks after accepting hunk 0, got %+v", revAfter1)
	}
	// Reject next Clause (#2) immediately -> 1 hunk remains!
	clickID(t, driver, proposalHunkRejectNowIDs.At(0))
	assertV05LayoutClean(t, hs, driver, state, "battle4-after-hunk1-reject")
	_, revAfter2 := state.aiCtrl().currentProposal()
	if revAfter2 == nil || len(revAfter2.hunks) != 1 {
		t.Fatalf("expected 1 remaining hunk after rejecting hunk 1, got %+v", revAfter2)
	}
	// Accept final remaining Clause (#3) via primary Replace button!
	clickID(t, driver, revAfter2.buttonID(proposalReplace))
	assertV05LayoutClean(t, hs, driver, state, "battle4-after-final-accept")
	if activeProp, _ := state.aiCtrl().currentProposal(); activeProp.ID != "" {
		t.Fatalf("expected proposal closed after deciding all hunks, got %+v", activeProp)
	}
	wantFinalProse := "墨栈是一款旗舰级跨平台原生写作应用。第二句稳定衔接不变。第三句措辞有些重复。第四句保持原貌。末句已高度精炼。\n"
	if curAIDoc.Text() != wantFinalProse {
		t.Fatalf("unexpected final text after surgical hunk staging:\ngot:  %q\nwant: %q", curAIDoc.Text(), wantFinalProse)
	}

	// 4B. `@` Context Capsule Reference Picker (`@jgsj` -> `@架构设计方案`) + Prompt Grounding
	var lastAIPrompt string
	aiMock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		lastAIPrompt = string(body)
		w.Header().Set("Content-Type", "text/event-stream")
		if strings.Contains(lastAIPrompt, "inline Markdown autocomplete") {
			_, _ = fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":\"GPU 矢量渲染管线。\"}}]}\n\n")
		} else {
			_, _ = fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":\"基于架构契约生成的段落。\"}}]}\n\n")
		}
		_, _ = fmt.Fprintf(w, "data: [DONE]\n\n")
	}))
	defer aiMock.Close()

	state.ai.config = aiclient.Config{Provider: "openai", BaseURL: aiMock.URL, Model: "gpt-mock", APIKey: "sk-test"}
	targetAI, _, err := state.aiCtrl().prepareAITarget()
	if err != nil {
		t.Fatal(err)
	}
	targetAI.start, targetAI.end = len(curAIDoc.Text()), len(curAIDoc.Text())
	state.aiCtrl().openAIBar(targetAI, renderedModeID)
	assertV05LayoutClean(t, hs, driver, state, "battle4-aibar-open")
	if err := driver.Type("请结合 @jgsj"); err != nil {
		t.Fatal(err)
	}
	assertV05LayoutClean(t, hs, driver, state, "battle4-ai-mention-popup")
	if !state.ai.mention.open || len(state.ai.mention.items) == 0 {
		t.Fatalf("expected @jgsj to open @ Context Capsule popup, open=%v", state.ai.mention.open)
	}
	capture("v20-08-ai-at-mention-capsule-light", 1280, 820, false)
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	assertV05LayoutClean(t, hs, driver, state, "battle4-ai-capsule-attached")
	if state.ai.bar == nil || len(state.ai.bar.vaultRefs) != 1 || !strings.Contains(state.ai.bar.vaultRefs[0].Label, "架构设计方案") {
		t.Fatalf("expected @架构设计方案 capsule attached to AI Bar, got %+v", state.ai.bar)
	}
	if err := driver.Type(" 总结核心契约"); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, aiSendID)
	pumpAIUntil(t, driver, func() bool {
		p, _ := state.aiCtrl().currentProposal()
		return p.Status == editproposal.StatusPending
	})
	if !strings.Contains(lastAIPrompt, "MS_MENTION_REF_") || !strings.Contains(lastAIPrompt, "零 WebView 纯原生 GPU 场景树直出") {
		t.Fatalf("expected @ capsule note content injected into AI prompt, got:\n%s", lastAIPrompt)
	}
	_, mentionRev := state.aiCtrl().currentProposal()
	clickID(t, driver, mentionRev.buttonID(proposalReject))

	// 4C. Opt-In Inline AI Ghost Text Completion (`Cmd/Ctrl+Right` word accept + `Tab` full accept)
	state.cmdReg().setViewMode(editMode)
	state.cmdReg().changeFormatPreference(func(next *session.Preferences) { next.AIGhostText = true })
	setEditorAllText(editoradapter.Native(curAIDoc.Editor), "墨栈内置三端一致的")
	curAIDoc.Editor.MoveTo(curAIDoc.Editor.RuneCount(), false)
	if !state.aiCtrl().requestAIGhostCompletion() {
		t.Fatal("expected requestAIGhostCompletion to start")
	}
	pumpAIUntil(t, driver, func() bool {
		return state.aiCtrl().ghostSuggestionValid()
	})
	capture("v20-09-ai-ghost-completion-dark", 1280, 820, true)
	if err := driver.Key(gfx.KeyRight, primaryModifier()); err != nil {
		t.Fatal(err)
	}
	if got := curAIDoc.Text(); got != "墨栈内置三端一致的GPU" {
		t.Fatalf("expected partial word ghost accept 'GPU', got %q", got)
	}
	if err := driver.Key(gfx.KeyTab, 0); err != nil {
		t.Fatal(err)
	}
	if got := curAIDoc.Text(); got != "墨栈内置三端一致的GPU 矢量渲染管线。" {
		t.Fatalf("expected Tab full ghost accept, got %q", got)
	}
	state.cmdReg().changeFormatPreference(func(next *session.Preferences) { next.AIGhostText = false })
	state.dark = false
	state.preferences.Dark = false
	state.saveActive(false)

	// =========================================================================
	// BATTLE 5: Global Quick Capture Scratchpad (`PressGlobalShortcut`) &
	//           Cross-Platform OS File Association Metadata Verification
	// =========================================================================
	state.installGlobalQuickCapture()
	state.aux.dailyNoteClock = time.Date(2026, 12, 6, 9, 42, 0, 0, time.Local)

	handledShortcut, err := driver.PressGlobalShortcut(quickCaptureGlobalShortcut)
	if err != nil || !handledShortcut {
		t.Fatalf("PressGlobalShortcut(%+v) = (%v, %v), want (true, nil)", quickCaptureGlobalShortcut, handledShortcut, err)
	}
	pumpAIUntil(t, driver, func() bool { return state.quickCapture.open })
	assertV05LayoutClean(t, hs, driver, state, "battle5-quick-capture-open")
	if err := driver.Type("闪念速记：单画布 HTML 投影与无头验收全部闭环"); err != nil {
		t.Fatal(err)
	}
	capture("v20-10-global-quick-capture-light", 1280, 820, false)
	if err := hs.Resize(740, 500); err != nil {
		t.Fatal(err)
	}
	assertV05LayoutClean(t, hs, driver, state, "battle5-quick-capture-740x500")
	if err := hs.Resize(1280, 820); err != nil {
		t.Fatal(err)
	}
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	assertV05LayoutClean(t, hs, driver, state, "battle5-quick-capture-saved")
	if state.quickCapture.open {
		t.Fatal("expected Enter in Quick Capture to save and close modal")
	}
	dailyPath := filepath.Join(wsRoot, "daily", "2026-12-06.md")
	dailyBytes, err := os.ReadFile(dailyPath)
	if err != nil {
		t.Fatalf("expected Quick Capture to create %s: %v", dailyPath, err)
	}
	if !strings.Contains(string(dailyBytes), "- 09:42 闪念速记：单画布 HTML 投影与无头验收全部闭环") {
		t.Fatalf("unexpected Daily Note content after Quick Capture:\n%s", string(dailyBytes))
	}
	if filepath.Clean(state.session.Current().Path) != filepath.Clean(aiDocPath) {
		t.Fatalf("Quick Capture must not hijack active document tab, got %s", state.session.Current().Path)
	}

	// Verify OS association metadata and the Linux wrapper's actual Go patcher.
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	linuxScript, err := os.ReadFile(filepath.Join(repoRoot, "scripts", "package-linux.sh"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(linuxScript, []byte("go run ./scripts/patch-linux-package.go")) {
		t.Fatal("scripts/package-linux.sh does not invoke the Linux metadata patcher")
	}
	linuxPatcher, err := os.ReadFile(filepath.Join(repoRoot, "scripts", "patch-linux-package.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(linuxPatcher, []byte("MimeType=text/markdown;text/x-markdown;text/csv;text/tab-separated-values;text/plain;")) {
		t.Fatal("scripts/patch-linux-package.go missing Markdown & CSV/TSV MimeType association")
	}
	if runtime.GOOS == "darwin" {
		fakeApp := filepath.Join(t.TempDir(), "MarkStack.app")
		if err := os.MkdirAll(filepath.Join(fakeApp, "Contents"), 0o755); err != nil {
			t.Fatal(err)
		}
		minPlist := `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict><key>CFBundleIdentifier</key><string>dev.markstack.app</string></dict></plist>`
		plistPath := filepath.Join(fakeApp, "Contents", "Info.plist")
		if err := os.WriteFile(plistPath, []byte(minPlist), 0o644); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("bash", filepath.Join(repoRoot, "scripts", "patch-macos-bundle.sh"), fakeApp, repoRoot)
		if out, runErr := cmd.CombinedOutput(); runErr != nil {
			t.Fatalf("patch-macos-bundle.sh failed: %v\n%s", runErr, string(out))
		}
		patchedPlist, err := os.ReadFile(plistPath)
		if err != nil {
			t.Fatal(err)
		}
		for _, ext := range []string{"<string>md</string>", "<string>markdown</string>", "<string>mdx</string>", "<string>csv</string>", "<string>tsv</string>"} {
			if !bytes.Contains(patchedPlist, []byte(ext)) {
				t.Fatalf("patched Info.plist missing file association %s", ext)
			}
		}
	}
}

func TestLinuxCrossPlatformTopbarAndWordGhostAccept(t *testing.T) {
	// 1. Simulate Windows/Linux custom titlebar trailing window controls (138px) at narrow 740px viewport with 240px sidebar.
	engine := app.PlatformTextEngine()
	if engine == nil {
		t.Skip("platform text engine unavailable")
	}
	state := newModel()
	t.Cleanup(state.shutdownBackground)
	state.chrome.sidebarWidth = 240
	state.chrome.nativeMenuActive = false
	state.session.Current().Replace("# Head\n\nBody\n")
	var canvas gfx.Canvas
	canvas.SetTextEngine(engine)
	canvas.SetTitlebarInsets(0, 138)
	driver, err := app.NewDriver(newConfig(state), &canvas)
	if err != nil {
		t.Fatal(err)
	}
	if err := driver.Resize(740, 780); err != nil {
		t.Fatal(err)
	}
	canvas.SetTitlebarInsets(0, 138)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	clickID(t, driver, readModeID)
	if state.mode != readMode {
		t.Fatalf("clicking readModeID at 740px with 138px trailing window controls failed: mode=%v findOpen=%v", state.mode, state.find.open)
	}

	// 2. Verify TextMoveWordRight (Ctrl+Right on Linux/Windows, Alt+Right on macOS) accepts one ghost word cleanly.
	state.cmdReg().setViewMode(editMode)
	state.ai.config = aiclient.Config{Provider: "openai", BaseURL: "http://127.0.0.1:9", Model: "gpt-mock", APIKey: "sk-test"}
	state.preferences.AIGhostText = true
	doc := state.session.Current()
	setEditorAllText(editoradapter.Native(doc.Editor), "Prefix ")
	doc.Editor.MoveTo(doc.Editor.RuneCount(), false)
	state.ai.ghost.docID = doc.ID
	state.ai.ghost.generation = state.documentGeneration(doc)
	state.ai.ghost.caretByte = len(doc.Text())
	state.ai.ghost.source = doc.Editor.CommittedString()
	state.ai.ghost.suggestion = "Alpha Beta."
	state.ai.ghost.active = true
	if _, err := state.onMarkdownSourceTextEvent(app.TextEvent{Kind: app.TextCommandEvent, Command: app.TextMoveWordRight}); err != nil {
		t.Fatal(err)
	}
	if got := doc.Text(); got != "Prefix Alpha" {
		t.Fatalf("expected TextMoveWordRight to accept single word 'Alpha', got %q", got)
	}
}
