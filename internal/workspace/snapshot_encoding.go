package workspace

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/simplifiedchinese"
)

type TextEncoding uint8

const (
	EncodingUTF8 TextEncoding = iota
	EncodingUTF16LE
	EncodingUTF16BE
	EncodingGBK
	EncodingGB18030
)

func (encoding TextEncoding) String() string {
	switch encoding {
	case EncodingUTF8:
		return "UTF-8"
	case EncodingUTF16LE:
		return "UTF-16 LE"
	case EncodingUTF16BE:
		return "UTF-16 BE"
	case EncodingGBK:
		return "GBK"
	case EncodingGB18030:
		return "GB18030"
	}
	return "Unknown"
}
func (encoding TextEncoding) Valid() bool { return encoding <= EncodingGB18030 }

var ErrUnrepresentableEncoding = errors.New("text cannot be represented in the document encoding; save an explicit UTF-8 copy")
var ErrSourceProvenance = errors.New("original byte provenance is unavailable; the draft is preserved and can be saved as an explicit UTF-8 copy")

type DecodedText struct {
	Text     string
	Encoding TextEncoding
	BOM      bool
	Raw      []byte
	origin   *sourceOrigin
}
type sourceBoundary struct{ text, raw int }
type sourceOrigin struct {
	raw         []byte
	encoding    TextEncoding
	bom         int
	length      int
	checkpoints []sourceBoundary
}

const encodingCheckpointRunes = 256

func DecodeText(raw []byte) (DecodedText, error) {
	if bytes.HasPrefix(raw, []byte{0xff, 0xfe}) {
		return DecodeTextAs(raw, EncodingUTF16LE)
	}
	if bytes.HasPrefix(raw, []byte{0xfe, 0xff}) {
		return DecodeTextAs(raw, EncodingUTF16BE)
	}
	if utf8.Valid(raw) {
		return DecodeTextAs(raw, EncodingUTF8)
	}
	return DecodeTextAs(raw, EncodingGB18030)
}
func DecodeTextAs(raw []byte, encoding TextEncoding) (DecodedText, error) {
	return decodeTextLimit(raw, encoding, MaxDocumentSize)
}

// DecodeTextWithBOMPolicy uses an existing document's explicit BOM ownership;
// leading U+FEFF content in a BOM-less document must remain text.
func DecodeTextWithBOMPolicy(raw []byte, kind TextEncoding, bom bool) (DecodedText, error) {
	decoded, err := decodeTextWithBOMPolicy(raw, kind, MaxDocumentSize, !bom)
	if err == nil && bom && !decoded.BOM {
		return DecodedText{}, ErrSourceProvenance
	}
	return decoded, err
}

func decodeTextLimit(raw []byte, kind TextEncoding, limit int) (DecodedText, error) {
	return decodeTextWithBOMPolicy(raw, kind, limit, false)
}

func decodeTextWithBOMPolicy(raw []byte, kind TextEncoding, limit int, contentOnly bool) (DecodedText, error) {
	if len(raw) > MaxDocumentSize {
		return DecodedText{}, ErrDocumentTooLarge
	}
	if !kind.Valid() {
		return DecodedText{}, ErrReadOnlyEncoding
	}
	o := &sourceOrigin{raw: raw, encoding: kind}
	if kind == EncodingUTF8 {
		if !utf8.Valid(raw) || bytes.IndexByte(raw, 0) >= 0 {
			return DecodedText{}, ErrReadOnlyEncoding
		}
		if !contentOnly && bytes.HasPrefix(raw, utf8BOM) {
			o.bom = len(utf8BOM)
		}
		if len(raw)-o.bom > limit {
			return DecodedText{}, ErrDocumentTooLarge
		}
		o.length = len(raw) - o.bom
		return DecodedText{Text: string(raw[o.bom:]), Encoding: kind, BOM: o.bom != 0, Raw: raw, origin: o}, nil
	}
	if !contentOnly && (kind == EncodingUTF16LE || kind == EncodingUTF16BE) {
		if bytes.HasPrefix(raw, []byte{0xff, 0xfe}) {
			if kind != EncodingUTF16LE {
				return DecodedText{}, ErrReadOnlyEncoding
			}
			o.bom = 2
		}
		if bytes.HasPrefix(raw, []byte{0xfe, 0xff}) {
			if kind != EncodingUTF16BE {
				return DecodedText{}, ErrReadOnlyEncoding
			}
			o.bom = 2
		}
	}
	var out strings.Builder
	out.Grow(min(len(raw), limit))
	decoder := gbDecoder(kind)
	var scratch [utf8.UTFMax]byte
	count := 0
	for at := o.bom; at < len(raw); {
		if count%encodingCheckpointRunes == 0 {
			o.checkpoints = append(o.checkpoints, sourceBoundary{out.Len(), at})
		}
		r, size, err := decodeSourceRune(raw[at:], kind, decoder, scratch[:])
		if err != nil || r == 0 {
			return DecodedText{}, ErrReadOnlyEncoding
		}
		if utf8.RuneLen(r) > limit-out.Len() {
			return DecodedText{}, ErrDocumentTooLarge
		}
		out.WriteRune(r)
		at += size
		count++
	}
	o.length = out.Len()
	o.checkpoints = append(o.checkpoints, sourceBoundary{o.length, len(raw)})
	return DecodedText{Text: out.String(), Encoding: kind, BOM: o.bom != 0, Raw: raw, origin: o}, nil
}
func gbDecoder(kind TextEncoding) *encoding.Decoder {
	switch kind {
	case EncodingGBK:
		return simplifiedchinese.GBK.NewDecoder()
	case EncodingGB18030:
		return simplifiedchinese.GB18030.NewDecoder()
	}
	return nil
}
func decodeSourceRune(raw []byte, kind TextEncoding, decoder *encoding.Decoder, scratch []byte) (rune, int, error) {
	if len(raw) == 0 {
		return 0, 0, ErrReadOnlyEncoding
	}
	if kind == EncodingUTF8 {
		r, n := utf8.DecodeRune(raw)
		if r == utf8.RuneError && n == 1 {
			return 0, 0, ErrReadOnlyEncoding
		}
		return r, n, nil
	}
	if kind == EncodingUTF16LE || kind == EncodingUTF16BE {
		var order binary.ByteOrder = binary.LittleEndian
		if kind == EncodingUTF16BE {
			order = binary.BigEndian
		}
		if len(raw) < 2 {
			return 0, 0, ErrReadOnlyEncoding
		}
		first := rune(order.Uint16(raw))
		if first >= 0xdc00 && first <= 0xdfff {
			return 0, 0, ErrReadOnlyEncoding
		}
		if first < 0xd800 || first > 0xdbff {
			return first, 2, nil
		}
		if len(raw) < 4 {
			return 0, 0, ErrReadOnlyEncoding
		}
		second := rune(order.Uint16(raw[2:]))
		if second < 0xdc00 || second > 0xdfff {
			return 0, 0, ErrReadOnlyEncoding
		}
		return utf16.DecodeRune(first, second), 4, nil
	}
	first := raw[0]
	if first < 0x80 {
		return rune(first), 1, nil
	}
	if first == 0x80 {
		return '€', 1, nil
	}
	if first < 0x81 || first > 0xfe || len(raw) < 2 {
		return 0, 0, ErrReadOnlyEncoding
	}
	second := raw[1]
	size := 2
	if kind == EncodingGB18030 && second >= 0x30 && second <= 0x39 {
		if len(raw) < 4 || raw[2] < 0x81 || raw[2] > 0xfe || raw[3] < 0x30 || raw[3] > 0x39 {
			return 0, 0, ErrReadOnlyEncoding
		}
		size = 4
	} else if second < 0x40 || second > 0xfe || second == 0x7f {
		return 0, 0, ErrReadOnlyEncoding
	}
	n, consumed, err := decoder.Transform(scratch, raw[:size], true)
	if err != nil || consumed != size {
		return 0, 0, ErrReadOnlyEncoding
	}
	r, used := utf8.DecodeRune(scratch[:n])
	if used != n || r == utf8.RuneError && size != 4 {
		return 0, 0, ErrReadOnlyEncoding
	}
	return r, size, nil
}
func EncodeText(value string, kind TextEncoding, bom bool) ([]byte, error) {
	if !kind.Valid() || !utf8.ValidString(value) || strings.IndexByte(value, 0) >= 0 {
		return nil, ErrReadOnlyEncoding
	}
	if kind == EncodingUTF8 {
		if bom {
			return append(append([]byte(nil), utf8BOM...), value...), nil
		}
		return []byte(value), nil
	}
	if kind == EncodingUTF16LE || kind == EncodingUTF16BE {
		var order binary.AppendByteOrder = binary.LittleEndian
		if kind == EncodingUTF16BE {
			order = binary.BigEndian
		}
		out := make([]byte, 0, len(value)*2+2)
		if bom {
			out = order.AppendUint16(out, 0xfeff)
		}
		for _, r := range value {
			if r < 0x10000 {
				out = order.AppendUint16(out, uint16(r))
			} else {
				a, b := utf16.EncodeRune(r)
				out = order.AppendUint16(out, uint16(a))
				out = order.AppendUint16(out, uint16(b))
			}
		}
		return out, nil
	}
	encoder := simplifiedchinese.GB18030.NewEncoder()
	if kind == EncodingGBK {
		encoder = simplifiedchinese.GBK.NewEncoder()
	}
	result, err := encoder.Bytes([]byte(value))
	if err != nil {
		return nil, fmt.Errorf("%w (%s)", ErrUnrepresentableEncoding, kind)
	}
	return result, nil
}
func (origin *sourceOrigin) rawAt(offset int) (int, error) {
	if offset < 0 || offset > origin.length {
		return 0, ErrSourceProvenance
	}
	if origin.encoding == EncodingUTF8 {
		if offset < origin.length && !utf8.RuneStart(origin.raw[origin.bom+offset]) {
			return 0, ErrSourceProvenance
		}
		return origin.bom + offset, nil
	}
	lo, hi := 0, len(origin.checkpoints)
	for lo < hi {
		mid := lo + (hi-lo)/2
		if origin.checkpoints[mid].text <= offset {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	if lo == 0 {
		return 0, ErrSourceProvenance
	}
	point := origin.checkpoints[lo-1]
	decoder := gbDecoder(origin.encoding)
	var scratch [utf8.UTFMax]byte
	for point.text < offset {
		r, size, err := decodeSourceRune(origin.raw[point.raw:], origin.encoding, decoder, scratch[:])
		if err != nil {
			return 0, ErrSourceProvenance
		}
		point.text += utf8.RuneLen(r)
		point.raw += size
	}
	if point.text != offset {
		return 0, ErrSourceProvenance
	}
	return point.raw, nil
}

func previewEncodedPrefix(raw []byte, forced *TextEncoding) ([]byte, error) {
	kind := EncodingGB18030
	if forced != nil {
		kind = *forced
	} else if bytes.HasPrefix(raw, []byte{0xff, 0xfe}) {
		kind = EncodingUTF16LE
	} else if bytes.HasPrefix(raw, []byte{0xfe, 0xff}) {
		kind = EncodingUTF16BE
	} else {
		end := len(raw)
		if end > 0 {
			start := end - 1
			for start > 0 && end-start < utf8.UTFMax && !utf8.RuneStart(raw[start]) {
				start--
			}
			if !utf8.FullRune(raw[start:]) {
				end = start
			}
		}
		if utf8.Valid(raw[:end]) {
			return raw[:end], nil
		}
	}
	at := 0
	if kind == EncodingUTF8 && bytes.HasPrefix(raw, utf8BOM) {
		at = 3
	}
	if (kind == EncodingUTF16LE || kind == EncodingUTF16BE) && len(raw) >= 2 && (bytes.Equal(raw[:2], []byte{0xff, 0xfe}) || bytes.Equal(raw[:2], []byte{0xfe, 0xff})) {
		at = 2
	}
	decoder := gbDecoder(kind)
	var scratch [utf8.UTFMax]byte
	for at < len(raw) {
		r, size, err := decodeSourceRune(raw[at:], kind, decoder, scratch[:])
		if err == nil {
			if r == 0 {
				return nil, ErrReadOnlyEncoding
			}
			at += size
			continue
		}
		tail := raw[at:]
		if kind == EncodingUTF8 && !utf8.FullRune(tail) {
			return raw[:at], nil
		}
		if kind == EncodingUTF16LE || kind == EncodingUTF16BE {
			if len(tail) == 1 {
				return raw[:at], nil
			}
			var order binary.ByteOrder = binary.LittleEndian
			if kind == EncodingUTF16BE {
				order = binary.BigEndian
			}
			first := order.Uint16(tail)
			if first >= 0xd800 && first <= 0xdbff && len(tail) < 4 {
				return raw[:at], nil
			}
		}
		if (kind == EncodingGBK || kind == EncodingGB18030) && tail[0] >= 0x81 && tail[0] <= 0xfe {
			if len(tail) == 1 {
				return raw[:at], nil
			}
			if kind == EncodingGB18030 && tail[1] >= 0x30 && tail[1] <= 0x39 && (len(tail) == 2 || len(tail) == 3 && tail[2] >= 0x81 && tail[2] <= 0xfe) {
				return raw[:at], nil
			}
		}
		return nil, ErrReadOnlyEncoding
	}
	return raw, nil
}
