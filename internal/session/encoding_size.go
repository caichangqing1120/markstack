package session

import "markstack/internal/workspace"

// EncodedReplacementSize counts prospective saved bytes while retaining every
// untouched raw fragment, including alternate byte spellings of GB characters.
func (document *Document) EncodedReplacementSize(start, end int, replacement string) (int, error) {
	value := document.Editor.CommittedString()
	if end < start || !sourceBoundary(value, start) || !sourceBoundary(value, end) {
		return 0, workspace.ErrSourceProvenance
	}
	if document.Encoding() == workspace.EncodingUTF8 {
		size := len(value) - (end - start) + len(replacement)
		if document.HasBOM() {
			size += 3
		}
		return size, nil
	}
	if err := document.SyncEncoding(); err != nil {
		return 0, err
	}
	left, err := document.encoding.source.Slice(0, start)
	if err != nil {
		return 0, err
	}
	right, err := document.encoding.source.Slice(end, len(value))
	if err != nil {
		return 0, err
	}
	header, err := workspace.EncodeText("", document.Encoding(), document.HasBOM())
	if err != nil {
		return 0, err
	}
	decoded, err := workspace.DecodeTextAs(header, document.Encoding())
	if err != nil {
		return 0, err
	}
	prospective := workspace.NewSourceMap(decoded)
	fragments := left.Append(workspace.NewSourceFragments(len(replacement))).Append(right)
	if _, err := prospective.Splice(0, 0, fragments); err != nil {
		return 0, err
	}
	return prospective.EncodedSize(value[:start] + replacement + value[end:])
}
