package main

import (
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/vivaui/viva/gfx"

	"markstack/internal/aiclient"
	"markstack/internal/markdownmedia"
	"markstack/internal/remotemedia"
	"markstack/internal/session"
)

type remoteImageState struct {
	cache   *remotemedia.Cache
	version atomic.Uint64
	seen    uint64
	release func()
	err     error
}

type sharedRemoteImages struct {
	cache     *remotemedia.Cache
	listeners map[*remoteImageState]func()
	closing   chan struct{}
}

var remoteImageCaches struct {
	sync.Mutex
	entries map[string]*sharedRemoteImages
}

func remoteImageCacheDirectory() (string, error) {
	if path := os.Getenv("MARKSTACK_REMOTE_IMAGE_CACHE"); path != "" {
		return filepath.Abs(path)
	}
	if os.Getenv("VIVA_HEADLESS") == "1" {
		return "", errors.New("remote image cache is disabled in headless mode without an isolated path")
	}
	base, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "MarkStack", "remote-images"), nil
}

// A process shares one cache and its four workers across all native windows.
// Worker callbacks publish only a generation and an invalidation, never touch
// a document, selection, or a UI-owned bitmap map.
func ensureRemoteImages(state *model) *remoteImageState {
	if state.media.remote != nil {
		return state.media.remote
	}
	owner := &remoteImageState{}
	state.media.remote = owner
	directory, err := remoteImageCacheDirectory()
	if err != nil {
		owner.err = err
		return owner
	}
	remoteImageCaches.Lock()
	if remoteImageCaches.entries == nil {
		remoteImageCaches.entries = make(map[string]*sharedRemoteImages)
	}
	shared := remoteImageCaches.entries[directory]
	for shared != nil && shared.closing != nil {
		done := shared.closing
		remoteImageCaches.Unlock()
		<-done
		remoteImageCaches.Lock()
		shared = remoteImageCaches.entries[directory]
	}
	if shared == nil {
		shared = &sharedRemoteImages{listeners: make(map[*remoteImageState]func())}
		cache, openErr := remotemedia.Open(directory, func() {
			remoteImageCaches.Lock()
			callbacks := make([]func(), 0, len(shared.listeners))
			for listener, invalidate := range shared.listeners {
				listener.version.Add(1)
				callbacks = append(callbacks, invalidate)
			}
			remoteImageCaches.Unlock()
			for _, invalidate := range callbacks {
				invalidate()
			}
		})
		if openErr != nil {
			remoteImageCaches.Unlock()
			owner.err = openErr
			return owner
		}
		shared.cache = cache
		remoteImageCaches.entries[directory] = shared
	}
	shared.listeners[owner] = state.invalidator.Invalidate
	owner.cache = shared.cache
	remoteImageCaches.Unlock()
	owner.release = func() {
		remoteImageCaches.Lock()
		delete(shared.listeners, owner)
		last := len(shared.listeners) == 0
		if last {
			shared.closing = make(chan struct{})
		}
		remoteImageCaches.Unlock()
		if last {
			shared.cache.Close()
			remoteImageCaches.Lock()
			delete(remoteImageCaches.entries, directory)
			close(shared.closing)
			remoteImageCaches.Unlock()
		}
	}
	state.runtime.shutdownHooks = append(state.runtime.shutdownHooks, owner.release)
	return owner
}

func syncRemoteImageResults(state *model) {
	owner := state.media.remote
	if owner != nil && owner.seen != owner.version.Load() {
		owner.seen = owner.version.Load()
		state.media.markdownBlocks = nil
		state.media.markdownInlineBlocks = nil
		state.html.images = nil
	}
}

func isRemoteImage(destination string) bool {
	return strings.HasPrefix(strings.ToLower(destination), "https:") || strings.HasPrefix(strings.ToLower(destination), "http:")
}

func remotePreviewImage(state *model, destination string) (gfx.Bitmap, remotemedia.Result) {
	owner := ensureRemoteImages(state)
	if owner.err != nil {
		return gfx.Bitmap{}, remotemedia.Result{State: remotemedia.Failed, Err: owner.err}
	}
	result := owner.cache.RequestCached(destination)
	if state.preferences.AllowRemoteImages && (result.State == remotemedia.Missing || result.State == remotemedia.Loading) {
		result = owner.cache.Request(destination, false)
	}
	if result.State != remotemedia.Ready {
		return gfx.Bitmap{}, result
	}
	id := binary.LittleEndian.Uint64(result.Digest[:8])
	if id == 0 {
		id = 1
	}
	pixels := result.Pixels
	return gfx.Bitmap{Pix: pixels.Pix, Width: pixels.Width, Height: pixels.Height, Stride: pixels.Stride, ID: id}, result
}

func remoteImageLabel(state *model, destination string) string {
	owner := state.media.remote
	if _, err := aiclient.ValidateMediaURL(destination); err != nil {
		return state.local("远程图片：仅支持公共 HTTPS 地址", "Remote image: public HTTPS required")
	}
	if owner == nil || owner.cache == nil {
		return state.local("远程图片 · 点击加载", "Remote image · Click to load")
	}
	result := owner.cache.Lookup(destination)
	switch result.State {
	case remotemedia.Cached:
		return state.local("远程图片已缓存 · 点击显示", "Remote image cached · Click to display")
	case remotemedia.Loading:
		return state.local("远程图片 · 正在加载…", "Remote image · Loading…")
	case remotemedia.Failed:
		message := state.local("远程图片加载失败 · 点击重试", "Remote image failed · Click to retry")
		if result.Err != nil {
			message += " · " + result.Err.Error()
		}
		return message
	default:
		return state.local("远程图片 · 点击加载", "Remote image · Click to load")
	}
}

func requestRemoteImage(state *model, current *session.Document, destination string) error {
	if current == nil || current != state.session.Current() {
		return errors.New("image document changed")
	}
	present := false
	for _, reference := range markdownmedia.ImageReferences([]byte(current.Editor.CommittedString())) {
		if reference.Destination == destination {
			present = true
			break
		}
	}
	if !present {
		return errors.New("image reference changed")
	}
	owner := ensureRemoteImages(state)
	if owner.err != nil {
		return owner.err
	}
	result := owner.cache.Request(destination, true)
	owner.version.Add(1)
	state.invalidator.Invalidate()
	return result.Err
}
