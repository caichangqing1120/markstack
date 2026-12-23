# Inkstone Stack brand & icon assets

`markstack-icon.png` is the Inkstone Stacked Sheets (`墨砚叠页`) production master: `1024×1024`, full-bleed, opaque (`alpha = 1.0` across every pixel). It layers three warm alabaster/stone paper sheets, a central vermilion bookmark, and a rounded ink `M` over a matte sumi-inkstone gradient. Both `viva.toml` and the embedded running-window icon (`assets.WindowIcon`) consume this master; platform squircle/ICO masking is owned by Viva.

`markstack-mark.svg` (compiled into `icons.MarkstackMark`) is the simplified `24×24` multi-layer vector rendition of the Inkstone Stacked Sheets mark for chrome headers and about cards. Its five filled layers keep the page, letter and bookmark visible at small sizes. When changing it, regenerate the vector with `go tool viva icons -pkg icons -o internal/icons/mark.go assets/markstack-mark.svg`.

The functional SVGs in `lucide/` are unmodified Lucide static **0.468.0**, downloaded from `https://cdn.jsdelivr.net/npm/lucide-static@0.468.0/icons/`. Their upstream license is in `lucide/LICENSE`. Compiled Go vector icons in `internal/icons/` are calibrated to `Stroke: 1.65` on a `24×24` `ViewBox` for balanced optical weight beside CJK and Latin UI typography.

The adapted vectors in `markverse-icons/` supply the editor glyphs, including the blank folded sheet and folder. The file and folder variants in `internal/icons/documents.go` share those outlines. Regenerate the editor set from the repository root with the pinned Viva tool. The three alignment icons are maintained separately in `internal/icons/image_alignment.go`.

```sh
go tool viva icons -pkg icons -license assets/markverse-icons/LICENSE \
  -o internal/icons/editorial_icons.go \
  $(find assets/markverse-icons -name '*.svg' ! -name 'align-*' | sort)
```

Export a PNG scale proof on macOS (the master is never overwritten):

```sh
swift scripts/generate_icon.swift assets/markstack-icon.png build/icon-64.png 64
```

The compiled Go resources need no runtime SVG parser or downloaded font. Keep all icons in this family and preserve their license when redistributing.
