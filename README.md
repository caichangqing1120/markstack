<div align="center">

<img src="assets/markstack-icon.png" width="96" height="96" alt="MarkStack Logo" />

# MarkStack (墨栈)

**A fast, local-first, cross-platform Markdown & knowledge writing studio built with Go & Viva.**

English | [简体中文](README.zh-CN.md)

[![License](https://img.shields.io/badge/License-Apache_2.0-blue.svg)](LICENSE)
[![Go](https://img.shields.io/badge/Go-1.26+-00ADD8?logo=go&logoColor=white)](https://go.dev/)
[![Platform](https://img.shields.io/badge/Platform-macOS%20%7C%20Windows%20%7C%20Linux-lightgrey)](#build--package)
[![Zero WebView](https://img.shields.io/badge/Runtime-Native%20GPU%20%28No%20WebView%29-brightgreen)](#highlights)

<p>
  <a href="https://linux.do"><img src="assets/badge-linuxdo.svg" alt="LINUX DO Community" /></a>
</p>

</div>

---

MarkStack (墨栈) is a native desktop Markdown & knowledge writing studio built in **Go 1.26** and **[Viva](https://github.com/vivaui/viva)**. No Electron, no WebView, no cloud lock-in — just crisp 120Hz GPU-accelerated typography, first-class HTML-in-Markdown on a unified Single Canvas, a zero-cliff 50,000-note workspace index, offline math & full Mermaid diagrams, surgical AI co-writing, end-to-end encrypted multi-cloud sync, and publication-grade book export across **macOS, Windows, and Linux**.

## Screenshots

<p align="center">
  <img src="assets/media/preview-editor.png" width="92%" alt="MarkStack Workspace" />
</p>

<details open>
<summary><b>Modern Settings & Command Palette</b></summary>
<p align="center">
  <img src="assets/media/preview-settings.png" width="48%" alt="MarkStack Settings" />
  <img src="assets/media/preview-palette.png" width="48%" alt="MarkStack Command Palette" />
</p>
</details>

## Highlights

| Category | Capabilities |
| :--- | :--- |
| **Unified Single Canvas & HTML-in-Markdown** | Restrained **Canvas / Source / Read** top-bar switcher (with Split View in `View` menu); standard `.md` files natively render inline `<mark>`, tactile 3D `<kbd>`, dark-mode-adaptive `<span style>` / `<font color>`, interactive collapsible `<details><summary>`, embedded HTML `<table>`, `<center>` / `<div align>`, and `<img width align>`; live `![[note#Section]]` **Transclusion Cards** directly on the canvas with zero disk mutation; clickable YAML Front Matter **Properties** (`true`/`false` switches & `#tag` pills); **In-Place Block Source Drawer**; left-margin `⋮⋮` **Gutter Block Handle** (click to convert, drag to reorder); and lossless `0.12em` CJK/Latin visual micro-spacing. |
| **Zero-Cliff 50k Vault, Graph Physics & CSV Grid** | Persistent incremental in-memory **`VaultDaemon`** scaling past **50,000+ notes** with `< 2ms` universal `[[` completion (including Chinese Pinyin initials like `[[jgsj`); interactive Local & Global **Knowledge Graph** with **1-hop neighborhood spotlight** & coupled spring node dragging; `Primary + Hover` page/footnote preview cards; and **bidirectional `.csv` / `.tsv` Grid View** (numeric/date column sorting, `SUM`/`AVG` summary rows, and `Primary + S` lossless RFC-4180 writeback preserving UTF-8 BOM & CRLF). |
| **Editorial Offline Math & Full 8-Type Mermaid** | Pure-Go native **LaTeX math** (italic variables, Knuth operator spacing, `aligned`, `cases`, `mathbb`, `mathcal`, `mathbf`, `text`, `binom`, nth-roots & accents) and **theme-harmonized vector Mermaid** (`flowchart`, `sequenceDiagram`, `stateDiagram-v2`, `classDiagram`, `erDiagram`, `pie`, **`mindmap`**, and **`gantt`**) — zero WebView, 100% offline. |
| **Manuscript Binder & Publication Exports** | Multi-chapter **Manuscript Binder** compiling `SUMMARY.md` hierarchies, rebased images, and `.bib` BibTeX `[@key]` citations into a unified **PDF** or **DOCX** book; single-note pure-Go **PDF** (bundled Noto Sans SC, headers/footers, `[TOC]` & `/Outlines` bookmarks), **DOCX**, CSP-safe offline **HTML**, **Long PNG / Share Card**, and **4 Rich Text Copy themes**. |
| **47+ Language Syntax Highlighting & Themes** | Powered by `chroma/v2` across fenced code blocks, standalone code files, AI reply cards, and exports; Light & Dark modes paired with 6 paper themes (`Standard`, `Soft`, `GitHub`, `Parchment`, `Classic`, `Nord`) plus `.markstack/themes/*.json` custom theme packs, **Sans / Editorial Serif / Monospace** body fonts, **Writing Goals**, and a quiet `25:00` **Focus Timer**. |
| **Global Quick Capture, Multi-Window & Portable** | System-wide **`Alt + Shift + Space` Quick Capture** scratchpad appending timestamped `- HH:MM` thoughts straight to today's `daily/YYYY-MM-DD.md`; single-process **native multi-window** tab tear-off (`OpenContentWindow`), OS file-association single-instance handoff (`.md`, `.markdown`, `.mdx`, `.csv`, `.tsv`), regex `$1` capture-group find/replace, reviewed workspace-wide `#tag` rename, and `portable-data/` portable mode. |
| **Local Images & Cloud Upload** | Default local `assets/` storage with **Media Manager** orphan audit, or custom HTTP / S3-compatible upload (AWS S3, Cloudflare R2, MinIO, Aliyun OSS) in **Settings → Image Upload** with one-click offline local fallback and `0600` credential storage. |

In Canvas mode, use **Paragraph → Center heading** (or the heading's context menu) to center a Markdown heading without inserting spaces. The file retains its `#` heading and stores the alignment as an invisible `<!-- markstack:heading-center -->` marker on the same line.

## Encrypted Backup & Multi-Cloud Sync

In **Settings → Vault & Sync**, export/restore standalone **AES-256-GCM** encrypted `.msbackup` archives locally or enable multi-device cloud sync over **WebDAV**, **S3**, or **Git**:
- **Incremental Chunked E2EE & 3-Way Conflict Merge**: Content-addressed encrypted chunks over S3, Git, and WebDAV directories upload only changed blocks, track device identities & deletion tombstones, and **never overwrite concurrent edits** — preserving conflict copies automatically with a built-in **Line-Diff Conflict Resolver** (`Keep Local` / `Accept Remote` / `Keep Both`).
- **Background Auto-Sync**: Document saves, auto-saves, and preference changes schedule a 15-second debounced background sync that continues running cleanly even after closing Settings and drains gracefully on exit.
- **Granular Sync Scopes**: Independently choose whether to include **Preferences**, **AI Assistant, MCP & Image Upload config**, **Active workspace Markdown notes** (`.md`), and optionally **Local image assets** (up to 5 MB per file / 32 MB total for broken-link-free multi-device sync).

## Precision AI Co-Writing & Local MCP Server

In **Settings → AI Assistant**, switch between cloud APIs (OpenAI Chat, OpenAI Responses, Anthropic Messages, Gemini, Ollama) or local CLI providers (Claude Code, Codex, OpenCode, Pi, Qoder), probe available models, and collaborate via inline canvas bar (`Primary + J`), `.markstack/prompts/*.md` custom skills, or the right-hand AI panel:
- **Surgical Per-Clause / Per-Hunk Diff Staging**: Multi-line and multi-sentence edits split into independent clauses/hunks with immediate **`[✓ Accept]`** and **`[✕ Reject]`** buttons per hunk — staging accepted clauses straight into the undoable document while keeping undecided hunks live in the review card.
- **`@` Context Capsules & Neural Hybrid Retrieval**: Type `@note` or `@note#Section` (including Chinese Pinyin initials) in the AI bar or chat composer to attach exact note/section capsules; workspace questions fuse section-level **BM25F** with real **Ollama / OpenAI / Gemini neural embeddings** (cached in `.markstack/cache/embeddings-v2.json`) via Reciprocal Rank Fusion (RRF) and render clickable `[[Note]]` citation chips.
- **Opt-In Quiet Inline Ghost Completion**: Enable **View → Inline AI Ghost Completion** when desired; accept word-by-word with `Primary + Right` or full continuation with `Tab`.
- **Full-Workspace Local MCP Server**: Expose your vault to Claude Desktop, Cursor, Claude Code, Codex, OpenCode, VS Code, Windsurf, or Antigravity over `--mcp-stdio` or loopback HTTP (`POST /mcp`, default port `27182`) with `read_workspace_file` and write-gated `propose_workspace_edit`, plus `@ Resources` for external MCP servers.
  - **Codex** — Run `codex mcp add markstack -- "/absolute/path/to/markstack" --mcp-stdio` with the executable path from the copied configuration.

## Keyboard Shortcuts

> `Primary` is `⌘` (Command) on macOS and `Ctrl` on Windows / Linux. All bindings are customizable in **Settings → Shortcuts**.

| Action | Default Shortcut |
| :--- | :--- |
| Global Quick Capture (to Today's Daily Note) | `Alt + Shift + Space` |
| Command Palette | `Primary + Shift + P` |
| Quick Open File / Tab | `Primary + P` |
| Open Today's Daily Note | `Primary + Alt + Y` |
| AI Quick Writing Bar (`@note#Section` supported) | `Primary + J` |
| Settings | `Primary + ,` |
| Save / Save As | `Primary + S` / `Primary + Shift + S` |
| Switch Tab 1–9 | `Alt + 1..9` |
| Source / Split / Read Mode | `Primary + Alt + 1` / `2` / `3` |
| Filter Files / Workspace Search / Find & Regex `$1` Replace | `Primary + F` / `Primary + Shift + F` / `Primary + Alt + F` |

## Installation & First Launch (Unnotarized Builds)

Pre-built binaries currently have no Apple Developer notarization or Windows Authenticode certificate. Beta macOS bundles are signed ad hoc for the in-app updater, while signed release metadata verifies full packages and binary delta patches before restarting. In **Settings → About & Updates**, you can check manually, enable automatic background checks/downloads, or switch between **Stable** and **Beta** channels.

- **macOS**: After dragging `MarkStack.app` into `/Applications`, if macOS reports *"MarkStack is damaged"* or *"cannot be verified"*, remove the quarantine attribute and launch:
  ```sh
  xattr -dr com.apple.quarantine /Applications/MarkStack.app
  open /Applications/MarkStack.app
  ```
- **Windows**: If SmartScreen displays a warning, click **More info** → **Run anyway** (or unzip and run the portable `.zip` package; use **File → Register .md / .csv File Associations** for zero-UAC per-user file associations).
- **Linux**: Install the `.deb` package with:
  ```sh
  sudo apt install ./markstack_*.deb
  ```

## Build & Package

Requires **Go 1.26+** and the platform prerequisites documented by Viva.

```sh
# Run from source
go run ./cmd/markstack
go run ./cmd/markstack ./examples

# Run tests (native & headless vivahead)
go test ./...
go test -tags vivahead ./...

# Package macOS .app (unsigned local build)
bash scripts/package.sh --no-sign

# Package Linux .deb / Windows .exe & portable .zip
bash scripts/package-linux.sh --no-sign amd64
bash scripts/package-windows.sh --no-sign amd64
```

## License

MarkStack is licensed under the **[Apache License 2.0](LICENSE)**.

Third-party assets and dependencies remain subject to their respective licenses:
- **Noto Sans SC Regular** bundled for PDF export: [SIL Open Font License 1.1](internal/exportpdf/font/OFL.txt)
- **Lucide Icons**: [ISC License](assets/lucide/LICENSE)
- **Viva**, **Chroma**, **Goldmark**, **go-pdf/fpdf**, and other Go dependencies declared in `go.mod`
