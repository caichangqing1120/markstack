package abi

import (
	"reflect"
	"testing"
)

func TestInspectHostSymbolsChecksVivaEntry(t *testing.T) {
	cases := []struct {
		name    string
		symbols []string
		want    HostABIStatus
	}{
		{name: "missing", want: StatusUnverified},
		{name: "partial", symbols: []string{LitheBindExport}, want: StatusUnverified},
		{name: "plain", symbols: []string{VivaPluginOpenExport}, want: StatusSymbolsFound},
		{name: "v2", symbols: []string{VivaPluginOpenExport, "lithe_native_bind_v2"}, want: StatusSymbolsFound},
		{name: "v1", symbols: []string{VivaPluginOpenExport, LitheBindExport}, want: StatusSymbolsFound},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := InspectHostSymbols(tc.symbols); got != tc.want {
				t.Fatalf("InspectHostSymbols(%v) = %q, want %q", tc.symbols, got, tc.want)
			}
		})
	}
}

func TestNormalizeSymbolsDeduplicatesAndSorts(t *testing.T) {
	got := NormalizeSymbols([]string{"z", "", "a", "z", "m"})
	want := []string{"a", "m", "z"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("NormalizeSymbols = %v, want %v", got, want)
	}
}

func TestNewProbeResultSeparatesSymbolDiscoveryFromSignatureVerification(t *testing.T) {
	result := NewProbeResult("viva-test", true, []string{VivaPluginOpenExport, LitheBindExport, LitheBindExport})
	if result.Platform == "" || result.GoVersion == "" {
		t.Fatalf("missing runtime metadata: %+v", result)
	}
	if !result.CSharedBuildAvailable || result.VivaVersion != "viva-test" {
		t.Fatalf("unexpected probe metadata: %+v", result)
	}
	if result.HostABIStatus != StatusSymbolsFound {
		t.Fatalf("HostABIStatus = %q, want %q", result.HostABIStatus, StatusSymbolsFound)
	}
	if len(result.ExportedSymbols) != 2 {
		t.Fatalf("ExportedSymbols = %v, want deduplicated symbols", result.ExportedSymbols)
	}
}
