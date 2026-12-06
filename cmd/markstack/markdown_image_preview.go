package main

import (
	"crypto/sha256"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"

	"markstack/internal/markdownmedia"
	"markstack/internal/markdownsyntax"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

type cachedDecodedImage struct {
	bitmap gfx.Bitmap
	size   int
}

const maxCachedDecodedImages = 64

type markdownPreviewImage struct {
	bitmap   gfx.Bitmap
	alt      string
	align    string
	widthPx  int
	widthPct int
	ref      markdownmedia.ImageReference
}

type inlinePreviewPart struct {
	text string
	markdownPreviewImage
}

func (state *model) markdownPreviewImages(current *session.Document) map[int]markdownPreviewImage {
	return state.markdownPreviewImagesForSource(current, current.Text())
}

func (state *model) markdownPreviewImagesForSource(current *session.Document, source string) map[int]markdownPreviewImage {
	if state.media.markdownID == current.ID && state.media.markdownPath == current.Path && state.media.markdownSource == source && state.media.markdownBlocks != nil {
		return state.media.markdownBlocks
	}
	if state.media.markdownID == current.ID && state.media.markdownPath == current.Path && state.media.markdownBlocks != nil &&
		len(state.media.markdownBlocks) == 0 && len(state.media.markdownInlineBlocks) == 0 && !strings.Contains(source, "![") && !strings.Contains(strings.ToLower(source), "<img") {
		state.media.markdownSource = source
		return state.media.markdownBlocks
	}
	state.media.markdownID = current.ID
	state.media.markdownPath = current.Path
	state.media.markdownSource = source
	state.media.markdownBlocks = make(map[int]markdownPreviewImage)
	state.media.markdownInlineBlocks = make(map[int][]inlinePreviewPart)
	if !strings.Contains(source, "![") && !strings.Contains(strings.ToLower(source), "<img") {
		return state.media.markdownBlocks
	}
	loaded := make(map[string]gfx.Bitmap)
	references := markdownmedia.ImageReferences([]byte(source))
	load := func(destination string) (gfx.Bitmap, bool) {
		if current.Path == "" {
			return gfx.Bitmap{}, false
		}
		if bitmap, ok := loaded[destination]; ok {
			return bitmap, true
		}
		data, err := state.readDocumentOrVaultAsset(current, destination)
		if err != nil {
			return gfx.Bitmap{}, false
		}
		digest := sha256.Sum256(data)
		if state.media.decodedImages != nil {
			if cached, ok := state.media.decodedImages[digest]; ok && cached.size == len(data) {
				loaded[destination] = cached.bitmap
				return cached.bitmap, true
			}
		}
		bitmap, err := decodeRichImage(data)
		if err != nil {
			return gfx.Bitmap{}, false
		}
		if state.media.decodedImages == nil {
			state.media.decodedImages = make(map[[32]byte]cachedDecodedImage)
		} else if len(state.media.decodedImages) >= maxCachedDecodedImages {
			clear(state.media.decodedImages)
		}
		state.media.decodedImages[digest] = cachedDecodedImage{bitmap: bitmap, size: len(data)}
		loaded[destination] = bitmap
		return bitmap, true
	}
	findBlock := func(start, end int) int {
		pos := sort.Search(len(state.parsed.Blocks), func(i int) bool {
			return state.parsed.Blocks[i].Start >= start
		})
		for i := pos; i < len(state.parsed.Blocks) && state.parsed.Blocks[i].Start == start; i++ {
			block := state.parsed.Blocks[i]
			if block.Kind == markdown.Paragraph && block.End == end {
				return i
			}
		}
		return -1
	}
	for _, candidate := range markdownmedia.StandaloneImages([]byte(source)) {
		if index := findBlock(candidate.Start, candidate.End); index >= 0 {
			if bitmap, ok := load(candidate.Destination); ok {
				image := markdownPreviewImage{bitmap: bitmap, alt: candidate.Alt}
				position := sort.Search(len(references), func(index int) bool { return references[index].Start >= candidate.Start })
				if position < len(references) && references[position].Start == candidate.Start {
					image.ref = references[position]
				}
				state.media.markdownBlocks[index] = image
			}
		}
	}
	for index := range state.parsed.Blocks {
		if _, exists := state.media.markdownBlocks[index]; exists {
			continue
		}
		blk := state.parsed.Blocks[index]
		if blk.Kind != markdown.Paragraph || blk.Start < 0 || blk.End <= blk.Start || blk.End > len(source) {
			continue
		}
		if src, alt, wPx, wPct, align, ok := markdownsyntax.ParseHTMLImgBlock(source[blk.Start:blk.End]); ok {
			if bitmap, loadedOK := load(src); loadedOK {
				state.media.markdownBlocks[index] = markdownPreviewImage{
					bitmap:   bitmap,
					alt:      alt,
					align:    align,
					widthPx:  wPx,
					widthPct: wPct,
					ref:      markdownmedia.ImageReference{Start: blk.Start, End: blk.End, Destination: src},
				}
			}
		}
	}
	for _, candidate := range markdownmedia.MixedParagraphs([]byte(source)) {
		if index := findBlock(candidate.Start, candidate.End); index >= 0 {
			parts := make([]inlinePreviewPart, 0, len(candidate.Parts))
			position := sort.Search(len(references), func(index int) bool { return references[index].Start >= candidate.Start })
			for _, part := range candidate.Parts {
				if part.Destination == "" {
					parts = append(parts, inlinePreviewPart{text: part.Text})
					continue
				}
				image := markdownPreviewImage{alt: part.Alt}
				if position < len(references) && references[position].Start < candidate.End && references[position].Destination == part.Destination {
					image.ref = references[position]
					position++
				}
				if bitmap, ok := load(part.Destination); ok {
					image.bitmap = bitmap
					parts = append(parts, inlinePreviewPart{markdownPreviewImage: image})
				} else {
					alt := part.Alt
					if alt == "" {
						alt = "图"
					}
					parts = append(parts, inlinePreviewPart{text: "▧ 图片不可用: " + alt})
				}
			}
			state.media.markdownInlineBlocks[index] = parts
		}
	}
	return state.media.markdownBlocks
}

func (state *model) readDocumentOrVaultAsset(current *session.Document, destination string) ([]byte, error) {
	if current == nil || current.Path == "" {
		return nil, os.ErrNotExist
	}
	data, err := workspace.ReadAsset(state.session.Root, current.Path, current.SavedLocation(), destination)
	if err == nil || state.session.Root == "" {
		return data, err
	}
	fromRel, relErr := filepath.Rel(state.session.Root, current.Path)
	if relErr != nil {
		fromRel = ""
	}
	resolvedRel, ok := workspace.ResolveWikiLinkTarget(state.session.Root, filepath.ToSlash(fromRel), destination)
	if !ok || resolvedRel == "" {
		return nil, err
	}
	absTarget := filepath.Join(state.session.Root, filepath.FromSlash(resolvedRel))
	relFromDoc, relTargetErr := filepath.Rel(filepath.Dir(current.Path), absTarget)
	if relTargetErr != nil {
		return nil, err
	}
	return workspace.ReadAsset(state.session.Root, current.Path, current.SavedLocation(), filepath.ToSlash(relFromDoc))
}
