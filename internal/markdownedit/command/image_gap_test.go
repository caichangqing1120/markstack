package command_test

import (
	"markstack/internal/markdownedit"
	"markstack/internal/markdownedit/command"
	"testing"
)

func TestOnlyRemoveEmptySlotFollowingStandaloneImage(t *testing.T) {
	for _, nl := range []string{"\n", "\r\n"} {
		for _, pic := range []string{"![图](a.png)", "![[图.jpg]]", "<img src=\"local.png\" alt=\"封面\">"} {
			for _, tail := range []string{"", nl, nl + nl + "尾部", nl + nl + "~~~go" + nl + "code" + nl + "~~~", nl + nl + "|列|" + nl + "|---|" + nl + "|内容|", nl + nl + "- "} {
				prefix := "正文" + nl + nl + pic
				at := len(prefix + nl + nl)
				src := []byte(prefix + nl + nl + tail)
				r := command.CollapseEmptySlot(src, caret(at), command.Slot{Kind: markdownedit.Paragraph, Start: at, End: at}, nl)
				if r.Err != nil || string(command.Apply(src, r.Patches)) != prefix+tail {
					t.Errorf("collapse %q patches %+v err %v", src, r.Patches, r.Err)
				}
			}
		}
		for _, before := range []string{"正文 ![图](a.png)", "<div>未知</div>", "~~~" + nl + "![图](a.png)" + nl + "~~~"} {
			src := []byte(before + nl + nl)
			r := command.CollapseEmptySlot(src, caret(len(src)), command.Slot{Kind: markdownedit.Paragraph, Start: len(src), End: len(src)}, nl)
			if len(r.Patches) != 0 {
				t.Errorf("changed unrelated block %q", before)
			}
		}
	}
}

func TestOnlyRemoveGapThatKeepsNextBlockSeparated(t *testing.T) {
	const pic = "![photo](p.jpg)"
	for _, tail := range []string{"尾部", "\n尾部", "\n<!-- opaque -->", "\r\n# 标题"} {
		at := len(pic) + 2
		src := []byte(pic + "\n\n" + tail)
		r := command.CollapseEmptySlot(src, caret(at), command.Slot{Kind: markdownedit.Paragraph, Start: at, End: at}, "\n")
		if len(r.Patches) != 0 {
			t.Errorf("removing the blank would merge image and next block %q", tail)
		}
	}
}
