---
title: Long-Form Bilingual Architecture Notes
author: MarkStack
tags: [writing, architecture, bilingual]
draft: false
---

# Long-Form Bilingual Architecture Notes

MarkStack keeps the Markdown file on disk as the single source of truth. Untouched bytes, UTF-8 BOM headers, and `CRLF`/`LF` line endings remain completely intact across edits and mode switches[^1].

> [!TIP]
> **Calm Paper, Exact Source**: Rendered-mode edits write back through validated byte-range patches without reformatting unrelated paragraphs, tables, or inline HTML.

## 1. Mixed-Script Typography & Safe Inline HTML

Bilingual paragraphs — for example referencing 中文排版规范 (`CLREQ`) alongside Go 1.26 and native GPU pipelines — automatically receive `0.12em` visual CJK-Latin micro-spacing without modifying source bytes.

Standard `.md` documents also render safe inline HTML directly on the canvas: <mark>highlighted takeaways</mark>, keycaps such as <kbd>Ctrl</kbd> + <kbd>Shift</kbd> + <kbd>P</kbd>, and collapsible sections:

<details>
<summary>Read the lossless editing contract</summary>
Every visual edit lowers to an atomic `ApplyPatches` / `EditRange` mutation paired with single-step undo. Uncommitted IME composition text is never persisted to disk.
</details>

## 2. Export & Publishing Matrix

| Target | Styling Strategy | Notes |
| :--- | :--- | :--- |
| WeChat Official Account | Pure inline `style` (zero `class` / `<style>`) | Reports pending local images or uses uploader callback |
| Zhihu | Strict tag allowlist | Emits `data-formula` math nodes |
| Academic PDF | 1.5x line height, 1.5em EN / 2em ZH indent | Supports APA & GB/T 7714 BibTeX citations |
| Official PDF | Official margins (156×225 mm box) | 14pt body with bundled Noto Sans SC |

## 3. Offline Math & Vector Diagrams

Inline math $E = mc^2$ and display equations render offline in pure Go without a WebView:

$$\sum_{i=1}^{n} x_i^2 = \|x\|_2^2$$

```mermaid
flowchart LR
    A[Source .md] --> B[Single-Canvas Renderer]
    B --> C[Rich Copy Presets]
    B --> D[PDF / DOCX / Offline HTML]
```

## 4. Syntax-Highlighted Code

```go
package main

import "fmt"

func main() {
	fmt.Println("MarkStack: open and write, zero data loss.")
}
```

[^1]: Configure Latin spell checking, CJK punctuation compression, micro-spacing, and smart punctuation in **Settings → Writing**.
