# Bundled code font

`JetBrainsMono-Regular.ttf` and `JetBrainsMono-Bold.ttf` are unmodified files
from JetBrains Mono **v2.304**
(`https://github.com/JetBrains/JetBrainsMono/tree/v2.304/fonts/ttf`), licensed
under the SIL Open Font License 1.1 in `OFL.txt`.

| File | Bytes | SHA-256 |
| --- | --- | --- |
| `JetBrainsMono-Regular.ttf` | 273,900 | `a0bf60ef0f83c5ed4d7a75d45838548b1f6873372dfac88f71804491898d138f` |
| `JetBrainsMono-Bold.ttf` | 277,828 | `5590990c82e097397517f275f430af4546e1c45cff408bde4255dad142479dcb` |
| `OFL.txt` | 4,399 | `30f0c136e3c88e422d0791acd97238870f9054a9729bc34cf2ff0d4ed8cac4ad` |

The Windows and Linux builds embed them (`assets/fonts_bundled.go`); macOS
keeps its own TrueType Courier. Windows has no TrueType "Courier", and
DirectWrite measured the code cell in a proportional stand-in, which spread
every code character to the width of an `M`. Linux resolves "Courier" through
fontconfig and can hit the same problem when no metric-compatible font is
installed. The app registers the files for its own process at startup (nothing
is installed system-wide). If registration fails it uses an installed
monospace font (Cascadia/Consolas on Windows; Fira Code, Noto Sans Mono, DejaVu
Sans Mono, Liberation Mono or Ubuntu Mono on Linux).
