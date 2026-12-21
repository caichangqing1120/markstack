package exportpdf

import (
	htmlnode "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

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
	size := printer.bodySize - 1
	bodyFont := printer.bodyFontName()
	colWidths, cellPad, err := computeTableColumnWidths(printer, rows, columns, printer.contentWidth(), size, bodyFont, printer.onLandscapeSheet())
	if err != nil {
		return err
	}
	minColWidth := colWidths[0]
	for _, w := range colWidths[1:] {
		minColWidth = min(minColWidth, w)
	}
	metric := TableMetric{Columns: columns, ColumnWidth: minColWidth, Landscape: printer.onLandscapeSheet()}
	twoGlyphs := 2 * size * 25.4 / 72

	printer.tableSeq++
	var captionFlow *inlineFlow
	var captionH float64
	if printer.autoCaptionNumbers {
		captionText := printer.formatCaption("table", printer.tableSeq, tableCaptionText(node))
		captionFlow, captionH, err = printer.prepareCaption(captionText)
		if err != nil {
			return err
		}
	}
	captionDrawn := false

	printer.ensureFont(bodyFont, size)
	maxImgH := min(80.0, max(1.0, printer.height()-6))
	var header []tableCell
	var headerHeight float64
	missedHeader := false
	// Repeat the measured header only when the next row can make progress.
	nextPage := func(need float64) {
		printer.addSheet(metric.Landscape)
		printer.activeFont = ""
		printer.ensureFont(bodyFont, size)
		if len(header) > 0 && headerHeight+need <= printer.height() {
			printer.drawTableRow(header, colWidths, cellPad, headerHeight, printer.pdf.GetY())
			metric.RepeatedHeader = !missedHeader
		} else if metric.FirstPage > 0 {
			missedHeader = true
			metric.RepeatedHeader = false
		}
	}
	for _, row := range rows {
		var cells []tableCell
		height := 8.0
		colIdx := 0
		for cell := row.FirstChild; cell != nil; cell = cell.NextSibling {
			if cell.DataAtom != atom.Th && cell.DataAtom != atom.Td {
				continue
			}
			colW := colWidths[min(colIdx, len(colWidths)-1)]
			colIdx++
			textWidth := max(1.0, colW-cellPad)
			isHeader := cell.DataAtom == atom.Th
			entry := tableCell{
				header: isHeader,
				align:  tableCellAlign(cell),
			}
			printer.ensureFont(bodyFont, size)
			flow := &inlineFlow{printer: printer, fontFamily: bodyFont, limit: textWidth, size: size, measureOnly: true}
			baseStyle := inlineStyle{bold: isHeader}
			for child := cell.FirstChild; child != nil; child = child.NextSibling {
				if err := flow.collect(child, baseStyle); err != nil {
					return err
				}
			}
			flow.flush(false)
			// Wrapping at less than two full-width characters per line can
			// technically fit but still make prose unreadable. Numeric cells
			// that fit on a single line don't need this much space.
			if len(flow.lines) > 1 && flow.limit < twoGlyphs {
				metric.Narrow = true
			}
			for _, line := range flow.lines {
				up, down := flow.lineMetrics(line)
				if flow.lineVisualWidth(line) > textWidth+.01 {
					metric.Overflow = true
				}
				if up+down+4 > printer.height() {
					return ErrLayout
				}
				entry.textHeight += up + down
			}
			entry.flow = flow

			var imageNodes []*htmlnode.Node
			collectImages(cell, &imageNodes)
			if len(imageNodes) > 8 {
				return ErrLayout
			}
			for _, imageNode := range imageNodes {
				prepared, err := printer.prepareImage(imageNode, max(1.0, colW-cellPad), maxImgH)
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
		if len(cells) == 0 {
			continue
		}
		if captionFlow != nil && !captionDrawn {
			captionDrawn = true
			keepH := captionH + 1.5 + min(height, printer.height())
			if printer.pdf.GetY() > printer.effectiveTop()+0.5 && printer.pdf.GetY()+keepH > printer.bottom() {
				printer.addSheet(metric.Landscape)
				printer.activeFont = ""
			}
			printer.drawCaption(captionFlow, 1.5)
			printer.ensureFont(bodyFont, size)
		}
		if height <= printer.height() {
			if printer.pdf.GetY()+height > printer.bottom() {
				nextPage(height)
			}
			y := printer.pdf.GetY()
			if metric.FirstPage == 0 {
				metric.FirstPage = printer.pdf.PageNo()
			}
			printer.drawTableRow(cells, colWidths, cellPad, height, y)
			if metric.Landscape && len(cells) == columns && cells[0].header && height <= printer.height()/3 {
				header = cells
				headerHeight = height
			}
			continue
		}
		// Tall row exceeds a single page height: split gracefully across pages line-by-line.
		if metric.FirstPage == 0 {
			metric.FirstPage = printer.pdf.PageNo()
		}
		if err := printer.drawSplitTableRow(cells, colWidths, cellPad, bodyFont, size, nextPage); err != nil {
			return err
		}
	}
	if proof := printer.proof; proof != nil && printer.proofBlock > 0 && metric.FirstPage > 0 {
		if proof.Tables == nil {
			proof.Tables = make(map[int]TableMetric)
		}
		metric.LastPage = printer.pdf.PageNo()
		metric.Previewed = !proof.Truncated
		// Lists and blockquotes can contain several tables under one proof
		// block. Keep the worst measurement instead of replacing it.
		if previous, ok := proof.Tables[printer.proofBlock]; ok {
			metric.FirstPage = min(metric.FirstPage, previous.FirstPage)
			metric.Columns = max(metric.Columns, previous.Columns)
			metric.ColumnWidth = min(metric.ColumnWidth, previous.ColumnWidth)
			metric.Previewed = metric.Previewed && previous.Previewed
			metric.Landscape = metric.Landscape && previous.Landscape
			metric.Overflow = metric.Overflow || previous.Overflow
			metric.Narrow = metric.Narrow || previous.Narrow
			metric.RepeatedHeader = false
		}
		proof.Tables[printer.proofBlock] = metric
	}
	printer.pdf.Ln(4)
	return printer.pdf.Error()
}

func (printer *pageRenderer) drawTableRow(cells []tableCell, colWidths []float64, cellPad, height, y float64) {
	x := printer.contentX()
	halfPad := cellPad / 2
	for column, entry := range cells {
		width := colWidths[min(column, len(colWidths)-1)]
		printer.drawTableCellFrame(x, y, width, height, entry.header)
		lineY := y + 2
		for _, line := range entry.flow.lines {
			up, down := entry.flow.lineMetrics(line)
			drawTableCellLine(entry, line, x, width, lineY, up)
			lineY += up + down
		}
		imageY := y + 2 + entry.textHeight
		for _, image := range entry.images {
			printer.placeImage(image, image.alignedX(x+halfPad, max(1.0, width-cellPad)), imageY)
			imageY += image.height + 2
		}
		x += width
	}
	printer.pdf.SetY(y + height)
}

func (printer *pageRenderer) drawTableCellFrame(x, y, width, height float64, header bool) {
	printer.pdf.SetDrawColor(printer.outputColor("rule", 0xdce2e6))
	printer.pdf.SetLineWidth(0.2)
	if header {
		printer.pdf.SetFillColor(printer.outputColor("tableHead", 0xf3f5f6))
		printer.rectangle(x, y, width, height, "FD")
		return
	}
	printer.rectangle(x, y, width, height, "D")
}

func drawTableCellLine(entry tableCell, line []inlineGlyph, cellX, cellW, lineY, up float64) {
	innerW := entry.flow.limit
	drawX := cellX + (cellW-innerW)/2
	if entry.align == "center" || entry.align == "right" {
		lineW := entry.flow.lineVisualWidth(line)
		if entry.align == "center" {
			drawX += max(0, (innerW-lineW)/2)
		} else {
			drawX += max(0, innerW-lineW)
		}
	}
	entry.flow.x = drawX
	entry.flow.drawAt(line, drawX, lineY, up)
}

func (printer *pageRenderer) drawSplitTableRow(cells []tableCell, colWidths []float64, cellPad float64, bodyFont string, size float64, nextPage func(float64)) error {
	halfPad := cellPad / 2
	lineIdx := make([]int, len(cells))
	imgIdx := make([]int, len(cells))
	hasRemaining := func() bool {
		for c, entry := range cells {
			if lineIdx[c] < len(entry.flow.lines) || imgIdx[c] < len(entry.images) {
				return true
			}
		}
		return false
	}
	for hasRemaining() {
		avail := printer.bottom() - printer.pdf.GetY() - 4
		nextLine := make([]int, len(cells))
		nextImg := make([]int, len(cells))
		copy(nextLine, lineIdx)
		copy(nextImg, imgIdx)
		sliceContentH := 0.0
		progressed := false
		for c, entry := range cells {
			used := 0.0
			for nextLine[c] < len(entry.flow.lines) {
				up, down := entry.flow.lineMetrics(entry.flow.lines[nextLine[c]])
				lh := up + down
				if used+lh > avail {
					break
				}
				used += lh
				nextLine[c]++
				progressed = true
			}
			if nextLine[c] == len(entry.flow.lines) {
				for nextImg[c] < len(entry.images) {
					ih := entry.images[nextImg[c]].height + 2
					if used+ih > avail {
						break
					}
					used += ih
					nextImg[c]++
					progressed = true
				}
			}
			sliceContentH = max(sliceContentH, used)
		}
		if !progressed {
			if printer.pdf.GetY() > printer.effectiveTop()+0.5 {
				nextPage(printer.height())
				continue
			}
			return ErrLayout
		}
		sliceH := max(8.0, sliceContentH+4)
		y := printer.pdf.GetY()
		x := printer.contentX()
		for c, entry := range cells {
			width := colWidths[min(c, len(colWidths)-1)]
			printer.ensureFont(bodyFont, size)
			printer.drawTableCellFrame(x, y, width, sliceH, entry.header)
			curY := y + 2
			for i := lineIdx[c]; i < nextLine[c]; i++ {
				line := entry.flow.lines[i]
				up, down := entry.flow.lineMetrics(line)
				drawTableCellLine(entry, line, x, width, curY, up)
				curY += up + down
			}
			for i := imgIdx[c]; i < nextImg[c]; i++ {
				img := entry.images[i]
				printer.placeImage(img, img.alignedX(x+halfPad, max(1.0, width-cellPad)), curY)
				curY += img.height + 2
			}
			lineIdx[c] = nextLine[c]
			imgIdx[c] = nextImg[c]
			x += width
		}
		printer.pdf.SetY(y + sliceH)
		if hasRemaining() {
			need := 8.0
			for i, entry := range cells {
				if lineIdx[i] < len(entry.flow.lines) {
					up, down := entry.flow.lineMetrics(entry.flow.lines[lineIdx[i]])
					need = max(need, up+down+4)
				} else if imgIdx[i] < len(entry.images) {
					need = max(need, entry.images[imgIdx[i]].height+6)
				}
			}
			nextPage(need)
		}
	}
	return printer.pdf.Error()
}
