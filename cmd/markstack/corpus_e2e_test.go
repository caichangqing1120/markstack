//go:build vivahead

package main

import (
	"fmt"
	"testing"

	"markstack/internal/corpus"
)

func TestHeadlessGoldenCorpusModeToggleRoundTrip(t *testing.T) {
	state, hs, driver, _ := openV05HeadlessSession(t, 1180, 760)
	t.Cleanup(state.shutdownBackground)

	docs := corpus.Load300()
	// Exercise 30 diverse documents (10% stride across zh/en/bi including all 3 primary seeds).
	for i := 0; i < len(docs); i += 10 {
		d := docs[i]
		doc := state.session.Current()
		original := string(d.Raw)
		doc.ResetCleanContent(d.Name, original)
		state.resetDocumentView()

		for cycle := range 10 {
			if cycle%2 == 0 {
				state.cmdReg().setViewMode(renderedMode)
			} else {
				state.cmdReg().setViewMode(editMode)
			}
			_ = hs.Frame()
		}
		_ = driver.Snapshot()
		if doc.Text() != original {
			t.Fatalf("%s: byte drift after 10 rendered<->source toggles (got %d bytes, want %d)", d.Name, len(doc.Text()), len(original))
		}
	}
	t.Log(fmt.Sprintf("verified 30 representative corpus docs x 10 mode toggles with 0 byte drift"))
}
