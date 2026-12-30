package imagecodec

import (
	"crypto/sha256"
	"encoding/binary"
)

// Preview stores decoded pixels and the identity used to reuse a thumbnail.
type Preview struct {
	Pixels
	ID        uint64
	Animation *Animation
}

func DecodePreview(data []byte) (Preview, error) {
	pixels, _, err := DecodePixels(data)
	if err != nil {
		return Preview{}, err
	}
	return NewPreview(data, pixels), nil
}

func NewPreview(data []byte, pixels Pixels) Preview {
	digest := sha256.Sum256(data)
	id := binary.LittleEndian.Uint64(digest[:8])
	if id == 0 {
		id = 1
	}
	return Preview{Pixels: pixels, ID: id}
}

func Thumbnail(src Preview, maxDim int) Preview {
	if maxDim <= 0 || src.Width <= maxDim && src.Height <= maxDim || !ValidDimensions(src.Width, src.Height) || src.Stride < src.Width*4 || len(src.Pix)/src.Stride < src.Height {
		return src
	}
	var dstW, dstH int
	if src.Width >= src.Height {
		dstW = maxDim
		dstH = max(1, src.Height*maxDim/src.Width)
	} else {
		dstH = maxDim
		dstW = max(1, src.Width*maxDim/src.Height)
	}
	dst := make([]byte, dstW*dstH*4)
	for y := range dstH {
		sy := y * src.Height / dstH
		rowOff := sy * src.Stride
		for x := range dstW {
			sx := x * src.Width / dstW
			so := rowOff + sx*4
			do := (y*dstW + x) * 4
			copy(dst[do:do+4], src.Pix[so:so+4])
		}
	}
	id := src.ID ^ (uint64(dstW)<<32 | uint64(dstH)<<16 | 0x5448)
	if id == 0 {
		id = 1
	}
	return Preview{Pixels: Pixels{Pix: dst, Width: dstW, Height: dstH, Stride: dstW * 4}, ID: id}
}
