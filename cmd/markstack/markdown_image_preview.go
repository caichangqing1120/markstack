package main

import (
	"crypto/sha256"
	"image"
	"os"

	"sync"
	"sync/atomic"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"

	"markstack/internal/i18n"
	"markstack/internal/imagecodec"
	"markstack/internal/lru"
	"markstack/internal/markdownmedia"

	"markstack/internal/mediadecode"
	"markstack/internal/session"
)

type cachedDecodedImage struct {
	bitmap     gfx.Bitmap
	animation  *imagecodec.Animation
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

func storeDecodedImage(cache *map[[32]byte]cachedDecodedImage, digest [32]byte, bitmap gfx.Bitmap, dataSize int, animation ...*imagecodec.Animation) {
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
	if len(animation) > 0 && animation[0] != nil {
		entry.animation = animation[0]
		incomingBytes = entry.animation.PixelBytes()
		entry.pixelBytes = incomingBytes
	}
	delete(m, digest)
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
	resolve := func(p markdownmedia.ProjectedImage, waiting bool) (markdownPreviewImage, bool) {
		bitmap, ok := load(p.Destination)
		img := markdownPreviewImage{bitmap: bitmap, alt: p.Alt, ref: p.Ref, widthPx: p.WidthPx, widthPct: p.WidthPct, align: p.Align}
		if !ok && (waiting || markdownmedia.IsRemoteImage(p.Destination)) {
			img.remoteLabel = remoteImageLabel(state, p.Destination)
			if img.alt != "" {
				img.remoteLabel = img.alt + " · " + img.remoteLabel
			}
			return img, true
		}
		return img, ok
	}
	markdownmedia.ProjectImages(parsed, source, references, func(i int, p markdownmedia.ProjectedImage) bool {
		img, ok := resolve(p, pending)
		if ok {
			images[i] = img
		}
		return ok
	}, func(i int, src []markdownmedia.ProjectedImage) {
		parts := make([]inlinePreviewPart, len(src))
		for j, p := range src {
			if p.Destination == "" {
				parts[j].text = p.Text
				continue
			}
			if img, ok := resolve(p, false); ok {
				parts[j].markdownPreviewImage = img
			} else {
				alt := p.Alt
				if alt == "" {
					alt = i18n.Text(state.effectiveLocale(), "image.inline_alt")
				}
				parts[j].text = "▧ " + i18n.Text(state.effectiveLocale(), "image.unavailable_inline", alt)
			}
		}
		mixed[i] = parts
	})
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
	preview, err := imagecodec.DecodeAnimatedPreview(data, maxCachedDecodedImageBytes)
	bitmap := previewBitmap(preview)
	if err != nil {
		storePreviewImageTarget(key, previewImageTargetEntry{checkedAt: now})
		return gfx.Bitmap{}, false
	}
	storeDecodedImage(&state.media.decodedImages, digest, bitmap, len(data), preview.Animation)
	state.preview.asyncImage.player.Bind(bitmap.ID, preview.Animation)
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

func (media *mediaCacheState) beginAnimations(canvas *gfx.Canvas, main *previewView, ref *referencePaneState) {
	now := time.Now()
	mainPlayer, referencePlayer := &main.asyncImage.player, &ref.preview.asyncImage.player
	mainPlayer.Begin(now, canvas.ReduceMotion())

	referencePlayer.Begin(now, canvas.ReduceMotion())

	for _, img := range media.decodedImages {
		mainPlayer.Bind(img.bitmap.ID, img.animation)
	}
	for _, img := range ref.imageCache {
		referencePlayer.Bind(img.ID, img.Animation)
	}
}
