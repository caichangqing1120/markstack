package workspace

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"markstack/internal/fswatch"
)

type vaultDaemonEntry struct {
	daemon    *VaultDaemon
	refs      int
	canonical string
	aliases   []string
}

var (
	vaultDaemonRegistryMu sync.Mutex
	vaultDaemonRegistry   = make(map[string]*vaultDaemonEntry) // keyed by canonical abs path
	vaultDaemonRawIndex   = make(map[string]*vaultDaemonEntry) // keyed by cleaned raw, abs, and canonical paths
	vaultDaemonMissCache  = make(map[string]struct{})
	vaultDaemonRegGen     uint64
	vaultEvalSymlinks     = filepath.EvalSymlinks
)

func resolveVaultRootKeys(root string) (rawKey, absKey, canonical string, err error) {
	trimmed := strings.TrimSpace(root)
	if trimmed == "" {
		return "", "", "", os.ErrNotExist
	}
	rawKey = filepath.Clean(trimmed)
	abs, err := filepath.Abs(rawKey)
	if err != nil {
		return "", "", "", err
	}
	absKey = filepath.Clean(abs)
	canonical = absKey
	if eval, evalErr := vaultEvalSymlinks(absKey); evalErr == nil {
		canonical = filepath.Clean(eval)
	}
	return rawKey, absKey, canonical, nil
}
func registerDaemonAliasesLocked(entry *vaultDaemonEntry, keys ...string) {
	for _, key := range keys {
		if key == "" {
			continue
		}
		delete(vaultDaemonMissCache, key)
		if existing := vaultDaemonRawIndex[key]; existing == entry {
			continue
		}
		vaultDaemonRawIndex[key] = entry
		entry.aliases = append(entry.aliases, key)
	}
}
func unregisterDaemonEntryLocked(entry *vaultDaemonEntry) {
	if entry == nil {
		return
	}
	if vaultDaemonRegistry[entry.canonical] == entry {
		delete(vaultDaemonRegistry, entry.canonical)
	}
	for _, alias := range entry.aliases {
		if vaultDaemonRawIndex[alias] == entry {
			delete(vaultDaemonRawIndex, alias)
		}
	}
	entry.aliases = nil
}
func (d *VaultDaemon) maxTextBytes() int64 {
	if d.maxTextBytesOverride > 0 {
		return d.maxTextBytesOverride
	}
	return maxVaultDaemonTextBytes
}
func (d *VaultDaemon) maxSectionTokenBytes() int64 {
	if d.maxSectionTokenBytesOverride > 0 {
		return d.maxSectionTokenBytesOverride
	}
	return maxVaultSectionTokenBytes
}
func (d *VaultDaemon) maxSectionTokenEntries() int64 {
	if d.maxSectionTokenEntriesOverride > 0 {
		return d.maxSectionTokenEntriesOverride
	}
	return maxVaultSectionTokenEntries
}
func (d *VaultDaemon) publishInterval() time.Duration {
	if d.publishIntervalOverride > 0 {
		return d.publishIntervalOverride
	}
	return vaultSnapshotPublishInterval
}
func (d *VaultDaemon) dirtyDebounce() time.Duration {
	if d.dirtyDebounceOverride > 0 {
		return d.dirtyDebounceOverride
	}
	if d.dirtyDebounceOverride < 0 {
		return 0
	}
	return vaultDirtyDebounce
}

// OpenVaultIndex starts a dedicated background VaultIndex for root. Call Close to stop it.
func OpenVaultIndex(ctx context.Context, root string, opts VaultIndexOptions) *VaultIndex {
	if strings.TrimSpace(root) == "" {
		return nil
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return nil
	}
	if eval, evalErr := vaultEvalSymlinks(absRoot); evalErr == nil {
		absRoot = eval
	}
	if opts.BatchSize <= 0 {
		opts.BatchSize = vaultIndexBatchSize
	}
	if opts.PollInterval <= 0 {
		opts.PollInterval = 5 * time.Second
	}
	if ctx == nil {
		ctx = context.Background()
	}
	wctx, cancel := context.WithCancel(ctx)
	d := &VaultDaemon{
		root:        absRoot,
		notes:       make(map[string]*VaultNoteEntry),
		docFreq:     make(map[string]int),
		dirtySet:    make(map[string]struct{}, 32),
		dirtySignal: make(chan struct{}, 1),
		readyCh:     make(chan struct{}),
		opts:        opts,
		cancel:      cancel,
	}
	d.snap.Store(&VaultSnapshot{Notes: map[string]*VaultNoteEntry{}, DocFreq: map[string]int{}, AvgChunkLen: 1})
	if !opts.DisableWatcher {
		if w, wErr := fswatch.New(absRoot, fswatch.Options{PollInterval: opts.PollInterval}); wErr == nil {
			d.watcher = w
		}
	}
	d.wg.Add(1)
	go d.backgroundLoop(wctx)
	return d
}
func getOrCreateVaultDaemon(root string, acquire bool) (*VaultDaemon, error) {
	rawKey, absKey, canonical, err := resolveVaultRootKeys(root)
	if err != nil {
		return nil, err
	}
	vaultDaemonRegistryMu.Lock()
	entry, exists := vaultDaemonRegistry[canonical]
	if !exists {
		vaultDaemonRegistryMu.Unlock()
		if info, statErr := os.Stat(canonical); statErr != nil || !info.IsDir() {
			if statErr != nil {
				return nil, statErr
			}
			return nil, os.ErrInvalid
		}
		vaultDaemonRegistryMu.Lock()
		entry, exists = vaultDaemonRegistry[canonical]
		if !exists {
			daemon := OpenVaultIndex(context.Background(), canonical, VaultIndexOptions{})
			if daemon == nil {
				vaultDaemonRegistryMu.Unlock()
				return nil, os.ErrInvalid
			}
			daemon.inReg = true
			entry = &vaultDaemonEntry{
				daemon:    daemon,
				canonical: canonical,
			}
			vaultDaemonRegistry[canonical] = entry
			vaultDaemonRegGen++
			clear(vaultDaemonMissCache)
		}
	}
	registerDaemonAliasesLocked(entry, rawKey, absKey, canonical)
	if acquire {
		entry.refs++
	}
	daemon := entry.daemon
	vaultDaemonRegistryMu.Unlock()
	return daemon, nil
}

// GetVaultDaemon returns the singleton background VaultDaemon for root WITHOUT performing
// any blocking filesystem Sync on the caller's thread. It does not increment the reference
// count, keeping existing read-only callers compatible with AcquireVaultDaemon/ReleaseVaultDaemon.
func GetVaultDaemon(root string) (*VaultDaemon, error) {
	return getOrCreateVaultDaemon(root, false)
}

// AcquireVaultDaemon returns the singleton background VaultDaemon for root and increments
// its owner reference count. Call ReleaseVaultDaemon with the same root when done.
func AcquireVaultDaemon(root string) (*VaultDaemon, error) {
	return getOrCreateVaultDaemon(root, true)
}
func releaseVaultDaemonEntry(root string, onlyIfUnreferenced bool) *VaultDaemon {
	trimmed := strings.TrimSpace(root)
	if trimmed == "" {
		return nil
	}
	rawKey := filepath.Clean(trimmed)
	vaultDaemonRegistryMu.Lock()
	entry := vaultDaemonRawIndex[rawKey]
	if entry == nil {
		if len(vaultDaemonRegistry) == 0 {
			vaultDaemonRegistryMu.Unlock()
			return nil
		}
		vaultDaemonRegistryMu.Unlock()
		_, _, canonical, err := resolveVaultRootKeys(root)
		if err != nil {
			return nil
		}
		vaultDaemonRegistryMu.Lock()
		entry = vaultDaemonRegistry[canonical]
	}
	if entry == nil {
		vaultDaemonRegistryMu.Unlock()
		return nil
	}
	if onlyIfUnreferenced {
		if entry.refs > 0 {
			vaultDaemonRegistryMu.Unlock()
			return nil
		}
	} else if entry.refs > 0 {
		entry.refs--
	}
	if entry.refs > 0 {
		vaultDaemonRegistryMu.Unlock()
		return nil
	}
	unregisterDaemonEntryLocked(entry)
	d := entry.daemon
	vaultDaemonRegistryMu.Unlock()
	return d
}

// ReleaseVaultDaemon decrements the reference count for root's registered daemon, closing
// and unregistering it once the reference count reaches zero.
func ReleaseVaultDaemon(root string) {
	if d := releaseVaultDaemonEntry(root, false); d != nil {
		_ = d.Close()
	}
}

// ReleaseVaultDaemonAsync decrements the reference count synchronously (and unregisters
// immediately when it hits zero so PeekVaultDaemon returns nil right away), then closes
// the daemon on a background goroutine so UI callers do not block on watcher shutdown.
// It returns a channel closed once Close finishes, or nil if no daemon was closed.
func ReleaseVaultDaemonAsync(root string) <-chan struct{} {
	return closeDaemonAsync(releaseVaultDaemonEntry(root, false))
}

// ReleaseVaultDaemonIfUnreferencedAsync unregisters and asynchronously closes root's
// daemon only if it currently has zero AcquireVaultDaemon owners (e.g. started via
// GetVaultDaemon). Active refcounted owners are never disturbed.
func ReleaseVaultDaemonIfUnreferencedAsync(root string) <-chan struct{} {
	return closeDaemonAsync(releaseVaultDaemonEntry(root, true))
}
func closeDaemonAsync(d *VaultDaemon) <-chan struct{} {
	if d == nil {
		return nil
	}
	EvictVaultIndex(d.root)
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = d.Close()
	}()
	return done
}

// PeekVaultDaemon returns an already-registered VaultDaemon for root without starting one.
// Cleaned raw and canonical keys (and misses for the current registry generation) are cached
// so per-frame calls do not execute filepath.EvalSymlinks.
func PeekVaultDaemon(root string) *VaultDaemon {
	trimmed := strings.TrimSpace(root)
	if trimmed == "" {
		return nil
	}
	rawKey := filepath.Clean(trimmed)
	vaultDaemonRegistryMu.Lock()
	if entry := vaultDaemonRawIndex[rawKey]; entry != nil {
		d := entry.daemon
		vaultDaemonRegistryMu.Unlock()
		return d
	}
	if len(vaultDaemonRegistry) == 0 {
		vaultDaemonRegistryMu.Unlock()
		return nil
	}
	if _, missed := vaultDaemonMissCache[rawKey]; missed {
		vaultDaemonRegistryMu.Unlock()
		return nil
	}
	vaultDaemonRegistryMu.Unlock()

	abs, err := filepath.Abs(rawKey)
	if err != nil {
		return nil
	}
	absKey := filepath.Clean(abs)
	vaultDaemonRegistryMu.Lock()
	if entry := vaultDaemonRawIndex[absKey]; entry != nil {
		registerDaemonAliasesLocked(entry, rawKey)
		d := entry.daemon
		vaultDaemonRegistryMu.Unlock()
		return d
	}
	if _, missed := vaultDaemonMissCache[absKey]; missed {
		if len(vaultDaemonMissCache) >= maxVaultPeekMissCache {
			clear(vaultDaemonMissCache)
		}
		vaultDaemonMissCache[rawKey] = struct{}{}
		vaultDaemonRegistryMu.Unlock()
		return nil
	}
	genBefore := vaultDaemonRegGen
	vaultDaemonRegistryMu.Unlock()

	canonical := absKey
	if eval, evalErr := vaultEvalSymlinks(absKey); evalErr == nil {
		canonical = filepath.Clean(eval)
	}
	vaultDaemonRegistryMu.Lock()
	if entry := vaultDaemonRegistry[canonical]; entry != nil {
		registerDaemonAliasesLocked(entry, rawKey, absKey)
		d := entry.daemon
		vaultDaemonRegistryMu.Unlock()
		return d
	}
	if vaultDaemonRegGen == genBefore {
		if len(vaultDaemonMissCache) >= maxVaultPeekMissCache {
			clear(vaultDaemonMissCache)
		}
		vaultDaemonMissCache[rawKey] = struct{}{}
	}
	vaultDaemonRegistryMu.Unlock()
	return nil
}

// RegisterUnreadyVaultDaemonForTest registers a stationary VaultDaemon whose snapshot
// remains empty and unready (Ready: false) with no background indexing goroutine.
// Callers must invoke the returned release function when done.
func RegisterUnreadyVaultDaemonForTest(root string) (func(), error) {
	rawKey, absKey, canonical, err := resolveVaultRootKeys(root)
	if err != nil {
		return nil, err
	}
	d := &VaultDaemon{
		root:    canonical,
		notes:   make(map[string]*VaultNoteEntry),
		docFreq: make(map[string]int),
		readyCh: make(chan struct{}),
		inReg:   true,
	}
	d.snap.Store(&VaultSnapshot{Notes: map[string]*VaultNoteEntry{}, DocFreq: map[string]int{}, AvgChunkLen: 1})
	entry := &vaultDaemonEntry{
		daemon:    d,
		refs:      1,
		canonical: canonical,
	}
	vaultDaemonRegistryMu.Lock()
	if _, exists := vaultDaemonRegistry[canonical]; exists {
		vaultDaemonRegistryMu.Unlock()
		return nil, os.ErrExist
	}
	vaultDaemonRegistry[canonical] = entry
	vaultDaemonRegGen++
	clear(vaultDaemonMissCache)
	registerDaemonAliasesLocked(entry, rawKey, absKey, canonical)
	vaultDaemonRegistryMu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() { ReleaseVaultDaemon(canonical) })
	}, nil
}

// CloseVaultDaemon closes and unregisters the singleton daemon for root if present.
func CloseVaultDaemon(root string) {
	trimmed := strings.TrimSpace(root)
	if trimmed == "" {
		return
	}
	rawKey := filepath.Clean(trimmed)
	vaultDaemonRegistryMu.Lock()
	entry := vaultDaemonRawIndex[rawKey]
	if entry == nil && len(vaultDaemonRegistry) > 0 {
		vaultDaemonRegistryMu.Unlock()
		_, _, canonical, err := resolveVaultRootKeys(root)
		if err != nil {
			return
		}
		vaultDaemonRegistryMu.Lock()
		entry = vaultDaemonRegistry[canonical]
	}
	var d *VaultDaemon
	if entry != nil {
		unregisterDaemonEntryLocked(entry)
		d = entry.daemon
	}
	vaultDaemonRegistryMu.Unlock()
	if d != nil {
		_ = d.Close()
	}
}

// Close stops background indexing and filesystem watching and waits for all goroutines to exit.
func (d *VaultDaemon) Close() error {
	if d == nil {
		return nil
	}
	d.closeOnce.Do(func() {
		if d.inReg {
			vaultDaemonRegistryMu.Lock()
			if entry := vaultDaemonRegistry[d.root]; entry != nil && entry.daemon == d {
				unregisterDaemonEntryLocked(entry)
			}
			vaultDaemonRegistryMu.Unlock()
		}
		if d.cancel != nil {
			d.cancel()
		}
		if d.watcher != nil {
			_ = d.watcher.Close()
		}
		d.wg.Wait()
		d.notifyFn.Store(nil)
		d.notifyMu.Lock()
		clear(d.notifySubs)
		d.notifyMu.Unlock()
		d.markReady()
		if active := PeekVaultDaemon(d.root); active == nil || active == d {
			EvictVaultIndex(d.root)
		}
	})
	return nil
}
