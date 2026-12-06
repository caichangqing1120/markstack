package exportpdf

import (
	"bytes"
	"encoding/base64"
	"errors"
	"github.com/go-pdf/fpdf"
	htmlnode "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
	"image"
	"image/color"
	"image/png"
	"markstack/internal/cjktype"
	"markstack/internal/editorcore"
	"net/url"
	"strings"
	"unicode"
)

func (flow *inlineFlow) glyphFont(style inlineStyle) string {
	if style.code {
		return "Unicode"
	}
	if flow.fontFamily != "" {
		return flow.fontFamily
	}
	return flow.printer.bodyFontName()
}

func (flow *inlineFlow) render(node *htmlnode.Node, prefix string, after float64) error {
	pdf := flow.printer.pdf
	flow.printer.ensureFont(flow.glyphFont(inlineStyle{}), flow.size)
	for _, value := range prefix {
		flow.add(value, inlineStyle{})
	}
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		if err := flow.collect(child, inlineStyle{}); err != nil {
			return err
		}
	}
	flow.flush(false)
	if flow.content {
		pdf.Ln(after)
	}
	return pdf.Error()
}

func (flow *inlineFlow) collect(node *htmlnode.Node, style inlineStyle) error {
	if vector := flow.printer.vector(node); vector != nil {
		if !vector.inline {
			flow.flush(false)
			flow.content = true
			flow.printer.vectorBlock(vector)
			return nil
		}
		scale := vector.fit(flow.limit, flow.printer.height()-8)
		flow.append(inlineGlyph{vector: vector, width: vector.scene.Width * scale, scale: scale})
		return nil
	}
	if node.Type == htmlnode.TextNode {
		if err := validatePDFText(node.Data); err != nil {
			return err
		}
		for _, value := range node.Data {
			flow.add(value, style)
		}
		return nil
	}
	if node.DataAtom == atom.Br {
		flow.flush(true)
		return nil
	}
	if node.DataAtom == atom.Img {
		if flow.measureOnly {
			return nil
		}
		flow.flush(false)
		flow.content = true
		return flow.printer.image(node)
	}
	if node.DataAtom == atom.P && len(flow.line) > 0 && flow.line[len(flow.line)-1].value != ' ' {
		flow.flush(false)
	}
	switch node.DataAtom {
	case atom.Strong:
		style.bold = true
	case atom.Em:
		style.italic = true
	case atom.Code:
		style.code = true
	case atom.U:
		style.underline = true
	case atom.Mark:
		style.highlight = true
	case atom.Sub:
		style.vertical = -1
	case atom.Sup:
		style.vertical = 1
	case atom.Del:
		style.strike = true
	case atom.A:
		for _, attribute := range node.Attr {
			if attribute.Key == "href" && safePDFLink(attribute.Val) {
				style.link = attribute.Val
			}
		}
	}
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		if err := flow.collect(child, style); err != nil {
			return err
		}
	}
	return nil
}

func (flow *inlineFlow) add(value rune, style inlineStyle) {
	if value == '\n' {
		flow.flush(true)
		return
	}
	if unicode.IsSpace(value) && len(flow.line) == 0 {
		return
	}
	size := inlineSize(flow.size, style)
	flow.printer.ensureFont(flow.glyphFont(style), size)
	flow.append(inlineGlyph{value: value, style: style, width: flow.printer.pdf.GetStringWidth(string(value))})
}

func (flow *inlineFlow) effectiveLimit() float64 {
	if !flow.firstLineDone && flow.firstLineIndent > 0 && flow.limit > flow.firstLineIndent+10 {
		return flow.limit - flow.firstLineIndent
	}
	return flow.limit
}

func (flow *inlineFlow) append(glyph inlineGlyph) {
	// Inject zero-disk-mutation 0.12em visual micro-spacing at CJK <-> Latin/digit boundaries.
	if flow.printer != nil && flow.printer.cjkVisualSpacing && glyph.vector == nil && !glyph.style.code && len(flow.line) > 0 {
		prev := flow.line[len(flow.line)-1]
		if prev.vector == nil && !prev.style.code && editorcore.NeedsCJKLatinGap(prev.value, glyph.value) {
			gapMM := editorcore.MicroGapEM * inlineSize(flow.size, glyph.style) * 0.352778
			flow.line[len(flow.line)-1].adjustMM += gapMM
			flow.width += gapMM
		}
	}
	for len(flow.line) > 0 && flow.width+glyph.width > flow.effectiveLimit() {
		split := flow.lastBreak
		if split == 0 {
			split = len(flow.line)
		}
		// Apply CLREQ kinsoku (避头尾) prohibition across the boundary between line[:split] and line[split:]+glyph.
		runes := make([]rune, len(flow.line)+1)
		for i, g := range flow.line {
			runes[i] = g.value
		}
		runes[len(flow.line)] = glyph.value
		adjusted := cjktype.ChooseBreak(runes, split)
		if adjusted > 0 && adjusted <= len(flow.line) {
			split = adjusted
		}
		flow.draw(flow.line[:split])
		flow.line = flow.line[split:]
		for len(flow.line) > 0 && unicode.IsSpace(flow.line[0].value) {
			flow.line = flow.line[1:]
		}
		flow.remeasure()
	}
	flow.line = append(flow.line, glyph)
	flow.width += glyph.width
	if unicode.IsSpace(glyph.value) || editorcore.IsCJKLetter(glyph.value) || cjktype.IsCJKPunct(glyph.value) {
		flow.lastBreak = len(flow.line)
	}
	flow.content = true
}

func (flow *inlineFlow) remeasure() {
	flow.width, flow.lastBreak = 0, 0
	for index, glyph := range flow.line {
		flow.width += glyph.width + glyph.adjustMM
		if unicode.IsSpace(glyph.value) || editorcore.IsCJKLetter(glyph.value) || cjktype.IsCJKPunct(glyph.value) {
			flow.lastBreak = index + 1
		}
	}
}

func (flow *inlineFlow) flush(force bool) {
	if len(flow.line) > 0 {
		flow.draw(flow.line)
		flow.line = flow.line[:0]
		flow.width, flow.lastBreak = 0, 0
	} else if force {
		flow.draw(nil)
	}
	if force {
		flow.content = true
	}
}

func (flow *inlineFlow) draw(line []inlineGlyph) {
	for len(line) > 0 && unicode.IsSpace(line[len(line)-1].value) {
		line = line[:len(line)-1]
	}
	if flow.measureOnly {
		flow.lines = append(flow.lines, append([]inlineGlyph(nil), line...))
		flow.firstLineDone = true
		return
	}
	up, down := flow.lineMetrics(line)
	if flow.printer.pdf.GetY()+up+down > flow.printer.bottom() {
		flow.printer.pdf.AddPage()
	}
	if flow.onFirstLine != nil {
		flow.onFirstLine()
		flow.onFirstLine = nil
	}
	y := flow.printer.pdf.GetY()
	x := flow.x
	if !flow.firstLineDone && flow.firstLineIndent > 0 && !flow.center {
		x += flow.firstLineIndent
	}
	flow.firstLineDone = true
	if flow.center {
		width := float64(0)
		for _, glyph := range line {
			width += glyph.width + glyph.adjustMM
		}
		x += max(0, (flow.limit-width)/2)
	}
	flow.drawAt(line, x, y, up)
	flow.printer.pdf.SetXY(flow.x, y+up+down)
}

func (flow *inlineFlow) lineMetrics(line []inlineGlyph) (up, down float64) {
	up, down = flow.printer.inlineMetrics(flow.size)
	for _, glyph := range line {
		if glyph.vector != nil {
			scene := glyph.vector.scene
			up = max(up, scene.Baseline*glyph.scale)
			down = max(down, (scene.Height-scene.Baseline)*glyph.scale)
		}
	}
	return up, down
}

func (flow *inlineFlow) drawAt(line []inlineGlyph, x, y, up float64) {
	pdf := flow.printer.pdf
	baseline := y + up
	textUp, _ := flow.printer.inlineMetrics(flow.size)
	pdf.SetXY(x, baseline-textUp)
	// Compute CLREQ punctuation compression deltas for this line when enabled.
	var punctDeltas []float32
	if flow.printer != nil && flow.printer.punctOpts.Mode != cjktype.ModeOff && len(line) > 0 {
		hasPunct := false
		for _, g := range line {
			if g.vector == nil && !g.style.code && cjktype.IsCJKPunct(g.value) {
				hasPunct = true
				break
			}
		}
		if hasPunct {
			runes := make([]rune, len(line))
			for i, g := range line {
				runes[i] = g.value
			}
			punctDeltas = cjktype.Adjust(runes, flow.printer.punctOpts)
		}
	}
	for start := 0; start < len(line); {
		if glyph := line[start]; glyph.vector != nil {
			x, textY := pdf.GetXY()
			flow.printer.drawVector(glyph.vector.scene, x, baseline-glyph.vector.scene.Baseline*glyph.scale, glyph.scale)
			pdf.SetXY(x+glyph.width, textY)
			start++
			continue
		}
		deltaAt := func(idx int) float64 {
			d := line[idx].adjustMM
			if idx < len(punctDeltas) && punctDeltas[idx] != 0 && !line[idx].style.code {
				d += float64(punctDeltas[idx]) * inlineSize(flow.size, line[idx].style) * 0.352778 * 0.5
			}
			return d
		}
		end := start + 1
		if deltaAt(start) == 0 {
			for end < len(line) && line[end].vector == nil && line[end].style == line[start].style && deltaAt(end) == 0 {
				end++
			}
		}
		var value strings.Builder
		for _, glyph := range line[start:end] {
			value.WriteRune(glyph.value)
		}
		flow.printer.segmentWithFont(flow.glyphFont(line[start].style), value.String(), line[start].style, flow.size)
		if adj := deltaAt(end - 1); adj != 0 {
			cx, cy := pdf.GetXY()
			pdf.SetXY(max(flow.x, cx+adj), cy)
		}
		start = end
	}
}

func (printer *pageRenderer) segment(value string, style inlineStyle, size float64) {
	printer.segmentWithFont(printer.bodyFontName(), value, style, size)
}

func (printer *pageRenderer) segmentWithFont(fontFamily, value string, style inlineStyle, size float64) {
	originalX, originalY := printer.pdf.GetXY()
	fontSize := inlineSize(size, style)
	shift := 0.0
	if style.vertical != 0 {
		shift = size * .352778 * .17 * float64(style.vertical)
	}
	printer.pdf.SetXY(originalX, originalY-shift+(size-fontSize)*.13)
	printer.ensureFont(fontFamily, fontSize)
	printer.pdf.SetTextColor(41, 50, 56)
	width := printer.pdf.GetStringWidth(value)
	up, down := printer.inlineMetrics(size)
	height := up + down
	if style.highlight {
		printer.pdf.SetFillColor(255, 235, 170)
		printer.pdf.Rect(printer.pdf.GetX(), printer.pdf.GetY(), width, height, "F")
	} else if style.code {
		printer.pdf.SetTextColor(80, 90, 97)
		printer.pdf.SetFillColor(243, 245, 246)
		printer.pdf.Rect(printer.pdf.GetX(), printer.pdf.GetY(), width, height, "F")
	}
	if style.link != "" {
		printer.pdf.SetTextColor(32, 119, 154)
	}
	if style.color != ([3]uint8{}) {
		printer.pdf.SetTextColor(int(style.color[0]), int(style.color[1]), int(style.color[2]))
	}
	if style.bold {
		printer.pdf.SetDrawColor(41, 50, 56)
		printer.pdf.SetLineWidth(0.1)
		printer.pdf.SetTextRenderingMode(2)
	}
	if style.italic {
		x, y := printer.pdf.GetXY()
		printer.pdf.TransformBegin()
		printer.pdf.TransformSkewX(10, x, y)
	}
	printer.pdf.CellFormat(width, height, value, "", 0, "", false, 0, style.link)
	if style.italic {
		printer.pdf.TransformEnd()
	}
	if style.bold {
		printer.pdf.SetTextRenderingMode(0)
	}
	if style.underline || style.strike {
		printer.pdf.SetDrawColor(41, 50, 56)
		printer.pdf.SetLineWidth(.22)
		underlineY := originalY - shift + height*.80
		if style.underline {
			printer.pdf.Line(originalX, underlineY, originalX+width, underlineY)
		}
		if style.strike {
			strikeY := originalY - shift + height*.57
			printer.pdf.Line(originalX, strikeY, originalX+width, strikeY)
		}
	}
	printer.pdf.SetXY(originalX+width, originalY)
}

func inlineSize(size float64, style inlineStyle) float64 {
	if style.vertical != 0 {
		return size * .78
	}
	return size
}

func hasExtendedStyle(node *htmlnode.Node) bool {
	switch node.DataAtom {
	case atom.U, atom.Mark, atom.Sub, atom.Sup:
		return true
	}
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		if hasExtendedStyle(child) {
			return true
		}
	}
	return false
}

func safePDFLink(value string) bool {
	parsed, err := url.Parse(value)
	if err != nil {
		return false
	}
	switch strings.ToLower(parsed.Scheme) {
	case "https", "http":
		return parsed.Host != ""
	case "mailto":
		return parsed.Opaque != "" || parsed.Path != ""
	default:
		return false
	}
}

func (printer *pageRenderer) table(node *htmlnode.Node) error {
	var rows []*htmlnode.Node
	var collect func(*htmlnode.Node)
	collect = func(current *htmlnode.Node) {
		if current.DataAtom == atom.Tr {
			rows = append(rows, current)
			return
		}
		for child := current.FirstChild; child != nil; child = child.NextSibling {
			collect(child)
		}
	}
	collect(node)
	columns := 0
	for _, row := range rows {
		count := 0
		for cell := row.FirstChild; cell != nil; cell = cell.NextSibling {
			if cell.DataAtom == atom.Th || cell.DataAtom == atom.Td {
				count++
			}
		}
		columns = max(columns, count)
	}
	if columns == 0 {
		return nil
	}
	width := printer.contentWidth() / float64(columns)
	size, lineHeight := printer.bodySize-1, 5*printer.lineScale
	bodyFont := printer.bodyFontName()
	printer.ensureFont(bodyFont, size)
	printer.pdf.SetTextColor(41, 50, 56)
	printer.pdf.SetDrawColor(220, 226, 230)
	printer.pdf.SetLineWidth(0.2)
	for _, row := range rows {
		var cells []tableCell
		height := 8.0
		for cell := row.FirstChild; cell != nil; cell = cell.NextSibling {
			if cell.DataAtom == atom.Th || cell.DataAtom == atom.Td {
				entry := tableCell{value: strings.TrimSpace(visible(cell))}
				printer.ensureFont(bodyFont, size)
				if printer.hasVector(cell) || hasExtendedStyle(cell) {
					flow := &inlineFlow{printer: printer, fontFamily: bodyFont, limit: width - 4, size: size, measureOnly: true}
					if err := flow.collect(cell, inlineStyle{}); err != nil {
						return err
					}
					flow.flush(false)
					for _, line := range flow.lines {
						up, down := flow.lineMetrics(line)
						entry.textHeight += up + down
					}
					entry.flow = flow
				} else if entry.value != "" {
					if err := validatePDFText(entry.value); err != nil {
						return err
					}
					entry.textHeight = float64(len(printer.pdf.SplitText(entry.value, width-4))) * lineHeight
				}
				var imageNodes []*htmlnode.Node
				collectImages(cell, &imageNodes)
				if len(imageNodes) > 8 {
					return ErrLayout
				}
				for _, imageNode := range imageNodes {
					prepared, err := printer.prepareImage(imageNode, width-4, 80)
					if err != nil {
						return err
					}
					entry.images = append(entry.images, prepared)
				}
				cellHeight := entry.textHeight + 4
				for _, image := range entry.images {
					cellHeight += image.height + 2
				}
				cells = append(cells, entry)
				height = max(height, cellHeight)
			}
		}
		if height > printer.height() {
			return ErrLayout
		}
		if printer.pdf.GetY()+height > printer.bottom() {
			printer.pdf.AddPage()
			printer.activeFont = ""
			printer.ensureFont(bodyFont, size)
		}
		y := printer.pdf.GetY()
		for column, entry := range cells {
			x := printer.contentX() + float64(column)*width
			printer.ensureFont(bodyFont, size)
			printer.pdf.SetTextColor(41, 50, 56)
			printer.pdf.SetDrawColor(220, 226, 230)
			printer.pdf.SetLineWidth(0.2)
			printer.pdf.Rect(x, y, width, height, "D")
			if entry.flow != nil {
				lineY := y + 2
				for _, line := range entry.flow.lines {
					up, down := entry.flow.lineMetrics(line)
					entry.flow.drawAt(line, x+2, lineY, up)
					lineY += up + down
				}
			} else if entry.value != "" {
				printer.ensureFont(bodyFont, size)
				printer.pdf.SetXY(x+2, y+2)
				printer.pdf.MultiCell(width-4, lineHeight, entry.value, "", "L", false)
			}
			imageY := y + 2 + entry.textHeight
			for _, image := range entry.images {
				printer.pdf.ImageOptions(image.name, x+2, imageY, image.width, image.height, false, image.options, 0, "")
				imageY += image.height + 2
			}
		}
		printer.pdf.SetY(y + height)
	}
	printer.pdf.Ln(4)
	return printer.pdf.Error()
}

func collectImages(node *htmlnode.Node, images *[]*htmlnode.Node) {
	if node.DataAtom == atom.Img {
		*images = append(*images, node)
		return
	}
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		collectImages(child, images)
	}
}

func (printer *pageRenderer) prepareImage(node *htmlnode.Node, maxWidth, maxHeight float64) (preparedImage, error) {
	if maxWidth <= 0 || maxHeight <= 0 {
		return preparedImage{}, ErrLayout
	}
	var source string
	for _, attribute := range node.Attr {
		if attribute.Key == "src" {
			source = attribute.Val
		}
	}
	if registered, ok := printer.adam7Images[source]; ok {
		return registered.fit(maxWidth, maxHeight), nil
	}
	parts := strings.SplitN(source, ",", 2)
	if len(parts) != 2 || !strings.HasPrefix(parts[0], "data:image/") || !strings.HasSuffix(parts[0], ";base64") || len(parts[1]) > 12<<20 {
		return preparedImage{}, errors.New("invalid sanitized PDF image")
	}
	data, err := base64.StdEncoding.DecodeString(parts[1])
	if err != nil || len(data) > 8<<20 {
		return preparedImage{}, errors.New("invalid sanitized PDF image")
	}
	configuration, kind, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || configuration.Width <= 0 || configuration.Height <= 0 || configuration.Width > 4096 || configuration.Height > 4096 || kind != "png" && kind != "jpeg" && kind != "gif" {
		return preparedImage{}, errors.New("invalid sanitized PDF image")
	}
	size := image.Pt(configuration.Width, configuration.Height)
	resourceSize := size
	adam7 := kind == "png" && len(data) > pngInterlaceOffset && data[pngInterlaceOffset] == 1
	if kind == "gif" || adam7 {
		decoded, _, err := image.Decode(bytes.NewReader(data))
		if err != nil {
			return preparedImage{}, err
		}
		if adam7 {
			decoded, err = prepareAdam7Pixels(decoded)
			if err != nil {
				return preparedImage{}, err
			}
		}
		var converted bytes.Buffer
		if err := png.Encode(&converted, decoded); err != nil {
			return preparedImage{}, err
		}
		data, kind = converted.Bytes(), "png"
		resourceSize = decoded.Bounds().Size()
	}
	options := fpdf.ImageOptions{ImageType: strings.ToUpper(kind), ReadDpi: false}
	name, err := printer.images.register(printer.pdf, data, options, resourceSize)
	if err != nil {
		return preparedImage{}, err
	}
	registered := registeredImage{name: name, size: size, options: options}
	if adam7 {
		if printer.adam7Images == nil {
			printer.adam7Images = make(map[string]registeredImage)
		}
		printer.adam7Images[source] = registered
	}
	return registered.fit(maxWidth, maxHeight), nil
}

func (registered registeredImage) fit(maxWidth, maxHeight float64) preparedImage {
	width := min(maxWidth, float64(registered.size.X)*0.2646)
	height := width * float64(registered.size.Y) / float64(registered.size.X)
	if height > maxHeight {
		height = maxHeight
		width = height * float64(registered.size.X) / float64(registered.size.Y)
	}
	return preparedImage{name: registered.name, width: width, height: height, options: registered.options}
}

func prepareAdam7Pixels(decoded image.Image) (image.Image, error) {
	switch bitmap := decoded.(type) {
	case *image.NRGBA64:
		if !bitmap.Opaque() {
			return nil, errors.New("Adam7 PNG with 16-bit transparency is not supported in PDF export")
		}
	case *image.Paletted:
		if !bitmap.Opaque() {
			straight := image.NewNRGBA(bitmap.Bounds())
			var palette [256]color.NRGBA
			for index, entry := range bitmap.Palette {
				palette[index] = color.NRGBAModel.Convert(entry).(color.NRGBA)
			}
			for row := bitmap.Rect.Min.Y; row < bitmap.Rect.Max.Y; row++ {
				for column := bitmap.Rect.Min.X; column < bitmap.Rect.Max.X; column++ {
					straight.SetNRGBA(column, row, palette[bitmap.ColorIndexAt(column, row)])
				}
			}
			return straight, nil
		}
	}
	return decoded, nil
}

func (printer *pageRenderer) image(node *htmlnode.Node) error {
	prepared, err := printer.prepareImage(node, printer.contentWidth(), printer.height()-4)
	if err != nil {
		return err
	}
	if printer.pdf.GetY()+prepared.height+4 > printer.bottom() {
		printer.pdf.AddPage()
	}
	printer.pdf.ImageOptions(prepared.name, printer.contentX(), printer.pdf.GetY(), prepared.width, prepared.height, false, prepared.options, 0, "")
	printer.pdf.SetY(printer.pdf.GetY() + prepared.height + 4)
	return printer.pdf.Error()
}
