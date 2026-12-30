package command

import (
	"bytes"
	"markstack/internal/editing"
	"markstack/internal/markdownedit"
	"markstack/internal/markdownmedia"
	"markstack/internal/markdownsyntax"
)

// A standalone picture has no prose caret at its end. Remove only the
// separators owned by the emptied paragraph. Preserve both the picture and
// the remaining blank line before the following Markdown block.
func collapseAfterImage(src []byte, sel Selection, slot Slot, nl string, previous markdownedit.Block) (Result, bool) {
	end := slot.Start - 2*len(nl)
	if end <= 0 || string(src[end:slot.Start]) != nl+nl {
		return Result{}, false
	}
	tail := src[slot.Start:]
	if len(tail) > 0 && string(tail) != nl && !bytes.HasPrefix(tail, []byte(nl+nl)) {
		return Result{}, false
	}
	start := bytes.LastIndexByte(src[:end], '\n') + 1
	if previous.Start < start || previous.Start >= end {
		return Result{}, false
	}
	line := src[start:end]
	standalone := false
	if bytes.Contains(line, []byte("![")) {
		for _, pic := range markdownmedia.StandaloneImages(src) {
			if pic.Start == start && pic.End == end {
				standalone = true
				break
			}
		}
	} else if bytes.Contains(line, []byte("<")) {
		_, _, _, _, _, standalone = markdownsyntax.ParseHTMLImgBlock(string(line))
	}
	if !standalone {
		return Result{}, false
	}
	next := replacement(src, end, slot.Start, "")
	target := editing.Selection{Card: start, Anchor: start, Head: end}
	r := finish(markdownedit.ParseSnapshot(src), sel, next, target, false)
	return r, true
}
