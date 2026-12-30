package main

import (
	"context"
	"encoding/binary"
	"image"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vivaui/viva/gfx"

	"markstack/internal/imagecodec"
	"markstack/internal/markdownmedia"
	"markstack/internal/markdownsyntax"
	"markstack/internal/mediadecode"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

type previewAsyncImageState struct {
	player imagecodec.Player
	dims   map[string]image.Point
	pool   *mediadecode.Pool
	probes map[string]imageProbe
	force  bool
	frame  func()
}

func (view *previewView) asyncImages() bool { return !testing.Testing() || view.asyncImage.force }

func (view *previewView) initImagePool(state *model, options mediadecode.Options) {
	if view.asyncImage.pool != nil || state.runtime.isClosed() {
		return
	}
	view.asyncImage.pool = mediadecode.New(options)
	state.runtime.shutdownHooks = append(state.runtime.shutdownHooks, view.asyncImage.pool.Close)
	// Height is queried for every visible frame, including cached scroll frames.
	// Re-probing here refreshes revisions and promotes queued images after scrolling.
	view.asyncImage.frame = func() { view.refreshAsyncImages(state) }
}
func (view *previewView) refreshAsyncImages(state *model) {
	current := state.session.Current()
	if current == nil || state.runtime.isClosed() {
		return
	}
	previewImageTargetCache.mu.Lock()
	var keys []previewImageTargetKey
	if previewImageTargetCache.entries != nil {
		// The bounded cache exposes iteration through DeleteFunc without removal.
		previewImageTargetCache.entries.DeleteFunc(func(k previewImageTargetKey, _ previewImageTargetEntry) bool {
			if k.owner == &state.media && k.docPath == current.Path {
				keys = append(keys, k)
			}
			return false
		})
	}
	previewImageTargetCache.mu.Unlock()
	for _, k := range keys {
		if _, ok := view.asyncBitmap(state, current, k.dest); !ok {
			state.media.markdownBlocks = nil
			view.layoutKey = previewLayoutKey{}
		}
	}
}
func imageDimensionKey(path, destination string) string { return path + "\x00" + destination }
func (view *previewView) rememberImageDimensions(key string, size image.Point) {
	if size.X <= 0 || size.Y <= 0 {
		return
	}
	if view.asyncImage.dims == nil {
		view.asyncImage.dims = make(map[string]image.Point)
	}
	if _, ok := view.asyncImage.dims[key]; !ok && len(view.asyncImage.dims) >= 512 {
		for k := range view.asyncImage.dims {
			delete(view.asyncImage.dims, k)
			break
		}
	}
	view.asyncImage.dims[key] = size
}
func (view *previewView) imagePosition(state *model, destination string) (int, float32, float32) {
	for i, b := range state.parsed.Blocks {
		source := state.media.markdownSource
		if b.Start < 0 || b.End > len(source) || !strings.Contains(source[b.Start:b.End], destination) {
			continue
		}
		if i < len(view.blocks) {
			v := view.blocks[i]
			return i, v.top, v.height
		}
		return i, float32(i) * 196, 192
	}
	return -1, 0, 192
}
func (view *previewView) imagePriority(state *model, destination string) (mediadecode.Priority, uint64) {
	index, top, height := view.imagePosition(state, destination)
	screen := max(float32(1), state.previewRect.Height)
	if top+height >= state.previewScroll-screen && top <= state.previewScroll+2*screen {
		return mediadecode.PriorityViewport, decodedImageUseSeq.Add(1)
	}
	return mediadecode.PriorityPrefetch, uint64(max(index, 0))
}

// maxImageProbeConcurrency bounds concurrent metadata probes per frame.
const maxImageProbeConcurrency = 16

// imageProbe is one frame's zero-byte authority result. Prepared probes spare
// repeated root walks when several blocks reference the same frame.
type imageProbe struct {
	ok       bool
	resolved string
	info     os.FileInfo
	job      mediadecode.JobKey
}

// settledImage reports whether the cached revision still matches on disk. Such
// references need neither a probe nor a decode, so they are left out of the
// batch probe set and answered by the metadata fast path during layout.
func (view *previewView) settledImage(state *model, current *session.Document, destination string) bool {
	key := previewImageTargetKey{owner: &state.media, root: state.session.Root, docPath: current.Path, dest: destination}
	previewImageTargetCache.mu.Lock()
	cached, _ := previewImageTargetCache.entries.Get(key)
	previewImageTargetCache.mu.Unlock()
	if cached.pending || !cached.ok || cached.failure != "" || cached.resolvedAbs == "" {
		return false
	}
	info, err := os.Stat(cached.resolvedAbs)
	return err == nil && info.Mode().IsRegular() && info.Size() == cached.size && info.ModTime().UnixNano() == cached.modTimeNano
}

// beginImageProbes validates every local reference of the next projection
// before any decode is queued. Unsafe or missing assets are recorded as
// failures and never reach the pool.
func (view *previewView) beginImageProbes(state *model, current *session.Document, destinations []string) {
	view.asyncImage.probes = nil
	if current == nil || len(destinations) == 0 {
		return
	}
	seen := make(map[string]struct{}, len(destinations))
	unique := destinations[:0]
	for _, destination := range destinations {
		if markdownmedia.IsRemoteImage(destination) {
			continue
		}
		if _, ok := seen[destination]; ok {
			continue
		}
		seen[destination] = struct{}{}
		if view.settledImage(state, current, destination) {
			continue
		}
		unique = append(unique, destination)
	}
	if len(unique) == 0 {
		return
	}
	access := markdownmedia.Access{Root: state.session.Root, Path: current.Path, Saved: current.SavedLocation(), Roots: append([]string(nil), state.imageHost.cfg.Local.AuthorizedRoots...)}
	results := make([]imageProbe, len(unique))
	// One verified asset root serves every document-relative probe of this
	// frame, so a cold frame pays one root walk instead of one per image.
	keys := make([]string, len(unique))
	for i, destination := range unique {
		if !workspace.IsFileURI(destination) {
			keys[i] = markdownmedia.LocalImageKey(destination)
		}
	}
	for i, probe := range workspace.ProbeAssetsWithPath(access.Root, access.Path, access.Saved, keys) {
		if probe.Err != nil || probe.Resolved == "" || probe.Info == nil || probe.Info.Size() > imagecodec.MaxBytes {
			continue
		}
		results[i] = imageProbe{ok: true, resolved: probe.Resolved, info: probe.Info, job: mediadecode.JobKey{CleanPath: filepath.Clean(probe.Resolved), ModTimeNano: probe.Info.ModTime().UnixNano(), Size: probe.Info.Size()}}
	}
	var wg sync.WaitGroup
	sem := make(chan struct{}, maxImageProbeConcurrency)
	for i, destination := range unique {
		// References the batch could not settle (file:// URIs, authorized
		// roots, encoded or wiki-link spellings) keep the per-reference
		// resolver so the authority semantics stay exactly the same.
		if results[i].ok {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			_, resolved, err := access.ResolveImage(destination, true)
			if err != nil {
				return
			}
			if workspace.IsFileURI(destination) {
				resolved, err = workspace.FileImagePath(destination)
			}
			if err != nil || resolved == "" {
				return
			}
			info, err := os.Stat(resolved)
			if err != nil || !info.Mode().IsRegular() || info.Size() > imagecodec.MaxBytes {
				return
			}
			results[i] = imageProbe{ok: true, resolved: resolved, info: info, job: mediadecode.JobKey{CleanPath: filepath.Clean(resolved), ModTimeNano: info.ModTime().UnixNano(), Size: info.Size()}}
		}()
	}
	wg.Wait()
	view.asyncImage.probes = make(map[string]imageProbe, len(unique))
	for i, destination := range unique {
		view.asyncImage.probes[destination] = results[i]
	}
}

func (view *previewView) imageProbeFor(destination string) (imageProbe, bool) {
	if view.asyncImage.probes == nil {
		return imageProbe{}, false
	}
	probe, ok := view.asyncImage.probes[destination]
	return probe, ok
}

func (view *previewView) asyncBitmap(state *model, current *session.Document, destination string) (gfx.Bitmap, bool) {
	access := markdownmedia.Access{Root: state.session.Root, Path: current.Path, Saved: current.SavedLocation(), Roots: append([]string(nil), state.imageHost.cfg.Local.AuthorizedRoots...)}
	key := previewImageTargetKey{owner: &state.media, root: access.Root, docPath: current.Path, dest: destination}
	// A settled revision is confirmed by metadata alone. The zero-byte root
	// probe runs only when the entry is missing or the file revision moved.
	previewImageTargetCache.mu.Lock()
	cached, _ := previewImageTargetCache.entries.Get(key)
	previewImageTargetCache.mu.Unlock()
	if cached.ok && !cached.pending && cached.resolvedAbs != "" && cached.failure == "" {
		if info, err := os.Stat(cached.resolvedAbs); err == nil && info.Mode().IsRegular() && info.Size() == cached.size && info.ModTime().UnixNano() == cached.modTimeNano {
			if decoded, ok := state.media.decodedImages[cached.digest]; ok && decoded.size == cached.dataSize {
				return decoded.bitmap, true
			}
		}
	}
	gen := state.runtime.windowGen.Load()
	old := gfx.Bitmap{}
	if cached.ok {
		old = state.media.decodedImages[cached.digest].bitmap
	}
	priority, seq := view.imagePriority(state, destination)
	// A job already in flight needs no further probing; re-submitting the same
	// revision promotes it in place when the viewport moved.
	if cached.pending && cached.generation == gen && view.asyncImage.pool != nil && view.asyncImage.pool.Pending(cached.job) {
		view.asyncImage.pool.Submit(cached.job, priority, seq, nil)
		return old, true
	}
	var resolved string
	var info os.FileInfo
	var job mediadecode.JobKey
	if probe, prepared := view.imageProbeFor(destination); prepared {
		if !probe.ok {
			return gfx.Bitmap{}, false
		}
		resolved, info, job = probe.resolved, probe.info, probe.job
	} else {
		_, probeResolved, err := access.ResolveImage(destination, true)
		if err != nil {
			return gfx.Bitmap{}, false
		}
		resolved = probeResolved
		if workspace.IsFileURI(destination) {
			resolved, err = workspace.FileImagePath(destination)
		}
		if err != nil || resolved == "" {
			return gfx.Bitmap{}, false
		}
		if info, err = os.Stat(resolved); err != nil || !info.Mode().IsRegular() || info.Size() > imagecodec.MaxBytes {
			return gfx.Bitmap{}, false
		}
		job = mediadecode.JobKey{CleanPath: filepath.Clean(resolved), ModTimeNano: info.ModTime().UnixNano(), Size: info.Size()}
	}
	if cached.job == job && cached.generation == gen {
		if cached.failure != "" {
			if time.Since(cached.checkedAt) < imageNegativeCacheTTL {
				return old, old.Width > 0
			}
		} else if old.Width > 0 {
			return old, true
		}
	}
	view.initImagePool(state, mediadecode.Options{})
	if view.asyncImage.pool == nil {
		return old, false
	}
	cached.pending = true
	cached.job = job
	cached.generation = gen
	cached.checkedAt = time.Now()
	cached.failure = ""
	storePreviewImageTarget(key, cached)
	// This immutable authority snapshot is the only data the worker reads.
	reader := func(k mediadecode.JobKey) ([]byte, error) {
		before, e := os.Stat(k.CleanPath)
		if e != nil {
			return nil, e
		}
		if !os.SameFile(info, before) || before.Size() != k.Size || before.ModTime().UnixNano() != k.ModTimeNano {
			return nil, mediadecode.ErrChanged
		}
		data, _, e := access.ResolveImage(destination, false)
		if e != nil {
			return nil, e
		}
		after, e := os.Stat(k.CleanPath)
		if e != nil {
			return nil, e
		}
		if !os.SameFile(before, after) || after.Size() != k.Size || after.ModTime().UnixNano() != k.ModTimeNano {
			return nil, mediadecode.ErrChanged
		}
		return data, nil
	}
	docID := current.ID
	view.asyncImage.pool.SubmitWithReader(job, priority, seq, reader, func(res mediadecode.Result) {
		if res.Err == mediadecode.ErrEvicted {
			return
		}
		// Capture the submission generation. dispatchUIAsync also guards the queued
		// generation, covering both completion-before-close and completion-after-close.
		ctx, cancel := context.WithTimeout(context.Background(), uiDispatchTimeout)
		defer cancel()
		finished := make(chan struct{})
		err := state.dispatchUIAsync(ctx, func() {
			defer close(finished)
			if gen != state.runtime.windowGen.Load() {
				return
			}
			active := state.session.Current()
			if active == nil || active.ID != docID || active.Path != key.docPath {
				return
			}
			previewImageTargetCache.mu.Lock()
			entry, _ := previewImageTargetCache.entries.Get(key)
			previewImageTargetCache.mu.Unlock()
			if entry.job != res.Key || entry.generation != gen {
				return
			}
			entry.pending = false
			entry.checkedAt = time.Now()
			if res.Err != nil {
				entry.failure = res.Err.Error()
				storePreviewImageTarget(key, entry)
			} else {
				// Revalidate authority and revision on the UI thread before publishing.
				_, _, e := access.ResolveImage(destination, true)
				latest, se := os.Stat(res.Key.CleanPath)
				if e != nil || se != nil || latest.Size() != res.Key.Size || latest.ModTime().UnixNano() != res.Key.ModTimeNano {
					entry.failure = mediadecode.ErrChanged.Error()
					storePreviewImageTarget(key, entry)
				} else {
					bitmap := bitmapFromImageResult(res)
					storeDecodedImage(&state.media.decodedImages, res.Digest, bitmap, res.DataSize, res.Animation)
					entry.ok = true
					entry.digest = res.Digest
					entry.dataSize = res.DataSize
					entry.resolvedAbs = res.Key.CleanPath
					entry.size = res.Key.Size
					entry.modTimeNano = res.Key.ModTimeNano
					storePreviewImageTarget(key, entry)
					view.rememberImageDimensions(imageDimensionKey(key.docPath, destination), image.Pt(bitmap.Width, bitmap.Height))
					view.completeImageGeometry(state, destination, bitmap)
					state.html.images = nil
				}
			}
			state.media.markdownBlocks = nil
			view.layoutKey = previewLayoutKey{}
			state.invalidator.Invalidate()
		})
		if err != nil {
			return
		}
		ticker := time.NewTicker(10 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-finished:
				return
			case <-state.runtime.uiDone:
				return
			case <-ctx.Done():
				return
			case <-ticker.C:
				if gen != state.runtime.windowGen.Load() {
					return
				}
			}
		}
	})
	return old, true
}
func bitmapFromImageResult(res mediadecode.Result) gfx.Bitmap {
	id := binary.LittleEndian.Uint64(res.Digest[:8])
	if id == 0 {
		id = 1
	}
	p := res.Pixels
	return gfx.Bitmap{Pix: p.Pix, Width: p.Width, Height: p.Height, Stride: p.Stride, ID: id}
}
func (view *previewView) prepareAsyncImages(images map[int]markdownPreviewImage, mixed map[int][]inlinePreviewPart, source, path string, failed map[string]bool) {
	if !view.asyncImages() {
		return
	}
	prepare := func(img *markdownPreviewImage) {
		if markdownmedia.IsRemoteImage(img.ref.Destination) {
			return
		}
		img.async = true
		img.dimensions = view.asyncImage.dims[imageDimensionKey(path, img.ref.Destination)]
		if img.dimensions.X == 0 && img.ref.Start >= 0 && img.ref.End <= len(source) {
			img.dimensions = markdownsyntax.HTMLImageDimensions(source[img.ref.Start:img.ref.End])
		}
		if img.bitmap.Width > 0 {
			img.remoteLabel = ""
		} else {
			img.remoteLabel = view.localText("图片加载中", "Image loading")
			if failed[img.ref.Destination] {
				img.remoteLabel = view.localText("图片不可用", "Image unavailable")
			}
		}
	}
	for i, img := range images {
		prepare(&img)
		images[i] = img
	}
	for i, parts := range mixed {
		for j := range parts {
			if parts[j].text == "" {
				prepare(&parts[j].markdownPreviewImage)
			}
		}
		mixed[i] = parts
	}
}
func (view *previewView) asyncImageGeometry(layout *previewBlock, img markdownPreviewImage, width float32) {
	if !img.async {
		return
	}
	dimensions := img.dimensions
	if img.bitmap.Width > 0 {
		dimensions = image.Pt(img.bitmap.Width, img.bitmap.Height)
	}
	w, h := width, float32(180)
	if dimensions.X > 0 && dimensions.Y > 0 {
		w = min(width, float32(dimensions.X))
		if img.widthPx > 0 {
			w = min(width, float32(img.widthPx))
		} else if img.widthPct > 0 {
			w = width * float32(img.widthPct) / 100
		}
		h = w * float32(dimensions.Y) / float32(dimensions.X)
	}
	layout.imageWidth, layout.imageHeight = w, h
	layout.height = h + 12
	layout.baseHeight = layout.height
}
func (view *previewView) completeImageGeometry(state *model, destination string, bitmap gfx.Bitmap) {
	// Update every occurrence exactly once before rebuilding. Multiple callbacks
	// in one UI drain then observe the already-adjusted positions and heights.
	for i, img := range view.lazy.images {
		if img.ref.Destination != destination || i >= len(view.blocks) {
			continue
		}
		block := &view.blocks[i]
		oldHeight, oldBottom := block.height, block.top+block.height
		img.bitmap = bitmap
		img.remoteLabel = ""
		img.async = true
		view.lazy.images[i] = img
		view.asyncImageGeometry(block, img, block.width)
		dh := block.height - oldHeight
		if dh != 0 {
			view.shiftBlocks(i+1, dh)
			if oldBottom <= state.previewScroll {
				state.previewScroll = max(0, state.previewScroll+dh)
			}
		}
	}
}

func (view *previewView) Height() float32 {
	if view.asyncImage.frame != nil {
		view.asyncImage.frame()
	}
	return view.height
}
