package markdownedit

import (
	"encoding/binary"
	"hash/maphash"
)

var (
	fpSeedA = maphash.MakeSeed()
	fpSeedB = maphash.MakeSeed()
	fpSeedC = maphash.MakeSeed()
)

// sourceFingerprint computes a fast, zero-allocation 256-bit full-content
// fingerprint used to verify that source bytes match a parsed Block snapshot.
func sourceFingerprint(source []byte) [32]byte {
	var out [32]byte
	binary.LittleEndian.PutUint64(out[0:8], uint64(len(source)))
	binary.LittleEndian.PutUint64(out[8:16], maphash.Bytes(fpSeedA, source))
	binary.LittleEndian.PutUint64(out[16:24], maphash.Bytes(fpSeedB, source))
	binary.LittleEndian.PutUint64(out[24:32], maphash.Bytes(fpSeedC, source))
	return out
}
