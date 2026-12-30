<div align="center">

<img src="assets/markstack-icon.png" width="96" height="96" alt="MarkStack Logo" />

# MarkStack (墨栈)

**A Chinese-first, fully bilingual native Markdown editor built with Go & Viva — open and write, zero data loss, publication-ready typography.**

English | [简体中文](README.zh-CN.md)

[![License](https://img.shields.io/badge/License-Apache_2.0-blue.svg)](LICENSE)
[![Go](https://img.shields.io/badge/Go-1.26+-00ADD8?logo=go&logoColor=white)](https://go.dev/)
[![Platform](https://img.shields.io/badge/Platform-macOS%20%7C%20Windows%20%7C%20Linux-lightgrey)](#installation--first-launch)
[![Zero WebView](https://img.shields.io/badge/Runtime-Native%20GPU%20%28No%20WebView%29-brightgreen)](#core-highlights)

</div>

---

**MarkStack (墨栈)** is a local-first native desktop Markdown editor written in **Go 1.26** and **[Viva](https://github.com/vivaui/viva)** for **macOS, Windows, and Linux**. It ships without Electron or WebView, requires no cloud account, sends zero telemetry, and keeps every `.md` file on disk byte-accurate.

Try the sample documents in [examples/long-form-sample.md](examples/long-form-sample.md) and [examples/中文长文示例.md](examples/中文长文示例.md).

## MarkStack for Lithe

The [Lithe community plugin](plugin/lithe/README.md) opens a native Markdown tab. Open a local Markdown file, choose **MarkStack** in the right tool window and select **Open in MarkStack**. Lithe loads the native view from `lib/markstack.dylib`, `lib/markstack.so` or `lib/markstack.dll` and starts the packaged local process `bin/backend` (`bin/backend.exe` on Windows). The plugin uses Lithe's document buffer, permission prompts and save operations. It needs no network access or separate MarkStack installation.

## What's New in v1.2.25

- **Side-by-side Reading** shows two passages of one document or a second file beside your draft. Press `⌘⌥P` on macOS or `Ctrl+Alt+P` on Windows and Linux.
- Copy a passage from the reference pane and press `Esc` to resume at your original caret. To edit the reference, click a spot and choose **Edit here**.
- Scroll the panes independently, swap them or stack them vertically. Hide and reopen the reference to resume both positions.
- Fixed long paragraphs blocking toolbar clicks and text getting selected when dragging the divider in a narrow window.
- List writing now keeps same-level continuation, nested indentation, Shift+Return soft breaks, IME composition, task items, drag selection, undo and source-preserving history together.
- Deleting list text, markers or empty rows returns to the correct neighboring paragraph without crossing headings, links or code blocks. Large-document deletion avoids repeated full parses.
- List style cards avoid the active editor, virtual empty rows hide unrelated gutter insertion controls, task state refreshes across source, canvas and accessibility, and side-by-side reading highlights the matching reference paragraph.

See the bilingual [release notes](CHANGELOG.md#v1225) for details.

## Screenshots

<p align="center">
  <img src="assets/media/preview-editor-en.png" width="92%" alt="MarkStack English Rendered Canvas" />
</p>

<details open>
<summary><b>Chinese Light & Dark Canvas, Settings Workbench & Command Palette</b></summary>
<p align="center">
  <img src="assets/media/preview-editor.png" width="48%" alt="MarkStack Chinese Light Canvas" />
  <img src="assets/media/preview-editor-dark.png" width="48%" alt="MarkStack Dark Canvas" />
</p>
<p align="center">
  <img src="assets/media/preview-settings.png" width="48%" alt="MarkStack Settings Workbench" />
  <img src="assets/media/preview-palette.png" width="48%" alt="MarkStack Command Palette" />
</p>
</details>

<p align="center">
  <img src="assets/media/preview-sync.png" width="48%" alt="Backup and sync settings with no sync configured" />
  <img src="assets/media/preview-passphrase.png" width="48%" alt="Generated backup passphrase dialog with Copy, Use and Cancel" />
</p>

The passphrase shown is a disposable demo value. Keep your own passphrase private; older backups still require their original passphrase.

## Core Highlights

| Pillar | What MarkStack Does |
| :--- | :--- |
| **1. Open & Write** | Native GPU rendering via Go + Viva (no WebView or Electron) with a **Paper-First** borderless topbar (centered `.md`-hidden single-doc title, Auto-Quiet typing chrome, wide-canvas In-Paper Floating TOC, drag-and-drop Outline reordering with subtree Promote/Demote, and quiet `26px` footer with `DocInfoCard` prose word stats), paired with an instant **`38px` Selection Bubble Menu** (including table-cell inline formatting, `*`/`` ` ``/`~`/`=` auto-wrap & URL paste-to-link) and grouped `/` Slash Menu; zero setup wizard on first launch (creates a local `~/Documents/MarkStack` or `~/Documents/墨栈` starter folder); lock-free background `VaultDaemon` using native OS file watchers (`kqueue` dirty-directory scanning on macOS, `inotify` on Linux, `ReadDirectoryChangesW` on Windows) so typing never stalls on filesystem scans. |
| **2. Zero Data Loss** | Visual edits apply validated byte-range patches (`EditRange` / `ApplyPatches`) that preserve untouched bytes, `UTF-8 BOM`, and `CRLF`/`LF` line endings. Uncommitted IME preedit text never writes to disk (verified across a 100-case IME matrix, a 300-doc bilingual round-trip corpus, and 4 Go fuzz targets). Crashes write redacted local reports with zero document text and offer one-click recovery on next launch. |
| **3. Chinese-First, Bilingual Typography** | Lossless `0.12em` visual CJK-Latin micro-spacing, **CLREQ** punctuation compression (`all` / `edges` / `off`) in PDF/HTML exports & kinsoku line-breaking (keeping live canvas caret geometry jump-free), opt-in IME-safe smart punctuation, unified local proofreading (opt-in Pangu spacing, quote-style checks, workspace `.markstack/writing-terms.md` glossary & repeated-punctuation lint preserving `……` and `——`), bounded-worker zero-CGO native offline Latin spell checking (`NSSpellChecker` on macOS, `ISpellChecker` COM on Windows, `libhunspell` on Linux with graceful fallback), and zero-CGO macOS rich-HTML clipboard paste via `purego` (no `import "C"` in `cmd/markstack/clipboard_html_read_darwin.go`; two platform-specific macOS CGO bridges remain for OS locale in `cmd/markstack/locale_darwin.go` and Trash in `internal/workspace/trash_darwin.go`, both with non-CGO fallbacks, alongside Viva's macOS GUI CGO runtime). |
| **4. One-Click Publish & Export** | Visual Export popover with **`[PDF]` / `[DOCX]` / `[HTML]` format tiles**, plus one-click copy for **WeChat Official Account** (pure inline `style`, zero `<style>`/`class`, inline `<svg>` math & Mermaid, pending local image summary & optional uploader hook), **Zhihu** (strict allowlist + `data-formula`), or **Generic Rich Text** (with quick style chips). Export pure-Go **PDF** with bundled Noto Sans SC and **JetBrains Mono** code font (automatic CJK fallback), system CJK **true bold** headings, **bidirectional internal links** (`#heading` & footnote jumps), adaptive table column widths, automatic figure/table numbering (`Academic` preset default or opt-in), `U+FFFF`+ supplementary-plane vector outline fallback (`/ActualText`), across **5 presets** (`Standard`, `Compact`, `Tech`, `Academic`, and `Official` 156×225 mm — with zero-bloat system CJK serif extraction & toggle in Settings, OS/2 `fsType` checks, and optional Emoji fallback); **DOCX** with **native bottom-of-page footnotes** (`word/footnotes.xml`) and **`PAGE` / `NUMPAGES` footer page numbers**; CSP-safe offline **HTML**; and multi-chapter books via **Manuscript Binder** (chapter word counts, atomic `SUMMARY.md` save, Publication Preview integration, async export, and `GB/T 7714` & `APA` BibTeX). |

## Measured Performance

Two reproducible headless gates measure **Source mode** and **Rendered Canvas Chinese IME** separately on **Apple M4 (macOS, Go 1.26)**:

### Source Mode (`TestPerfGateMatrix`)

Command: `go test -tags 'vivahead perfgate' ./cmd/markstack -count=1 -run '^TestPerfGateMatrix$'`

| Metric | Measured (Headless M4, Source Mode) | Gate Budget |
| :--- | :---: | :---: |
| Model init to first interactive frame (headless) | `43.8 ms` | `< 400 ms` |
| Typing latency (`100 KB` doc, p99) | `0.038 ms` | `< 8 ms` |
| Typing latency (`1 MiB` doc, p99) | `0.265 ms` | `< 16 ms` |
| Open `5 MiB` Markdown file | `91.6 ms` | `< 1 s` |
| `[[` wikilink query across 5,000 notes (p99) | `0.625 ms` (`0` UI FS calls) | `< 16 ms` |
| Idle heap with 10 open tabs | `47.7 MiB` | `< 200 MiB` |

### Rendered Canvas Chinese IME (`TestRenderedIMEPerfGate`)

Command: `go test -tags 'vivahead perfgate' ./cmd/markstack -run '^TestRenderedIMEPerfGate$' -v -count=1 -p=1` (200 preedit steps per corpus on middle plain paragraphs in `renderedMode`; asserts `0` full re-parses, `0` image re-scans, and `1` active-block layout per preedit step):

| Metric | Measured (Headless M4, `renderedMode`) | Gate Budget |
| :--- | :---: | :---: |
| Chinese IME preedit (`100 KiB` doc, p99) | `0.267 ms` (`266.7 µs`, `243 allocs/op`, `11.2 KiB/op`) | `< 8 ms` |
| Chinese IME preedit (`1 MiB` doc, p99) | `0.244 ms` (`244.4 µs`, `243 allocs/op`, `11.3 KiB/op`) | `< 16 ms` |
| Chinese IME preedit (`1 MiB` mixed-media doc, p99) | `0.262 ms` (`261.5 µs`, `277 allocs/op`, `12.8 KiB/op`) | `< 16 ms` |
| Chinese IME preedit (`5 MiB` doc, p95) | `0.190 ms` (`190.0 µs`, p99 `0.288 ms`, `243 allocs/op`, `11.4 KiB/op`) | `< 33 ms` |

> Numbers reflect headless `vivahead` automated tests on Apple M4; real-world startup and GPU frame timing vary by OS, display scale, and system fonts. Use `--measure-startup` to time a GUI launch locally.

## Additional Capabilities & Opt-In Labs

To keep the main writing workspace focused without removing working code, capabilities are organized into two layers:

### Included in Mainline

- **Single-Canvas HTML & Dialect Fusion**: Renders `<mark>`, `<kbd>`, `<span style>`, `<details><summary>`, HTML `<table>`, `<picture>`, `<center>`/`<div align>`, `<img width align>`, Setext headings, `:emoji:` shortcodes, heading `{#id}` anchors, and VitePress / Docusaurus / MkDocs containers (`:::`, `!!!`, `???`, interactive `::: code-group` & `=== "Tab"` cards) inline in standard `.md` files with one-click in-place card source editing (legacy `.mh` files remain supported for opening and editing).
- **Offline Math & Vector Mermaid**: Pure-Go LaTeX formulas (supporting `$`/`$$`, `\(...\)`, `\[...\]`, `\begin{...}`, and academic macros such as `\substack` and modular operators) and **13 Mermaid diagram types** (`flowchart`, `sequenceDiagram`, `stateDiagram-v2`, `classDiagram`, `erDiagram`, `pie`, `mindmap`, `gantt`, `timeline`, `journey`, `quadrantChart`, `gitGraph`, `xychart-beta`).
- **47+ Language Syntax Highlighting & 8 Paired Workbench Themes**: Powered by `chroma/v2`, with **Light / Dark / System** appearance modes, **8 Light/Dark paired whole-workbench themes** (`Paper`, `Warm`, `Mist`, `Pine`, `Graphite`, `Sakura`, `Amber`, `Nord` with 2×4 miniature preview cards), `.markstack/themes/*.json` overrides, and Sans / Serif / Mono body fonts with a live bilingual typography specimen.
- **Side-by-side Reading** lets you keep two passages of one Markdown document in view or read a second document alongside your draft. Choose **View → Side-by-side Reading**, or hover over a file and click **Open to the Side**. Scroll each pane independently. After copying a passage, press `Esc` to resume writing at the original caret. To edit the other pane, click a spot in the text and choose **Edit here**. Two views of the same document share one draft and undo history. Collapse and reopen to resume both positions. Choose **Source and Preview** for synchronized scrolling.
- **Vault, Backlinks & Multi-Window**: `[[` wikilink autocomplete (including Chinese Pinyin initials), `![[note#Section]]` transclusion previews, backlinks, workspace search across **unsaved dirty open buffers** with hit highlighting and direct jump, cross-file regex `$1` **preview replace** via multi-file diff review, drag-and-drop outline reordering & subtree promote/demote, word-level local history diff with selection copy, customizable Daily Note templates (global & `.markstack/templates/daily.md`), global Quick Capture (`Alt + Shift + Space`), native multi-window tab tear-off, and local/HTTP/S3 image upload.
- **AI Co-Writing & E2EE Sync**: Per-clause diff staging (`✓ Accept` / `✕ Reject`), full-document **Diff Replace** for attached AI chat rewrites, and `Mermaid` flowchart/sequence/mindmap templates with cloud API or local CLI providers; AES-256-GCM encrypted `.msbackup` archives and incremental WebDAV / S3 / Git sync with 3-way conflict merge.
- **CLI MCP Stdio**: `--mcp-stdio` remains directly usable for external editors (e.g. `codex mcp add markstack -- "/path/to/markstack" --mcp-stdio`).

### Opt-In Labs (Off by Default)

Enable any of the following in **Settings → Labs** (`settings.json` v5 migrates legacy preferences, `aiGhostText`, and v4→v5 `Primary + F` default shortcut bindings automatically):

- **Knowledge Graph** — Local and global interactive note graph with asynchronous loading and zero background graph rebuilds while off.
- **Inline AI Ghost Text** — Quiet continuation suggestions (auto-triggers at end of line; manual mid-paragraph trigger via `Alt + \` or `Alt + Space`; `Primary + Right` word / `Tab` accept).
- **Manuscript Consistency Audit** — Local cross-chapter broken-link, duplicate-anchor, terminology, and casing-drift checks in Manuscript Binder; zero entrypoints and zero background scans while off.
- **Local MCP HTTP Server** — Loopback `POST /mcp` (`127.0.0.1:27182`); binds no port while off.
- **CSV / TSV Grid View** — Bidirectional table view for `.csv` / `.tsv`; files open as plain text while off.
- **Focus Timer** — `25:00` writing countdown inside the stats popover.

## Keyboard Shortcuts

> `Primary` is `⌘` (Command) on macOS and `Ctrl` on Windows / Linux. Customize all bindings in **Settings → Shortcuts**.

| Action | Default Shortcut |
| :--- | :--- |
| `540px` Command Palette (`#` jumps to headings) | `Primary + Shift + P` |
| Quick Open File / Tab | `Primary + P` |
| Toggle Pinned Formatting Toolbar | `Primary + Shift + M` |
| Toggle Side-by-side Reading | `Primary + Alt + P` |
| Open an outline heading, Quick Open file, or Find match to the side | `Alt + Enter` (`⌥ + Return` on macOS) |
| Toggle Source / Source and Preview / Read Mode | `Primary + Alt + 1` / `2` / `3` |
| Save / Save As | `Primary + S` / `Primary + Shift + S` |
| Global Quick Capture (Daily Note) | `Alt + Shift + Space` |
| Open Today's Daily Note | `Primary + Alt + Y` |
| AI Quick Writing Bar | `Primary + J` |
| Find in Document / Workspace Search & Replace / Filter Files | `Primary + F` / `Primary + Shift + F` / `Primary + Alt + F` |
| Settings | `Primary + ,` |
| Switch Tab 1–9 | `Alt + 1..9` |

## Privacy & Local Diagnostics

- **Zero telemetry, zero automatic network upload.** MarkStack never phones home unless you explicitly check for updates or use a provider you configured (AI, sync, or image host).
- Lightweight anonymous usage counters (session count, mode switches, export counts, crash count) are stored locally in `0600` JSON.
- Crash reports redact local usernames/home paths and record **only** the panic type, stack trace, and last 20 action IDs — never document contents.
- Export or review diagnostics voluntarily from **Settings → About & Updates**, the Command Palette (`Primary + Shift + P`), or the macOS **Help** menu (**Export Diagnostic Report** / **Send Feedback**).

## Installation & First Launch

- **Downloads (mirrored byte-for-byte with shared Ed25519 feed signatures & `SHA256SUMS`)**: [**GitHub Releases**](https://github.com/caichangqing1120/markstack/releases/latest) | [**CNB Mainland China High-Speed Mirror**](https://cnb.cool/caichangqing1120/markstack/-/releases) (switch between **CNB** and **GitHub** anytime in **Settings → About & Updates**, with automatic bidirectional fallback across update checks, delta patches, and full installers).

Pre-built releases are currently **unsigned** (macOS bundles are **ad-hoc signed**; we do not yet hold paid Apple Developer ID or Windows EV certificates). Every release includes a verifiable `SHA256SUMS` file. See [packaging/FIRST_LAUNCH.md](packaging/FIRST_LAUNCH.md) for the full guide.

- **macOS (including macOS 15 Sequoia & newer)**:
  > On macOS 15+, **Control-click → Open** no longer bypasses Gatekeeper.
  1. Drag `MarkStack.app` into `/Applications` and try opening it once (click **Done** on the warning).
  2. Open **System Settings → Privacy & Security**, scroll to **Security**, and click **Open Anyway**.
  3. Or clear quarantine in Terminal after checking `SHA256SUMS`:
     ```sh
     xattr -dr com.apple.quarantine /Applications/MarkStack.app
     open -a /Applications/MarkStack.app
     ```
  4. Or inspect and run the auditable installer script (supports `--source auto|cnb|github` with automatic bidirectional fallback):
     ```sh
     curl -fsSLO https://raw.githubusercontent.com/caichangqing1120/markstack/main/scripts/install-macos.sh
     less install-macos.sh
     bash install-macos.sh               # auto-selects source by locale, or:
     bash install-macos.sh --source cnb  # prefer CNB mainland China mirror first
     ```
- **Windows**: Verify `SHA256SUMS` with `Get-FileHash`, then click **More info → Run anyway** if SmartScreen prompts (portable `.zip` also available).
- **Linux**: Both GitHub Releases and CNB publish `.deb` (`sudo apt install ./markstack_*.deb`) and `.tar.gz` archives. If you prefer an AppImage, build it locally via `scripts/package-appimage.sh` (`chmod +x MarkStack-*.AppImage && ./MarkStack-*.AppImage`).
- **Package manager templates**: Self-hosted templates live in [packaging/homebrew/markstack.rb](packaging/homebrew/markstack.rb), [packaging/scoop/markstack.json](packaging/scoop/markstack.json), and [packaging/winget/caichangqing1120.MarkStack.yaml](packaging/winget/caichangqing1120.MarkStack.yaml). Templates intentionally keep placeholder digests in git until real release `SHA256SUMS` are built; sync or verify them with `node scripts/sync-packaging-manifests.mjs --version <semver> --checksums <SHA256SUMS> [--check]`.

## Build & Verification

Requires **Go 1.26+** and the platform prerequisites documented by Viva.

```sh
# Run from source
go run ./cmd/markstack
go run ./cmd/markstack ./examples

# Run unit & headless vivahead tests
go test -race ./internal/... -count=1
go test -tags vivahead ./cmd/markstack -count=1

# Verify cross-platform compilation and zero-CGO internal packages (note: Viva's macOS GUI runtime plus locale_darwin.go & trash_darwin.go use CGO on darwin)
CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build ./internal/...
GOOS=windows GOARCH=amd64 go build ./...
GOOS=linux GOARCH=amd64 go build ./...

# Run headless performance gates (Source mode & Rendered Canvas Chinese IME)
go test -tags 'vivahead perfgate' ./cmd/markstack -count=1 -p=1 -run '^TestPerfGateMatrix$'
go test -tags 'vivahead perfgate' ./cmd/markstack -count=1 -p=1 -v -run '^TestRenderedIMEPerfGate$'

# Verify bilingual README parity and packaging manifest sync tool
node scripts/check-readme-parity.cjs
node --test scripts/sync-packaging-manifests.test.mjs

# Package unsigned local builds
bash scripts/package.sh --no-sign
bash scripts/package-linux.sh --no-sign amd64
bash scripts/package-appimage.sh amd64 1.2.7 build
bash scripts/package-windows.sh --no-sign amd64
```

## License

MarkStack is licensed under the **[Apache License 2.0](LICENSE)**.

Third-party bundled assets and dependencies remain under their respective licenses:
- **Noto Sans SC Regular** (bundled PDF CJK font): [SIL Open Font License 1.1](internal/bundledfont/font/OFL.txt)
- Desktop fonts under the SIL Open Font License 1.1 include [JetBrains Mono](assets/fonts/OFL.txt) and [Open Sans](assets/fonts/OpenSans-OFL.txt).
- **Lucide Icons**: [ISC License](assets/lucide/LICENSE)
- **MarkVerse functional icons** (adapted) and **multilingual message references**: MIT notices for [icons](assets/markverse-icons/LICENSE) and [message catalogs](internal/i18n/LICENSE.markverse). See [third-party notices](THIRD-PARTY-NOTICES.txt).
- **Viva**, **Chroma**, **Goldmark**, **go-pdf/fpdf**, **purego**, and other Go dependencies declared in [go.mod](go.mod).

## Community

[![LINUX DO Community](assets/badge-linuxdo.svg)](https://linux.do/)

MarkStack recognizes the LINUX DO community and thanks it for providing a place to share and discuss open-source projects.
