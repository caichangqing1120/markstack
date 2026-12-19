package exportdocx

import (
	"encoding/xml"
	"fmt"
	"strings"

	"markstack/internal/exporthtml"
)

const (
	listStep    = 420
	listHanging = 240
	listLevels  = 9
	bodyFonts   = `<w:rFonts w:ascii="Calibri" w:hAnsi="Calibri" w:eastAsia="Noto Sans SC" w:cs="Calibri"/>`
	monoFonts   = `<w:rFonts w:ascii="Courier New" w:hAnsi="Courier New" w:eastAsia="Noto Sans SC"/>`
	codeShade   = `<w:shd w:val="clear" w:color="auto" w:fill="F3F5F6"/>`
)

func renderStyles(theme *exporthtml.ThemeSnapshot) string {
	bodySize, codeSize, line := 22, 20, 276
	footnoteSize := 18
	color, codeColor, quoteShade := "", "", ""
	quoteBar, quoteText, link, shade := "76A2B6", "58646A", "0563C1", codeShade
	if theme != nil {
		bodySize, codeSize, line = themedMetrics(theme)
		footnoteSize = max(1, (18*bodySize+11)/22)
		color = fmt.Sprintf(`<w:color w:val="%06X"/>`, theme.Text&0xffffff)
		codeColor = color
		quoteBar, quoteText, link = rgbHex(theme.QuoteBar), rgbHex(theme.Muted), rgbHex(theme.Accent)
		shade = shadeXML(theme.Code)
		quoteShade = shadeXML(theme.Quote)
	}
	var styles strings.Builder
	fmt.Fprintf(&styles, xml.Header+`<w:styles xmlns:w="`+wordNS+`">`+
		`<w:style w:type="paragraph" w:default="1" w:styleId="Normal"><w:name w:val="Normal"/>`+
		`<w:pPr><w:kinsoku/><w:autoSpaceDE/><w:autoSpaceDN/><w:spacing w:after="140" w:line="%d" w:lineRule="auto"/></w:pPr>`+
		`<w:rPr>`+bodyFonts+`<w:sz w:val="%d"/><w:szCs w:val="%d"/>%s</w:rPr></w:style>`, line, bodySize, bodySize, color)
	for index, size := range []int{36, 32, 28, 26, 24, 22} {
		if theme != nil {
			size = max(1, (size*bodySize+11)/22)
		}
		fmt.Fprintf(&styles, `<w:style w:type="paragraph" w:styleId="Heading%d"><w:name w:val="heading %d"/>`+
			`<w:basedOn w:val="Normal"/><w:next w:val="Normal"/><w:qFormat/>`+
			`<w:pPr><w:keepNext/><w:keepLines/><w:spacing w:before="240" w:after="100"/><w:outlineLvl w:val="%d"/></w:pPr>`+
			`<w:rPr><w:b/><w:sz w:val="%d"/></w:rPr></w:style>`, index+1, index+1, index, size)
	}
	fmt.Fprintf(&styles, `<w:style w:type="paragraph" w:styleId="Quote"><w:name w:val="Quote"/><w:basedOn w:val="Normal"/>`+
		`<w:pPr><w:pBdr><w:left w:val="single" w:sz="18" w:space="8" w:color="%s"/></w:pBdr>%s`+
		`<w:ind w:left="360"/></w:pPr><w:rPr><w:color w:val="%s"/></w:rPr></w:style>`+
		`<w:style w:type="paragraph" w:styleId="CodeBlock"><w:name w:val="Code Block"/><w:basedOn w:val="Normal"/>`+
		`<w:pPr>%s<w:autoSpaceDE w:val="0"/><w:autoSpaceDN w:val="0"/><w:spacing w:before="120" w:after="180"/></w:pPr>`+
		`<w:rPr>`+monoFonts+`<w:sz w:val="%d"/>%s</w:rPr></w:style>`+
		`<w:style w:type="paragraph" w:styleId="FootnoteText"><w:name w:val="footnote text"/><w:basedOn w:val="Normal"/>`+
		`<w:pPr><w:spacing w:after="60" w:line="240" w:lineRule="auto"/></w:pPr>`+
		`<w:rPr><w:sz w:val="%d"/><w:szCs w:val="%d"/></w:rPr></w:style>`+
		`<w:style w:type="character" w:styleId="Hyperlink"><w:name w:val="Hyperlink"/>`+
		`<w:rPr><w:color w:val="%s"/><w:u w:val="single"/></w:rPr></w:style>`+
		`<w:style w:type="character" w:styleId="InlineCode"><w:name w:val="Inline Code"/>`+
		`<w:rPr>`+monoFonts+`%s%s</w:rPr></w:style>`+
		`<w:style w:type="character" w:styleId="FootnoteReference"><w:name w:val="footnote reference"/>`+
		`<w:rPr><w:vertAlign w:val="superscript"/></w:rPr></w:style></w:styles>`,
		quoteBar, quoteShade, quoteText, shade, codeSize, codeColor, footnoteSize, footnoteSize, link, shade, codeColor)
	return styles.String()
}

type listNumber struct {
	ordered bool
	level   int
	start   int32
}

func renderNumbering(lists []listNumber) *limitedBuffer {
	out := &limitedBuffer{}
	out.write(xml.Header + `<w:numbering xmlns:w="` + wordNS + `">`)
	for index, format := range []string{"bullet", "decimal"} {
		fmt.Fprintf(out, `<w:abstractNum w:abstractNumId="%d"><w:multiLevelType w:val="multilevel"/>`, index)
		for level := range listLevels {
			label := []string{"•", "◦", "▪"}[level%3]
			if format == "decimal" {
				label = fmt.Sprintf("%%%d.", level+1)
			}
			indent := (level + 1) * listStep
			fmt.Fprintf(out, `<w:lvl w:ilvl="%d"><w:start w:val="1"/><w:numFmt w:val="%s"/><w:lvlText w:val="%s"/>`+
				`<w:lvlJc w:val="left"/><w:pPr><w:tabs><w:tab w:val="num" w:pos="%d"/></w:tabs>`+
				`<w:ind w:left="%d" w:hanging="%d"/></w:pPr></w:lvl>`, level, format, label, indent, indent, listHanging)
		}
		out.write(`</w:abstractNum>`)
	}
	for index, list := range lists {
		abstract := 0
		if list.ordered {
			abstract = 1
		}
		fmt.Fprintf(out, `<w:num w:numId="%d"><w:abstractNumId w:val="%d"/>`, index+1, abstract)
		if list.ordered && list.start != 1 {
			fmt.Fprintf(out, `<w:lvlOverride w:ilvl="%d"><w:startOverride w:val="%d"/></w:lvlOverride>`, list.level, list.start)
		}
		out.write(`</w:num>`)
		if out.err != nil {
			break
		}
	}
	out.write(`</w:numbering>`)
	return out
}
