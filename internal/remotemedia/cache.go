// Package remotemedia owns a bounded, asynchronous HTTPS image cache. Merely
// looking up an image never permits a network request; Request is the consent
// boundary. The cache has no access to AI or image-host credentials.
package remotemedia

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io"
	"os"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"markstack/internal/aiclient"
	"markstack/internal/imagecodec"
)

type State uint8

const (
	Missing State = iota
	Loading
	Ready
	Failed
	Cached // bytes remain offline; decoded pixels were evicted from memory
)

var (
	ErrNotCached = errors.New("remote image is not available in the offline cache")
	ErrQueueFull = errors.New("remote image queue is full")
	ErrClosed    = errors.New("remote image cache is closed")
)

type Result struct {
	State  State
	Pixels imagecodec.Pixels
	Digest [32]byte
	Err    error
}

type cacheLimits struct {
	entries               int
	diskBytes, pixelBytes int64
}

const accessFlushInterval = 60 * time.Second

var defaultLimits = cacheLimits{entries: 512, diskBytes: 150 << 20, pixelBytes: 96 << 20}

type entry struct {
	Result
	used    uint64
	network bool
}
type diskEntry struct {
	Size     int64  `json:"size"`
	Digest   string `json:"digest"`
	Accessed int64  `json:"accessed"`
}
type job struct {
	key, url string
}

type Cache struct {
	mu              sync.Mutex
	entries         map[string]*entry
	clock           uint64
	pixelBytes      int64
	closed          bool
	ctx             context.Context
	cancel          context.CancelFunc
	jobs            chan job
	wg              sync.WaitGroup
	closeOnce       sync.Once
	changed         func()
	fetch           func(context.Context, string) ([]byte, error)
	limits          cacheLimits
	initialized     chan struct{}
	diskMu          sync.Mutex
	root            *os.Root
	disk            map[string]diskEntry
	diskBytes       int64
	dirtyAccess     map[string]struct{}
	lastAccessFlush time.Time
	now             func() time.Time
	probeHeader     func([]byte) error
	decodePixels    func([]byte) (imagecodec.Pixels, string, error)
	decodeImage     func([]byte) (image.Image, string, error)
	atomicWrites    atomic.Int64
}

// Open starts four workers and scans the private cache off the calling thread.
// changed may run on a worker and should only enqueue a UI repaint.
func Open(directory string, changed func()) (*Cache, error) {
	return openWith(directory, changed, fetchURL, defaultLimits)
}

type cacheHooks struct {
	now          func() time.Time
	probeHeader  func([]byte) error
	decodePixels func([]byte) (imagecodec.Pixels, string, error)
	decodeImage  func([]byte) (image.Image, string, error)
}

func openWith(directory string, changed func(), fetch func(context.Context, string) ([]byte, error), limits cacheLimits) (*Cache, error) {
	return openWithHooks(directory, changed, fetch, limits, cacheHooks{})
}

func openWithHooks(directory string, changed func(), fetch func(context.Context, string) ([]byte, error), limits cacheLimits, hooks cacheHooks) (*Cache, error) {
	if err := os.MkdirAll(directory, 0700); err != nil {
		return nil, err
	}
	info, err := os.Lstat(directory)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0 {
		return nil, errors.New("remote image cache must be a private directory")
	}
	root, err := os.OpenRoot(directory)
	if err != nil {
		return nil, err
	}
	opened, err := root.Stat(".")
	if err != nil || !os.SameFile(info, opened) {
		root.Close()
		return nil, errors.New("remote image cache directory changed")
	}
	if hooks.now == nil {
		hooks.now = time.Now
	}
	if hooks.probeHeader == nil {
		hooks.probeHeader = imagecodec.ProbeHeader
	}
	if hooks.decodePixels == nil {
		hooks.decodePixels = imagecodec.DecodePixels
	}
	if hooks.decodeImage == nil {
		hooks.decodeImage = imagecodec.Decode
	}
	ctx, cancel := context.WithCancel(context.Background())
	cache := &Cache{
		entries:         make(map[string]*entry),
		ctx:             ctx,
		cancel:          cancel,
		jobs:            make(chan job, limits.entries),
		changed:         changed,
		fetch:           fetch,
		limits:          limits,
		initialized:     make(chan struct{}),
		root:            root,
		disk:            make(map[string]diskEntry),
		dirtyAccess:     make(map[string]struct{}),
		lastAccessFlush: hooks.now(),
		now:             hooks.now,
		probeHeader:     hooks.probeHeader,
		decodePixels:    hooks.decodePixels,
		decodeImage:     hooks.decodeImage,
	}
	cache.wg.Add(1)
	go func() { defer cache.wg.Done(); cache.scan(); close(cache.initialized) }()
	for range 4 {
		cache.wg.Add(1)
		go cache.worker()
	}
	return cache, nil
}

func imageKey(raw string) (string, string, error) {
	parsed, err := aiclient.ValidateMediaURL(raw)
	if err != nil {
		return "", "", err
	}
	parsed.Fragment = ""
	canonical := parsed.String()
	return fmt.Sprintf("%x", sha256.Sum256([]byte(canonical))), canonical, nil
}

func (cache *Cache) Lookup(raw string) Result {
	key, _, err := imageKey(raw)
	if err != nil {
		return Result{State: Failed, Err: err}
	}
	cache.mu.Lock()
	defer cache.mu.Unlock()
	if cache.closed {
		return Result{State: Failed, Err: ErrClosed}
	}
	if found := cache.entries[key]; found != nil {
		cache.clock++
		found.used = cache.clock
		return found.Result
	}
	return Result{State: Missing}
}

// Request allows an asynchronous disk lookup or download. A failed image is
// not requested again until retry is true, preventing repeated paint requests.
func (cache *Cache) Request(raw string, retry bool) Result {
	return cache.request(raw, retry, true)
}

// RequestCached can decode a previously authorized disk entry in the background,
// but cannot make a network request. Missing cache entries remain Missing.
func (cache *Cache) RequestCached(raw string) Result {
	return cache.request(raw, false, false)
}

func (cache *Cache) request(raw string, retry, network bool) Result {
	key, canonical, err := imageKey(raw)
	if err != nil {
		return Result{State: Failed, Err: err}
	}
	cache.mu.Lock()
	defer cache.mu.Unlock()
	if cache.closed {
		return Result{State: Failed, Err: ErrClosed}
	}
	cache.clock++
	if found := cache.entries[key]; found != nil {
		found.used = cache.clock
		if found.State == Loading && network {
			found.network = true
		}
		if !network {
			return found.Result
		}
		if found.State == Loading || found.State == Ready && len(found.Pixels.Pix) > 0 || found.State == Failed && !retry {
			return found.Result
		}
		cache.pixelBytes -= int64(len(found.Pixels.Pix))
	} else if len(cache.entries) >= cache.limits.entries {
		var oldest string
		var age uint64 = ^uint64(0)
		for k, value := range cache.entries {
			if value.State != Loading && value.used < age {
				oldest, age = k, value.used
			}
		}
		if oldest == "" {
			return Result{State: Failed, Err: ErrQueueFull}
		}
		cache.pixelBytes -= int64(len(cache.entries[oldest].Pixels.Pix))
		delete(cache.entries, oldest)
	}
	result := Result{State: Loading}
	cache.entries[key] = &entry{Result: result, used: cache.clock, network: network}
	select {
	case cache.jobs <- job{key: key, url: canonical}:
	default:
		result = Result{State: Failed, Err: ErrQueueFull}
		cache.entries[key].Result = result
	}
	return result
}

func (cache *Cache) worker() {
	defer cache.wg.Done()
	select {
	case <-cache.initialized:
	case <-cache.ctx.Done():
		return
	}
	for {
		select {
		case <-cache.ctx.Done():
			return
		case task := <-cache.jobs:
			cache.load(task)
		}
	}
}

func (cache *Cache) load(task job) {
	ctx, cancel := context.WithTimeout(cache.ctx, 30*time.Second)
	defer cancel()
	data, err := cache.readDisk(task.key)
	fromDisk := err == nil
	if err != nil {
		cache.mu.Lock()
		network := cache.entries[task.key].network
		if !network {
			cache.entries[task.key].Result = Result{State: Missing, Err: ErrNotCached}
			cache.mu.Unlock()
			if cache.changed != nil {
				cache.changed()
			}
			return
		}
		cache.mu.Unlock()
		data, err = cache.fetch(ctx, task.url)
	}
	var pixels imagecodec.Pixels
	if err == nil {
		pixels, _, err = cache.decodePixels(data)
		if err != nil && fromDisk {
			cache.removeDisk(task.key)
		}
	}
	if err == nil && !fromDisk {
		err = cache.writeDisk(task.key, data)
	}
	cache.mu.Lock()
	if cache.closed {
		cache.mu.Unlock()
		return
	}
	result := Result{State: Ready, Pixels: pixels, Digest: sha256.Sum256(data), Err: err}
	if err != nil {
		result = Result{State: Failed, Err: err}
	}
	cache.clock++
	cache.entries[task.key] = &entry{Result: result, used: cache.clock}
	cache.pixelBytes += int64(len(result.Pixels.Pix))
	for cache.pixelBytes > cache.limits.pixelBytes {
		var oldest string
		var age uint64 = ^uint64(0)
		for key, value := range cache.entries {
			if key != task.key && len(value.Pixels.Pix) > 0 && value.used < age {
				oldest, age = key, value.used
			}
		}
		if oldest == "" {
			break
		}
		value := cache.entries[oldest]
		cache.pixelBytes -= int64(len(value.Pixels.Pix))
		value.Pixels = imagecodec.Pixels{}
		value.State = Cached
	}
	cache.mu.Unlock()
	if cache.changed != nil {
		cache.changed()
	}
}

// ReadCached validates bytes for an explicit offline export. It never fetches.
func (cache *Cache) ReadCached(raw string) ([]byte, error) {
	key, _, err := imageKey(raw)
	if err != nil {
		return nil, err
	}
	select {
	case <-cache.initialized:
	case <-cache.ctx.Done():
		return nil, ErrClosed
	}
	data, err := cache.readDisk(key)
	if err != nil {
		return nil, err
	}
	if _, _, err = cache.decodeImage(data); err != nil {
		cache.removeDisk(key)
		return nil, ErrNotCached
	}
	return data, nil
}

// CachedMeta returns the verified disk-cache digest and byte size for raw
// using only the in-memory disk index. It performs zero disk reads and returns
// ok=false when the image is not cached or the cache is closed.
func (cache *Cache) CachedMeta(raw string) (digest string, size int64, ok bool) {
	key, _, err := imageKey(raw)
	if err != nil {
		return "", 0, false
	}
	select {
	case <-cache.initialized:
	case <-cache.ctx.Done():
		return "", 0, false
	}
	cache.diskMu.Lock()
	defer cache.diskMu.Unlock()
	if cache.ctx.Err() != nil {
		return "", 0, false
	}
	entry, exists := cache.disk[key]
	if !exists || entry.Size <= 0 || !validKey(entry.Digest) {
		return "", 0, false
	}
	return entry.Digest, entry.Size, true
}

func (cache *Cache) Close() {
	cache.closeOnce.Do(func() {
		cache.mu.Lock()
		cache.closed = true
		cache.mu.Unlock()
		cache.cancel()
		cache.wg.Wait()
		cache.diskMu.Lock()
		cache.flushDirtyAccessLocked(cache.now())
		cache.root.Close()
		cache.diskMu.Unlock()
	})
}

func validKey(key string) bool {
	if len(key) != 64 {
		return false
	}
	decoded, err := hex.DecodeString(key)
	return err == nil && len(decoded) == 32 && strings.ToLower(key) == key
}

func (cache *Cache) scan() {
	cache.diskMu.Lock()
	defer cache.diskMu.Unlock()
	// Stream both passes so a stale or tampered cache directory cannot grow an
	// unbounded filename list or temporarily exceed the 512-entry memory index.
	for pass := 0; pass < 2; pass++ {
		directory, err := cache.root.Open(".")
		if err != nil {
			return
		}
		for {
			items, readErr := directory.ReadDir(128)
			for _, item := range items {
				if cache.ctx.Err() != nil {
					directory.Close()
					return
				}
				name := item.Name()
				if pass == 1 {
					if strings.HasSuffix(name, ".img") {
						key := strings.TrimSuffix(name, ".img")
						if validKey(key) {
							if _, ok := cache.disk[key]; !ok {
								cache.root.Remove(name)
							}
						}
					}
					continue
				}
				if strings.HasPrefix(name, "media-") && strings.HasSuffix(name, ".tmp") {
					cache.root.Remove(name)
					continue
				}
				if !strings.HasSuffix(name, ".json") {
					continue
				}
				key := strings.TrimSuffix(name, ".json")
				if !validKey(key) {
					continue
				}
				metadata, err := readRegular(cache.root, name, 1024)
				var value diskEntry
				if err != nil || json.Unmarshal(metadata, &value) != nil || value.Size <= 0 || value.Size > imagecodec.MaxBytes || !validKey(value.Digest) {
					cache.removeDiskLocked(key)
					continue
				}
				data, err := readRegular(cache.root, key+".img", imagecodec.MaxBytes)
				if err != nil || int64(len(data)) != value.Size || fmt.Sprintf("%x", sha256.Sum256(data)) != value.Digest {
					cache.removeDiskLocked(key)
					continue
				}
				if err = cache.probeHeader(data); err != nil {
					cache.removeDiskLocked(key)
					continue
				}
				cache.disk[key] = value
				cache.diskBytes += value.Size
				cache.pruneDiskLocked(0, 0, "")
			}
			if readErr != nil {
				break
			}
		}
		directory.Close()
	}
}

// CacheReadHook, when non-nil, observes remote image cache content reads at
// the disk boundary with the number of bytes returned before any error.
var CacheReadHook func(bytesRead int)

func readRegular(root *os.Root, name string, limit int64) ([]byte, error) {
	info, err := root.Lstat(name)
	if err != nil || !info.Mode().IsRegular() || info.Size() > limit {
		return nil, ErrNotCached
	}
	file, err := root.Open(name)
	if err != nil {
		return nil, ErrNotCached
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return nil, ErrNotCached
	}
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if CacheReadHook != nil {
		CacheReadHook(len(data))
	}
	if err != nil || int64(len(data)) > limit {
		return nil, ErrNotCached
	}
	return data, nil
}

func (cache *Cache) readDisk(key string) ([]byte, error) {
	cache.diskMu.Lock()
	defer cache.diskMu.Unlock()
	if cache.ctx.Err() != nil {
		return nil, ErrClosed
	}
	value, ok := cache.disk[key]
	if !ok {
		return nil, ErrNotCached
	}
	data, err := readRegular(cache.root, key+".img", imagecodec.MaxBytes)
	if err != nil || int64(len(data)) != value.Size || fmt.Sprintf("%x", sha256.Sum256(data)) != value.Digest {
		cache.removeDiskLocked(key)
		return nil, ErrNotCached
	}
	now := cache.now()
	value.Accessed = now.UnixNano()
	cache.disk[key] = value
	cache.dirtyAccess[key] = struct{}{}
	if now.Sub(cache.lastAccessFlush) >= accessFlushInterval {
		cache.flushDirtyAccessLocked(now)
	}
	return data, nil
}

func (cache *Cache) flushDirtyAccessLocked(now time.Time) {
	if len(cache.dirtyAccess) == 0 {
		cache.lastAccessFlush = now
		return
	}
	for key := range cache.dirtyAccess {
		value, ok := cache.disk[key]
		if !ok {
			delete(cache.dirtyAccess, key)
			continue
		}
		metadata, err := json.Marshal(value)
		if err != nil {
			delete(cache.dirtyAccess, key)
			continue
		}
		if err := cache.atomicWrite(key+".json", metadata); err == nil {
			delete(cache.dirtyAccess, key)
		}
	}
	cache.lastAccessFlush = now
}

func (cache *Cache) removeDisk(key string) {
	cache.diskMu.Lock()
	defer cache.diskMu.Unlock()
	cache.removeDiskLocked(key)
}
func (cache *Cache) removeDiskLocked(key string) {
	if value, ok := cache.disk[key]; ok {
		cache.diskBytes -= value.Size
		delete(cache.disk, key)
	}
	delete(cache.dirtyAccess, key)
	cache.root.Remove(key + ".img")
	cache.root.Remove(key + ".json")
}

func (cache *Cache) pruneDiskLocked(bytes int64, count int, keep string) {
	keys := make([]string, 0, len(cache.disk))
	for key := range cache.disk {
		if key != keep {
			keys = append(keys, key)
		}
	}
	sort.Slice(keys, func(i, j int) bool { return cache.disk[keys[i]].Accessed < cache.disk[keys[j]].Accessed })
	for _, key := range keys {
		if cache.diskBytes+bytes <= cache.limits.diskBytes && len(cache.disk)+count <= cache.limits.entries {
			break
		}
		cache.removeDiskLocked(key)
	}
}

func (cache *Cache) writeDisk(key string, data []byte) error {
	cache.diskMu.Lock()
	defer cache.diskMu.Unlock()
	if cache.ctx.Err() != nil {
		return ErrClosed
	}
	if int64(len(data)) > cache.limits.diskBytes {
		return imagecodec.ErrTooLarge
	}
	cache.removeDiskLocked(key)
	cache.pruneDiskLocked(int64(len(data)), 1, key)
	if err := cache.atomicWrite(key+".img", data); err != nil {
		return err
	}
	value := diskEntry{Size: int64(len(data)), Digest: fmt.Sprintf("%x", sha256.Sum256(data)), Accessed: cache.now().UnixNano()}
	metadata, _ := json.Marshal(value)
	if err := cache.atomicWrite(key+".json", metadata); err != nil {
		cache.root.Remove(key + ".img")
		return err
	}
	cache.disk[key] = value
	cache.diskBytes += value.Size
	delete(cache.dirtyAccess, key)
	return nil
}

func (cache *Cache) atomicWrite(name string, data []byte) error {
	cache.atomicWrites.Add(1)
	// The root confines every path; a random exclusive temporary file prevents
	// either a stale crash file or a symlink from being followed while writing.
	temporary := "media-" + rand.Text() + ".tmp"
	file, err := cache.root.OpenFile(temporary, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	defer cache.root.Remove(temporary)
	info, err := cache.root.Lstat(temporary)
	opened, statErr := file.Stat()
	if err != nil || statErr != nil || !os.SameFile(info, opened) {
		file.Close()
		return errors.New("remote image cache directory changed")
	}
	if _, err = file.Write(data); err == nil {
		err = file.Sync()
	}
	closeErr := file.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return cache.root.Rename(temporary, name)
}
