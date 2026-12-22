package themepack

import "testing"

func TestLegacyAndCustomFamilyKeys(t *testing.T) {
	for input, want := range map[string]string{"": "paper", "standard": "paper", "soft": "warm", "github": "mist", "academic": "amber", "nord": "nord", "custom:mine": "custom:mine"} {
		if got := CanonicalKey(input); got != want {
			t.Fatalf("key %q = %q", input, got)
		}
	}
	fallback, ok := LookupFamily("custom:mine")
	if ok || fallback.Key != "paper" {
		t.Fatal("custom theme should remain distinguishable from a built-in")
	}
	for _, family := range BuiltinFamilies() {
		if family.Light == family.Dark || family.Variant(true) != family.Dark {
			t.Fatal(family.Key)
		}
	}
}
