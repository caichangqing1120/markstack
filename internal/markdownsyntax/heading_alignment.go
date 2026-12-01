package markdownsyntax

import "bytes"

const CenterHeadingMarker = "<!-- markstack:heading-center -->"

func CenterHeadingMarkerRange(source []byte, start, end int) (int, int, bool) {
	if start < 0 || end < start || end > len(source) {
		return 0, 0, false
	}
	line := bytes.TrimRight(source[start:end], " \t\r")
	if !bytes.HasSuffix(line, []byte(CenterHeadingMarker)) {
		finish := len(line)
		for len(line) > 0 && line[len(line)-1] == '#' {
			line = line[:len(line)-1]
		}
		if len(line) == finish || len(line) == 0 || line[len(line)-1] != ' ' && line[len(line)-1] != '\t' {
			return 0, 0, false
		}
		line = bytes.TrimRight(line, " \t")
		if !bytes.HasSuffix(line, []byte(CenterHeadingMarker)) {
			return 0, 0, false
		}
	}
	finish := start + len(line)
	return finish - len(CenterHeadingMarker), finish, true
}
