<div align="center">

<img src="assets/markstack-icon.png" width="96" height="96" alt="MarkStack Logo" />

# MarkStack (墨栈)

**A fast, local-first, cross-platform Markdown document workspace built with Go & Viva.**

English | [简体中文](README.zh-CN.md)

[![License](https://img.shields.io/badge/License-Apache_2.0-blue.svg)](LICENSE)
[![Go](https://img.shields.io/badge/Go-1.26+-00ADD8?logo=go&logoColor=white)](https://go.dev/)
[![Platform](https://img.shields.io/badge/Platform-macOS%20%7C%20Windows%20%7C%20Linux-lightgrey)](#build--package)
[![Zero WebView](https://img.shields.io/badge/Runtime-Native%20GPU%20%28No%20WebView%29-brightgreen)](#highlights)

</div>

---

MarkStack (墨栈) is a native desktop Markdown workspace built in **Go 1.26** and **[Viva](https://github.com/vivaui/viva)**. No Electron, no WebView, no cloud lock-in — just crisp GPU-accelerated typography, offline math & diagram rendering, end-to-end encrypted backup & multi-cloud sync, professional PDF/DOCX/HTML/PNG export, and fast local knowledge base workflows across **macOS, Windows, and Linux**.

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
| **Four-Mode Seamless Writing** | Switch effortlessly between WYSIWYG **Edit**, **Source**, **Split**, and distraction-free **Read** modes; supports Slash command menu (`/` with footnotes, YAML front matter & 6 Mermaid templates), live inline formatting state detection (`**`, `*`, `<u>`, `~~`, `` ` ``, `==`), selection format bubble, typewriter & focus modes, and GFM table editing with row duplicate / move up / move down actions. |
| **Offline Math & Diagrams** | Pure-Go native **LaTeX math** (`$inline$` / `$$block$$`) and **Mermaid** (`flowchart`, `sequenceDiagram`, `stateDiagram`, `classDiagram`, `erDiagram`, `pie`) vector rendering — zero WebView, 100% offline. |
| **47+ Language Syntax Highlighting** | Powered by `chroma/v2` across editor fenced code blocks, standalone code files, **AI reply code cards**, and **PDF & HTML exports** — covering `Go`, `Rust`, `Python`, `TypeScript`, `Java`, `C/C++`, `C#`, `SQL` (`mysql`, `postgresql`, `plsql`, `sqlite`), `YAML`, `TOML`, `Dockerfile`, `Nginx`, `GraphQL`, `Protobuf`, `Diff`, `PowerShell`, and more. |
| **Professional PDF, DOCX, HTML & PNG Export** | Pure-Go **PDF** export (bundled Noto Sans SC font, running header/footer page numbers, 3 page presets: `Standard`, `Compact`, `Formal`, clickable `[TOC]` & `/Outlines` bookmarks, syntax-highlighted wrapped code blocks); **DOCX** export with native Word heading outlines & embedded images; offline CSP-safe **HTML** export with dynamic `<title>`, syntax highlighting & automatic dark mode; **Long PNG** export and **4 Rich Text Copy themes** (`Classic`, `Blue`, `Editorial`, `Dark`). |
| **6 Reading Themes & Word Goals** | Light & Dark modes paired with 6 reading themes (`Standard`, `Soft`, `GitHub`, `Parchment`, `Classic`, `Nord`), optional system/monospace body font, live manuscript preview card, bilingual UI (`简体中文` / `English`), UI scaling, and **Writing Word-Count Goals** (`500` / `1000` / `2000` / `5000`) with live progress inside the Document Statistics popover. |
| **Wikilinks, Diff History & Media Manager** | Caret-anchored `[[` wikilink completion with UTF-8/CJK support, `#heading` anchor filtering, and one-click note creation; **Backlinks** (linked & unlinked mentions); **Local Version History** two-pane line-diff modal with trigger tags (`Saved` / `Auto-save` / `Pre-restore`), explicit diff direction, pre-restore safety backup, and snapshot deletion; **Media Manager** split-pane thumbnail & live preview inspector with vector checkboxes, select-all, and safe Trash cleanup. |
| **Command Palette v2 & Quick Open** | Unified spotlight palette supporting `Primary + P` quick open (across `.md`, `.mh`, and code files), `>` for commands, `#` for indented heading badges & line numbers in the active document, plus full-text workspace search (`Primary + Shift + F`) and customizable shortcuts with conflict & reserved-key feedback. |
| **Local Images & Cloud Upload** | Default local `assets/` storage or custom HTTP / S3-compatible image upload (AWS S3, Cloudflare R2, MinIO, Aliyun OSS) in **Settings → Image Upload**, with one-click local fallback if offline and `0600` credential storage. |

In Rendered mode, use **Paragraph → Center heading** (or the heading's context menu) to center a Markdown heading without inserting spaces. The file retains its `#` heading and stores the alignment as an invisible `<!-- markstack:heading-center -->` marker on the same line. Other Markdown editors still recognize the heading, though they may display it left-aligned.

## Encrypted Backup & Multi-Cloud Sync

In **Settings → Vault & Sync**, export/restore standalone **AES-256-GCM** encrypted `.msbackup` archives locally or enable multi-device cloud sync over **WebDAV**, **S3**, or **Git**:
- **Zero-Knowledge Encryption**: Passphrases and provider credentials are stored locally with strict `0600` permissions; only AES-256-GCM encrypted archives leave your device.
- **Background Auto-Sync**: Document saves, auto-saves, and preference changes schedule a 15-second debounced background sync that continues running cleanly even after closing Settings and drains gracefully on exit.
- **Granular Sync Scopes**: Independently choose whether to include **Preferences** (appearance, typography, export settings & shortcuts), **AI Assistant, MCP & Image Upload config** (`config/ai.json` and `config/imagehost.json`), **Active workspace Markdown notes** (`.md`), and optionally **Local image assets & `.mh` rich notes** (up to 5 MB per file / 32 MB total for broken-link-free multi-device sync without cloud image hosting).

## AI Assistant & Local MCP Server

In **Settings → AI Assistant**, add and switch between cloud APIs (OpenAI Chat, OpenAI Responses, Anthropic Messages, Ollama Chat) or local CLI providers (Claude Code, Codex, OpenCode, Pi, Qoder), probe available models, and chat directly in the right sidebar or inline canvas bar:
- **Structured AI Chat**: Fenced code blocks render as syntax-highlighted cards with **Copy** and **Insert** buttons; model reasoning renders in a collapsible **Reasoning** drawer; supports single-click **Retry**, attaching the active document, and toggling **Attach Selection**. Every AI document edit goes through an interactive diff review card before modifying your file.
- **Local MCP Server & External Sources**: In **Settings → MCP**, expose your workspace to Claude Desktop, Cursor, Claude Code, Codex, OpenCode, VS Code, Windsurf, or Antigravity over `--mcp-stdio` or loopback HTTP (`POST /mcp`, default port `27182`) with explicit read/write approval, and attach read-only external MCP resources directly via `@ Reference`.
  - **Codex** — Run `codex mcp add markstack -- "/absolute/path/to/markstack" --mcp-stdio` with the executable path from the copied configuration.

## Keyboard Shortcuts

> `Primary` is `⌘` (Command) on macOS and `Ctrl` on Windows / Linux. All bindings are customizable in **Settings → Shortcuts**.

| Action | Default Shortcut |
| :--- | :--- |
| Command Palette | `Primary + Shift + P` |
| Quick Open File / Tab | `Primary + P` |
| Settings | `Primary + ,` |
| Save / Save As | `Primary + S` / `Primary + Shift + S` |
| Switch Tab 1–9 | `Alt + 1..9` |
| Source / Split / Read Mode | `Primary + Alt + 1` / `2` / `3` |
| Filter Files / Workspace Search / Find in Doc | `Primary + F` / `Primary + Shift + F` / `Primary + Alt + F` |

## Installation & First Launch (Unnotarized Builds)

Pre-built binaries currently have no Apple Developer notarization or Windows Authenticode certificate. Beta macOS bundles are signed ad hoc for the in-app updater, while the signed release metadata verifies full packages and binary delta patches before restarting. In **Settings → About & Updates**, you can check manually, enable automatic background checks/downloads, or switch between **Stable** and **Beta** channels.

- **macOS**: After dragging `MarkStack.app` into `/Applications`, if macOS reports *"MarkStack is damaged"* or *"cannot be verified"*, remove the quarantine attribute and launch:
  ```sh
  xattr -dr com.apple.quarantine /Applications/MarkStack.app
  open /Applications/MarkStack.app
  ```
- **Windows**: If SmartScreen displays a warning, click **More info** → **Run anyway** (or unzip and run the portable `.zip` package).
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
