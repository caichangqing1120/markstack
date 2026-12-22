package markdownedit

import "strings"

func snapshotBlockAt(snapshot *Snapshot, start, end int) (int, Block, bool) {
	if snapshot == nil {
		return -1, Block{}, false
	}
	for i := range snapshot.Blocks {
		b := snapshot.Blocks[i]
		if b.Start <= start && b.End >= end {
			return i, b, true
		}
	}
	return -1, Block{}, false
}

func SnapshotEditedBlock(snapshot *Snapshot, patch SourcePatch) (int, Block, bool) {
	if snapshot == nil {
		return -1, Block{}, false
	}
	newEnd := patch.Start + len(patch.Text)
	if snapshot.Local && snapshot.LocalBlockIndex >= 0 && snapshot.LocalBlockIndex < len(snapshot.Blocks) {
		block := snapshot.Blocks[snapshot.LocalBlockIndex]
		if block.Start <= patch.Start && newEnd <= block.End {
			return snapshot.LocalBlockIndex, block, true
		}
	}
	return snapshotBlockAt(snapshot, patch.Start, newEnd)
}

// blockLocator projects a single block fragment instead of reparsing the whole
// document. Full-document locators stay as a fallback for unusual fragments.
func BlockLocator(source string, block Block) (*Locator, int) {
	if block.Start >= 0 && block.End > block.Start && block.End <= len(source) {
		fragment := source[block.Start:block.End]
		locator := NewLocator([]byte(fragment))
		if len(locator.Blocks) == 1 && locator.Blocks[0].Start == 0 && locator.Blocks[0].Visible == block.Visible {
			locator.Shift(block.Start)
			return locator, 0
		}
	}
	locator := NewLocator([]byte(source))
	i := locator.BlockAt(block.Start)
	if i < 0 || locator.Blocks[i].Start != block.Start {
		return nil, -1
	}
	return locator, i
}

func RemovableRenderedParagraph(source string, block Block, sourceIndex int) ([]byte, bool) {
	if block.Kind != Paragraph || block.Start < 0 || block.End > len(source) ||
		source[block.Start:block.End] != block.Visible {
		return nil, false
	}
	next, err := PatchRaw([]byte(source), block, "")
	if err != nil {
		return nil, false
	}
	beforeBlocks, afterBlocks := Parse([]byte(source)), Parse(next)
	if sourceIndex < 0 || sourceIndex >= len(beforeBlocks) || len(afterBlocks)+1 != len(beforeBlocks) ||
		beforeBlocks[sourceIndex].Start != block.Start || beforeBlocks[sourceIndex].End != block.End {
		return nil, false
	}
	for index, before := range beforeBlocks {
		if index == sourceIndex {
			continue
		}
		afterIndex := index
		if index > sourceIndex {
			afterIndex--
			before.Start -= block.End - block.Start
			before.End -= block.End - block.Start
		}
		after := afterBlocks[afterIndex]
		if before.Kind != after.Kind || before.Start != after.Start || before.End != after.End || before.Visible != after.Visible ||
			before.Editable != after.Editable || before.Task != after.Task || before.Checked != after.Checked {
			return nil, false
		}
	}
	return next, true
}

func MatchVirtualBlock(block Block, kind Kind, start int, value string) (Block, bool) {
	if block.Kind != kind || !block.Editable || block.Start != start {
		return Block{}, false
	}
	end := start + len(value)
	if block.End == end && block.Visible == value {
		return block, true
	}
	if prefix, ok := strings.CutSuffix(value, " "); (kind == Paragraph || kind == ListItem) && ok && block.End == end-1 && block.Visible == prefix {
		matched := block
		matched.End = end
		matched.Visible = value
		return matched, true
	}
	return Block{}, false
}
