package main

import "testing"

func TestRenderedContextCutHintOnlyForUnsafeSelection(t *testing.T) {
	for _, test := range []struct {
		name, source           string
		selectText             bool
		wantLabel, wantLabelEN string
		wantHint, wantHintEN   string
	}{
		{
			name: "linked label needs source mode", source: "Alpha [beta](https://example.com) tail\n",
			selectText: true, wantLabel: "剪切（需源码模式）", wantLabelEN: "Cut (source mode)",
			wantHint: "请在源码模式修改", wantHintEN: "Edit in source mode",
		},
		{
			name: "safe bold token stays normal", source: "Alpha **beta** tail\n",
			selectText: true, wantLabel: "剪切", wantLabelEN: "Cut",
		},
		{
			name: "no selection stays omitted", source: "Alpha beta tail\n",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			state, driver := testDriver(t)
			state.session.Current().Replace(test.source)
			clickID(t, driver, renderedModeID)
			clickID(t, driver, renderedRows.At(0))
			if test.selectText {
				if err := driver.SelectText(6, 10); err != nil {
					t.Fatal(err)
				}
			}
			openRenderedContextForTest(t, state, driver, richInputID)
			found := false
			for _, hit := range driver.Snapshot().Hits {
				if hit.ID != renderedContextItems.At(renderedContextCut) {
					continue
				}
				found = true
				if hit.Label != state.local(test.wantLabel, test.wantLabelEN) ||
					hit.Hint != state.local(test.wantHint, test.wantHintEN) ||
					hit.Disabled != (test.wantHint != "") {
					t.Fatalf("Cut row = %+v", hit)
				}
			}
			if found != test.selectText {
				t.Fatalf("Cut row visible=%v, selected=%v", found, test.selectText)
			}
			if test.wantHint != "" {
				driver.SetClipboard("sentinel")
				if result := state.performRenderedContextAction(state.renderedContext, renderedContextCut); result.ClipboardText != "" {
					t.Fatalf("unsafe Cut copied %q", result.ClipboardText)
				}
				if state.session.Current().Text() != test.source || state.mode != renderedMode || driver.Clipboard() != "sentinel" {
					t.Fatalf("unsafe Cut changed source, mode or clipboard: %q, %v, %q", state.session.Current().Text(), state.mode, driver.Clipboard())
				}
			}
		})
	}
}
