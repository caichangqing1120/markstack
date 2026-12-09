# Inkstone Stack brand & icon assets

`markstack-icon.png` is the Inkstone Stacked Sheets (`墨砚叠页`) production master: `1024×1024`, full-bleed, opaque (`alpha = 1.0` across every pixel). It layers three warm alabaster/stone paper sheets, a vermilion silk bookmark ribbon, and an architectural geometric Ink `M` over a matte sumi-inkstone gradient. Both `viva.toml` and the embedded running-window icon (`assets.WindowIcon`) consume this master; platform squircle/ICO masking is owned by Viva.

`markstack-mark.svg` (compiled into `icons.MarkstackMark`) is the simplified `24×24` multi-layer vector rendition of the Inkstone Stacked Sheets mark for chrome headers and about cards.

The functional SVGs in `lucide/` are unmodified Lucide static **0.468.0**, downloaded from `https://cdn.jsdelivr.net/npm/lucide-static@0.468.0/icons/`. Their upstream license is in `lucide/LICENSE`. Compiled Go vector icons in `internal/icons/` are calibrated to `Stroke: 1.65` on a `24×24` `ViewBox` for balanced optical weight beside CJK and Latin UI typography.

Export a PNG scale proof on macOS (the master is never overwritten):

```sh
swift scripts/generate_icon.swift assets/markstack-icon.png build/icon-64.png 64
```

The compiled Go resources need no runtime SVG parser or downloaded font. Keep all icons in this family and preserve their license when redistributing.
