// Package themepack provides pure-Go custom theme pack discovery, validation,
// directory stamping, and mtime-validated caching without GUI dependencies.
package themepack

import (
	"encoding/json"
	"fmt"
	"hash/fnv"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
)

const (
	// MaxThemeBytes caps each custom theme JSON file to 128 KiB.
	MaxThemeBytes = 128 << 10
	// MaxThemeCount caps the number of custom themes loaded from one directory.
	MaxThemeCount = 32
)

// Palette defines light or dark hex colors inside .markstack/themes/<slug>.json
// or <configDir>/themes/<slug>.json.
type Palette struct {
	Paper    string `json:"paper"`
	Ink      string `json:"ink"`
	Muted    string `json:"muted"`
	Accent   string `json:"accent"`
	Quote    string `json:"quote,omitempty"`
	QuoteBar string `json:"quoteBar,omitempty"`
	Table    string `json:"table,omitempty"`
	Stripe   string `json:"stripe,omitempty"`
	Border   string `json:"border,omitempty"`
	Code     string `json:"code,omitempty"`
}

// Pack represents a user-defined theme pack loaded from a theme directory.
type Pack struct {
	Key   string  `json:"-"` // "custom:<slug>"
	Slug  string  `json:"-"`
	Name  string  `json:"name"`
	Light Palette `json:"light"`
	Dark  Palette `json:"dark"`
}

// CacheState holds the snapshot fields of a custom theme cache for callers
// integrating with flattened state or persisting cache inspection values.
type CacheState struct {
	RootKey   string
	DirExists bool
	Stamp     int64
	Loaded    bool
	Packs     []Pack
}

// Cache caches merged global + workspace custom theme packs and automatically
// refreshes whenever directory contents, sizes, mtimes, modes, or roots change.
// Its zero value is ready to use and safe for concurrent access.
type Cache struct {
	mu    sync.Mutex
	state CacheState
}

// Load returns the merged custom theme packs for workspaceRoot and globalRoot,
// serving from cache when directory stamps and root keys are unchanged.
// Workspace packs override global packs with the same sanitized slug.
func (c *Cache) Load(workspaceRoot, globalRoot string) []Pack {
	c.mu.Lock()
	defer c.mu.Unlock()
	next, packs := Resolve(c.state, workspaceRoot, globalRoot)
	c.state = next
	return packs
}

// Find looks up themeKey ("custom:<slug>") in the cached theme packs.
// Non-custom keys return immediately without touching disk or acquiring the lock.
func (c *Cache) Find(workspaceRoot, globalRoot, themeKey string) (Pack, bool) {
	if !strings.HasPrefix(themeKey, "custom:") {
		return Pack{}, false
	}
	return Find(c.Load(workspaceRoot, globalRoot), themeKey)
}

// Invalidate marks the cache stale so the next Load re-reads theme directories.
func (c *Cache) Invalidate() {
	c.mu.Lock()
	c.state.Loaded = false
	c.mu.Unlock()
}

// Loaded reports whether the cache currently holds a populated theme snapshot.
func (c *Cache) Loaded() bool {
	c.mu.Lock()
	loaded := c.state.Loaded
	c.mu.Unlock()
	return loaded
}

// Reset clears all cached metadata and packs.
func (c *Cache) Reset() {
	c.mu.Lock()
	c.state = CacheState{}
	c.mu.Unlock()
}

// Resolve computes the next CacheState and merged theme packs for workspaceRoot
// and globalRoot, returning prev unchanged when stamps and root key match.
func Resolve(prev CacheState, workspaceRoot, globalRoot string) (CacheState, []Pack) {
	root := strings.TrimSpace(workspaceRoot)
	global := strings.TrimSpace(globalRoot)
	exists, mtime := WorkspaceDirStamp(root)
	globalExists, globalStamp := false, int64(0)
	if global != "" {
		globalExists, globalStamp = DirectoryStamp(filepath.Join(global, "themes"))
	}
	stamp := CombinedStamp(mtime, globalStamp)
	key := root + "\x00" + global
	dirExists := exists || globalExists
	if prev.Loaded && prev.RootKey == key && prev.DirExists == dirExists && prev.Stamp == stamp {
		return prev, prev.Packs
	}

	bySlug := make(map[string]Pack)
	if globalExists {
		for _, pack := range LoadDirectory(global, "themes") {
			bySlug[pack.Slug] = pack
		}
	}
	if exists {
		for _, pack := range LoadWorkspace(root) {
			bySlug[pack.Slug] = pack
		}
	}
	packs := make([]Pack, 0, len(bySlug))
	for _, pack := range bySlug {
		packs = append(packs, pack)
	}
	slices.SortFunc(packs, func(first, second Pack) int {
		if order := strings.Compare(strings.ToLower(first.Name), strings.ToLower(second.Name)); order != 0 {
			return order
		}
		return strings.Compare(first.Slug, second.Slug)
	})

	next := CacheState{
		RootKey:   key,
		DirExists: dirExists,
		Stamp:     stamp,
		Loaded:    true,
		Packs:     packs,
	}
	return next, packs
}

// Find locates a theme pack matching themeKey ("custom:<slug>") within packs.
func Find(packs []Pack, themeKey string) (Pack, bool) {
	if !strings.HasPrefix(themeKey, "custom:") {
		return Pack{}, false
	}
	for _, pack := range packs {
		if pack.Key == themeKey {
			return pack, true
		}
	}
	return Pack{}, false
}

// LoadWorkspace loads theme packs from <root>/.markstack/themes using root-jailed I/O.
func LoadWorkspace(root string) []Pack {
	root = strings.TrimSpace(root)
	if root == "" {
		return nil
	}
	if info, err := os.Lstat(filepath.Join(root, ".markstack")); err != nil || !info.IsDir() {
		return nil
	}
	return LoadDirectory(root, filepath.Join(".markstack", "themes"))
}

// LoadDirectory loads up to MaxThemeCount validated theme JSON files from
// themesRel inside root using os.OpenRoot to block symlink and path escapes.
func LoadDirectory(root, themesRel string) []Pack {
	root = strings.TrimSpace(root)
	if root == "" {
		return nil
	}
	rootHandle, err := os.OpenRoot(root)
	if err != nil {
		return nil
	}
	defer rootHandle.Close()

	dirInfo, err := rootHandle.Lstat(themesRel)
	if err != nil || !dirInfo.IsDir() {
		return nil
	}
	dirFile, err := rootHandle.Open(themesRel)
	if err != nil {
		return nil
	}
	entries, readDirErr := dirFile.ReadDir(-1)
	_ = dirFile.Close()
	if readDirErr != nil {
		return nil
	}
	slices.SortFunc(entries, func(a, b os.DirEntry) int {
		return strings.Compare(a.Name(), b.Name())
	})

	seenSlug := make(map[string]bool)
	var out []Pack
	for _, entry := range entries {
		if len(out) >= MaxThemeCount {
			break
		}
		name := entry.Name()
		if entry.IsDir() || strings.HasPrefix(name, ".") || !strings.EqualFold(filepath.Ext(name), ".json") {
			continue
		}
		slug := SanitizeSlug(strings.TrimSuffix(name, filepath.Ext(name)))
		if slug == "" || seenSlug[slug] {
			continue
		}
		relPath := filepath.Join(themesRel, name)
		info, statErr := rootHandle.Lstat(relPath)
		if statErr != nil || !info.Mode().IsRegular() || info.Size() > MaxThemeBytes {
			continue
		}
		f, openErr := rootHandle.Open(relPath)
		if openErr != nil {
			continue
		}
		raw, readErr := io.ReadAll(io.LimitReader(f, MaxThemeBytes+1))
		_ = f.Close()
		if readErr != nil || len(raw) > MaxThemeBytes {
			continue
		}
		var pack Pack
		if json.Unmarshal(raw, &pack) != nil {
			continue
		}
		if strings.TrimSpace(pack.Name) == "" {
			pack.Name = slug
		}
		pack.Slug = slug
		pack.Key = "custom:" + slug
		seenSlug[slug] = true
		out = append(out, pack)
	}
	slices.SortFunc(out, func(a, b Pack) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return out
}

// SanitizeSlug keeps only ASCII alphanumeric, underscore, and hyphen characters
// and caps the slug length at 64 bytes.
func SanitizeSlug(s string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(s) {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			b.WriteRune(r)
		}
	}
	out := b.String()
	if len(out) > 64 {
		out = out[:64]
	}
	return out
}

// WorkspaceDirStamp computes the existence flag and content-metadata stamp for
// <root>/.markstack/themes without following a symlinked .markstack directory.
func WorkspaceDirStamp(root string) (exists bool, stamp int64) {
	if root == "" {
		return false, 0
	}
	dotInfo, err := os.Lstat(filepath.Join(root, ".markstack"))
	if err != nil || !dotInfo.IsDir() {
		return false, 0
	}
	return DirectoryStamp(filepath.Join(root, ".markstack", "themes"))
}

// DirectoryStamp hashes visible .json file metadata inside directory to detect
// in-place edits even when directory mtime is unchanged.
func DirectoryStamp(directory string) (exists bool, stamp int64) {
	info, err := os.Lstat(directory)
	if err != nil || !info.IsDir() {
		return false, 0
	}
	entries, err := os.ReadDir(directory)
	if err != nil {
		return true, info.ModTime().UnixNano()
	}
	hash := fnv.New64a()
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".") || !strings.EqualFold(filepath.Ext(entry.Name()), ".json") {
			continue
		}
		if file, err := entry.Info(); err == nil {
			fmt.Fprintf(hash, "%s\x00%d\x00%d\x00%d\n", entry.Name(), file.Size(), file.ModTime().UnixNano(), file.Mode())
		}
	}
	return true, int64(hash.Sum64())
}

// CombinedStamp mixes workspace and global directory stamps asymmetrically so
// swapping or modifying either directory invalidates the cache.
func CombinedStamp(workspaceStamp, globalStamp int64) int64 {
	return int64(uint64(workspaceStamp) ^ (uint64(globalStamp)<<1 | uint64(globalStamp)>>63))
}

// EnsureUserThemeDir safely creates or verifies <baseDir>/themes inside baseDir
// using os.OpenRoot, rejecting non-directory or symlink targets.
func EnsureUserThemeDir(baseDir string) (string, error) {
	root, err := os.OpenRoot(baseDir)
	if err != nil {
		return "", err
	}
	defer root.Close()

	err = root.Mkdir("themes", 0o700)
	if os.IsExist(err) {
		info, statErr := root.Lstat("themes")
		err = statErr
		if err == nil && !info.IsDir() {
			err = fmt.Errorf("theme path is not a directory")
		}
	}
	if err != nil {
		return "", err
	}
	return filepath.Join(baseDir, "themes"), nil
}
