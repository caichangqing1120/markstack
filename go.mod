module markstack

go 1.26.0

require (
	github.com/alecthomas/chroma/v2 v2.27.0
	github.com/go-pdf/fpdf v0.9.0
	github.com/vivaui/viva v0.6.11-0.20261130044453-df223f971192
	github.com/yuin/goldmark v1.8.7
	golang.org/x/net v0.63.0
	golang.org/x/sys v0.50.0
)

require (
	github.com/Microsoft/go-winio v0.6.4 // indirect
	github.com/dlclark/regexp2/v2 v2.2.1 // indirect
	github.com/dsnet/compress v0.0.0-20171208185109-cc9eb1d7ad76 // indirect
	github.com/ebitengine/purego v0.11.1 // indirect
	github.com/gabstv/go-bsdiff v1.0.5 // indirect
	github.com/pelletier/go-toml/v2 v2.4.3 // indirect
)

tool github.com/vivaui/viva/cmd/viva

replace github.com/vivaui/viva => github.com/caichangqing1120/viva v0.6.1-0.20261201041602-19070f756aca
