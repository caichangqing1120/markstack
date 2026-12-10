package exportdocx

import (
	"fmt"
	"math"

	"markstack/internal/exporthtml"
)

func copyTheme(theme *exporthtml.ThemeSnapshot) *exporthtml.ThemeSnapshot {
	if theme == nil {
		return nil
	}
	snapshot := *theme
	return &snapshot
}

func rgbHex(color uint32) string { return fmt.Sprintf("%06X", color&0xffffff) }
func shadeXML(color uint32) string {
	return `<w:shd w:val="clear" w:color="auto" w:fill="` + rgbHex(color) + `"/>`
}

func themedMetrics(theme *exporthtml.ThemeSnapshot) (bodySize, codeSize, line int) {
	bodySize, codeSize, line = 22, 20, 276
	if theme == nil {
		return
	}
	// Word stores sizes as half-points and automatic spacing as 240ths of a
	// line. CSS pixels are 3/4 of a point. Non-finite snapshots cannot enter XML.
	if finitePositive(theme.BodySize) {
		bodySize = max(1, min(1638, int(math.Round(min(theme.BodySize, 1092)*1.5))))
	}
	codeSize = max(1, (bodySize*20+11)/22)
	if finitePositive(theme.LineHeight) {
		line = max(1, int(math.Round(min(theme.LineHeight, 100)*240)))
	}
	return
}

func themedColumnWidth(theme *exporthtml.ThemeSnapshot) int {
	if theme == nil || !finitePositive(theme.ColumnWidth) {
		return pageWidth
	}
	return max(1, int(math.Round(min(theme.ColumnWidth, float64(pageWidth)/15)*15)))
}

func finitePositive(value float64) bool {
	return value > 0 && !math.IsNaN(value) && !math.IsInf(value, 0)
}

func (doc *document) ruleColor(fallback string) string {
	if doc.theme != nil {
		return rgbHex(doc.theme.Rule)
	}
	return fallback
}

func (doc *document) inlineCodeShade() string {
	if doc.theme != nil {
		return shadeXML(doc.theme.Code)
	}
	return codeShade
}
