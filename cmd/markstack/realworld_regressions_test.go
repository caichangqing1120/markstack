package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"

	"markstack/internal/markdownsyntax"
	"markstack/internal/markdownview"
)

func TestRealWorldMathOperatorsAndZeroOverlap(t *testing.T) {
	t.Setenv("VIVA_HEADLESS", "1")
	privDir := filepath.Join(t.TempDir(), "private")
	t.Setenv("MARKSTACK_SETTINGS_PATH", filepath.Join(privDir, "settings.json"))
	t.Setenv("MARKSTACK_RECOVERY_PATH", filepath.Join(privDir, "recovery.json"))
	t.Setenv("MARKSTACK_SESSION_PATH", filepath.Join(privDir, "session.json"))
	t.Setenv("MARKSTACK_RECENT_PATH", filepath.Join(privDir, "recent.json"))

	const doc = `## 欧几里得算法

如果我们已知两个数 $a$ 和 $b$，我们发现如果 $b$ 是 $a$ 的约数，那么 $b$ 就是二者的最大公约数．
下面讨论不能整除的情况，即 $a = b \times q + r$，其中 $r < b$．

我们通过证明可以得到 $\gcd(a,b)=\gcd(b,a \bmod b)$，且 $a \equiv r \pmod{b}$，最小公倍数为 $\lcm(a,b)$．
设 $d \mid a,~d \mid b$，则 $c=a-bk,~\frac{c}{d}=\frac{a}{d}-\frac{b}{d}k$．
`
	state := newModel()
	t.Cleanup(state.shutdownBackground)
	var canvas gfx.Canvas
	hs, err := headless.Open(newConfig(state), &canvas, headless.Options{Scale: 2})
	if err != nil {
		t.Fatal(err)
	}
	defer hs.Close()
	if err := hs.Resize(1280, 860); err != nil {
		t.Fatal(err)
	}
	driver := hs.Driver()
	state.preferences.CJKVisualSpacing = true
	state.session.Current().Replace(doc)
	clickID(t, driver, renderedModeID)
	if err := hs.Rest(); err != nil {
		t.Fatal(err)
	}
	if hasText(driver, "[不支持的公式]") {
		t.Fatal("real-world modular arithmetic formula fell back to unsupported placeholder")
	}
	for _, p := range headless.CheckLayout(hs.Snapshot()) {
		if p.Kind == headless.LayoutOverlap || p.Kind == headless.LayoutSpill {
			t.Fatalf("unexpected math layout issue: %+v", p)
		}
	}
	if got := state.session.Current().Text(); got != doc {
		t.Fatalf("source mutated: got %q", got)
	}
}

func TestRealWorldGitHubHeroHTMLAndSetextHeadings(t *testing.T) {
	if _, _, ok := markdownsyntax.ParseAlignedHTMLBlock("<div>opaque</div>"); ok {
		t.Fatal("plain opaque div without presentational attributes must remain raw fallback")
	}

	t.Setenv("VIVA_HEADLESS", "1")
	privDir := filepath.Join(t.TempDir(), "private")
	t.Setenv("MARKSTACK_SETTINGS_PATH", filepath.Join(privDir, "settings.json"))
	t.Setenv("MARKSTACK_RECOVERY_PATH", filepath.Join(privDir, "recovery.json"))
	t.Setenv("MARKSTACK_SESSION_PATH", filepath.Join(privDir, "session.json"))
	t.Setenv("MARKSTACK_RECENT_PATH", filepath.Join(privDir, "recent.json"))

	var sb strings.Builder
	sb.WriteString("goldmark\n==========================================\n\n")
	sb.WriteString(`<p align="center">
  <a href="https://vite.dev" target="_blank" rel="noopener noreferrer">
    <picture>
      <source media="(prefers-color-scheme: dark)" srcset="https://vite.dev/vite-light.svg">
      <img alt="vite logo" src="https://vite.dev/vite-dark.svg" height="60">
    </picture>
  </a>
</p>
<h1 align="center">Mermaid</h1>
<p align="center">
  <a href="https://npmjs.com/package/vite"><img src="https://img.shields.io/npm/v/vite.svg" alt="npm package"></a>
  <a href="https://chat.vite.dev"><img src="https://img.shields.io/badge/chat-discord-blue" alt="discord chat"></a>
</p>
<br/>

Motivation
----------------------

`)
	for range 24 {
		sb.WriteString("This paragraph provides realistic vertical scroll height below the formatting toolbar for overlap and spill verification.\n\n")
	}
	orig := sb.String()
	docPath := filepath.Join(t.TempDir(), "readme.md")
	if err := os.WriteFile(docPath, []byte(orig), 0o644); err != nil {
		t.Fatal(err)
	}

	state := newModel()
	t.Cleanup(state.shutdownBackground)
	var canvas gfx.Canvas
	hs, err := headless.Open(newConfig(state), &canvas, headless.Options{Scale: 2})
	if err != nil {
		t.Fatal(err)
	}
	defer hs.Close()
	if err := hs.Resize(1200, 780); err != nil {
		t.Fatal(err)
	}
	driver := hs.Driver()
	if !state.openFile(docPath) {
		t.Fatalf("openFile failed: %s", state.message)
	}
	clickID(t, driver, renderedModeID)
	state.preferences.HideFormatBar = false
	state.invalidator.Invalidate()
	_ = driver.Pump()
	_ = hs.Rest()

	if hasText(driver, "==========================================") || hasText(driver, "<picture>") {
		t.Fatal("Setext underline or raw <picture> tag leaked onto rendered canvas")
	}
	if !hasText(driver, "npm package") || !hasText(driver, "Mermaid") {
		t.Fatal("projected badge or centered heading missing from rendered canvas")
	}

	for _, scrollY := range []float32{0, 260, 520} {
		state.previewScroll = scrollY
		state.invalidator.Invalidate()
		_ = driver.Pump()
		_ = hs.Rest()
		for _, p := range headless.CheckLayout(hs.Snapshot()) {
			if p.Kind == headless.LayoutOverlap || p.Kind == headless.LayoutSpill {
				t.Fatalf("scroll=%.0f layout issue: %+v", scrollY, p)
			}
		}
	}

	clickID(t, driver, editModeID)
	clickID(t, driver, renderedModeID)
	if state.session.Current().Dirty() || state.session.Current().Text() != orig {
		t.Fatal("round-trip mode switch altered document bytes or dirty state")
	}
}

func TestRealWorldDialectsLaTeXAndPDFEmojiFallback(t *testing.T) {
	t.Setenv("MARKSTACK_PDF_SUPPLEMENTARY_FONT", "none")
	t.Setenv("VIVA_HEADLESS", "1")
	privDir := filepath.Join(t.TempDir(), "private")
	t.Setenv("MARKSTACK_SETTINGS_PATH", filepath.Join(privDir, "settings.json"))
	t.Setenv("MARKSTACK_RECOVERY_PATH", filepath.Join(privDir, "recovery.json"))
	t.Setenv("MARKSTACK_SESSION_PATH", filepath.Join(privDir, "session.json"))
	t.Setenv("MARKSTACK_RECENT_PATH", filepath.Join(privDir, "recent.json"))

	const doc = `# 现代方言兼容实测 {#modern-dialects}

:trophy: 奖项与 :rocket: 性能提升，同时保留 URL https://localhost:8080/api:star:v1 与 C++ ` + "`std::vector`" + ` 及字面 std::chrono::seconds。

在凸优化中，设 \( f: \mathbb{R}^n \to \mathbb{R} \)，复杂度 \( \mathcal{O}(1/\sqrt{T}) \)，转义 \[TOC] 与 [链接](a\(b\).md) 保持原样：

\[
x_{k+1} = x_k - \eta \nabla f(x_k)
\]

\begin{equation}
\mathcal{L}(\theta) = \mathbb{E}[x] - \big(a \parallel b\big) \label{eq:1} \tag{1}
\end{equation}

\begin{align}
u &= x + y \\
v &= x - y
\end{align}

::: tip 兼容性建议
支持 VitePress 容器与行内 \( \alpha + \beta \) 公式 :white_check_mark:
:::

::: code-group

` + "```bash [npm]\nnpm create vite@latest\n```\n\n```bash [pnpm]\npnpm create vite\n```" + `

:::

???+ note "证明"
    由同余性质可知：
    $$
    a \equiv b \pmod m
    $$

=== "Go"
    ` + "```go\nfunc Add(a, b int) int { return a + b }\n```" + `
`
	tmpDir := t.TempDir()
	docPath := filepath.Join(tmpDir, "dialects.md")
	if err := os.WriteFile(docPath, []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}

	state := newModel()
	t.Cleanup(state.shutdownBackground)
	var canvas gfx.Canvas
	hs, err := headless.Open(newConfig(state), &canvas, headless.Options{Scale: 2})
	if err != nil {
		t.Fatal(err)
	}
	defer hs.Close()
	if err := hs.Resize(1280, 860); err != nil {
		t.Fatal(err)
	}
	driver := hs.Driver()
	state.preferences.AlwaysShowTabs = true
	state.preferences.HideFormatBar = false

	if !state.openFile(docPath) {
		t.Fatalf("openFile failed: %s", state.message)
	}
	clickID(t, driver, renderedModeID)
	_ = hs.Rest()

	if hasText(driver, "[不支持的公式]") {
		t.Fatal("LaTeX delimiter or environment formula fell back to unsupported placeholder")
	}
	if hasText(driver, "{#modern-dialects}") || hasText(driver, "::: code-group") || hasText(driver, "???+ note") {
		t.Fatal("dialect control markers leaked onto rendered canvas")
	}
	if !hasText(driver, "🏆") || !hasText(driver, "🚀") {
		t.Fatal("GitHub :shortcode: emojis were not projected onto rendered canvas")
	}

	for _, scrollY := range []float32{0, 320, 640} {
		state.previewScroll = scrollY
		state.invalidator.Invalidate()
		_ = driver.Pump()
		_ = hs.Rest()
		for _, p := range headless.CheckLayout(hs.Snapshot()) {
			if p.Kind == headless.LayoutOverlap || p.Kind == headless.LayoutSpill {
				t.Fatalf("scroll=%.0f layout issue: %+v", scrollY, p)
			}
		}
	}

	// Default strict PDF export gives actionable Settings guidance on emoji.
	pdfOut := filepath.Join(tmpDir, "out.pdf")
	state.exportPDFWithPicker(func(app.SaveFileOptions) (string, error) { return pdfOut, nil })
	waitForDirectExport(t, state, driver)
	if !strings.Contains(state.message, "U+1F") || !strings.Contains(state.message, "设置 -> PDF 导出") {
		t.Fatalf("expected actionable emoji PDF hint in message, got %q", state.message)
	}

	// Toggle PDFEmojiFallback in Settings -> Writing -> PDF 导出 and re-export.
	state.settingsOpen = true
	state.settings.section = settingsWriting
	state.settings.scroll = 560
	state.invalidator.Invalidate()
	_ = driver.Pump()
	clickID(t, driver, pdfEmojiFallbackID)
	if !state.preferences.PDFEmojiFallback {
		t.Fatal("clicking pdfEmojiFallbackID did not enable PDFEmojiFallback")
	}
	state.settingsOpen = false
	state.invalidator.Invalidate()
	_ = driver.Pump()

	state.exportPDFWithPicker(func(app.SaveFileOptions) (string, error) { return pdfOut, nil })
	waitForDirectExport(t, state, driver)
	exported, err := os.ReadFile(pdfOut)
	if err != nil || !strings.HasPrefix(string(exported), "%PDF-") {
		t.Fatalf("PDF export after enabling PDFEmojiFallback failed: err=%v msg=%q", err, state.message)
	}

	clickID(t, driver, editModeID)
	clickID(t, driver, readModeID)
	clickID(t, driver, renderedModeID)
	if state.session.Current().Dirty() || state.session.Current().Text() != doc {
		t.Fatal("source bytes mutated or marked dirty after dialect & export interactions")
	}
}

func TestInteractiveCodeGroupTabsAndCardSourceMicroEditor(t *testing.T) {
	t.Setenv("VIVA_HEADLESS", "1")
	privDir := filepath.Join(t.TempDir(), "private")
	t.Setenv("MARKSTACK_SETTINGS_PATH", filepath.Join(privDir, "settings.json"))
	t.Setenv("MARKSTACK_RECOVERY_PATH", filepath.Join(privDir, "recovery.json"))
	t.Setenv("MARKSTACK_SESSION_PATH", filepath.Join(privDir, "session.json"))
	t.Setenv("MARKSTACK_RECENT_PATH", filepath.Join(privDir, "recent.json"))

	const prefix = "# 卡片交互实测\n\n导言段落保持字节无损。\n\n"
	const codeGroupAndTabs = "::: code-group\n\n```bash [npm]\nnpm install markstack-cli\n```\n\n```bash [pnpm]\npnpm add markstack-cli\n```\n\n:::\n\n=== \"Python\"\n    ```python\n    print(\"py-variant-one\")\n    ```\n\n=== \"Rust\"\n    ```rust\n    println!(\"rs-variant-two\");\n    ```\n\n"
	const oldCallout = "::: warning 注意事项\n原始卡片正文内容\n:::\n"
	const fullDoc = prefix + codeGroupAndTabs + oldCallout

	docPath := filepath.Join(t.TempDir(), "cards.md")
	if err := os.WriteFile(docPath, []byte(fullDoc), 0o644); err != nil {
		t.Fatal(err)
	}

	state := newModel()
	t.Cleanup(state.shutdownBackground)
	var canvas gfx.Canvas
	hs, err := headless.Open(newConfig(state), &canvas, headless.Options{Scale: 2})
	if err != nil {
		t.Fatal(err)
	}
	defer hs.Close()
	if err := hs.Resize(1280, 900); err != nil {
		t.Fatal(err)
	}
	driver := hs.Driver()
	if !state.openFile(docPath) {
		t.Fatalf("openFile failed: %s", state.message)
	}
	clickID(t, driver, renderedModeID)
	_ = hs.Rest()

	// Locate the two codegroup blocks and the dialect warning callout block.
	viteGroupIdx, mkdocsGroupIdx, calloutIdx := -1, -1, -1
	for i, blk := range state.preview.blocks {
		switch blk.card.kind {
		case "codegroup":
			if viteGroupIdx < 0 {
				viteGroupIdx = i
			} else {
				mkdocsGroupIdx = i
			}
		case "":
			if !blk.card.metadata && strings.Contains(blk.card.label, "注意事项") {
				calloutIdx = i
			}
		}
	}
	if viteGroupIdx < 0 || mkdocsGroupIdx < 0 || calloutIdx < 0 {
		t.Fatalf("expected 2 codegroups and 1 callout card, got vite=%d mkdocs=%d callout=%d", viteGroupIdx, mkdocsGroupIdx, calloutIdx)
	}

	// Initially tab 0 is active on both code groups.
	if !hasText(driver, "npm install markstack-cli") || hasText(driver, "pnpm add markstack-cli") {
		t.Fatal("expected VitePress code-group to display tab 0 (npm) initially")
	}
	if !hasText(driver, "py-variant-one") || hasText(driver, "rs-variant-two") {
		t.Fatal("expected MkDocs tab group to display tab 0 (Python) initially")
	}

	// Click tab 1 on both code groups; active code switches cleanly without mutating .md bytes.
	clickID(t, driver, codeGroupTabID(viteGroupIdx, 1))
	clickID(t, driver, codeGroupTabID(mkdocsGroupIdx, 1))
	_ = hs.Rest()

	if !hasText(driver, "pnpm add markstack-cli") || hasText(driver, "npm install markstack-cli") {
		t.Fatal("clicking [pnpm] tab did not switch VitePress code-group body")
	}
	if !hasText(driver, "rs-variant-two") || hasText(driver, "py-variant-one") {
		t.Fatal("clicking Rust tab did not switch MkDocs tab-group body")
	}
	if state.session.Current().Dirty() || state.session.Current().Text() != fullDoc {
		t.Fatal("switching code-group tabs mutated document bytes or dirty state")
	}
	for _, p := range headless.CheckLayout(hs.Snapshot()) {
		if p.Kind == headless.LayoutOverlap || p.Kind == headless.LayoutSpill {
			t.Fatalf("layout issue after switching code-group tabs: %+v", p)
		}
	}

	// Verify active code-group tab survives byte-offset shifts from edits above the card.
	if err := state.session.Current().EditRange(0, 0, "<!-- header shift -->\n\n"); err != nil {
		t.Fatal(err)
	}
	state.preview.layoutKey = previewLayoutKey{}
	state.invalidator.Invalidate()
	_ = driver.Pump()
	_ = hs.Rest()
	if !hasText(driver, "pnpm add markstack-cli") || !hasText(driver, "rs-variant-two") {
		var tabs []int
		for _, blk := range state.preview.blocks {
			if blk.card.kind == "codegroup" {
				tabs = append(tabs, blk.card.activeTab)
			}
		}
		t.Fatalf("editing above code groups reset active tab selection: pnpm=%v rust=%v activeTabs=%v", hasText(driver, "pnpm add markstack-cli"), hasText(driver, "rs-variant-two"), tabs)
	}
	if err := state.session.Current().EditRange(0, len("<!-- header shift -->\n\n"), ""); err != nil {
		t.Fatal(err)
	}
	state.preview.layoutKey = previewLayoutKey{}
	state.invalidator.Invalidate()
	_ = driver.Pump()
	_ = hs.Rest()

	// Verify English UI language switches the specific card edit button hit label and caption.
	findCardEditHit := func(id gfx.ID) (gfx.Hit, bool) {
		for _, hit := range driver.Snapshot().Hits {
			if hit.ID == id {
				return hit, true
			}
		}
		return gfx.Hit{}, false
	}
	hasCardEditCaption := func(want string) bool {
		for _, label := range driver.Snapshot().Labels {
			if label.Value == want && label.Layer == 2 {
				return true
			}
		}
		return false
	}
	calloutEditID := cardSourceEditButtons.At(calloutIdx)
	state.preferences.Language = "en"
	state.invalidator.Invalidate()
	_ = driver.Pump()
	_ = hs.Rest()
	enHit, ok := findCardEditHit(calloutEditID)
	if !ok || !strings.HasPrefix(enHit.Label, "Edit card source ") || !hasCardEditCaption("Edit") {
		t.Fatalf("expected English card edit hit %v with prefix 'Edit card source ' and layer-2 'Edit' caption, got ok=%v label=%q", calloutEditID, ok, enHit.Label)
	}
	state.preferences.Language = "zh"
	state.invalidator.Invalidate()
	_ = driver.Pump()
	_ = hs.Rest()
	zhHit, ok := findCardEditHit(calloutEditID)
	if !ok || !strings.HasPrefix(zhHit.Label, "编辑卡片源码 ") || !hasCardEditCaption("编辑") {
		t.Fatalf("expected Chinese card edit hit %v with prefix '编辑卡片源码 ' and layer-2 '编辑' caption, got ok=%v label=%q", calloutEditID, ok, zhHit.Label)
	}

	// Editing a code group's content prunes its stale tab-state key without dropping the other group's state.
	state.cards.codeGroupTabs["999999:stale#0"] = 1
	beforeTabs := len(state.cards.codeGroupTabs)
	if beforeTabs != 3 {
		t.Fatalf("expected 3 codeGroupTabs entries before prune (2 active + 1 closed-tab stale), got %d (%v)", beforeTabs, state.cards.codeGroupTabs)
	}
	npmIdx := strings.Index(state.session.Current().Text(), "npm install markstack-cli")
	if npmIdx < 0 {
		t.Fatal("missing npm snippet")
	}
	if err := state.session.Current().EditRange(npmIdx, npmIdx+len("npm install markstack-cli"), "npm install markstack-next"); err != nil {
		t.Fatal(err)
	}
	state.preview.layoutKey = previewLayoutKey{}
	state.invalidator.Invalidate()
	_ = driver.Pump()
	_ = hs.Rest()
	if got := len(state.cards.codeGroupTabs); got != 1 {
		t.Fatalf("expected stale and closed-tab codeGroupTabs keys to be pruned leaving 1 active group, got %d (%v)", got, state.cards.codeGroupTabs)
	}
	if !hasText(driver, "rs-variant-two") {
		t.Fatal("pruning stale codeGroupTabs dropped active selection on untouched MkDocs tab group")
	}
	// Restore original npm text so later callout drawer check runs on expected document.
	if err := state.session.Current().EditRange(npmIdx, npmIdx+len("npm install markstack-next"), "npm install markstack-cli"); err != nil {
		t.Fatal(err)
	}
	state.preview.layoutKey = previewLayoutKey{}
	state.invalidator.Invalidate()
	_ = driver.Pump()
	_ = hs.Rest()

	// Click the one-click "编辑" button on the read-only dialect callout card.
	clickID(t, driver, cardSourceEditButtons.At(calloutIdx))
	_ = hs.Rest()
	if state.sourceLocation == nil || state.sourceLocation.editor == nil {
		t.Fatal("clicking card '编辑' button did not open in-place Block Source Drawer")
	}
	snippet := state.sourceLocation.editor.CommittedString()
	if !strings.Contains(snippet, "原始卡片正文内容") {
		t.Fatalf("drawer snippet = %q, missing callout source", snippet)
	}
	setEditorAllText(state.sourceLocation.editor, strings.Replace(snippet, "原始卡片正文内容", "原位局部微编辑已生效", 1))
	clickID(t, driver, sourceLocationApplyID)
	_ = hs.Rest()

	if state.sourceLocation != nil {
		t.Fatal("expected Block Source Drawer to close after applying edit")
	}
	if !hasText(driver, "原位局部微编辑已生效") {
		t.Fatal("updated callout body did not re-project onto rendered canvas")
	}
	wantDoc := prefix + codeGroupAndTabs + "::: warning 注意事项\n原位局部微编辑已生效\n:::\n"
	if got := state.session.Current().Text(); got != wantDoc {
		t.Fatalf("byte-lossless range patch mismatch:\ngot:  %q\nwant: %q", got, wantDoc)
	}
}

func TestSourceDrawerPreservesCRLFAndUTF8BOM(t *testing.T) {
	const crlf = "\xef\xbb\xbf# Title\r\n\r\nalpha beta\r\n\r\n::: warning Note\r\nold body\r\n:::\r\n\r\ntail\r\n"
	alphaIdx := strings.Index(crlf, "alpha beta")
	bs, be := enclosingSourceDrawerBounds(crlf, alphaIdx+2, alphaIdx+5)
	if got := crlf[bs:be]; got != "alpha beta" {
		t.Fatalf("CRLF paragraph drawer bounds = %q, want %q", got, "alpha beta")
	}

	// Zero-length selection at offset 0 (e.g. clicking read-only fallback block) must not panic.
	if zbs, zbe := enclosingSourceDrawerBounds("> - nested item\r\n", 0, 0); zbs != 0 || zbe != len("> - nested item") {
		t.Fatalf("zero-length offset 0 drawer bounds = (%d,%d), want (0,%d)", zbs, zbe, len("> - nested item"))
	}

	// First block immediately following UTF-8 BOM must exclude the BOM from the editable range.
	titleIdx := strings.Index(crlf, "# Title")
	tbs, tbe := enclosingSourceDrawerBounds(crlf, titleIdx, titleIdx+4)
	if tbs != 3 || crlf[tbs:tbe] != "# Title" {
		t.Fatalf("BOM first-block drawer bounds = (%d,%d) %q, want (3,10) \"# Title\"", tbs, tbe, crlf[tbs:tbe])
	}

	// End-to-end drawer apply on CRLF + BOM document preserves BOM, CRLF, and exact trailing char.
	t.Setenv("VIVA_HEADLESS", "1")
	privDir := filepath.Join(t.TempDir(), "private")
	t.Setenv("MARKSTACK_SETTINGS_PATH", filepath.Join(privDir, "settings.json"))
	t.Setenv("MARKSTACK_RECOVERY_PATH", filepath.Join(privDir, "recovery.json"))
	t.Setenv("MARKSTACK_SESSION_PATH", filepath.Join(privDir, "session.json"))
	t.Setenv("MARKSTACK_RECENT_PATH", filepath.Join(privDir, "recent.json"))

	docPath := filepath.Join(t.TempDir(), "crlf-bom.md")
	if err := os.WriteFile(docPath, []byte(crlf), 0o644); err != nil {
		t.Fatal(err)
	}
	state := newModel()
	t.Cleanup(state.shutdownBackground)
	if !state.openFile(docPath) {
		t.Fatalf("openFile failed: %s", state.message)
	}
	curText := state.session.Current().Text()
	inMemAlpha := strings.Index(curText, "alpha beta")
	state.revealSourceLocation(inMemAlpha+1, inMemAlpha+4, "edit CRLF paragraph")
	if got := state.sourceLocation.editor.CommittedString(); got != "alpha beta" {
		t.Fatalf("drawer editor snippet = %q, want %q", got, "alpha beta")
	}
	setEditorAllText(state.sourceLocation.editor, "gamma")
	if !state.applyBlockSourceDrawer() {
		t.Fatalf("applyBlockSourceDrawer failed: %s", state.message)
	}
	wantMem := strings.Replace(curText, "alpha beta", "gamma", 1)
	if got := state.session.Current().Text(); got != wantMem {
		t.Fatalf("CRLF drawer apply corrupted text:\ngot:  %q\nwant: %q", got, wantMem)
	}
	// Multi-line dialect card round-trip on CRLF + verify on-disk UTF-8 BOM + CRLF.
	warnStart := strings.Index(wantMem, "::: warning Note")
	warnEnd := strings.Index(wantMem, "\r\n\r\ntail") + 2
	state.revealSourceLocation(warnStart, warnEnd, "edit CRLF callout")
	setEditorAllText(state.sourceLocation.editor, "::: warning Note\nnew body\n:::")
	if !state.applyBlockSourceDrawer() {
		t.Fatalf("applyBlockSourceDrawer on callout failed: %s", state.message)
	}
	state.saveActive(false)
	if state.session.Current().Dirty() {
		t.Fatalf("saveActive left document dirty: %s", state.message)
	}
	diskBytes, err := os.ReadFile(docPath)
	if err != nil {
		t.Fatal(err)
	}
	wantDisk := strings.Replace(strings.Replace(crlf, "alpha beta", "gamma", 1), "old body", "new body", 1)
	if string(diskBytes) != wantDisk {
		t.Fatalf("on-disk CRLF/BOM round-trip mismatch:\ngot:  %q\nwant: %q", string(diskBytes), wantDisk)
	}
}

func TestHasTechnicalSyntaxSingleCharSetextUnderline(t *testing.T) {
	for _, positive := range []string{
		"Title\n=",
		"Title\n=\n",
		"Title\r\n=\r\n",
		"Subtitle\n-",
		"Subtitle\n   -  \n",
		"Title\n===\n",
		"Subtitle\n---\n",
	} {
		if !markdownview.HasTechnicalSyntax(positive) {
			t.Errorf("hasTechnicalSyntax(%q) = false, want true", positive)
		}
	}
	for _, plain := range []string{
		"Just a paragraph without underline",
		"- list item one\n- list item two\n",
		"Title\n    =\n",
		"a - b\nc = d\n",
		"Title\n- not underline\n",
	} {
		if markdownview.HasTechnicalSyntax(plain) {
			t.Errorf("hasTechnicalSyntax(%q) = true, want false", plain)
		}
	}
}
