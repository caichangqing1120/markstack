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
| **Four-Mode Writing & Daily Templates** | Switch seamlessly between WYSIWYG **Edit**, **Source**, **Split**, and **Read** modes (automatically launching into distraction-free Zen Paper mode for single files); built-in **Daily Notes** (`Primary + Alt + Y`), custom `.markstack/templates/*.md` variable templates (`{{date}}`, `{{time}}`, `{{weekday}}`, `{{title}}`), `/` Slash menu, YAML Front Matter tag pills, and typewriter/focus modes. |
| **Editorial Offline Math & Theme Diagrams** | Pure-Go native **LaTeX math** (italic variables, Knuth operator spacing, `aligned`, `cases`, `mathbb`, `mathcal`, `mathbf`, `text`, `binom`, nth-roots & accents) and **theme-harmonized rounded Mermaid** (`flowchart`, `sequenceDiagram`, `stateDiagram`, `classDiagram`, `erDiagram`, `pie`) — zero WebView, 100% offline. |
| **47+ Language Syntax Highlighting** | Powered by `chroma/v2` across editor fenced code blocks, standalone code files, **AI reply code cards**, and **PDF & HTML exports** — covering `Go`, `Rust`, `Python`, `TypeScript`, `Java`, `C/C++`, `C#`, `SQL` (`mysql`, `postgresql`, `plsql`, `sqlite`), `YAML`, `TOML`, `Dockerfile`, `Nginx`, `GraphQL`, `Protobuf`, `Diff`, `PowerShell`, and more. |
| **Professional PDF, DOCX, HTML & PNG Export** | Pure-Go **PDF** export (bundled Noto Sans SC font, running header/footer page numbers, 3 page presets: `Standard`, `Compact`, `Formal`, clickable `[TOC]` & `/Outlines` bookmarks, syntax-highlighted wrapped code blocks); **DOCX** export with native Word heading outlines & embedded images; offline CSP-safe **HTML** export with dynamic `<title>`, syntax highlighting & automatic dark mode; **Long PNG** export and **4 Rich Text Copy themes** (`Classic`, `Blue`, `Editorial`, `Dark`). |
| **6 Paper Themes & 3 Body Font Families** | Light & Dark modes paired with 6 reading themes (`Standard`, `Soft`, `GitHub`, `Parchment`, `Classic`, `Nord`), **Sans / Editorial Serif / Monospace** body typography across live editing & HTML export, bilingual UI (`简体中文` / `English`), and **Writing Word-Count Goals**. |
| **Wikilinks, Structured Search & Live Watcher** | Caret-anchored `[[` wikilink completion, **Backlinks** & one-click Unlinked Mentions; automatic background workspace tree refresh when external Git or AI CLIs add/remove files; workspace search operators (`tag:`, `path:`, `title:`); **Local Version History** diff modal and **Media Manager** split preview. |
| **Command Palette v2 & Quick Open** | Unified spotlight palette supporting `Primary + P` quick open (across `.md`, `.mh`, and code files), `>` for commands, `#` for indented heading badges & line numbers in the active document, plus full-text workspace search (`Primary + Shift + F`) and customizable shortcuts with conflict & reserved-key feedback. |
| **Local Images & Cloud Upload** | Default local `assets/` storage or custom HTTP / S3-compatible image upload (AWS S3, Cloudflare R2, MinIO, Aliyun OSS) in **Settings → Image Upload**, with one-click local fallback if offline and `0600` credential storage. |

In Rendered mode, use **Paragraph → Center heading** (or the heading's context menu) to center a Markdown heading without inserting spaces. The file retains its `#` heading and stores the alignment as an invisible `<!-- markstack:heading-center -->` marker on the same line. Other Markdown editors still recognize the heading, though they may display it left-aligned.

## Encrypted Backup & Multi-Cloud Sync

In **Settings → Vault & Sync**, export/restore standalone **AES-256-GCM** encrypted `.msbackup` archives locally or enable multi-device cloud sync over **WebDAV**, **S3**, or **Git**:
- **Incremental Chunked E2EE & 3-Way Conflict Merge**: Content-addressed encrypted chunks over S3, Git, and WebDAV directories upload only changed blocks, track device identities & deletion tombstones, and **never overwrite concurrent edits** — preserving conflict copies automatically with a built-in **Line-Diff Conflict Resolver** (`Keep Local` / `Accept Remote` / `Keep Both`).
- **Background Auto-Sync**: Document saves, auto-saves, and preference changes schedule a 15-second debounced background sync that continues running cleanly even after closing Settings and drains gracefully on exit.
- **Granular Sync Scopes**: Independently choose whether to include **Preferences** (appearance, typography, export settings & shortcuts), **AI Assistant, MCP & Image Upload config** (`config/ai.json` and `config/imagehost.json`), **Active workspace Markdown notes** (`.md`), and optionally **Local image assets & `.mh` rich notes** (up to 5 MB per file / 32 MB total for broken-link-free multi-device sync without cloud image hosting).

## AI Assistant & Local MCP Server

In **Settings → AI Assistant**, add and switch between cloud APIs (OpenAI Chat, OpenAI Responses, Anthropic Messages, Ollama Chat) or local CLI providers (Claude Code, Codex, OpenCode, Pi, Qoder), probe available models, and chat directly in the right sidebar or inline canvas bar:
- **Structured AI Chat & Automatic Vault Citations**: Highlighted code cards with Copy/Insert actions; asking questions inside a workspace automatically retrieves top **BM25-ranked notes** and renders clickable `[[Note]]` citation chips; every edit goes through per-hunk diff review before touching disk.
- **Full-Workspace Local MCP Server**: Expose your vault to Claude Desktop, Cursor, Claude Code, Codex, OpenCode, VS Code, Windsurf, or Antigravity over `--mcp-stdio` or loopback HTTP (`POST /mcp`, default port `27182`) with `read_workspace_file` for any note and write-gated `propose_workspace_edit` for cross-file human-reviewed proposals, plus `@ Reference` for external MCP resources.
  - **Codex** — Run `codex mcp add markstack -- "/absolute/path/to/markstack" --mcp-stdio` with the executable path from the copied configuration.

## Keyboard Shortcuts

> `Primary` is `⌘` (Command) on macOS and `Ctrl` on Windows / Linux. All bindings are customizable in **Settings → Shortcuts**.

| Action | Default Shortcut |
| :--- | :--- |
| Command Palette | `Primary + Shift + P` |
| Quick Open File / Tab | `Primary + P` |
| Open Today's Daily Note | `Primary + Alt + Y` |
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
