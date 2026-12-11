module markstack

go 1.26.0

require (
	github.com/alecthomas/chroma/v2 v2.27.0
	github.com/ebitengine/purego v0.11.1
	github.com/go-pdf/fpdf v0.9.0
	github.com/vivaui/viva v0.6.13-0.20261208121013-2b0ea6571b45
	github.com/yuin/goldmark v1.8.7
	golang.org/x/net v0.63.0
	golang.org/x/sys v0.50.0
)

require (
	github.com/Microsoft/go-winio v0.6.4 // indirect
	github.com/dlclark/regexp2/v2 v2.2.1 // indirect
	github.com/dsnet/compress v0.0.0-20171208185109-cc9eb1d7ad76 // indirect
	github.com/fyne-io/oksvg v0.2.0
	github.com/gabstv/go-bsdiff v1.0.5 // indirect
	github.com/godbus/dbus/v5 v5.2.4
	github.com/pelletier/go-toml/v2 v2.4.3 // indirect
	github.com/srwiley/rasterx v0.0.0-20220730225603-2ab79fcdd4ef
	golang.org/x/image v0.48.0
	golang.org/x/text v0.44.0
)

tool github.com/vivaui/viva/cmd/viva

replace github.com/vivaui/viva => github.com/caichangqing1120/viva v0.6.1-0.20261211072046-ad41473a847f
