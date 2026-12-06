package markdownsyntax

import (
	"bytes"
	"html"
	"strings"
	"unicode"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

type DialectKind uint8

const (
	DialectCallout DialectKind = iota + 1
	DialectDetails
	DialectTab
	DialectTransparent
	DialectCodeGroup
)

// CodeGroupTab represents one selectable code pane inside a ::: code-group or consecutive === "Tab" set.
type CodeGroupTab struct {
	Label        string
	BodyMarkdown string
}

// DialectBlock represents VitePress/VuePress/Docusaurus fenced containers (:::)
// and MkDocs Material admonitions/tabs (!!!, ???, ???+, === "Tab").
type DialectBlock struct {
	ast.BaseBlock
	Dialect        DialectKind
	Alert          Alert
	Title          string
	OpenByDefault  bool
	Start, End     int
	GroupEnd       int
	MergedFollowup bool
	BodyText       string
	Tabs           []CodeGroupTab
	closeStart     int
	indented       bool
}

var kindDialectBlock = ast.NewNodeKind("MarkStackDialectBlock")

func (*DialectBlock) Kind() ast.NodeKind { return kindDialectBlock }
func (node *DialectBlock) Dump(source []byte, level int) {
	ast.DumpHelper(node, source, level, nil, nil)
}

// DialectAlertType maps VitePress, Docusaurus, and MkDocs admonition names to Alert palettes.
func DialectAlertType(name string) (Alert, bool) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "note", "info", "todo", "abstract", "summary", "tldr", "example", "quote", "cite":
		return AlertType("note")
	case "tip", "hint", "success", "check", "done":
		return AlertType("tip")
	case "important", "question", "help", "faq":
		return AlertType("important")
	case "warning", "warn", "attention":
		return AlertType("warning")
	case "caution", "danger", "error", "failure", "fail", "missing", "bug":
		return AlertType("caution")
	default:
		return Alert{}, false
	}
}

type dialectBlockParser struct{}

func (dialectBlockParser) Trigger() []byte                             { return []byte{':', '!', '?', '='} }
func (dialectBlockParser) CanInterruptParagraph() bool                 { return true }
func (dialectBlockParser) CanAcceptIndentedLine() bool                 { return false }
func (dialectBlockParser) Close(ast.Node, text.Reader, parser.Context) {}

func (dialectBlockParser) Open(parent ast.Node, reader text.Reader, _ parser.Context) (ast.Node, parser.State) {
	if parent.Kind() != ast.KindDocument {
		return nil, parser.NoChildren
	}
	line, segment := reader.PeekLine()
	width, indent := util.IndentWidth(line, reader.LineOffset())
	if width > 3 || indent >= len(line) {
		return nil, parser.NoChildren
	}
	rest := bytes.TrimRight(line[indent:], "\r\n")
	if len(rest) < 3 {
		return nil, parser.NoChildren
	}
	switch rest[0] {
	case ':':
		return openFencedContainer(rest, segment, reader.Source())
	case '!', '?', '=':
		return openMkDocsBlock(rest, segment, reader.Source())
	default:
		return nil, parser.NoChildren
	}
}

func openFencedContainer(rest []byte, segment text.Segment, source []byte) (ast.Node, parser.State) {
	fenceLen := 0
	for fenceLen < len(rest) && rest[fenceLen] == ':' {
		fenceLen++
	}
	if fenceLen < 3 {
		return nil, parser.NoChildren
	}
	header := bytes.TrimSpace(rest[fenceLen:])
	if len(header) == 0 {
		return nil, parser.NoChildren
	}
	nameEnd := 0
	for nameEnd < len(header) && (header[nameEnd] >= 'a' && header[nameEnd] <= 'z' || header[nameEnd] >= 'A' && header[nameEnd] <= 'Z' || header[nameEnd] == '-') {
		nameEnd++
	}
	if nameEnd == 0 {
		return nil, parser.NoChildren
	}
	kindName := strings.ToLower(string(header[:nameEnd]))
	tail := bytes.TrimSpace(header[nameEnd:])
	title := string(tail)
	if len(tail) >= 2 && tail[0] == '[' && tail[len(tail)-1] == ']' {
		title = strings.TrimSpace(string(tail[1 : len(tail)-1]))
	}
	var dialectKind DialectKind
	var alert Alert
	if kindName == "details" {
		dialectKind = DialectDetails
		if title == "" {
			title = "详情"
		}
	} else if kindName == "code-group" || kindName == "raw" {
		dialectKind = DialectTransparent
	} else if a, ok := DialectAlertType(kindName); ok {
		dialectKind = DialectCallout
		alert = a
	} else {
		return nil, parser.NoChildren
	}

	var codeFence byte
	codeFenceLen := 0
	nestedDepth := 0
	for pos := segment.Stop; pos < len(source); {
		nl := bytes.IndexByte(source[pos:], '\n')
		lineEnd := len(source)
		if nl >= 0 {
			lineEnd = pos + nl
		}
		rawLine := bytes.TrimSuffix(source[pos:lineEnd], []byte("\r"))
		w, idx := util.IndentWidth(rawLine, 0)
		trimmed := rawLine
		if idx <= len(rawLine) {
			trimmed = rawLine[idx:]
		}
		if w <= 3 && len(trimmed) >= 3 && (trimmed[0] == '`' || trimmed[0] == '~') {
			ch := trimmed[0]
			n := 0
			for n < len(trimmed) && trimmed[n] == ch {
				n++
			}
			if codeFence == 0 {
				codeFence, codeFenceLen = ch, n
			} else if ch == codeFence && n >= codeFenceLen && len(bytes.TrimSpace(trimmed[n:])) == 0 {
				codeFence, codeFenceLen = 0, 0
			}
		} else if codeFence == 0 && w <= 3 && len(trimmed) >= 3 && trimmed[0] == ':' {
			colons := 0
			for colons < len(trimmed) && trimmed[colons] == ':' {
				colons++
			}
			if colons >= 3 {
				after := bytes.TrimSpace(trimmed[colons:])
				if len(after) == 0 {
					if nestedDepth == 0 && colons >= fenceLen {
						body := strings.TrimRight(strings.ReplaceAll(string(source[segment.Stop:pos]), "\r\n", "\n"), "\n")
						var tabs []CodeGroupTab
						if kindName == "code-group" {
							if parsedTabs, ok := ParseCodeGroupFences(body); ok {
								dialectKind = DialectCodeGroup
								tabs = parsedTabs
							}
						}
						return &DialectBlock{
							Dialect:    dialectKind,
							Alert:      alert,
							Title:      title,
							Start:      segment.Start,
							End:        pos + len(bytes.TrimRight(rawLine, " \t")),
							BodyText:   body,
							Tabs:       tabs,
							closeStart: pos,
						}, parser.NoChildren
					}
					if nestedDepth > 0 {
						nestedDepth--
					}
				} else {
					nestedDepth++
				}
			}
		}
		if nl < 0 {
			break
		}
		pos = lineEnd + 1
	}
	return nil, parser.NoChildren
}

func unquoteMkDocsTitle(raw []byte) (string, bool) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) < 2 {
		return "", false
	}
	q := trimmed[0]
	if (q == '"' || q == '\'') && trimmed[len(trimmed)-1] == q {
		inner := string(trimmed[1 : len(trimmed)-1])
		inner = strings.ReplaceAll(inner, `\"`, `"`)
		inner = strings.ReplaceAll(inner, `\'`, `'`)
		return inner, true
	}
	return "", false
}

func openMkDocsBlock(rest []byte, segment text.Segment, source []byte) (ast.Node, parser.State) {
	var dialectKind DialectKind
	var alert Alert
	var title string
	openDefault := false

	switch {
	case bytes.HasPrefix(rest, []byte("===")):
		after := rest[3:]
		if len(after) == 0 || after[0] != ' ' && after[0] != '\t' {
			return nil, parser.NoChildren
		}
		tabTitle, ok := unquoteMkDocsTitle(after)
		if !ok || strings.TrimSpace(tabTitle) == "" {
			return nil, parser.NoChildren
		}
		dialectKind = DialectTab
		title = strings.TrimSpace(tabTitle)

	case bytes.HasPrefix(rest, []byte("!!!")), bytes.HasPrefix(rest, []byte("???")):
		isDetails := rest[0] == '?'
		pos := 3
		if isDetails && pos < len(rest) && rest[pos] == '+' {
			openDefault = true
			pos++
		}
		if pos >= len(rest) || rest[pos] != ' ' && rest[pos] != '\t' {
			return nil, parser.NoChildren
		}
		after := bytes.TrimSpace(rest[pos:])
		if len(after) == 0 {
			return nil, parser.NoChildren
		}
		nameEnd := 0
		for nameEnd < len(after) && (after[nameEnd] >= 'a' && after[nameEnd] <= 'z' || after[nameEnd] >= 'A' && after[nameEnd] <= 'Z' || after[nameEnd] == '-') {
			nameEnd++
		}
		if nameEnd == 0 {
			return nil, parser.NoChildren
		}
		a, ok := DialectAlertType(string(after[:nameEnd]))
		if !ok {
			return nil, parser.NoChildren
		}
		alert = a
		tail := bytes.TrimSpace(after[nameEnd:])
		hasQuoted := false
		if len(tail) > 0 {
			qTitle, qOK := unquoteMkDocsTitle(tail)
			if !qOK {
				return nil, parser.NoChildren
			}
			hasQuoted = true
			title = strings.TrimSpace(qTitle)
		}
		if isDetails {
			dialectKind = DialectDetails
			if title != "" {
				title = alert.Glyph + " " + title
			} else if !hasQuoted {
				title = alert.Label()
			} else {
				title = alert.Glyph
			}
		} else {
			dialectKind = DialectCallout
		}
	default:
		return nil, parser.NoChildren
	}

	lastContentEnd := -1
	var rawLines [][]byte
	var pendingBlank [][]byte
	for pos := segment.Stop; pos < len(source); {
		nl := bytes.IndexByte(source[pos:], '\n')
		lineEnd := len(source)
		if nl >= 0 {
			lineEnd = pos + nl
		}
		rawLine := bytes.TrimSuffix(source[pos:lineEnd], []byte("\r"))
		if util.IsBlank(rawLine) {
			pendingBlank = append(pendingBlank, rawLine)
		} else {
			w, _ := util.IndentWidth(rawLine, 0)
			if w < 4 {
				break
			}
			for range pendingBlank {
				rawLines = append(rawLines, nil)
			}
			pendingBlank = nil
			stripPos, pad := util.IndentPosition(rawLine, 0, 4)
			var dedented []byte
			for range pad {
				dedented = append(dedented, ' ')
			}
			dedented = append(dedented, rawLine[stripPos:]...)
			rawLines = append(rawLines, dedented)
			lastContentEnd = pos + len(bytes.TrimRight(rawLine, " \t"))
		}
		if nl < 0 {
			break
		}
		pos = lineEnd + 1
	}
	if lastContentEnd < 0 {
		return nil, parser.NoChildren
	}
	var body strings.Builder
	for i, l := range rawLines {
		if i > 0 {
			body.WriteByte('\n')
		}
		body.Write(l)
	}
	return &DialectBlock{
		Dialect:       dialectKind,
		Alert:         alert,
		Title:         title,
		OpenByDefault: openDefault,
		Start:         segment.Start,
		End:           lastContentEnd,
		BodyText:      body.String(),
		indented:      true,
	}, parser.NoChildren
}

func (dialectBlockParser) Continue(node ast.Node, reader text.Reader, _ parser.Context) parser.State {
	block := node.(*DialectBlock)
	line, span := reader.PeekLine()
	if block.indented {
		if span.Start >= block.End {
			return parser.Close
		}
		if util.IsBlank(line) {
			reader.AdvanceToEOL()
			return parser.Continue | parser.HasChildren
		}
		pos, padding := util.IndentPosition(line, reader.LineOffset(), 4)
		reader.AdvanceAndSetPadding(pos, padding)
		return parser.Continue | parser.HasChildren
	}
	if span.Start >= block.closeStart {
		if span.Start == block.closeStart {
			reader.Advance(block.End - block.closeStart)
		}
		return parser.Close
	}
	return parser.Continue | parser.HasChildren
}

func renderDialectBlock(writer util.BufWriter, _ []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	block := node.(*DialectBlock)
	switch block.Dialect {
	case DialectCallout:
		if entering {
			title := block.Alert.Label()
			if block.Title != "" {
				title += " · " + block.Title
			}
			_, _ = writer.WriteString(`<div class="` + block.Alert.Class() + `"><p class="callout-title"><strong>` + html.EscapeString(title) + "</strong></p>\n")
		} else {
			_, _ = writer.WriteString("</div>\n")
		}
	case DialectDetails:
		if entering {
			alert := block.Alert
			if alert.Name == "" {
				alert, _ = AlertType("note")
			}
			title := block.Title
			if title == "" {
				title = "详情"
			}
			_, _ = writer.WriteString(`<div class="` + alert.Class() + `"><p class="callout-title"><strong>` + html.EscapeString(title) + "</strong></p>\n")
		} else {
			_, _ = writer.WriteString("</div>\n")
		}
	case DialectTab:
		if entering {
			_, _ = writer.WriteString(`<p><strong>` + html.EscapeString(block.Title) + "</strong></p>\n")
		}
	}
	return ast.WalkContinue, nil
}

// EmojiShortcode projects GitHub :shortcode: tokens or hidden heading {#id} attributes visually without altering source bytes.
type EmojiShortcode struct {
	ast.BaseInline
	Range  text.Segment
	Emoji  string
	Hidden bool
}

var kindEmojiShortcode = ast.NewNodeKind("MarkStackEmojiShortcode")

func (*EmojiShortcode) Kind() ast.NodeKind { return kindEmojiShortcode }
func (node *EmojiShortcode) Dump(source []byte, level int) {
	ast.DumpHelper(node, source, level, nil, nil)
}

var githubEmojiShortcodes = map[string]string{
	"+1": "👍", "-1": "👎", "100": "💯",
	"art": "🎨", "arrow_down": "⬇️", "arrow_left": "⬅️", "arrow_right": "➡️", "arrow_up": "⬆️",
	"bell": "🔔", "book": "📖", "bookmark": "🔖", "books": "📚", "boom": "💥", "bug": "🐛", "bulb": "💡",
	"calendar": "📅", "chart_with_upwards_trend": "📈", "checkered_flag": "🏁", "clap": "👏",
	"clipboard": "📋", "clock1": "🕐", "cloud": "☁️", "computer": "💻", "construction": "🚧", "crown": "👑",
	"dart": "🎯", "eyes": "👀", "file_folder": "📁", "fire": "🔥", "first_place_medal": "🥇",
	"gear": "⚙️", "gem": "💎", "gift": "🎁", "globe_with_meridians": "🌐", "green_heart": "💚",
	"hammer": "🔨", "handshake": "🤝", "heart": "❤️", "heavy_check_mark": "✔️", "heavy_plus_sign": "➕",
	"hourglass": "⌛", "information_source": "ℹ️", "key": "🔑", "keyboard": "⌨️",
	"label": "🏷️", "laptop": "💻", "light_bulb": "💡", "link": "🔗", "lock": "🔒", "loudspeaker": "📢",
	"mag": "🔍", "mega": "📣", "memo": "📝", "microscope": "🔬", "moneybag": "💰", "muscle": "💪",
	"new": "🆕", "octocat": "🐙", "ok_hand": "👌", "open_book": "📖", "open_file_folder": "📂",
	"package": "📦", "page_facing_up": "📄", "party_popper": "🎉", "pencil": "📝", "pencil2": "✏️",
	"pin": "📌", "point_down": "👇", "point_left": "👈", "point_right": "👉", "point_up": "👆",
	"pray": "🙏", "pushpin": "📌", "question": "❓", "raised_hands": "🙌",
	"recycle": "♻️", "rocket": "🚀", "rotating_light": "🚨",
	"scissors": "✂️", "second_place_medal": "🥈", "seedling": "🌱", "shield": "🛡️",
	"smile": "😄", "sparkles": "✨", "speech_balloon": "💬", "star": "⭐", "star2": "🌟",
	"stop_sign": "🛑", "stopwatch": "⏱️", "sunny": "☀️",
	"tada": "🎉", "test_tube": "🧪", "third_place_medal": "🥉", "thought_balloon": "💭",
	"thumbsdown": "👎", "thumbsup": "👍", "toolbox": "🧰", "trophy": "🏆",
	"unlock": "🔓", "v": "✌️", "warning": "⚠️", "wave": "👋", "white_check_mark": "✅",
	"wrench": "🔧", "x": "❌", "zap": "⚡",
}

// LookupEmojiShortcode resolves a lowercase GitHub shortcode name (without colons).
func LookupEmojiShortcode(name string) (string, bool) {
	emoji, ok := githubEmojiShortcodes[name]
	return emoji, ok
}

func validShortcodePrev(r rune) bool {
	if r <= 0 || r == '\n' || r == '\r' || unicode.IsSpace(r) || r > 127 {
		return true
	}
	return strings.ContainsRune("([{\"'*_<~-|", r)
}

func isShortcodeByte(ch byte) bool {
	return ch >= 'a' && ch <= 'z' || ch >= '0' && ch <= '9' || ch == '_' || ch == '+' || ch == '-'
}

func hasKnownEmojiShortcode(source string) bool {
	for i := 0; i < len(source); {
		rel := strings.IndexByte(source[i:], ':')
		if rel < 0 {
			return false
		}
		start := i + rel
		if start+2 >= len(source) || source[start+1] == ':' {
			i = start + 1
			continue
		}
		limit := min(len(source), start+40)
		end := -1
		for j := start + 1; j < limit; j++ {
			ch := source[j]
			if ch == ':' {
				end = j
				break
			}
			if !isShortcodeByte(ch) {
				break
			}
		}
		if end >= start+2 {
			if _, ok := LookupEmojiShortcode(source[start+1 : end]); ok {
				return true
			}
			i = end
			continue
		}
		i = start + 1
	}
	return false
}

type shortcodeParser struct{}

func (shortcodeParser) Trigger() []byte { return []byte{':'} }

func (shortcodeParser) Parse(_ ast.Node, reader text.Reader, _ parser.Context) ast.Node {
	line, segment := reader.PeekLine()
	if len(line) < 3 || line[0] != ':' || line[1] == ':' {
		return nil
	}
	if !validShortcodePrev(reader.PrecendingCharacter()) {
		return nil
	}
	end := -1
	maxScan := min(len(line), 40)
	for i := 1; i < maxScan; i++ {
		ch := line[i]
		if ch == ':' {
			end = i
			break
		}
		if !isShortcodeByte(ch) {
			return nil
		}
	}
	if end < 2 {
		return nil
	}
	emoji, ok := LookupEmojiShortcode(string(line[1:end]))
	if !ok {
		return nil
	}
	reader.Advance(end + 1)
	return &EmojiShortcode{
		Range: text.NewSegment(segment.Start, segment.Start+end+1),
		Emoji: emoji,
	}
}

func renderEmojiShortcode(writer util.BufWriter, _ []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if entering {
		sc := node.(*EmojiShortcode)
		if !sc.Hidden && sc.Emoji != "" {
			_, _ = writer.WriteString(sc.Emoji)
		}
	}
	return ast.WalkContinue, nil
}

type headingAttrParser struct{}

func (headingAttrParser) Trigger() []byte { return []byte{'{'} }

func (headingAttrParser) Parse(parent ast.Node, reader text.Reader, _ parser.Context) ast.Node {
	if parent == nil || parent.Kind() != ast.KindHeading {
		return nil
	}
	line, segment := reader.PeekLine()
	source := reader.Source()
	if len(line) < 4 || line[0] != '{' || line[1] != '#' {
		return nil
	}
	if segment.Start > 0 && source[segment.Start-1] == '\\' {
		return nil
	}
	i := 2
	for i < len(line) {
		ch := line[i]
		if ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' || ch >= '0' && ch <= '9' || ch == '_' || ch == '-' || ch == '.' || ch == ':' {
			i++
			continue
		}
		break
	}
	if i <= 2 || i >= len(line) || line[i] != '}' {
		return nil
	}
	if len(bytes.TrimSpace(line[i+1:])) != 0 {
		return nil
	}
	reader.Advance(i + 1)
	return &EmojiShortcode{
		Range:  text.NewSegment(segment.Start, segment.Start+i+1),
		Hidden: true,
	}
}

// ParseCodeGroupFences extracts fenced code blocks with optional [Tab] labels from a ::: code-group body.
func ParseCodeGroupFences(body string) ([]CodeGroupTab, bool) {
	lines := strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n")
	var tabs []CodeGroupTab
	for i := 0; i < len(lines); {
		trimmed := strings.TrimSpace(lines[i])
		if trimmed == "" {
			i++
			continue
		}
		if len(trimmed) < 3 || (trimmed[0] != '`' && trimmed[0] != '~') {
			return nil, false
		}
		ch := trimmed[0]
		fenceLen := 0
		for fenceLen < len(trimmed) && trimmed[fenceLen] == ch {
			fenceLen++
		}
		if fenceLen < 3 {
			return nil, false
		}
		info := strings.TrimSpace(trimmed[fenceLen:])
		lang, label := info, ""
		if lb := strings.IndexByte(info, '['); lb >= 0 && strings.HasSuffix(info, "]") {
			label = strings.TrimSpace(info[lb+1 : len(info)-1])
			lang = strings.TrimSpace(info[:lb])
		}
		if fields := strings.Fields(lang); len(fields) > 0 {
			lang = fields[0]
		}
		if label == "" {
			if lang != "" {
				label = lang
			} else {
				label = "Code"
			}
		}
		var blockLines []string
		fenceHeader := strings.Repeat(string(ch), fenceLen)
		if lang != "" {
			fenceHeader += lang
		}
		blockLines = append(blockLines, fenceHeader)
		i++
		closed := false
		for i < len(lines) {
			cand := strings.TrimSpace(lines[i])
			n := 0
			for n < len(cand) && cand[n] == ch {
				n++
			}
			if n >= fenceLen && strings.TrimSpace(cand[n:]) == "" {
				blockLines = append(blockLines, strings.Repeat(string(ch), fenceLen))
				i++
				closed = true
				break
			}
			blockLines = append(blockLines, lines[i])
			i++
		}
		if !closed {
			return nil, false
		}
		tabs = append(tabs, CodeGroupTab{
			Label:        label,
			BodyMarkdown: strings.Join(blockLines, "\n"),
		})
	}
	return tabs, len(tabs) > 0
}

const (
	codeGroupRecordSep = "\x1e"
	codeGroupFieldSep  = "\x1f"
)

// EncodeCodeGroupTabs serializes tabs for preview card projection.
func EncodeCodeGroupTabs(tabs []CodeGroupTab) string {
	var parts []string
	for _, t := range tabs {
		parts = append(parts, t.Label+codeGroupFieldSep+t.BodyMarkdown)
	}
	return strings.Join(parts, codeGroupRecordSep)
}

// DecodeCodeGroupTabs deserializes tabs from preview card projection.
func DecodeCodeGroupTabs(encoded string) []CodeGroupTab {
	if encoded == "" {
		return nil
	}
	raw := strings.Split(encoded, codeGroupRecordSep)
	tabs := make([]CodeGroupTab, 0, len(raw))
	for _, item := range raw {
		label, body, ok := strings.Cut(item, codeGroupFieldSep)
		if !ok {
			continue
		}
		tabs = append(tabs, CodeGroupTab{Label: label, BodyMarkdown: body})
	}
	return tabs
}

type dialectTabGroupTransformer struct{}

func (dialectTabGroupTransformer) Transform(root *ast.Document, _ text.Reader, _ parser.Context) {
	for node := root.FirstChild(); node != nil; {
		first, ok := node.(*DialectBlock)
		if !ok || first.Dialect != DialectTab {
			node = node.NextSibling()
			continue
		}
		tabs := []CodeGroupTab{{Label: first.Title, BodyMarkdown: first.BodyText}}
		groupEnd := first.End
		next := node.NextSibling()
		for next != nil {
			follow, ok := next.(*DialectBlock)
			if !ok || follow.Dialect != DialectTab {
				break
			}
			tabs = append(tabs, CodeGroupTab{Label: follow.Title, BodyMarkdown: follow.BodyText})
			groupEnd = follow.End
			follow.MergedFollowup = true
			next = next.NextSibling()
		}
		if len(tabs) >= 2 {
			first.Tabs = tabs
			first.GroupEnd = groupEnd
		}
		node = next
	}
}

// HasDialectOrShortcode reports whether source may contain fenced/MkDocs dialect blocks, {#id}, or known :shortcode: tokens.
func HasDialectOrShortcode(source string) bool {
	return strings.Contains(source, ":::") ||
		strings.Contains(source, "!!!") ||
		strings.Contains(source, "???") ||
		strings.Contains(source, "===") ||
		strings.Contains(source, "{#") ||
		hasKnownEmojiShortcode(source)
}
