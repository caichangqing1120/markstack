package main

import (
	"context"
	"encoding/binary"
	"fmt"
	"hash/fnv"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/base"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"

	"markstack/internal/buildinfo"
	"markstack/internal/crashlog"
	"markstack/internal/diagnostics"
	"markstack/internal/icons"
	"markstack/internal/markdownedit"
	"markstack/internal/session"
	"markstack/internal/spell"
	"markstack/internal/workspace"
)

const markstackRepoURL = "https://github.com/caichangqing1120/markstack"

var (
	spellCheckToggleID    = controlTree.ID(page, "spell-check-toggle")
	autoPairsToggleID     = controlTree.ID(page, "auto-pairs-toggle")
	smartPunctToggleID    = controlTree.ID(page, "smart-punct-toggle")
	punctCompAllID        = controlTree.ID(page, "punct-comp-all")
	punctCompEdgesID      = controlTree.ID(page, "punct-comp-edges")
	punctCompOffID        = controlTree.ID(page, "punct-comp-off")
	pdfTechID             = controlTree.ID(page, "pdf-tech")
	pdfOfficialID         = controlTree.ID(page, "pdf-official")
	crashViewBtnID        = controlTree.ID(page, "crash-banner-view")
	crashCopyBtnID        = controlTree.ID(page, "crash-banner-copy")
	crashIssueBtnID       = controlTree.ID(page, "crash-banner-issue")
	crashDismissBtnID     = controlTree.ID(page, "crash-banner-dismiss")
	crashModalCloseID     = controlTree.ID(page, "crash-modal-close")
	crashModalCopyID      = controlTree.ID(page, "crash-modal-copy")
	crashModalBackdropID  = controlTree.ID(page, "crash-modal-backdrop")
	renderedSpellItems    = controlTree.Sub(page, controlTree.Name("rendered-spell-items"))
	renderedSpellLearnID  = controlTree.ID(page, "rendered-spell-learn")
	renderedSpellIgnoreID = controlTree.ID(page, "rendered-spell-ignore")
	spellWaveColorLight   = ui.RGBA(220, 38, 38, 0.82)
	spellWaveColorDark    = ui.RGBA(248, 113, 113, 0.85)
	processStartupBegin   = time.Now()
)

type spellContextTarget struct {
	active      bool
	word        string
	sourceStart int
	sourceEnd   int
	suggestions []string
}

// studioAux holds cohesive runtime services (spell check, crash logging, local-only
// diagnostics, and startup instrumentation) plus minor misc state so model stays compact.
type studioAux struct {
	dailyNoteClock  time.Time
	appliedBodyFont string
	fontFamilies    []string

	spellChecker    spell.Checker
	spellDictPath   string
	spellIdleUntil  time.Time
	spellTimer      *time.Timer
	spellDrawCount  int
	spellMenuTarget spellContextTarget
	spellMu         sync.Mutex
	spellResults    map[uint64][]spell.Misspelling
	spellPending    map[uint64]struct{}
	spellSeq        uint64

	crashStore       *crashlog.Store
	pendingCrash     *crashlog.Report
	crashRecoveredN  int
	crashModalOpen   bool
	crashModalReport string

	diag *diagnostics.Store

	measureStartup   bool
	startupBegin     time.Time
	startupLogged    bool
	firstFrameLogged bool
}

func initRuntimeServices(state *model, configDir string, recoveredDocs int) {
	if configDir != "" {
		state.aux.spellDictPath = filepath.Join(configDir, "dictionary.txt")
		meta := crashlog.Metadata{
			Version:     buildinfo.Version,
			Commit:      buildinfo.Commit,
			VivaVersion: buildinfo.VivaVersion(),
		}
		if store, err := crashlog.Install(filepath.Join(configDir, "crashes"), meta); err == nil {
			state.aux.crashStore = store
			loadPendingCrashReport(state, recoveredDocs)
		}
		state.aux.diag = diagnostics.Open(filepath.Join(configDir, "diagnostics.json"))
		state.aux.diag.IncSession()
		if state.aux.pendingCrash != nil {
			state.aux.diag.IncCrash()
		}
		_ = state.aux.diag.Save()
	}
}

func shutdownRuntimeServices(state *model) {
	if state.aux.spellTimer != nil {
		state.aux.spellTimer.Stop()
		state.aux.spellTimer = nil
	}
	if state.aux.diag != nil {
		_ = state.aux.diag.Save()
	}
	if state.aux.crashStore != nil {
		_ = state.aux.crashStore.Close()
		state.aux.crashStore = nil
	}
}

func loadPendingCrashReport(state *model, recoveredDocs int) {
	if state.aux.crashStore == nil {
		return
	}
	reports := state.aux.crashStore.PendingReports()
	if len(reports) == 0 {
		return
	}
	latest := reports[0]
	state.aux.pendingCrash = &latest
	state.aux.crashRecoveredN = max(0, recoveredDocs)
}

func recordCommandForCrashLog(state *model, name string) {
	if state != nil && state.aux.crashStore != nil {
		state.aux.crashStore.RecordCommand(name)
	}
}

// safeGo launches fn in a goroutine with panic recovery that writes a strictly redacted
// crash report to crashlog without exposing document content or raw filesystem paths.
func safeGo(state *model, name string, fn func()) {
	go func() {
		defer func() {
			if r := recover(); r != nil {
				stack := debug.Stack()
				if state != nil {
					if state.aux.crashStore != nil {
						if _, err := state.aux.crashStore.WriteRecovered(name, r, stack); err == nil {
							_ = state.dispatchUIAsync(context.Background(), func() {
								loadPendingCrashReport(state, len(state.session.Tabs))
								if state.aux.diag != nil {
									state.aux.diag.IncCrash()
									_ = state.aux.diag.Save()
								}
								state.invalidator.Invalidate()
							})
						}
					}
				}
			}
		}()
		fn()
	}()
}

// recoverPanicForReport records a panic directly (used on the UI boundary and in tests).
func recoverPanicForReport(state *model, name string, panicVal any, stack []byte) (string, error) {
	if state == nil || state.aux.crashStore == nil {
		return "", os.ErrInvalid
	}
	p, err := state.aux.crashStore.WriteRecovered(name, panicVal, stack)
	if err != nil {
		return "", err
	}
	loadPendingCrashReport(state, len(state.session.Tabs))
	if state.aux.diag != nil {
		state.aux.diag.IncCrash()
		_ = state.aux.diag.Save()
	}
	return p, nil
}

func ensureSpellChecker(state *model) spell.Checker {
	if state.aux.spellChecker == nil {
		state.aux.spellChecker = spell.NewSystemChecker(state.aux.spellDictPath)
	}
	return state.aux.spellChecker
}

func activeSpellChecker(state *model) spell.Checker {
	if state == nil {
		return nil
	}
	checker := state.aux.spellChecker
	if checker == nil {
		if isVivaHeadlessBuild || os.Getenv("VIVA_HEADLESS") == "1" {
			return nil
		}
		checker = ensureSpellChecker(state)
	}
	if checker == nil || !checker.Available() {
		return nil
	}
	return checker
}

func invalidateSpellCache(state *model) {
	if state == nil {
		return
	}
	state.aux.spellMu.Lock()
	state.aux.spellSeq++
	clear(state.aux.spellResults)
	clear(state.aux.spellPending)
	state.aux.spellMu.Unlock()
}

func hasASCIILatinLetter(s string) bool {
	for i := 0; i < len(s); i++ {
		b := s[i]
		if (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z') {
			return true
		}
	}
	return false
}

// lookupOrScheduleSpell returns cached misspellings without blocking the UI paint thread.
// Cache misses schedule a background check via safeGo and trigger Invalidate when ready.
func lookupOrScheduleSpell(state *model, checker spell.Checker, text string) ([]spell.Misspelling, bool) {
	if text == "" || !hasASCIILatinLetter(text) {
		return nil, true
	}
	state.aux.spellMu.Lock()
	seq := state.aux.spellSeq
	h := fnv.New64a()
	var buf [16]byte
	binary.LittleEndian.PutUint64(buf[0:8], seq)
	binary.LittleEndian.PutUint64(buf[8:16], uint64(len(text)))
	_, _ = h.Write(buf[:])
	_, _ = h.Write([]byte(text))
	key := h.Sum64()

	if res, ok := state.aux.spellResults[key]; ok {
		state.aux.spellMu.Unlock()
		return res, true
	}
	if _, inflight := state.aux.spellPending[key]; inflight {
		state.aux.spellMu.Unlock()
		return nil, false
	}
	if state.aux.spellResults == nil {
		state.aux.spellResults = make(map[uint64][]spell.Misspelling, 64)
	}
	if state.aux.spellPending == nil {
		state.aux.spellPending = make(map[uint64]struct{}, 16)
	}
	state.aux.spellPending[key] = struct{}{}
	state.aux.spellMu.Unlock()

	safeGo(state, "spell.check", func() {
		misses := checker.Check(context.Background(), text, "en")
		shouldInvalidate := false
		state.aux.spellMu.Lock()
		if state.aux.spellSeq == seq {
			if len(state.aux.spellResults) >= 512 {
				clear(state.aux.spellResults)
			}
			state.aux.spellResults[key] = misses
			shouldInvalidate = len(misses) > 0
		}
		delete(state.aux.spellPending, key)
		state.aux.spellMu.Unlock()
		if shouldInvalidate {
			state.invalidator.Invalidate()
		}
	})
	return nil, false
}

func scheduleSpellCheckDebounce(state *model) {
	if state == nil || !state.preferences.SpellCheckEnabled() {
		return
	}
	state.aux.spellIdleUntil = time.Now().Add(300 * time.Millisecond)
	if state.aux.spellTimer != nil {
		state.aux.spellTimer.Stop()
	}
	state.aux.spellTimer = time.AfterFunc(310*time.Millisecond, func() {
		state.invalidator.Invalidate()
	})
}

func paintWavyUnderline(canvas *gfx.Canvas, bounds ui.Rect, color ui.Color) {
	if bounds.Width < 2 {
		return
	}
	baseY := bounds.Y + bounds.Height - 2
	const step = float32(3)
	up := false
	for x := bounds.X; x < bounds.Right(); x += step {
		segW := min(step, bounds.Right()-x)
		y := baseY
		if up {
			y -= 1.2
		}
		canvas.Fill(ui.Rect{X: x, Y: y, Width: segW, Height: 1.2}, color)
		up = !up
	}
}

// paintRenderedSpellUnderlines draws red wavy underlines on misspelled Latin words
// inside visible prose blocks (both plain BlockView and CJK-Latin technical runs),
// using non-blocking background cached results.
func paintRenderedSpellUnderlines(state *model, canvas *gfx.Canvas, originX, originY float32, clip ui.Rect, activeRichIdx int) {
	if state == nil || !state.preferences.SpellCheckEnabled() || state.mode != renderedMode {
		return
	}
	if !state.aux.spellIdleUntil.IsZero() && time.Now().Before(state.aux.spellIdleUntil) {
		return
	}
	checker := activeSpellChecker(state)
	if checker == nil {
		return
	}
	color := spellWaveColorLight
	if state.dark {
		color = spellWaveColorDark
	}
	view := &state.preview
	drawn := 0
	for index := view.firstVisible(clip.Y - originY); index < len(view.blocks); index++ {
		if index == activeRichIdx {
			continue
		}
		block := &view.blocks[index]
		top := originY + block.top
		if top > clip.Y+clip.Height {
			break
		}
		if top+block.height < clip.Y || block.lazyPending || block.card.label != "" {
			continue
		}
		if block.kind != markdown.Paragraph && block.kind != markdown.Heading && block.kind != markdown.Item {
			continue
		}
		if block.vector.Width > 0 || block.image.Width > 0 || len(block.inline) > 0 {
			continue
		}
		baseX := originX + block.inset + block.centerX
		if len(block.technical) > 0 {
			for _, run := range block.technical {
				if run.mono || run.scene.Width > 0 || run.text == "" {
					continue
				}
				misses, ok := lookupOrScheduleSpell(state, checker, run.text)
				if !ok || len(misses) == 0 {
					continue
				}
				for _, m := range misses {
					if m.Start < 0 || m.End <= m.Start || m.End > len(run.text) {
						continue
					}
					x0 := canvas.TextWidthStyle(run.text[:m.Start], run.style)
					x1 := canvas.TextWidthStyle(run.text[:m.End], run.style)
					if x1 > x0 {
						paintWavyUnderline(canvas, ui.Rect{
							X:      baseX + run.bounds.X + x0,
							Y:      top + run.bounds.Y,
							Width:  x1 - x0,
							Height: run.bounds.Height,
						}, color)
						drawn++
					}
				}
			}
			continue
		}
		visible := renderedProseMaskForSpell(&state.parsed, index)
		if visible == "" || block.view.TextLen() != len(visible) {
			continue
		}
		misses, ok := lookupOrScheduleSpell(state, checker, visible)
		if !ok || len(misses) == 0 {
			continue
		}
		for _, m := range misses {
			if m.Start < 0 || m.End <= m.Start || m.End > block.view.TextLen() {
				continue
			}
			view.reuse.markedCanvas.Reset()
			view.reuse.markedMeasure.canvas = canvas
			view.reuse.markedCanvas.SetTextEngine(&view.reuse.markedMeasure)
			paint := components.MarkdownPaint{
				X: baseX, Y: top,
				Look:      components.MarkdownLook{Selection: color},
				Selection: base.TextRange{Anchor: m.Start, Focus: m.End},
			}
			block.view.Paint(&view.reuse.markedCanvas, paint)
			for _, rect := range view.reuse.markedCanvas.Rectangles() {
				if rect.Color == color {
					paintWavyUnderline(canvas, rect.Bounds, color)
					drawn++
				}
			}
		}
	}
	state.aux.spellDrawCount = drawn
}

// renderedProseMaskForSpell builds a string of identical byte length to renderedPlain
// while masking inline code spans (markdown.Mono) with spaces so spell check skips inline
// code while keeping exact 1:1 byte offsets for block.view underline geometry.
func renderedProseMaskForSpell(doc *markdown.Document, blockIndex int) string {
	if doc == nil || blockIndex < 0 || blockIndex >= len(doc.Blocks) {
		return ""
	}
	spans := doc.Spans(&doc.Blocks[blockIndex])
	if len(spans) == 0 {
		return ""
	}
	var b strings.Builder
	for _, sp := range spans {
		if sp.Style&markdown.Mono != 0 {
			for i := 0; i < len(sp.Text); i++ {
				b.WriteByte(' ')
			}
		} else {
			b.WriteString(sp.Text)
		}
	}
	return b.String()
}

// buildSourceSpellDecorations returns native CodeEditor underline decorations for
// misspelled Latin words in source/split mode without blocking the UI thread.
func buildSourceSpellDecorations(state *model, value string) *components.CodeEditorDecorations {
	if state == nil || !state.preferences.SpellCheckEnabled() || value == "" {
		return nil
	}
	if !state.aux.spellIdleUntil.IsZero() && time.Now().Before(state.aux.spellIdleUntil) {
		return nil
	}
	checker := activeSpellChecker(state)
	if checker == nil {
		return nil
	}
	checkSlice := value
	baseOffset := 0
	const maxFullSourceSpellBytes = 256 << 10
	if len(value) > maxFullSourceSpellBytes {
		firstLine, lastLine := state.source.VisibleLines()
		startByte, endByte := lineRangeByteBounds(value, max(0, firstLine-10), lastLine+20)
		checkSlice = value[startByte:endByte]
		baseOffset = startByte
	}
	misses, ok := lookupOrScheduleSpell(state, checker, checkSlice)
	if !ok {
		return nil
	}
	if state.mode == editMode {
		state.aux.spellDrawCount = len(misses)
	}
	if len(misses) == 0 {
		return nil
	}
	spans := make([]text.Span, 0, len(misses))
	prevEnd := 0
	for _, m := range misses {
		s, e := baseOffset+m.Start, baseOffset+m.End
		if s < prevEnd || s < 0 || e <= s || e > len(value) {
			continue
		}
		spans = append(spans, text.Span{Start: s, End: e})
		prevEnd = e
	}
	if len(spans) == 0 {
		return nil
	}
	color := spellWaveColorLight
	if state.dark {
		color = spellWaveColorDark
	}
	return &components.CodeEditorDecorations{
		IndicatorLayers: []components.CodeEditorIndicatorLayer{{
			Spans: spans,
			Color: color,
			Style: components.CodeEditorUnderline,
		}},
	}
}

func lineRangeByteBounds(s string, firstLine, lastLine int) (int, int) {
	line := 0
	start := 0
	startSet := firstLine <= 0
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			line++
			if !startSet && line >= firstLine {
				start = i + 1
				startSet = true
			}
			if line > lastLine {
				return start, i
			}
		}
	}
	if !startSet {
		return len(s), len(s)
	}
	return start, len(s)
}

func resolveSourceSpellTarget(state *model, source string, byteOffset int) spellContextTarget {
	if state == nil || !state.preferences.SpellCheckEnabled() || source == "" || byteOffset < 0 || byteOffset > len(source) {
		return spellContextTarget{}
	}
	checker := activeSpellChecker(state)
	if checker == nil {
		return spellContextTarget{}
	}
	// Bound synchronous right-click check to a 4KB window around byteOffset on huge files.
	winStart := max(0, byteOffset-2048)
	for winStart > 0 && source[winStart-1] != '\n' {
		winStart--
	}
	winEnd := min(len(source), byteOffset+2048)
	for winEnd < len(source) && source[winEnd] != '\n' {
		winEnd++
	}
	localOff := byteOffset - winStart
	misses := checker.Check(context.Background(), source[winStart:winEnd], "en")
	for _, m := range misses {
		if localOff >= m.Start && localOff <= m.End {
			suggs := checker.Suggest(m.Word, "en")
			if len(suggs) > 4 {
				suggs = suggs[:4]
			}
			return spellContextTarget{
				active:      true,
				word:        m.Word,
				sourceStart: winStart + m.Start,
				sourceEnd:   winStart + m.End,
				suggestions: suggs,
			}
		}
	}
	return spellContextTarget{}
}

// resolveSpellMenuTarget inspects the word under the caret inside menu.value and maps it
// back to exact document byte offsets for atomic ApplyPatches replacement.
func resolveSpellMenuTarget(state *model, menu renderedContextMenu) spellContextTarget {
	if state == nil || !state.preferences.SpellCheckEnabled() || menu.target != richInputID || !state.renderedContextMatches(menu) {
		return spellContextTarget{}
	}
	checker := state.aux.spellChecker
	if checker == nil {
		if os.Getenv("VIVA_HEADLESS") == "1" {
			return spellContextTarget{}
		}
		checker = ensureSpellChecker(state)
	}
	if !checker.Available() || menu.value == "" {
		return spellContextTarget{}
	}
	caretRune := min(menu.selection.Start, menu.selection.End)
	caretByte := byteOffsetOfRune(menu.value, caretRune)
	misses := checker.Check(context.Background(), menu.value, "en")
	for _, m := range misses {
		if caretByte >= m.Start && caretByte <= m.End {
			locator := markdownedit.NewLocator([]byte(menu.source))
			index := locator.BlockAt(menu.blockStart)
			if index < 0 {
				return spellContextTarget{}
			}
			block := locator.Blocks[index]
			if !block.Editable || block.Start != menu.blockStart || block.End != menu.blockEnd || block.Visible != menu.value {
				return spellContextTarget{}
			}
			start := locator.VisibleToSource(index, m.Start)
			end := locator.VisibleToSourceUpstream(index, m.End)
			if start < block.Start || end > block.End || start >= end || menu.source[start:end] != m.Word {
				return spellContextTarget{}
			}
			suggs := checker.Suggest(m.Word, "en")
			if len(suggs) > 4 {
				suggs = suggs[:4]
			}
			return spellContextTarget{
				active:      true,
				word:        m.Word,
				sourceStart: start,
				sourceEnd:   end,
				suggestions: suggs,
			}
		}
	}
	return spellContextTarget{}
}

// applySpellReplacement applies a spell-check replacement atomically through Document.ApplyPatches
// so it preserves untouched bytes/BOM/CRLF and participates in single-step undo.
func applySpellReplacement(state *model, target spellContextTarget, replacement string) bool {
	if state == nil || !target.active {
		return false
	}
	doc := state.session.Current()
	if doc == nil || doc.ReadOnly() {
		return false
	}
	src := doc.Text()
	if target.sourceStart < 0 || target.sourceEnd > len(src) || target.sourceStart >= target.sourceEnd {
		return false
	}
	if src[target.sourceStart:target.sourceEnd] != target.word {
		return false
	}
	beforeRuneStart := utf8.RuneCountInString(src[:target.sourceStart])
	beforeRuneEnd := beforeRuneStart + utf8.RuneCountInString(target.word)
	afterRune := beforeRuneStart + utf8.RuneCountInString(replacement)
	if err := doc.ApplyPatches(
		[]session.Patch{{Start: target.sourceStart, End: target.sourceEnd, Text: replacement}},
		text.Range{Start: beforeRuneStart, End: beforeRuneEnd},
		text.Range{Start: afterRune, End: afterRune},
	); err != nil {
		return false
	}
	if state.rich.active && state.rich.documentID == doc.ID {
		state.rich.active = false
		state.rich.input = nil
	}
	syncDocumentFind(state)
	state.invalidator.Invalidate()
	return true
}

func paintCrashRecoveryBanner(state *model, canvas *gfx.Canvas, palette colors, bounds ui.Rect, reserve func(float32, ui.Color, ui.Color) ui.Rect) ui.Rect {
	if state == nil || state.aux.pendingCrash == nil {
		return bounds
	}
	rep := *state.aux.pendingCrash
	local := state.local
	bar := reserve(36, palette.warningBg, palette.warning.WithAlpha(0.35)).Inset(gfx.Insets{Left: 14, Right: 14})
	xRight := bar.Right()
	placeBtn := func(id gfx.ID, label string, w float32, fn func()) {
		xRight -= w
		button(canvas, id, label, ui.Rect{X: xRight, Y: bar.Y + 6, Width: w, Height: 24}, false, palette, fn)
		xRight -= 6
	}
	placeBtn(crashDismissBtnID, local("忽略", "Dismiss"), 56, func() {
		if state.aux.crashStore != nil {
			_ = state.aux.crashStore.Acknowledge(rep.Path)
		}
		state.aux.pendingCrash = nil
		state.aux.crashModalOpen = false
	})
	placeBtn(crashIssueBtnID, local("预填 Issue", "File Issue"), 84, func() {
		_ = app.OpenURL(crashlog.BuildGitHubIssueURL(markstackRepoURL, rep))
	})
	placeBtn(crashCopyBtnID, local("复制", "Copy"), 56, func() {
		_ = app.SetClipboardText(rep.Content)
		state.showToast("已复制脱敏崩溃报告", "Copied redacted crash report")
	})
	placeBtn(crashViewBtnID, local("查看报告", "View Report"), 78, func() {
		state.aux.crashModalReport = rep.Content
		state.aux.crashModalOpen = true
	})
	msg := fmt.Sprintf(local("上次异常退出，已恢复 %d 个文档（报告已脱敏，不含文档内容）", "Recovered %d document(s) after unexpected exit (report is redacted)"), state.aux.crashRecoveredN)
	canvas.DrawIcon(icons.Info, ui.Rect{X: bar.X, Y: bar.Y + (bar.Height-14)/2, Width: 14, Height: 14}, palette.warning)
	canvas.Label(ellipsize(canvas, msg, max(40, xRight-(bar.X+22)-4), palette.textSize(12)),
		ui.Rect{X: bar.X + 22, Y: bar.Y, Width: max(40, xRight-(bar.X+22)-4), Height: bar.Height},
		gfx.TextStyle{Size: palette.textSize(12), Weight: gfx.WeightMedium, Color: palette.ink})
	return bounds
}

func paintCrashReportModal(state *model, canvas *gfx.Canvas, palette colors, viewport ui.Rect) {
	if state == nil || !state.aux.crashModalOpen {
		return
	}
	local := state.local
	canvas.PushLayer(layerModal)
	defer canvas.PopLayer()
	w := min(float32(620), viewport.Width-40)
	h := min(float32(420), viewport.Height-60)
	box, _ := paintModalSurface(canvas, palette, viewport, crashModalBackdropID, local("关闭报告", "Close report"), true, w, h, palette.elevated)
	if canvas.Clicked(crashModalBackdropID) {
		state.aux.crashModalOpen = false
		return
	}
	canvas.Label(local("诊断 / 崩溃报告（已脱敏）", "Diagnostic / Crash Report (Redacted)"),
		ui.Rect{X: box.X + 16, Y: box.Y + 12, Width: box.Width - 110, Height: 22},
		gfx.TextStyle{Size: palette.textSize(14), Weight: gfx.WeightSemibold, Color: palette.ink})
	button(canvas, crashModalCloseID, local("关闭", "Close"), ui.Rect{X: box.Right() - 72, Y: box.Y + 10, Width: 56, Height: 26}, false, palette, func() {
		state.aux.crashModalOpen = false
	})
	button(canvas, crashModalCopyID, local("复制全部", "Copy All"), ui.Rect{X: box.Right() - 154, Y: box.Y + 10, Width: 76, Height: 26}, true, palette, func() {
		_ = app.SetClipboardText(state.aux.crashModalReport)
		state.showToast("已复制到剪贴板", "Copied to clipboard")
	})
	body := ui.Rect{X: box.X + 16, Y: box.Y + 46, Width: box.Width - 32, Height: box.Height - 62}
	canvas.RoundedBorder(body, radiusSM, 1, palette.border, palette.well)
	canvas.Clip(body.Inset(gfx.All(8)))
	lines := strings.Split(state.aux.crashModalReport, "\n")
	y := body.Y + 8
	for _, line := range lines {
		if y > body.Bottom()-8 {
			break
		}
		canvas.Label(ellipsize(canvas, line, body.Width-16, 11), ui.Rect{X: body.X + 8, Y: y, Width: body.Width - 16, Height: 16},
			gfx.TextStyle{Size: 11, Mono: true, Color: palette.inkSecondary})
		y += 16
	}
	canvas.Unclip()
}

func openFeedbackIssuePage(state *model) {
	url := diagnostics.BuildFeedbackURL(markstackRepoURL, buildinfo.Version, buildinfo.Commit)
	_ = app.OpenURL(url)
	state.showToast("已打开发送反馈页面", "Opened feedback page")
}

func exportDiagnosticReport(state *model) string {
	backend := "uninitialized"
	if state.aux.spellChecker != nil {
		backend = state.aux.spellChecker.Backend()
	}
	var c diagnostics.Counters
	if state.aux.diag != nil {
		c = state.aux.diag.Snapshot()
	}
	report := diagnostics.FormatReport(buildinfo.Version, buildinfo.Commit, buildinfo.VivaVersion(), backend, c)
	_ = app.SetClipboardText(report)
	state.aux.crashModalReport = report
	state.aux.crashModalOpen = true
	state.showToast("已生成并复制本地诊断报告（无文档内容）", "Copied local diagnostic report (no document data)")
	return report
}

func logStartupMeasurementIfNeeded(state *model) {
	if state == nil || !state.aux.measureStartup || state.aux.startupLogged {
		return
	}
	start := state.aux.startupBegin
	if start.IsZero() {
		start = processStartupBegin
	}
	elapsed := float64(time.Since(start).Microseconds()) / 1000.0
	if !state.aux.firstFrameLogged {
		state.aux.firstFrameLogged = true
		fmt.Printf("startup_begin_unix_ms=%d\nfirst_frame_ms=%.2f\n", start.UnixMilli(), elapsed)
	}
	if state.session.Current() != nil {
		state.aux.startupLogged = true
		fmt.Printf("interactive_ms=%.2f\n", elapsed)
	}
}

func filterStartupArgs(args []string) (rest []string, measure bool) {
	for _, a := range args {
		if a == "--measure-startup" {
			measure = true
			continue
		}
		rest = append(rest, a)
	}
	return rest, measure
}

func spellContextRuneCount(s string) int { return utf8.RuneCountInString(s) }
func spellIsMarkdownDoc(doc *session.Document) bool {
	return doc != nil && doc.Kind == workspace.MarkdownKind && !doc.ReadOnly()
}
