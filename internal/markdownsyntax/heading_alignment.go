package markdownsyntax

import "bytes"

const CenterHeadingMarker = "<!-- markstack:heading-center -->"

func CenterHeadingMarkerRange(source []byte, start, end int) (int, int, bool) {
	if start < 0 || end < start || end > len(source) {
		return 0, 0, false
	}
	line := bytes.TrimRight(source[start:end], " \t\r")
	if !bytes.HasSuffix(line, []byte(CenterHeadingMarker)) {
		return 0, 0, false
	}
	finish := start + len(line)
	return finish - len(CenterHeadingMarker), finish, true
}
