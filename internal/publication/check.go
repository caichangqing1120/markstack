// Package publication checks a single immutable Markdown revision. The caller
// supplies its local resource policy. A scan never uploads or edits anything.
package publication

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"markstack/internal/diagramrender"
	"markstack/internal/markdownedit"
	"markstack/internal/markdownmedia"
	"markstack/internal/markdownsyntax"
	"markstack/internal/mathrender"
)

type Target string

const (
	PDF       Target = "pdf"
	DOCX      Target = "docx"
	HTML      Target = "html"
	WeChat    Target = "wechat"
	Zhihu     Target = "zhihu"
	MaxIssues        = 250
)

type Severity uint8

const (
	Info Severity = iota
	Warning
	Error
)

// Start and End are UTF-8 byte offsets into the checked revision. Only a
// nonempty Replacement on a verified source range may be offered as an edit.
type Issue struct {
	Kind                   string
	Severity               Severity
	Start, End, Line       int
	Page, Block            int // One-based proof coordinates. Zero means no corresponding PDF location.
	DiagramPt              float64
	CodeLines, LongestLine int // Populated for a grouped listing in a large PDF preflight.
	CheckedStart           int // Original byte offset in the checked projection, before navigation mapping.
	ZH, EN                 string
	Number                 int  // Optional page number or Unicode code point in a localized message.
	Generated              bool // The location is a reference, not an editable source range.
	Replacement            string
}

type Options struct {
	Target Target
	Quick  bool // Skip resource and diagram work during the typing idle check.
	Image  func(destination string) error
	Link   func(destination string) bool
}

type checker struct {
	Options
	source []byte
	result []Issue
}

func (c *checker) add(kind string, severity Severity, start, end int, zh, en string) {
	if start < 0 || end <= start || end > len(c.source) || len(c.result) > MaxIssues {
		return
	}
	if len(c.result) == MaxIssues {
		kind, severity, zh, en = "truncated", Info, "问题较多，请修正后重新检查", "More findings available after fixing these issues"
	}
	c.result = append(c.result, Issue{Kind: kind, Severity: severity, Start: start, CheckedStart: start, End: end, ZH: zh, EN: en})
}

func Check(ctx context.Context, src []byte, opts Options) ([]Issue, error) {
	if len(src) == 0 || ctx.Err() != nil {
		return nil, ctx.Err()
	}
	c := checker{Options: opts, source: src}
	projection := markdownedit.ParseProjection(src)
	// Mask protected syntax with spaces, preserving original byte and line
	// coordinates, including CRLF and non-ASCII source before an issue.
	prose := bytes.Clone(src)
	var channelSource []byte
	if c.channel() && bytes.Contains(src, []byte("<")) {
		channelSource = bytes.Clone(src)
		for _, body := range projection.CodeBodies {
			clear(channelSource[body.Start:body.End])
		}
	}
	mask := func(a, b int) {
		for i := a; i < b; i++ {
			if prose[i] != '\n' && prose[i] != '\r' {
				prose[i] = ' '
			}
		}
	}
	checked := make(map[string]error)
	var images []markdownmedia.ImageReference
	if !opts.Quick {
		images = markdownmedia.ImageReferences(src)
	}
	for _, image := range images {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if len(c.result) > MaxIssues {
			break
		}
		c.image(image, checked)
	}
	for _, b := range projection.Blocks {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if b.Start < 0 || b.End < b.Start || b.End > len(src) {
			continue
		}
		switch b.Kind {
		case markdownedit.Raw:
			// Goldmark represents standalone footnote definitions as raw
			// reference blocks. Retain their labels for duplicate detection.
			raw := bytes.TrimSpace(src[b.Start:b.End])
			if !bytes.HasPrefix(raw, []byte("[^")) || !bytes.Contains(raw, []byte("]:")) {
				mask(b.Start, b.End)
			} else {
				mask(b.Start+bytes.Index(src[b.Start:b.End], []byte("]:"))+2, b.End)
			}
		case markdownedit.FrontMatter, markdownedit.CodeGroupCard:
			mask(b.Start, b.End)
			if channelSource != nil {
				clear(channelSource[b.Start:b.End])
			}
		case markdownedit.FencedCode:
			if channelSource != nil {
				clear(channelSource[b.Start:b.End])
			}
			if c.Quick {
				mask(b.Start, b.End)
				continue
			}
			if b.Code.Math {
				c.math(b.Start, b.End, b.Code.Visible)
			} else if strings.EqualFold(markdownedit.FenceLanguage(b.Code.Info), "mermaid") {
				if _, err := diagramrender.Layout(b.Code.Visible, nil); err != nil {
					c.add("diagram", Warning, b.Start, b.End, "流程图无法排版", "Diagram cannot be laid out")
				}
			}
			mask(b.Start, b.End)
		case markdownedit.Table:
			columns := 0
			for _, cell := range b.Cells {
				columns = max(columns, cell.Column+1)
			}
			if columns > 8 || c.channel() && columns > 5 {
				c.add("wide-table", Warning, b.Start, b.End, "宽表格可能超出版心，请检查预览", "Wide table may exceed available width")
			}
		}
		if b.Task && !b.Checked {
			c.add("task", Info, b.Start, b.End, "还有未完成的任务", "Unfinished task")
		}
		if b.HasRawInlineHTML {
			mask(b.Start, b.End)
		}
	}
	for _, in := range projection.Inlines {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		switch in.Kind {
		case "link":
			// Goldmark can resolve a footnote as a shortcut reference link.
			// Leave it in the prose for the footnote checker below.
			if markdownsyntax.IsFootnoteReference(src[in.Span.Start:in.Span.End]) {
				continue
			}
			u, err := url.Parse(in.Destination)
			if err != nil || in.Destination == "" || (u.IsAbs() && !allowedScheme(u.Scheme)) || (!u.IsAbs() && u.Host == "" && c.Link != nil && !c.Link(in.Destination)) {
				c.add("link", Warning, in.Span.Start, in.Span.End, "链接目标不可用", "Link target unavailable")
			}
		case "math":
			if !c.Quick {
				c.math(in.Span.Start, in.Span.End, string(src[in.Content.Start:in.Content.End]))
			}
		case "code", "image", "keyboard", "colorspan", "autolink":
			if channelSource != nil {
				clear(channelSource[in.Span.Start:in.Span.End])
			}
		default:
			continue
		}
		mask(in.Span.Start, in.Span.End)
	}
	for _, note := range markdownsyntax.FootnoteProblems(string(prose)) {
		if note.Definition {
			c.add("footnote", Warning, note.Start, note.End, "脚注重复定义", "Duplicate footnote definition")
		} else {
			c.add("footnote", Warning, note.Start, note.End, "脚注缺少定义", "Missing footnote definition")
		}
	}
	lineStart := len(c.result)
	c.checkLines(ctx, prose, channelSource, false)
	// Preserve individual line locations on ordinary documents. If long
	// listings fill the result budget, rescan lines only, keeping one
	// location per listing so later figures and code can still be reviewed.
	if opts.Target == PDF && len(c.result) >= MaxIssues {
		for _, issue := range c.result[lineStart:] {
			if issue.Kind == "wide-code" {
				c.result = c.result[:lineStart]
				c.checkLines(ctx, prose, channelSource, true)
				break
			}
		}
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	sort.SliceStable(c.result, func(i, j int) bool { return c.result[i].Start < c.result[j].Start })
	last, line := 0, 1
	for i, issue := range c.result {
		line += bytes.Count(src[last:issue.Start], []byte{'\n'})
		last = issue.Start
		c.result[i].Line = line
	}
	return c.result, nil
}

func allowedScheme(s string) bool {
	return s == "http" || s == "https" || s == "mailto" || s == "tel"
}

func (c *checker) channel() bool { return c.Target == WeChat || c.Target == Zhihu }

func (c *checker) image(ref markdownmedia.ImageReference, checked map[string]error) {
	if u, err := url.Parse(ref.Destination); err == nil && (u.Scheme == "http" || u.Scheme == "https" || u.Scheme != "file" && u.Host != "") {
		c.add("remote", Info, ref.Start, ref.End, "远程图片未联网验证", "Remote image not checked online")
		return
	}
	if c.Image == nil {
		return
	}
	key := markdownmedia.LocalImageKey(ref.Destination)
	err, seen := checked[key]
	if !seen {
		err = c.Image(ref.Destination)
		checked[key] = err
	}
	switch {
	case errors.Is(err, fs.ErrNotExist):
		c.add("missing", Error, ref.Start, ref.End, "找不到本地图片", "Local image missing")
	case err != nil:
		c.add("image", Error, ref.Start, ref.End, "图片无法读取或解码", "Image unreadable or damaged")
	case c.Target == WeChat && !seen:
		c.add("pending", Warning, ref.Start, ref.End, "本地图片需要上传", "Local image needs upload")
	}
}

func (c *checker) math(start, end int, body string) {
	if _, err := mathrender.Layout(body, 16, nil); err != nil {
		c.add("math", Warning, start, end, "公式无法排版", "Equation cannot be laid out")
	}
}

var placeholder = regexp.MustCompile("(?i)\\b(TODO|FIXME|TBD|XXX)\\b|待补充|待填写")
var channelTag = regexp.MustCompile("(?i)<(details|summary|video|audio|iframe|script|style|form|input)([ >\\t/])")
var doubled = regexp.MustCompile("，，|。。|、、|！！|？？|：：|；；")

func (c *checker) checkLines(ctx context.Context, prose, channelSource []byte, groupCode bool) {
	listing := -1
	var marker string
	open := -1
	for start := 0; start < len(prose) && len(c.result) <= MaxIssues && ctx.Err() == nil; {
		end := bytes.IndexByte(c.source[start:], '\n')
		if end < 0 {
			end = len(prose)
		} else {
			end += start
		}
		raw := strings.TrimSpace(string(c.source[start:end]))
		line := prose[start:end]
		switch {
		case marker != "":
			if strings.HasPrefix(raw, marker) && strings.Trim(raw, marker[:1]) == "" {
				marker = ""
				listing = -1
			} else if length := utf8.RuneCountInString(raw); length > 100 || c.channel() && length > 52 {
				if listing < 0 {
					c.add("wide-code", Warning, start, end, "代码行过长，请检查换行", "Long code line may wrap")
					if groupCode && len(c.result) <= MaxIssues {
						listing = len(c.result) - 1
					}
				}
				if listing >= 0 {
					issue := &c.result[listing]
					issue.CodeLines++
					issue.LongestLine = max(issue.LongestLine, length)
				}
			}
		case strings.HasPrefix(raw, "```") || strings.HasPrefix(raw, "~~~"):
			marker = raw[:len(raw)-len(strings.TrimLeft(raw, raw[:1]))]
			open = start
		default:
			if channelSource != nil && channelTag.Match(channelSource[start:end]) {
				c.add("channel", Warning, start, end, "此平台可能移除部分 HTML 样式或元素", "Some HTML may be removed by this platform")
			}
			if i := placeholder.FindIndex(line); i != nil {
				c.add("placeholder", Info, start+i[0], start+i[1], "发现待补充内容", "Unresolved placeholder")
			}
			for _, i := range doubled.FindAllIndex(line, MaxIssues) {
				if len(c.result) >= MaxIssues {
					break
				}
				c.add("punctuation", Info, start+i[0], start+i[1], "标点重复", "Repeated punctuation")
				c.result[len(c.result)-1].Replacement = string(line[i[0] : i[0]+(i[1]-i[0])/2])
			}
		}
		start = end + 1
	}
	if marker != "" && ctx.Err() == nil && len(c.result) < MaxIssues {
		c.add("fence", Warning, open, open+len(marker), "代码围栏缺少结束标记", "Code fence has no closing marker")
	}
}
