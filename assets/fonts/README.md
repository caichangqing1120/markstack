# Bundled desktop fonts

`JetBrainsMono-Regular.ttf` and `JetBrainsMono-Bold.ttf` are unmodified files
from JetBrains Mono **v2.304**
(`https://github.com/JetBrains/JetBrainsMono/tree/v2.304/fonts/ttf`), licensed
under the SIL Open Font License 1.1 in `OFL.txt`. Their single embedded copy
lives under `internal/bundledfont/font/` and is exposed via
`internal/bundledfont.MonoFonts()` so both desktop rendering and pure-Go PDF
export share the exact same read-only singleton without duplicating binary size.

The four Open Sans files are unmodified static TTFs from
[googlefonts/opensans](https://github.com/googlefonts/opensans/tree/bd7e37632246368c60fdcbd374dbf9bad11969b6/fonts/ttf).
Their SIL Open Font License 1.1 and copyright are in `OpenSans-OFL.txt`.

| File | Bytes | SHA-256 |
| --- | --- | --- |
| `JetBrainsMono-Regular.ttf` | 273,900 | `a0bf60ef0f83c5ed4d7a75d45838548b1f6873372dfac88f71804491898d138f` |
| `JetBrainsMono-Bold.ttf` | 277,828 | `5590990c82e097397517f275f430af4546e1c45cff408bde4255dad142479dcb` |
| `OFL.txt` | 4,399 | `30f0c136e3c88e422d0791acd97238870f9054a9729bc34cf2ff0d4ed8cac4ad` |
| `OpenSans-Regular.ttf` | 147,528 | `c53aceea2dcf5b4098099c0c4d0a061d17e178a049317b42a422b1a9f7f8eb59` |
| `OpenSans-Bold.ttf` | 147,264 | `27da758f4dcac9a65abe914c13b463b42982b9909bc65713424099f4810bd1e6` |
| `OpenSans-Italic.ttf` | 153,256 | `93bc1bb6abf4e6b7c75d7131714061d5b57cc478abcabe4cb3519bb38fb917aa` |
| `OpenSans-BoldItalic.ttf` | 153,308 | `d672a770037104b6af45e1336b3d3c1729c8aea940f81e010f5a8a7319c29a21` |
| `OpenSans-OFL.txt` | 4,216 | `01cd5ffb3a528c219a86e49a814c6c53bd8a69b9a3c305dd237074ba1c811af7` |

The macOS, Windows and Linux builds embed these files in the executable and
register them for the application process. JetBrains Mono is the default for
code. Open Sans is an optional body and interface font. The system supplies
Chinese glyphs. Sarasa Mono SC appears as a recommendation when installed.
