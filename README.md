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

## What's New in v1.2.12

- **Clear backup and sync status**: A fresh installation shows “Sync is not configured”; real failures use error warnings, and settings success messages disappear automatically.
- **Generate backup passphrases**: Generate a secure random passphrase in a dialog, copy it explicitly, then choose Use and Save. The dialog reminds you to keep it safe and retain the original passphrase for older backups.
- **Accurate local CLI guidance**: Codex and other local CLI providers manage their own login. MarkStack explains that its credential storage options apply to API/MCP keys.

See the bilingual [release notes](CHANGELOG.md#v1212) for details. The screenshots below were regenerated from this version's UI.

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
| **1. Open & Write** | Native GPU rendering via Go + Viva (no WebView or Electron) with a **Paper-First** borderless topbar (centered `.md`-hidden single-doc title, Auto-Quiet typing chrome, wide-canvas In-Paper Floating TOC, and quiet `26px` footer with `DocInfoCard`), paired with an instant **`38px` Selection Bubble Menu** (`*`/`` ` ``/`~`/`=` auto-wrap & URL paste-to-link) and grouped `/` Slash Menu; zero setup wizard on first launch (creates a local `~/Documents/MarkStack` or `~/Documents/墨栈` starter folder); lock-free background `VaultDaemon` using native OS file watchers (`kqueue`, `inotify`, `ReadDirectoryChangesW`) so typing never stalls on filesystem scans. |
| **2. Zero Data Loss** | Visual edits apply validated byte-range patches (`EditRange` / `ApplyPatches`) that preserve untouched bytes, `UTF-8 BOM`, and `CRLF`/`LF` line endings. Uncommitted IME preedit text never writes to disk (verified across a 100-case IME matrix, a 300-doc bilingual round-trip corpus, and 4 Go fuzz targets). Crashes write redacted local reports with zero document text and offer one-click recovery on next launch. |
| **3. Chinese-First, Bilingual Typography** | Lossless `0.12em` visual CJK-Latin micro-spacing, **CLREQ** punctuation compression (`all` / `edges` / `off`) in PDF/HTML exports & kinsoku line-breaking (keeping live canvas caret geometry jump-free), opt-in IME-safe smart punctuation, repeated-punctuation lint (preserving `……` and `——`), and zero-CGO native offline Latin spell checking (`NSSpellChecker` on macOS, `ISpellChecker` COM on Windows, `libhunspell` on Linux with graceful fallback) across both Rendered and Source modes. |
| **4. One-Click Publish & Export** | Visual Export popover with **`[PDF]` / `[DOCX]` / `[HTML]` format tiles**, plus one-click copy for **WeChat Official Account** (pure inline `style`, zero `<style>`/`class`, inline `<svg>` math & Mermaid, pending local image summary & optional uploader hook), **Zhihu** (strict allowlist + `data-formula`), or **Generic Rich Text** (with quick style chips). Export pure-Go **PDF** with bundled Noto Sans SC across **5 presets** (`Standard`, `Compact`, `Tech`, `Academic`, and `Official` 156×225 mm text-box margin preset — with zero-bloat system CJK serif extraction & toggle in Settings, OS/2 `fsType` license checks, and optional Emoji fallback), **DOCX**, CSP-safe offline **HTML**, and multi-chapter books via **Manuscript Binder** (`GB/T 7714` & `APA` BibTeX). |

## Measured Performance

Measured on **Apple M4 (macOS, Go 1.26)** via the reproducible headless gate (`go test -tags 'vivahead perfgate' ./cmd/markstack -count=1 -run '^TestPerfGateMatrix$'`):

| Metric | Measured (Headless M4) | Gate Budget |
| :--- | :---: | :---: |
| Model init to first interactive frame (headless) | `43.8 ms` | `< 400 ms` |
| Typing latency (`100 KB` doc, p99) | `0.038 ms` | `< 8 ms` |
| Typing latency (`1 MiB` doc, p99) | `0.265 ms` | `< 16 ms` |
| Open `5 MiB` Markdown file | `91.6 ms` | `< 1 s` |
| `[[` wikilink query across 5,000 notes (p99) | `0.625 ms` (`0` UI FS calls) | `< 16 ms` |
| Idle heap with 10 open tabs | `47.7 MiB` | `< 200 MiB` |

> Numbers reflect headless `vivahead` automated tests on Apple M4; real-world startup and GPU frame timing vary by OS, display scale, and system fonts. Use `--measure-startup` to time a GUI launch locally.

## Additional Capabilities & Opt-In Labs

To keep the main writing workspace focused without removing working code, capabilities are organized into two layers:

### Included in Mainline

- **Single-Canvas HTML & Dialect Fusion**: Renders `<mark>`, `<kbd>`, `<span style>`, `<details><summary>`, HTML `<table>`, `<picture>`, `<center>`/`<div align>`, `<img width align>`, Setext headings, `:emoji:` shortcodes, heading `{#id}` anchors, and VitePress / Docusaurus / MkDocs containers (`:::`, `!!!`, `???`, interactive `::: code-group` & `=== "Tab"` cards) inline in standard `.md` files with one-click in-place card source editing (legacy `.mh` files remain supported for opening and editing).
- **Offline Math & Vector Mermaid**: Pure-Go LaTeX formulas (supporting `$`/`$$`, `\(...\)`, `\[...\]`, `\begin{...}`, and academic macros such as `\substack` and modular operators) and 8 Mermaid diagram types (`flowchart`, `sequenceDiagram`, `stateDiagram-v2`, `classDiagram`, `erDiagram`, `pie`, `mindmap`, `gantt`).
- **47+ Language Syntax Highlighting & 8 Paired Workbench Themes**: Powered by `chroma/v2`, with **Light / Dark / System** appearance modes, **8 Light/Dark paired whole-workbench themes** (`Paper`, `Warm`, `Mist`, `Pine`, `Graphite`, `Sakura`, `Amber`, `Nord` with 2×4 miniature preview cards), `.markstack/themes/*.json` overrides, and Sans / Serif / Mono body fonts with a live bilingual typography specimen.
- **Vault, Backlinks & Multi-Window**: `[[` wikilink autocomplete (including Chinese Pinyin initials), `![[note#Section]]` transclusion previews, backlinks, customizable Daily Note templates (global & `.markstack/templates/daily.md`), global Quick Capture (`Alt + Shift + Space`), native multi-window tab tear-off, regex `$1` find/replace, and local/HTTP/S3 image upload.
- **AI Co-Writing & E2EE Sync**: Per-clause diff staging (`✓ Accept` / `✕ Reject`), full-document **Diff Replace** for attached AI chat rewrites, and `Mermaid` flowchart/sequence/mindmap templates with cloud API or local CLI providers; AES-256-GCM encrypted `.msbackup` archives and incremental WebDAV / S3 / Git sync with 3-way conflict merge.
- **CLI MCP Stdio**: `--mcp-stdio` remains directly usable for external editors (e.g. `codex mcp add markstack -- "/path/to/markstack" --mcp-stdio`).

### Opt-In Labs (Off by Default)

Enable any of the following in **Settings → Labs** (`settings.json` v4 migrates legacy preferences and `aiGhostText` automatically):

- **Knowledge Graph** — Local and global interactive note graph with zero background graph rebuilds while off.
- **Inline AI Ghost Text** — Quiet continuation suggestions (`Primary + Right` word / `Tab` accept).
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
| Toggle Source / Split / Read Mode | `Primary + Alt + 1` / `2` / `3` |
| Save / Save As | `Primary + S` / `Primary + Shift + S` |
| Global Quick Capture (Daily Note) | `Alt + Shift + Space` |
| Open Today's Daily Note | `Primary + Alt + Y` |
| AI Quick Writing Bar | `Primary + J` |
| Filter Files / Workspace Search / Find & Regex Replace | `Primary + F` / `Primary + Shift + F` / `Primary + Alt + F` |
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
- **Package manager templates**: Self-hosted templates live in [packaging/homebrew/markstack.rb](packaging/homebrew/markstack.rb), [packaging/scoop/markstack.json](packaging/scoop/markstack.json), and [packaging/winget/caichangqing1120.MarkStack.yaml](packaging/winget/caichangqing1120.MarkStack.yaml).

## Build & Verification

Requires **Go 1.26+** and the platform prerequisites documented by Viva.

```sh
# Run from source
go run ./cmd/markstack
go run ./cmd/markstack ./examples

# Run unit & headless vivahead tests
go test -race ./internal/... -count=1
go test -tags vivahead ./cmd/markstack -count=1

# Run headless performance gate
go test -tags 'vivahead perfgate' ./cmd/markstack -count=1 -run '^TestPerfGateMatrix$'

# Package unsigned local builds
bash scripts/package.sh --no-sign
bash scripts/package-linux.sh --no-sign amd64
bash scripts/package-appimage.sh amd64 1.2.7 build
bash scripts/package-windows.sh --no-sign amd64
```

## License

MarkStack is licensed under the **[Apache License 2.0](LICENSE)**.

Third-party bundled assets and dependencies remain under their respective licenses:
- **Noto Sans SC Regular** (bundled PDF CJK font): [SIL Open Font License 1.1](internal/exportpdf/font/OFL.txt)
- **Lucide Icons**: [ISC License](assets/lucide/LICENSE)
- **MarkVerse functional icons** (adapted) and **multilingual message references**: MIT notices for [icons](assets/markverse-icons/LICENSE) and [message catalogs](internal/i18n/LICENSE.markverse). See [third-party notices](THIRD-PARTY-NOTICES.txt).
- **Viva**, **Chroma**, **Goldmark**, **go-pdf/fpdf**, **purego**, and other Go dependencies declared in [go.mod](go.mod).

## Community

[![LINUX DO Community](assets/badge-linuxdo.svg)](https://linux.do/)

MarkStack recognizes the LINUX DO community and thanks it for providing a place to share and discuss open-source projects.
