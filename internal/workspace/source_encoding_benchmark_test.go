package workspace

import (
	"bytes"
	"testing"
)

var encodingBenchmarkBytes []byte
var encodingBenchmarkText string

func benchmarkLegacySource(b *testing.B, kind TextEncoding) []byte {
	b.Helper()
	unit, err := EncodeText("中文写作 alpha\r\n", kind, false)
	if err != nil {
		b.Fatal(err)
	}
	raw := bytes.Repeat(unit, (8<<20)/len(unit))
	if kind == EncodingUTF16LE {
		raw = append([]byte{0xff, 0xfe}, raw...)
	}
	return raw
}

func BenchmarkLegacySourceDecode8MiB(b *testing.B) {
	for _, kind := range []TextEncoding{EncodingUTF16LE, EncodingGB18030} {
		b.Run(kind.String(), func(b *testing.B) {
			raw := benchmarkLegacySource(b, kind)
			b.SetBytes(int64(len(raw)))
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				d, err := DecodeTextAs(raw, kind)
				if err != nil {
					b.Fatal(err)
				}
				encodingBenchmarkText = d.Text
			}
		})
	}
}

func BenchmarkLegacySourceMapEndEdit8MiB(b *testing.B) {
	d, err := DecodeText(benchmarkLegacySource(b, EncodingGB18030))
	if err != nil {
		b.Fatal(err)
	}
	source := NewSourceMap(d)
	position := len(d.Text) - 2 // before the final CRLF, on an ASCII boundary
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		removed, err := source.Splice(position, position, NewSourceFragments(1))
		if err != nil {
			b.Fatal(err)
		}
		if _, err := source.Splice(position, position+1, removed); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkLegacySourceMapSave8MiB(b *testing.B) {
	d, err := DecodeText(benchmarkLegacySource(b, EncodingGB18030))
	if err != nil {
		b.Fatal(err)
	}
	source := NewSourceMap(d)
	if _, err := source.Splice(len(d.Text), len(d.Text), NewSourceFragments(1)); err != nil {
		b.Fatal(err)
	}
	value := d.Text + "!"
	b.SetBytes(int64(len(d.Raw)))
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		encodingBenchmarkBytes, err = source.Encode(value)
		if err != nil {
			b.Fatal(err)
		}
	}
}
