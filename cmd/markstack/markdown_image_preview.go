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
	"markstack/internal/session"
	"markstack/internal/workspace"
)

type cachedDecodedImage struct {
	bitmap gfx.Bitmap
	size   int
}

const maxCachedDecodedImages = 64

type markdownPreviewImage struct {
	bitmap gfx.Bitmap
	alt    string
	ref    markdownmedia.ImageReference
}

type inlinePreviewPart struct {
	text string
	markdownPreviewImage
}

func (state *model) markdownPreviewImages(current *session.Document) map[int]markdownPreviewImage {
	return state.markdownPreviewImagesForSource(current, current.Text())
}

func (state *model) markdownPreviewImagesForSource(current *session.Document, source string) map[int]markdownPreviewImage {
	if state.markdownMediaID == current.ID && state.markdownMediaPath == current.Path && state.markdownMediaSource == source && state.markdownMediaBlocks != nil {
		return state.markdownMediaBlocks
	}
	if state.markdownMediaID == current.ID && state.markdownMediaPath == current.Path && state.markdownMediaBlocks != nil &&
		len(state.markdownMediaBlocks) == 0 && len(state.markdownInlineBlocks) == 0 && !strings.Contains(source, "![") {
		state.markdownMediaSource = source
		return state.markdownMediaBlocks
	}
	state.markdownMediaID = current.ID
	state.markdownMediaPath = current.Path
	state.markdownMediaSource = source
	state.markdownMediaBlocks = make(map[int]markdownPreviewImage)
	state.markdownInlineBlocks = make(map[int][]inlinePreviewPart)
	if !strings.Contains(source, "![") {
		return state.markdownMediaBlocks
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
		if state.decodedImages != nil {
			if cached, ok := state.decodedImages[digest]; ok && cached.size == len(data) {
				loaded[destination] = cached.bitmap
				return cached.bitmap, true
			}
		}
		bitmap, err := decodeRichImage(data)
		if err != nil {
			return gfx.Bitmap{}, false
		}
		if state.decodedImages == nil {
			state.decodedImages = make(map[[32]byte]cachedDecodedImage)
		} else if len(state.decodedImages) >= maxCachedDecodedImages {
			clear(state.decodedImages)
		}
		state.decodedImages[digest] = cachedDecodedImage{bitmap: bitmap, size: len(data)}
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
				state.markdownMediaBlocks[index] = image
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
			state.markdownInlineBlocks[index] = parts
		}
	}
	return state.markdownMediaBlocks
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
