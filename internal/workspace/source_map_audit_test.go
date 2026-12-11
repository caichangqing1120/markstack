package workspace

import (
	"bytes"
	"math/rand/v2"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"
)

func BenchmarkSourceMapManyDisjointEdits(b *testing.B) {
	for _, lines := range []int{1000, 10000} {
		b.Run(strconv.Itoa(lines), func(b *testing.B) {
			value := strings.Repeat("中文\r\n", lines)
			raw, err := EncodeText(value, EncodingGB18030, false)
			if err != nil {
				b.Fatal(err)
			}
			decoded, err := DecodeText(raw)
			if err != nil {
				b.Fatal(err)
			}
			b.ResetTimer()
			for range b.N {
				source := NewSourceMap(decoded)
				for at := len(value) - 2; at >= 0; at -= len("中文\r\n") {
					if _, err := source.Splice(at, at+2, NewSourceFragments(1)); err != nil {
						b.Fatal(err)
					}
				}
				got, err := source.Encode(strings.ReplaceAll(value, "\r\n", "\n"))
				if err != nil || len(got) != len(raw)-lines {
					b.Fatal("wrong encoded result", err)
				}
			}
		})
	}
}

func TestSourceMapSplicesKeepOriginalBytesAtArbitraryRanges(t *testing.T) {
	decoded, err := DecodeText([]byte{0x80, '|', 0xa2, 0xe3, '|', 0x80})
	if err != nil {
		t.Fatal(err)
	}
	source := NewSourceMap(decoded)
	value := decoded.Text
	rawParts := [][]byte{{0x80}, {'|'}, {0xa2, 0xe3}, {'|'}, {0x80}}
	random := rand.New(rand.NewPCG(17, 29))
	for step := range 500 {
		runes := []rune(value)
		start := random.IntN(len(runes) + 1)
		end := start + random.IntN(len(runes)-start+1)
		replacement := []rune{'中', '€', 'x'}[random.IntN(3)]
		from, to := len(string(runes[:start])), len(string(runes[:end]))
		if _, err := source.Splice(from, to, NewSourceFragments(utf8.RuneLen(replacement))); err != nil {
			t.Fatalf("step %d: %v", step, err)
		}
		value = string(runes[:start]) + string(replacement) + string(runes[end:])
		encoded, err := EncodeText(string(replacement), EncodingGB18030, false)
		if err != nil {
			t.Fatal(err)
		}
		next := append([][]byte(nil), rawParts[:start]...)
		next = append(next, encoded)
		next = append(next, rawParts[end:]...)
		rawParts = next
		got, err := source.Encode(value)
		if err != nil || !bytes.Equal(got, bytes.Join(rawParts, nil)) {
			t.Fatalf("step %d got=%x want=%x err=%v", step, got, bytes.Join(rawParts, nil), err)
		}
	}
}

func TestSourceMapBOMlessUTF16ContentFEFFSurvivesSavedSourceMap(t *testing.T) {
	for _, kind := range []TextEncoding{EncodingUTF16LE, EncodingUTF16BE} {
		raw, err := EncodeText("\ufeffbody", kind, false)
		if err != nil {
			t.Fatal(err)
		}
		snapshot := Snapshot{Bytes: raw, Text: "\ufeffbody", Encoding: kind, BOM: false}
		source, err := snapshot.SourceMap()
		if err != nil {
			t.Fatal(err)
		}
		got, err := source.Encode(snapshot.Text)
		if err != nil || !bytes.Equal(got, raw) {
			t.Fatalf("%v mapped bytes=%x err=%v", kind, got, err)
		}
		state := source.State()
		// Recovery source maps retain their explicit BOM ownership as well.
		restored, err := RestoreSourceMapWithBOMPolicy(state, snapshot.Text, kind, false)
		if err != nil {
			t.Fatal(err)
		}
		got, err = restored.Encode(snapshot.Text)
		if err != nil || !bytes.Equal(got, raw) {
			t.Fatalf("restored bytes=%x err=%v", got, err)
		}
	}
}
