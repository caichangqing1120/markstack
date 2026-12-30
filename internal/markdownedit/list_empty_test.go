package markdownedit

import (
	"strings"
	"testing"
)

func TestListDeleteCompactEmptyMarker(t *testing.T) {
	for _, nl := range []string{"\n", "\r\n"} {
		for _, mark := range []string{"- ", "-", "* ", "+ ", "1. ", "1) "} {
			for _, prefix := range []string{"前文", "![image](photo.png)"} {
				src := strings.Join([]string{prefix, "", "- parent", "  - next", "    " + mark, "", "## untouched", ""}, nl)
				blocks := Parse([]byte(src))
				if len(blocks) != 5 || blocks[2].Visible != "next" || !blocks[2].Editable || !blocks[3].Editable || blocks[3].List == nil || blocks[3].List.Depth != 2 || blocks[3].Start != strings.Index(src, "    "+mark)+4+len(mark) || blocks[3].End != blocks[3].Start || blocks[4].Kind != Heading {
					t.Errorf("missing empty child in %q, blocks=%d", src, len(blocks))
				}
			}
		}
	}
}
func TestListDeleteLeavesRealHeadingsAndCodeAlone(t *testing.T) {
	for _, src := range []string{"Title\n-\n", "Title\n---\n", "- parent\n  ----\n", "- parent\n  =\n", "- parent\n  --\n", "~~~md\n- parent\n  - \n~~~", "- parent\n  -foo", "- one\n  - - -\n"} {
		for _, b := range Parse([]byte(src)) {
			if b.List != nil && b.List.Depth > 0 && b.Visible == "" {
				t.Fatalf("invented child in %q", src)
			}
		}
	}
}
