---
title: Long-Form Technical Writing in Plain Text
published: false
tags: [markdown, publishing, architecture]
---

# Designing a Local-First Markdown Editor

Great writing tools stay invisible. Your notes live as plain `.md` files with exact byte fidelity—preserving UTF-8 BOM, `CRLF` or `LF` line endings, and untouched whitespace across edits.

## Architecture Overview

1. Atomic patch commits with single-step undo
2. Background incremental indexing via immutable snapshots
   - Sub-millisecond link matching
   - Zero filesystem syscalls on keystrokes
   - Cross-platform native file watching

Inline math like $\sum_{i=1}^{n} x_i = \mu n$ and safe HTML such as <mark>highlighted phrases</mark> and <kbd>Cmd+S</kbd> stay portable[^ref].

```mermaid
flowchart LR
  Edit["Edit"] --> Patch["ApplyPatches"] --> Disk["fsync + rename"]
```

[^ref]: All data remains local by default with zero telemetry.
