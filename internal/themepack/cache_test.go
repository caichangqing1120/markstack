package themepack

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

func writeThemeFile(t *testing.T, dir, name, body string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestSanitizeSlug(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"  studio_ink-1  ", "studio_ink-1"},
		{"my@theme!.v2", "mythemev2"},
		{"中文Only", "Only"},
		{"***", ""},
		{strings.Repeat("a", 80), strings.Repeat("a", 64)},
	}
	for _, tc := range cases {
		if got := SanitizeSlug(tc.in); got != tc.want {
			t.Errorf("SanitizeSlug(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestLoadDirectorySecurityValidationAndCaps(t *testing.T) {
	root := t.TempDir()
	themesDir := filepath.Join(root, ".markstack", "themes")
	outside := filepath.Join(t.TempDir(), "secret.json")
	if err := os.WriteFile(outside, []byte(`{"name":"Outside"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	writeThemeFile(t, themesDir, "beta.json", `{"name":"Beta Theme","light":{"paper":"#ffffff","ink":"#111111"}}`)
	writeThemeFile(t, themesDir, "alpha.json", `{"name":"","light":{"paper":"#fafafa","ink":"#222222"}}`)
	writeThemeFile(t, themesDir, ".hidden.json", `{"name":"Hidden"}`)
	writeThemeFile(t, themesDir, "notes.txt", `{"name":"Ignored"}`)
	writeThemeFile(t, themesDir, "broken.json", `{not valid json`)
	writeThemeFile(t, themesDir, "my@theme.json", `{"name":"First Slug"}`)
	writeThemeFile(t, themesDir, "mytheme.json", `{"name":"Duplicate Slug"}`)
	writeThemeFile(t, themesDir, "huge.json", `{"name":"`+strings.Repeat("x", MaxThemeBytes+16)+`"}`)
	if err := os.MkdirAll(filepath.Join(themesDir, "subdir.json"), 0o700); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		_ = os.Symlink(outside, filepath.Join(themesDir, "leak.json"))
	}

	packs := LoadWorkspace(root)
	if len(packs) != 3 {
		t.Fatalf("expected 3 valid themes, got %d: %+v", len(packs), packs)
	}
	// Sorted case-insensitively by Name: alpha, Beta Theme, First Slug.
	if packs[0].Slug != "alpha" || packs[0].Name != "alpha" || packs[0].Key != "custom:alpha" {
		t.Fatalf("unexpected packs[0]=%+v", packs[0])
	}
	if packs[1].Slug != "beta" || packs[1].Name != "Beta Theme" {
		t.Fatalf("unexpected packs[1]=%+v", packs[1])
	}
	if packs[2].Slug != "mytheme" || packs[2].Key != "custom:mytheme" {
		t.Fatalf("unexpected packs[2]=%+v", packs[2])
	}

	// Verify MaxThemeCount cap.
	capRoot := t.TempDir()
	capDir := filepath.Join(capRoot, "themes")
	for i := 0; i < MaxThemeCount+8; i++ {
		writeThemeFile(t, capDir, fmt.Sprintf("t%02d.json", i), fmt.Sprintf(`{"name":"Theme %02d"}`, i))
	}
	capped := LoadDirectory(capRoot, "themes")
	if len(capped) != MaxThemeCount {
		t.Fatalf("len(capped)=%d, want %d", len(capped), MaxThemeCount)
	}
}

func TestCachePrecedenceInPlaceRefreshAndInvalidate(t *testing.T) {
	globalRoot := t.TempDir()
	globalThemes := filepath.Join(globalRoot, "themes")
	wsRoot := t.TempDir()
	wsThemes := filepath.Join(wsRoot, ".markstack", "themes")

	globalPath := writeThemeFile(t, globalThemes, "global.json", `{"name":"Global Theme"}`)
	writeThemeFile(t, globalThemes, "shared.json", `{"name":"Global Shared"}`)
	writeThemeFile(t, wsThemes, "shared.json", `{"name":"Workspace Shared"}`)

	var cache Cache
	if cache.Loaded() {
		t.Fatal("fresh cache should not report Loaded")
	}
	// Non-custom Find short-circuits without loading cache.
	if _, ok := cache.Find(wsRoot, globalRoot, "paper"); ok || cache.Loaded() {
		t.Fatalf("non-custom Find should not populate cache; loaded=%v", cache.Loaded())
	}

	packs := cache.Load("", globalRoot)
	if !cache.Loaded() || len(packs) != 2 {
		t.Fatalf("global-only load len=%d loaded=%v", len(packs), cache.Loaded())
	}

	packs = cache.Load(wsRoot, globalRoot)
	if len(packs) != 2 || !slices.ContainsFunc(packs, func(p Pack) bool {
		return p.Key == "custom:shared" && p.Name == "Workspace Shared"
	}) {
		t.Fatalf("workspace did not override global slug: %+v", packs)
	}
	if p, ok := cache.Find(wsRoot, globalRoot, "custom:shared"); !ok || p.Name != "Workspace Shared" {
		t.Fatalf("Cache.Find=(%+v, %v)", p, ok)
	}

	// Edit global theme in place while restoring directory mtime.
	dirBefore, err := os.Stat(globalThemes)
	if err != nil {
		t.Fatal(err)
	}
	writeThemeFile(t, globalThemes, "global.json", `{"name":"Edited Global"}`)
	future := time.Now().Add(2 * time.Second)
	if err := os.Chtimes(globalPath, future, future); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(globalThemes, dirBefore.ModTime(), dirBefore.ModTime()); err != nil {
		t.Fatal(err)
	}

	refreshed := cache.Load(wsRoot, globalRoot)
	if !slices.ContainsFunc(refreshed, func(p Pack) bool { return p.Name == "Edited Global" }) {
		t.Fatalf("in-place edit was not detected: %+v", refreshed)
	}

	cache.Invalidate()
	if cache.Loaded() {
		t.Fatal("Invalidate did not mark cache stale")
	}
	reloaded := cache.Load(wsRoot, globalRoot)
	if len(reloaded) != 2 || !cache.Loaded() {
		t.Fatalf("reload after Invalidate failed: len=%d loaded=%v", len(reloaded), cache.Loaded())
	}

	cache.Reset()
	if cache.Loaded() {
		t.Fatal("Reset did not clear Loaded")
	}
}

func TestCacheConcurrentAccessRace(t *testing.T) {
	globalRoot := t.TempDir()
	wsRoot := t.TempDir()
	writeThemeFile(t, filepath.Join(globalRoot, "themes"), "warm.json", `{"name":"Warm"}`)
	writeThemeFile(t, filepath.Join(wsRoot, ".markstack", "themes"), "cool.json", `{"name":"Cool"}`)

	var cache Cache
	var wg sync.WaitGroup
	for g := 0; g < 6; g++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := 0; i < 40; i++ {
				if i%7 == 0 {
					cache.Invalidate()
				}
				packs := cache.Load(wsRoot, globalRoot)
				if len(packs) != 2 {
					t.Errorf("goroutine %d got %d packs", id, len(packs))
					return
				}
				if _, ok := cache.Find(wsRoot, globalRoot, "custom:cool"); !ok {
					t.Errorf("goroutine %d missed custom:cool", id)
					return
				}
				_ = cache.Loaded()
			}
		}(g)
	}
	wg.Wait()
}

func TestEnsureUserThemeDir(t *testing.T) {
	base := t.TempDir()
	dir, err := EnsureUserThemeDir(base)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(base, "themes"); dir != want {
		t.Fatalf("dir=%q, want %q", dir, want)
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() {
		t.Fatalf("themes dir not created: %v", err)
	}
	// Idempotent second call.
	if dir2, err := EnsureUserThemeDir(base); err != nil || dir2 != dir {
		t.Fatalf("idempotent call=(%q, %v)", dir2, err)
	}

	// Regular file at <base>/themes must fail.
	badBase := t.TempDir()
	if err := os.WriteFile(filepath.Join(badBase, "themes"), []byte("nope"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := EnsureUserThemeDir(badBase); err == nil {
		t.Fatal("expected error when themes path is a regular file")
	}
}
