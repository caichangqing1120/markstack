package exportpdf

import (
	"bytes"
	"compress/zlib"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"image"
	"io"

	"github.com/go-pdf/fpdf"
)

const maxPDFImageAliases = 256

type pdfImages struct {
	groups     map[pdfImageBucket]*pdfImageGroup
	aliases    map[[sha256.Size]byte]string
	probeCount int
}

type pdfImageBucket struct {
	size    image.Point
	alpha8  bool
	content [sha256.Size]byte
}

type pdfImageGroup struct {
	first string
	names map[[sha256.Size]byte]string
}

func (images *pdfImages) register(pdf *fpdf.Fpdf, data []byte, options fpdf.ImageOptions, size image.Point) (string, error) {
	raw := sha256.Sum256(data)
	name := fmt.Sprintf("%s-%x", options.ImageType, raw)
	if pdf.GetImageInfo(name) != nil {
		return name, nil
	}
	if alias := images.aliases[raw]; alias != "" {
		return alias, nil
	}
	if options.ImageType == "JPEG" {
		return addPDFImage(pdf, name, data, options)
	}
	bucket, err := bucketPDFImage(data, size)
	if err != nil {
		return "", err
	}
	if images.groups == nil {
		images.groups = make(map[pdfImageBucket]*pdfImageGroup)
	}
	group := images.groups[bucket]
	if group == nil {
		images.groups[bucket] = &pdfImageGroup{first: name}
		return addPDFImage(pdf, name, data, options)
	}
	if group.names == nil {
		identity, err := registeredPDFImageKey(pdf.GetImageInfo(group.first))
		if err != nil {
			return "", err
		}
		group.names = map[[sha256.Size]byte]string{identity: group.first}
	}
	images.probeCount++
	probe := fpdf.New("P", "mm", "A4", "")
	info := probe.RegisterImageOptionsReader("image", options, bytes.NewReader(data))
	if err := probe.Error(); err != nil {
		return "", err
	}
	identity, err := registeredPDFImageKey(info)
	if err != nil {
		return "", err
	}
	if alias := group.names[identity]; alias != "" {
		if len(images.aliases) < maxPDFImageAliases {
			if images.aliases == nil {
				images.aliases = make(map[[sha256.Size]byte]string)
			}
			images.aliases[raw] = alias
		}
		return alias, nil
	}
	group.names[identity] = name
	return addPDFImage(pdf, name, data, options)
}

func addPDFImage(pdf *fpdf.Fpdf, name string, data []byte, options fpdf.ImageOptions) (string, error) {
	pdf.RegisterImageOptionsReader(name, options, bytes.NewReader(data))
	return name, pdf.Error()
}

func registeredPDFImageKey(info *fpdf.ImageInfoType) ([sha256.Size]byte, error) {
	encoded, err := info.GobEncode()
	return sha256.Sum256(encoded), err
}

var pngFileSignature = []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}

func bucketPDFImage(data []byte, size image.Point) (pdfImageBucket, error) {
	bucket := pdfImageBucket{size: size}
	if len(data) < 33 || !bytes.Equal(data[:8], pngFileSignature) || binary.BigEndian.Uint32(data[8:12]) != 13 || string(data[12:16]) != "IHDR" {
		bucket.content = sha256.Sum256(data)
		return bucket, nil
	}
	// FPDF preserves these filtered RGBA bytes across its color and mask streams.
	if data[24] == 8 && (data[25] == 4 || data[25] == 6) && data[28] == 0 {
		bucket.alpha8 = true
		stream, err := zlib.NewReader(&pngImageData{chunks: data[33:]})
		if err != nil {
			return bucket, err
		}
		defer stream.Close()
		digest := sha256.New()
		_, err = io.Copy(digest, stream)
		digest.Sum(bucket.content[:0])
		return bucket, err
	}
	// For non-alpha8 PNGs (e.g., grayscale, RGB, indexed), hash only critical
	// image chunks (IHDR + PLTE + tRNS + concatenated IDAT payloads), skipping
	// ancillary metadata chunks like tEXt/iTXt/tIME. This keeps distinct
	// same-size screenshots in separate buckets (zero fpdf probe collisions)
	// while still deduplicating metadata-only aliases.
	digest := sha256.New()
	digest.Write([]byte("IHDR"))
	digest.Write(data[16:29])
	chunks := data[33:]
	sawIDAT := false
	for len(chunks) > 0 {
		if len(chunks) < 12 {
			bucket.content = sha256.Sum256(data)
			return bucket, nil
		}
		length := binary.BigEndian.Uint32(chunks[:4])
		if uint64(length) > uint64(len(chunks)-12) {
			bucket.content = sha256.Sum256(data)
			return bucket, nil
		}
		end := 8 + int(length)
		kind := string(chunks[4:8])
		payload := chunks[8:end]
		switch kind {
		case "PLTE", "tRNS":
			digest.Write(chunks[4:8])
			digest.Write(chunks[:4])
			digest.Write(payload)
		case "IDAT":
			if !sawIDAT {
				digest.Write([]byte("IDAT"))
				sawIDAT = true
			}
			digest.Write(payload)
		case "IEND":
			digest.Write([]byte("IEND"))
			chunks = nil
			continue
		}
		chunks = chunks[end+4:]
	}
	if !sawIDAT {
		bucket.content = sha256.Sum256(data)
		return bucket, nil
	}
	digest.Sum(bucket.content[:0])
	return bucket, nil
}

type pngImageData struct {
	chunks []byte
	data   []byte
}

func (reader *pngImageData) Read(destination []byte) (int, error) {
	for len(reader.data) == 0 {
		if len(reader.chunks) == 0 {
			return 0, io.EOF
		}
		if len(reader.chunks) < 12 {
			return 0, io.ErrUnexpectedEOF
		}
		length := binary.BigEndian.Uint32(reader.chunks[:4])
		if uint64(length) > uint64(len(reader.chunks)-12) {
			return 0, io.ErrUnexpectedEOF
		}
		end := 8 + int(length)
		switch string(reader.chunks[4:8]) {
		case "IDAT":
			reader.data = reader.chunks[8:end]
		case "IEND":
			return 0, io.EOF
		}
		reader.chunks = reader.chunks[end+4:]
	}
	count := copy(destination, reader.data)
	reader.data = reader.data[count:]
	return count, nil
}
