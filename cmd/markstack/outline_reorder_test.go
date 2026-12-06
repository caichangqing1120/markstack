package main

import (
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
)

func TestOutlineReorderSectionsWithSingleUndo(t *testing.T) {
	state, driver := testDriver(t)
	const initial = "# Doc\n\n## Alpha\nBody A\n\n## Beta\nBody B\n"
	state.session.Current().Replace(initial)
	state.outlinePanel.index(state.session.Current().ID, initial)
	state.outlines = state.outlinePanel.entries

	// Move section 2 ("## Beta") up above "## Alpha".
	if !state.moveOutlineSection(2, -1) {
		t.Fatal("moveOutlineSection(2, -1) returned false")
	}
	got := state.session.Current().Text()
	betaIdx := strings.Index(got, "## Beta")
	alphaIdx := strings.Index(got, "## Alpha")
	if betaIdx < 0 || alphaIdx < 0 || betaIdx >= alphaIdx {
		t.Fatalf("expected Beta before Alpha after move up, got:\n%s", got)
	}
	if _, err := driver.ShortcutChord(primaryModifier(), 'z'); err != nil {
		t.Fatal(err)
	}
	if restored := state.session.Current().Text(); restored != initial {
		t.Fatalf("single Undo did not restore original order:\n%s", restored)
	}
}

func TestWelcomeGuideOpensShowcaseDocument(t *testing.T) {
	state, _ := testDriver(t)
	state.openWelcomeGuide()
	cur := state.session.Current()
	if cur == nil {
		t.Fatal("expected welcome guide tab")
	}
	text := cur.Text()
	for _, needle := range []string{"MarkStack", "stateDiagram-v2", "pie", "```go", "> [!TIP]"} {
		if !strings.Contains(text, needle) {
			t.Fatalf("welcome guide missing %q", needle)
		}
	}
	if state.mode != renderedMode {
		t.Fatalf("expected renderedMode, got %v", state.mode)
	}
}

func TestImageInspectorCopiesPath(t *testing.T) {
	state, driver := testDriver(t)
	state.openImageInspectorBitmap(state.session.Current(), markdownPreviewImage{
		bitmap: func() gfx.Bitmap {
			b, _ := decodeRichImage(imagePNG(t, 4, 4))
			return b
		}(),
		alt: "demo",
	})
	state.media.imageInspector.ref.Destination = "assets/demo.png"
	state.copyInspectorImagePath()
	if got := driver.Clipboard(); got != "assets/demo.png" {
		t.Fatalf("clipboard path = %q, want assets/demo.png", got)
	}
}
