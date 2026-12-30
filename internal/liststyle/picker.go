package liststyle

import (
	"strconv"
	"strings"

	"markstack/internal/markdownedit"
)

// Picker keeps all transient preview state out of the document.
type Picker struct {
	hover               int
	Resume, Line        int
	resumeStyle         string
	Section             int
	Document, Group     int
	Source              string
	Ordered, SetDefault bool
	Selected, Keyboard  int
	Sheet               *Sheet
}

func (p *Picker) NextSection(reverse bool) {
	step := 1
	if reverse {
		step = 2
	}
	p.Section = (p.Section + step) % 3
	if label, _ := p.Sequence(); p.Section == 1 && label == "" {
		p.Section = (p.Section + step) % 3
	}
	if p.Section == 0 && p.Keyboard < 0 {
		p.Keyboard = max(0, p.Selected)
	}
}

func NewPicker(doc int, v *Sheet, at int, ordered bool) Picker {
	p := Picker{Document: doc, Group: v.GroupAt(at), Source: v.Source, Ordered: ordered, Selected: -1, Keyboard: -1, hover: -1, Sheet: v}
	if ordered && p.Group < 0 && at >= 0 && at <= len(v.Source) && len(v.Groups) > 0 {
		p.Line = markdownedit.FormatLineStart(v.Source, at)
		p.Resume, p.resumeStyle = v.resumeAt(p.Line)
	}
	for i, c := range Gallery(ordered) {
		if v.Style(p.Group) == c.ID {
			p.Selected = i
		}
	}
	return p
}

// Only moving onto a different card overrides keyboard navigation.
func (p *Picker) Hover(index int) {
	if p.Sheet == nil || index == p.hover {
		return
	}
	p.hover = index
	if index >= 0 && index < 8 {
		p.Keyboard = -1
		p.Section = 0
	}
}
func (p Picker) Current() int {
	if p.Keyboard >= 0 {
		return p.Keyboard
	}
	return p.hover
}
func (p *Picker) Move(dx int) {
	n := p.Current()
	if n < 0 {
		n = max(0, p.Selected)
	}
	p.Keyboard = min(7, max(0, n+dx))
}
func (p Picker) Sequence() (label string, restart bool) {
	if p.Resume > 0 {
		return Marker(p.resumeStyle, p.Resume), false
	}
	if !p.Ordered || p.Group < 0 || p.Sheet == nil || p.Sheet.Source != p.Source {
		return "", false
	}
	v := p.Sheet
	if start := v.Next(p.Group); start >= 0 {
		if v.Linked(p.Group) {
			return Marker(v.Style(p.Group), 1), true
		}
		return Marker(v.Style(v.Groups[p.Group].Prior), start), false
	}
	return "", false
}
func (p Picker) Scope() (zh, en string) {
	if p.Group < 0 {
		return "当前段落", "Paragraph"
	}
	if p.Sheet.Groups[p.Group].Ordered != p.Ordered {
		return "转换当前列表", "Convert list"
	}
	return "仅当前列表", "This list"
}

func (p Picker) Title() string {
	if p.Resume > 0 {
		return strings.TrimSpace(p.Source[p.Line:markdownedit.FormatLineEnd(p.Source, p.Line)])
	}
	if p.Sheet == nil || p.Source != p.Sheet.Source || p.Group < 0 || p.Group >= len(p.Sheet.Groups) {
		return ""
	}
	item := p.Sheet.Items[p.Sheet.Groups[p.Group].First]
	title, _, _ := strings.Cut(p.Source[item.Content:item.End], "\n")
	return strings.TrimSpace(title)
}

// Verify a proposed start against the Markdown grammar. Adjacent lists that
// merge and sections separated by headings or tasks cannot continue.
func (v *Sheet) resumeAt(line int) (int, string) {
	if line == 0 || strings.TrimSpace(v.Source[markdownedit.FormatLineStart(v.Source, line-1):line]) != "" {
		return 0, ""
	}
	end := markdownedit.FormatLineEnd(v.Source, line)
	if indent, prefix, _ := markdownedit.SplitFormatPrefix(v.Source[line:end]); indent != "" || prefix != "" {
		return 0, ""
	}
	test := v.Source[:line] + "1. " + v.Source[line:]
	idx := Build(test, markdownedit.Parse([]byte(test)))
	i := idx.At(line)
	if i < 0 {
		return 0, ""
	}
	group := idx.Items[i].Group
	g := idx.Groups[group]
	if g.First != i || g.Limit != i+1 || g.Prior < 0 || g.Prior >= len(v.Groups) {
		return 0, ""
	}
	start := idx.Next(group)
	if start <= 1 {
		return 0, ""
	}
	return start, v.Style(g.Prior)
}

func (p Picker) Prefix() string { return strconv.Itoa(p.Resume) + ". " }
