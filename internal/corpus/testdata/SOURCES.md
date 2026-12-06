# Golden Corpus Sources (internal/corpus/testdata)

All Markdown fixtures in `internal/corpus/testdata/` and generated deterministic
corpus variants in `internal/corpus/corpus.go` are original content authored for
MarkStack under the repository's Apache License 2.0.

- Total corpus size: 300 documents (total raw bytes < 2 MiB)
- Language distribution:
  - Chinese (`zh`): 150 documents (50%)
  - English (`en`): 90 documents (30%)
  - Bilingual (`bi`): 60 documents (20%)
- Structural coverage: GitHub READMEs, Chinese technical blogs, academic thesis
  drafts, Typora/Obsidian notes (`[[links]]`, callouts, YAML front matter), CRLF
  and LF endings, UTF-8 BOM, long lines (> 4 KiB), inline & block HTML, deeply
  nested lists, wide GFM tables, footnotes, LaTeX math, and Mermaid diagrams.
