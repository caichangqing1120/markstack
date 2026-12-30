package markdownview

import (
	"github.com/vivaui/viva/markdown"
	"markstack/internal/liststyle"
)

// ListProjection binds source item indices to the independent Viva block
// list once per layout, not by counting visible rows during paint.
type ListProjection struct {
	Sheet        *liststyle.Sheet
	rows         []int
	previewGroup int
	preview      string
}

func (p *ListProjection) Bind(doc *markdown.Document, sheet *liststyle.Sheet) {
	p.Sheet = sheet
	p.rows = p.rows[:0]
	if sheet == nil || len(sheet.Items) == 0 {
		return
	}
	if cap(p.rows) < len(doc.Blocks) {
		p.rows = make([]int, len(doc.Blocks))
	} else {
		p.rows = p.rows[:len(doc.Blocks)]
	}
	for i, b := range doc.Blocks {
		p.rows[i] = -1
		if b.Kind == markdown.Item {
			// A mixed list can indent a numbered peer by three spaces after
			// a two-space bullet. Trust the source tree over the renderer's
			// indentation estimate only for an exact item-line match.
			n := sheet.At(b.Start)
			if n >= 0 && sheet.Items[n].Line == b.Start && sheet.Items[n].Content <= b.End {
				item := sheet.Items[n]
				doc.Blocks[i].Level = item.Depth
				if item.Ordered {
					doc.Blocks[i].Number = item.Number
				}
				p.rows[i] = n
				continue
			}
			if n < 0 || sheet.Items[n].Depth != b.Level {
				n = sheet.At(b.End)
			}
			if n >= 0 && sheet.Items[n].Depth == b.Level {
				p.rows[i] = n
			}
		}
	}
}
func (p *ListProjection) Preview(picker liststyle.Picker) {
	p.preview = ""
	if picker.Sheet != nil && picker.Sheet == p.Sheet && picker.Sheet.Source == picker.Source && picker.Group >= 0 {
		if i := picker.Current(); i >= 0 {
			p.previewGroup, p.preview = picker.Group, liststyle.Gallery(picker.Ordered)[i].ID
		}
	}
}
func (p *ListProjection) Item(row int) (liststyle.Item, bool) {
	if row < 0 || row >= len(p.rows) || p.Sheet == nil {
		return liststyle.Item{}, false
	}
	i := p.rows[row]
	if i < 0 || i >= len(p.Sheet.Items) || p.Sheet.Items[i].Task {
		return liststyle.Item{}, false
	}
	return p.Sheet.Items[i], true
}
func (p *ListProjection) Label(row int) string {
	if _, ok := p.Item(row); !ok {
		return ""
	}
	return p.Sheet.Label(p.rows[row], p.previewGroup, p.preview)
}

func (p *ListProjection) Padding(row int) int {
	if item, ok := p.Item(row); ok {
		return p.Sheet.Groups[item.Group].MarkerExtra
	}
	return 0
}

func (p *ListProjection) Inset(row int, block *markdown.Block, size, width float32) (float32, float32) {
	native, extra := ListInset(block, size, width)
	if pad := p.Padding(row); pad > 0 {
		space := max(0, width-float32(block.Quote*14)-max(2*size, width/3))
		extra = min(space, native+extra+float32(pad)*size/16) - native
	}
	return native, extra
}

// RowBounds limits a drag from a marker to adjacent items in this list.
// A heading, task box, or source-only row is a boundary, even if the pointer
// skips it between two events.
func (p *ListProjection) RowBounds(row int) (int, int) {
	item, ok := p.Item(row)
	if !ok {
		return row, row
	}
	same := func(i int) bool { v, ok := p.Item(i); return ok && v.Group == item.Group }
	a, b := row, row
	for same(a - 1) {
		a--
	}
	for same(b + 1) {
		b++
	}
	return a, b
}
