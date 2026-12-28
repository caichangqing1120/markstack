package main

import (
	"crypto/sha256"
	"image"
	"os"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"

	"markstack/internal/lru"
	"markstack/internal/markdownmedia"
	"markstack/internal/markdownsyntax"
	"markstack/internal/mediadecode"
	"markstack/internal/session"
)

type cachedDecodedImage struct {
	bitmap     gfx.Bitmap
	size       int
	pixelBytes int64
	lastUsed   uint64
}

const (
	maxCachedDecodedImages     = 64
	maxCachedDecodedImageBytes = 64 << 20
	maxCachedImageTargets      = 256
	imageNegativeCacheTTL      = 3 * time.Second
)

var decodedImageUseSeq atomic.Uint64

func bitmapPixelBytes(bitmap gfx.Bitmap) int64 {
	if bitmap.Width <= 0 || bitmap.Height <= 0 {
		return 0
	}
	return int64(bitmap.Width) * int64(bitmap.Height) * 4
}

func storeDecodedImage(cache *map[[32]byte]cachedDecodedImage, digest [32]byte, bitmap gfx.Bitmap, dataSize int) {
	if *cache == nil {
		*cache = make(map[[32]byte]cachedDecodedImage)
	}
	m := *cache
	incomingBytes := bitmapPixelBytes(bitmap)
	entry := cachedDecodedImage{
		bitmap:     bitmap,
		size:       dataSize,
		pixelBytes: incomingBytes,
		lastUsed:   decodedImageUseSeq.Add(1),
	}
	if _, exists := m[digest]; exists {
		m[digest] = entry
		return
	}
	var totalBytes int64
	for _, existing := range m {
		totalBytes += existing.pixelBytes
	}
	for len(m) >= maxCachedDecodedImages || (len(m) > 0 && totalBytes+incomingBytes > maxCachedDecodedImageBytes) {
		var oldestKey [32]byte
		var oldestSeq uint64
		first := true
		for k, v := range m {
			if first || v.lastUsed < oldestSeq {
				oldestKey = k
				oldestSeq = v.lastUsed
				first = false
			}
		}
		if first {
			break
		}
		totalBytes -= m[oldestKey].pixelBytes
		delete(m, oldestKey)
	}
	m[digest] = entry
}

type previewImageTargetKey struct {
	owner   *mediaCacheState
	root    string
	docPath string
	dest    string
}

type previewImageTargetEntry struct {
	ok          bool
	digest      [32]byte
	dataSize    int
	resolvedAbs string
	size        int64
	modTimeNano int64
	checkedAt   time.Time
	pending     bool
	job         mediadecode.JobKey
	generation  uint64
	failure     string
}

var previewImageTargetCache struct {
	mu      sync.Mutex
	entries *lru.Cache[previewImageTargetKey, previewImageTargetEntry]
}

func clearPreviewImageTargetCache(owner *mediaCacheState) {
	previewImageTargetCache.mu.Lock()
	defer previewImageTargetCache.mu.Unlock()
	if previewImageTargetCache.entries == nil {
		return
	}
	previewImageTargetCache.entries.DeleteFunc(func(k previewImageTargetKey, _ previewImageTargetEntry) bool {
		return k.owner == owner
	})
}

type markdownPreviewImage struct {
	bitmap      gfx.Bitmap
	remoteLabel string
	alt         string
	align       string
	widthPx     int
	widthPct    int
	async       bool
	dimensions  image.Point
	ref         markdownmedia.ImageReference
}

type inlinePreviewPart struct {
	text string
	markdownPreviewImage
}

func (state *model) markdownPreviewImages(current *session.Document) map[int]markdownPreviewImage {
	return state.markdownPreviewImagesForSource(current, current.Text())
}

func (state *model) markdownPreviewImagesForSource(current *session.Document, source string) map[int]markdownPreviewImage {
	syncRemoteImageResults(state)
	if state.media.markdownID == current.ID && state.media.markdownPath == current.Path && state.media.markdownSource == source && state.media.markdownBlocks != nil {
		return state.media.markdownBlocks
	}
	wasInvalidated := state.media.markdownBlocks == nil
	hasImageSyntax := markdownmedia.ContainsImageSyntax(source)
	if !wasInvalidated && state.media.markdownID == current.ID && state.media.markdownPath == current.Path &&
		len(state.media.markdownBlocks) == 0 && len(state.media.markdownInlineBlocks) == 0 && !hasImageSyntax {
		state.media.markdownSource = source
		return state.media.markdownBlocks
	}
	state.media.markdownID = current.ID
	state.media.markdownPath = current.Path
	state.media.markdownSource = source
	state.media.markdownBlocks = make(map[int]markdownPreviewImage)
	state.media.markdownInlineBlocks = make(map[int][]inlinePreviewPart)
	if !hasImageSyntax {
		if wasInvalidated {
			clearPreviewImageTargetCache(&state.media)
		}
		return state.media.markdownBlocks
	}
	if wasInvalidated && !state.preview.asyncImages() {
		clearPreviewImageTargetCache(&state.media)
	}
	state.preview.perf.imageScanCount++
	loaded := make(map[string]gfx.Bitmap)
	failed := make(map[string]bool)
	references := markdownmedia.ImageReferences([]byte(source))
	if state.preview.asyncImages() {
		destinations := make([]string, 0, len(references))
		for _, reference := range references {
			destinations = append(destinations, reference.Destination)
		}
		state.preview.beginImageProbes(state, current, destinations)
	}
	load := func(destination string) (gfx.Bitmap, bool) {
		if bitmap, ok := loaded[destination]; ok {
			return bitmap, true
		}
		if failed[destination] {
			return gfx.Bitmap{}, false
		}
		bitmap, ok := previewImageBitmap(state, current, destination)
		if ok {
			loaded[destination] = bitmap
		} else {
			failed[destination] = true
		}
		return bitmap, ok
	}
	state.mapPreviewImages(&state.parsed, source, references, load, state.preview.asyncImages(), state.media.markdownBlocks, state.media.markdownInlineBlocks)
	state.preview.prepareAsyncImages(state.media.markdownBlocks, state.media.markdownInlineBlocks, source, current.Path, failed)
	return state.media.markdownBlocks
}

// Keep image spans, alignment and alt text identical in both projections.
func (state *model) mapPreviewImages(parsed *markdown.Document, source string, references []markdownmedia.ImageReference, load func(string) (gfx.Bitmap, bool), pending bool, images map[int]markdownPreviewImage, mixed map[int][]inlinePreviewPart) {
	findBlock := func(start, end int) int {
		pos := sort.Search(len(parsed.Blocks), func(i int) bool {
			return parsed.Blocks[i].Start >= start
		})
		for i := pos; i < len(parsed.Blocks) && parsed.Blocks[i].Start == start; i++ {
			block := parsed.Blocks[i]
			if block.Kind == markdown.Paragraph && block.End == end {
				return i
			}
		}
		return -1
	}
	for _, candidate := range markdownmedia.StandaloneImages([]byte(source)) {
		if index := findBlock(candidate.Start, candidate.End); index >= 0 {
			if bitmap, ok := load(candidate.Destination); ok || markdownmedia.IsRemoteImage(candidate.Destination) || pending {
				image := markdownPreviewImage{bitmap: bitmap, alt: candidate.Alt}
				if !ok {
					image.remoteLabel = remoteImageLabel(state, candidate.Destination)
					if candidate.Alt != "" {
						image.remoteLabel = candidate.Alt + " · " + image.remoteLabel
					}
				}
				position := sort.Search(len(references), func(index int) bool { return references[index].Start >= candidate.Start })
				if position < len(references) && references[position].Start == candidate.Start {
					image.ref = references[position]
				}
				images[index] = image
			}
		}
	}
	for index := range parsed.Blocks {
		if _, exists := images[index]; exists {
			continue
		}
		blk := parsed.Blocks[index]
		if blk.Kind != markdown.Paragraph || blk.Start < 0 || blk.End <= blk.Start || blk.End > len(source) {
			continue
		}
		if src, alt, wPx, wPct, align, ok := markdownsyntax.ParseHTMLImgBlock(source[blk.Start:blk.End]); ok {
			if bitmap, loadedOK := load(src); loadedOK || markdownmedia.IsRemoteImage(src) || pending {
				var reference markdownmedia.ImageReference
				for _, candidate := range references {
					if candidate.Start >= blk.Start && candidate.End <= blk.End && candidate.Destination == src {
						reference = candidate
						break
					}
				}
				images[index] = markdownPreviewImage{
					bitmap:   bitmap,
					alt:      alt,
					align:    align,
					widthPx:  wPx,
					widthPct: wPct,
					ref:      reference,
				}
				if !loadedOK {
					image := images[index]
					image.remoteLabel = remoteImageLabel(state, src)
					if alt != "" {
						image.remoteLabel = alt + " · " + image.remoteLabel
					}
					images[index] = image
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
				} else if markdownmedia.IsRemoteImage(part.Destination) {
					image.remoteLabel = remoteImageLabel(state, part.Destination)
					if part.Alt != "" {
						image.remoteLabel = part.Alt + " · " + image.remoteLabel
					}
					parts = append(parts, inlinePreviewPart{markdownPreviewImage: image})
				} else {
					alt := part.Alt
					if alt == "" {
						alt = "图"
					}
					parts = append(parts, inlinePreviewPart{text: "▧ 图片不可用: " + alt})
				}
			}
			mixed[index] = parts
		}
	}
}

func previewImageBitmap(state *model, current *session.Document, destination string) (gfx.Bitmap, bool) {
	if current == nil {
		return gfx.Bitmap{}, false
	}
	if markdownmedia.IsRemoteImage(destination) {
		bitmap, _ := remotePreviewImage(state, destination)
		return bitmap, bitmap.Width > 0
	}
	if current.Path == "" {
		return gfx.Bitmap{}, false
	}
	if state.preview.asyncImages() {
		return state.preview.asyncBitmap(state, current, destination)
	}
	now := time.Now()
	key := previewImageTargetKey{owner: &state.media, root: state.session.Root, docPath: current.Path, dest: destination}
	previewImageTargetCache.mu.Lock()
	cached, hit := previewImageTargetCache.entries.Get(key)
	previewImageTargetCache.mu.Unlock()
	if hit {
		if !cached.ok {
			if now.Sub(cached.checkedAt) < imageNegativeCacheTTL {
				return gfx.Bitmap{}, false
			}
		} else if cached.resolvedAbs != "" {
			if info, err := os.Stat(cached.resolvedAbs); err == nil && info.Mode().IsRegular() && info.Size() == cached.size && info.ModTime().UnixNano() == cached.modTimeNano {
				if decoded, ok := state.media.decodedImages[cached.digest]; ok && decoded.size == cached.dataSize {
					decoded.lastUsed = decodedImageUseSeq.Add(1)
					state.media.decodedImages[cached.digest] = decoded
					return decoded.bitmap, true
				}
			}
		}
	}
	data, resolved, err := readDocumentOrVaultAssetWithPath(state, current, destination)
	if err != nil {
		storePreviewImageTarget(key, previewImageTargetEntry{checkedAt: now})
		return gfx.Bitmap{}, false
	}
	var size, modified int64
	if resolved != "" {
		if info, err := os.Stat(resolved); err == nil && info.Mode().IsRegular() {
			size, modified = info.Size(), info.ModTime().UnixNano()
		}
	}
	digest := sha256.Sum256(data)
	if cached, ok := state.media.decodedImages[digest]; ok && cached.size == len(data) {
		cached.lastUsed = decodedImageUseSeq.Add(1)
		state.media.decodedImages[digest] = cached
		storePreviewImageTarget(key, previewImageTargetEntry{ok: true, digest: digest, dataSize: len(data), resolvedAbs: resolved, size: size, modTimeNano: modified, checkedAt: now})
		return cached.bitmap, true
	}
	bitmap, err := decodeRichImage(data)
	if err != nil {
		storePreviewImageTarget(key, previewImageTargetEntry{checkedAt: now})
		return gfx.Bitmap{}, false
	}
	storeDecodedImage(&state.media.decodedImages, digest, bitmap, len(data))
	storePreviewImageTarget(key, previewImageTargetEntry{ok: true, digest: digest, dataSize: len(data), resolvedAbs: resolved, size: size, modTimeNano: modified, checkedAt: now})
	return bitmap, true
}

func storePreviewImageTarget(key previewImageTargetKey, entry previewImageTargetEntry) {
	previewImageTargetCache.mu.Lock()
	defer previewImageTargetCache.mu.Unlock()
	if previewImageTargetCache.entries == nil {
		previewImageTargetCache.entries = lru.New[previewImageTargetKey, previewImageTargetEntry](maxCachedImageTargets)
	}
	previewImageTargetCache.entries.Put(key, entry)
}

func readDocumentOrVaultAssetWithPath(state *model, current *session.Document, destination string) ([]byte, string, error) {
	if current == nil {
		return nil, "", os.ErrNotExist
	}
	return markdownmedia.ReadImageAt(state.session.Root, current.Path, current.SavedLocation(), destination, state.imageHost.cfg.Local.AuthorizedRoots)
}
