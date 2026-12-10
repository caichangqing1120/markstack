package exporthtml

import (
	"fmt"
	"strconv"
	"strings"
)

// ThemeSnapshot contains output values captured when an export starts. Colors
// are RGB, sizes are CSS pixels, and LineHeight is a multiple of BodySize.
// Font families are intentionally separate: PDF and DOCX keep their own fonts.
type ThemeSnapshot struct {
	Paper, Text, Muted, Accent, Code, Rule, Quote, QuoteBar, TableHead uint32
	BodySize, LineHeight, ColumnWidth                                  float64
}

func (theme ThemeSnapshot) DarkPaper() bool {
	r, g, b := theme.Paper>>16&255, theme.Paper>>8&255, theme.Paper&255
	return 299*r+587*g+114*b < 128000
}

const printPaperCSS = `
@media print{html,body,main,main *{background:#fff!important;color:#000!important}a{color:#000!important}pre,code,kbd,th,td,blockquote{border-color:#777!important}}
`

func (theme ThemeSnapshot) css() string {
	css := fmt.Sprintf(`
html{background:#%06x;color:#%06x;font-size:%gpx;line-height:%g}
body,body.has-outline{max-width:%gpx}
a{color:#%06x}pre,p code,li code,kbd,th{background:#%06x}
h1,h2,th,td,main details,.markstack-outline,.markstack-toc-inline{border-color:#%06x}
blockquote{color:#%06x;background:#%06x;border-left-color:#%06x}
th{background:#%06x}.footnotes,.missing-image,.unsupported,del{color:#%06x}
.markstack-outline,.markstack-toc-inline,main details{background:#%06x}
.markstack-outline summary,.markstack-toc-title,kbd{color:#%06x}
mark{color:#293238}mark a{color:inherit}
span[style^="color:"] mark{color:inherit}
`, theme.Paper&0xffffff, theme.Text&0xffffff, theme.BodySize, theme.LineHeight,
		theme.ColumnWidth, theme.Accent&0xffffff, theme.Code&0xffffff, theme.Rule&0xffffff,
		theme.Muted&0xffffff, theme.Quote&0xffffff, theme.QuoteBar&0xffffff,
		theme.TableHead&0xffffff, theme.Muted&0xffffff, theme.Paper&0xffffff, theme.Text&0xffffff)
	if theme.DarkPaper() {
		css += "\n.markstack-vector-block,.markstack-vector-inline{background:#f8fafc;border-radius:8px}\n"
	}
	return css
}

func explicitFontCSS(body, code string) string {
	var output strings.Builder
	if body != "" {
		output.WriteString("\nhtml{font-family:" + cssFontFamily(body) + ",sans-serif}\n")
	}
	if code != "" {
		output.WriteString("\ncode,pre,kbd{font-family:" + cssFontFamily(code) + ",monospace}\n")
	}
	return output.String()
}

func cssFontFamily(family string) string {
	var output strings.Builder
	output.WriteByte('"')
	for _, value := range family {
		if value < 0x20 || strings.ContainsRune("\"\\<>&", value) || value == 0x7f {
			output.WriteByte('\\')
			output.WriteString(strconv.FormatInt(int64(value), 16))
			output.WriteByte(' ')
		} else {
			output.WriteRune(value)
		}
	}
	output.WriteByte('"')
	return output.String()
}
