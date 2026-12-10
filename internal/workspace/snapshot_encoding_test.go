package workspace

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func mustSnapshotEncode(t *testing.T, snapshot Snapshot, value string) []byte {
	t.Helper()
	encoded, err := snapshot.Encode(value)
	if err != nil {
		t.Fatal(err)
	}
	return encoded
}

func TestLegacyEncodingStrictDecodeAndNoopBytes(t *testing.T) {
	for _, encoding := range []TextEncoding{EncodingUTF8, EncodingUTF16LE, EncodingUTF16BE, EncodingGBK, EncodingGB18030} {
		t.Run(encoding.String(), func(t *testing.T) {
			bom := encoding == EncodingUTF8 || encoding == EncodingUTF16LE || encoding == EncodingUTF16BE
			raw, err := EncodeText("中文\r\nbody\n", encoding, bom)
			if err != nil {
				t.Fatal(err)
			}
			d, err := DecodeTextAs(raw, encoding)
			if err != nil || d.Text != "中文\r\nbody\n" {
				t.Fatalf("decode: %v", err)
			}
			got, err := NewSourceMap(d).Encode(d.Text)
			if err != nil || !bytes.Equal(got, raw) {
				t.Fatalf("no-op changed original bytes: %v", err)
			}
		})
	}
}
func TestLegacyEncodingSourceMapRetainsGBAlternateBytesThroughUndo(t *testing.T) {
	raw := []byte{0x80, '|', 0xa2, 0xe3}
	d, err := DecodeText(raw)
	if err != nil || d.Text != "€|€" || d.Encoding != EncodingGB18030 {
		t.Fatalf("alias decode: %q %v", d.Text, err)
	}
	m := NewSourceMap(d)
	removed, err := m.Splice(3, 4, NewSourceFragments(1))
	if err != nil {
		t.Fatal(err)
	}
	got, err := m.Encode("€X€")
	if err != nil || !bytes.Equal(got, []byte{0x80, 'X', 0xa2, 0xe3}) {
		t.Fatalf("untouched alternate spelling changed: %x %v", got, err)
	}
	if _, err := m.Splice(3, 4, removed); err != nil {
		t.Fatal(err)
	}
	got, err = m.Encode(d.Text)
	if err != nil || !bytes.Equal(got, raw) {
		t.Fatalf("Undo did not restore original raw provenance: %x %v", got, err)
	}
	fragment, err := m.Slice(0, 3)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Splice(4, 7, fragment); err != nil {
		t.Fatal(err)
	}
	got, err = m.Encode(d.Text)
	if err != nil || !bytes.Equal(got, []byte{0x80, '|', 0x80}) {
		t.Fatalf("copied raw source lost its spelling: %x %v", got, err)
	}
}
func TestLegacyEncodingMalformedAndLiteralReplacementCharacter(t *testing.T) {
	for _, raw := range [][]byte{{0xff, 0xfe, 0x41}, {0xff, 0xfe, 0x00, 0xd8}, {0xfe, 0xff, 0xdc, 0x00}, {0xff}, {0x81}, {0xfe, 0x39, 0xfe, 0x39}, {0x00, 0x41}} {
		if _, err := DecodeText(raw); !errors.Is(err, ErrReadOnlyEncoding) {
			t.Fatalf("accepted malformed input %x: %v", raw, err)
		}
	}
	raw, err := EncodeText("\ufffd", EncodingGB18030, false)
	if err != nil {
		t.Fatal(err)
	}
	if d, err := DecodeTextAs(raw, EncodingGB18030); err != nil || d.Text != "\ufffd" {
		t.Fatalf("rejected an actual encoded replacement character: %x %v", raw, err)
	}
	if _, err := EncodeText("😀", EncodingGBK, false); !errors.Is(err, ErrUnrepresentableEncoding) {
		t.Fatalf("GBK silently replaced an unsupported character: %v", err)
	}
}

func TestLegacyEncodingRetainsRawAndDecodedSizeCapsWithSafePreview(t *testing.T) {
	// UTF-16 Chinese may fit the raw cap while exceeding the UTF-8 editing cap.
	value := strings.Repeat("中", MaxDocumentSize/3+2)
	raw, err := EncodeText(value, EncodingUTF16BE, true)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "large.md")
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); !errors.Is(err, ErrDocumentTooLarge) {
		t.Fatalf("decoded size cap=%v", err)
	}
	preview, err := LoadView(path)
	if err != nil || !preview.Preview || preview.Encoding != EncodingUTF16BE || !preview.BOM || !strings.HasPrefix(value, preview.Text) {
		t.Fatalf("legacy preview=%+v err=%v", preview, err)
	}
	if _, err := Write(preview, preview.Bytes); !errors.Is(err, ErrReadOnlyPreview) {
		t.Fatalf("preview write=%v", err)
	}
	// A four-byte GB18030 source can be larger than its decoded UTF-8 value.
	encoded, err := EncodeText(strings.Repeat("\ufffd", MaxDocumentSize/4+1), EncodingGB18030, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := DecodeTextAs(encoded, EncodingGB18030); !errors.Is(err, ErrDocumentTooLarge) {
		t.Fatalf("raw size cap=%v bytes=%d", err, len(encoded))
	}
}
