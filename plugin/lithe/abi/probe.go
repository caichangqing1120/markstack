// Package abi contains the non-loadable ABI probe used before MarkStack ships
// a Lithe nativeView package. Symbol presence is useful for discovery, but it
// never proves that the function signatures or lifecycle contract match.
package abi

import (
	"runtime"
	"sort"
)

const (
	ProbeExport          = "markstack_native_probe_v0"
	LitheBindExport      = "lithe_native_bind_v1"
	VivaPluginOpenExport = "viva_plugin_open"
)

type HostABIStatus string

const (
	StatusUnverified        HostABIStatus = "unverified"
	StatusSymbolsFound      HostABIStatus = "symbols-found-signature-unverified"
	StatusSignatureVerified HostABIStatus = "signature-verified"
)

type ProbeResult struct {
	Platform              string        `json:"platform"`
	GoVersion             string        `json:"goVersion"`
	VivaVersion           string        `json:"vivaVersion"`
	CSharedBuildAvailable bool          `json:"cSharedBuildAvailable"`
	ExportedSymbols       []string      `json:"exportedSymbols"`
	HostABIStatus         HostABIStatus `json:"hostAbiStatus"`
}

// NewProbeResult builds a conservative discovery result. It marks symbol
// presence separately from signature verification so callers cannot mistake
// an nm match for a safe load decision.
func NewProbeResult(vivaVersion string, cSharedBuildAvailable bool, symbols []string) ProbeResult {
	symbols = NormalizeSymbols(symbols)
	return ProbeResult{
		Platform:              runtime.GOOS + "/" + runtime.GOARCH,
		GoVersion:             runtime.Version(),
		VivaVersion:           vivaVersion,
		CSharedBuildAvailable: cSharedBuildAvailable,
		ExportedSymbols:       symbols,
		HostABIStatus:         InspectHostSymbols(symbols),
	}
}

// InspectHostSymbols classifies symbol discovery conservatively. A symbol
// match is only a candidate because the public Lithe documentation does not
// publish the C signatures needed to safely call the functions.
func InspectHostSymbols(symbols []string) HostABIStatus {
	set := make(map[string]struct{}, len(symbols))
	for _, symbol := range symbols {
		set[symbol] = struct{}{}
	}
	if _, ok := set[LitheBindExport]; !ok {
		return StatusUnverified
	}
	if _, ok := set[VivaPluginOpenExport]; !ok {
		return StatusUnverified
	}
	return StatusSymbolsFound
}

func NormalizeSymbols(symbols []string) []string {
	seen := make(map[string]struct{}, len(symbols))
	result := make([]string, 0, len(symbols))
	for _, symbol := range symbols {
		if symbol == "" {
			continue
		}
		if _, ok := seen[symbol]; ok {
			continue
		}
		seen[symbol] = struct{}{}
		result = append(result, symbol)
	}
	sort.Strings(result)
	return result
}
