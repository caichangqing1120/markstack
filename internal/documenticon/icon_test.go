package documenticon

import (
	"bytes"
	"encoding/binary"
	"image/png"
	"testing"
)

func TestMarkdownDocumentIcon(t *testing.T) {
	data, err := ICO()
	if err != nil {
		t.Fatal(err)
	}
	if len(data) < 6 || binary.LittleEndian.Uint16(data[2:]) != 1 {
		t.Fatal("invalid ICO")
	}
	count := int(binary.LittleEndian.Uint16(data[4:]))
	seen := map[int]bool{}
	for n := range count {
		frame := data[6+16*n:]
		start := binary.LittleEndian.Uint32(frame[12:])
		size := binary.LittleEndian.Uint32(frame[8:])
		pic, err := png.Decode(bytes.NewReader(data[start : start+size]))
		if err != nil {
			t.Fatal(err)
		}
		seen[pic.Bounds().Dx()] = true
		if _, _, _, a := pic.At(0, 0).RGBA(); a > 0 {
			t.Fatal("expected transparent corners")
		}
	}
	for _, px := range []int{16, 20, 24, 32, 48, 64, 128, 256} {
		if !seen[px] {
			t.Fatalf("missing %dpx", px)
		}
	}
}
