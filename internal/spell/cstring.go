package spell

import "unsafe"

const maxCStringBytes = 128

// cStringToGo converts a NUL-terminated C string into a Go string by scanning
// byte-by-byte up to maxCStringBytes. It never constructs an oversized
// unsafe.Slice over p and stops immediately upon seeing NUL.
func cStringToGo(p *byte) string {
	return cStringToGoMax(p, maxCStringBytes)
}

func cStringToGoMax(p *byte, maxLen int) string {
	if p == nil || maxLen <= 0 {
		return ""
	}
	var stack [maxCStringBytes]byte
	var out []byte
	if maxLen <= len(stack) {
		out = stack[:0]
	} else {
		out = make([]byte, 0, min(maxLen, 256))
	}
	for i := 0; i < maxLen; i++ {
		b := *(*byte)(unsafe.Add(unsafe.Pointer(p), i))
		if b == 0 {
			break
		}
		out = append(out, b)
	}
	return string(out)
}
