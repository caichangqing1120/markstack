package syncbackup

import (
	"context"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"markstack/internal/workspace"
)

const (
	// MaxSyncAssetFileBytes caps each synced local image or .mh file to keep archives fast.
	MaxSyncAssetFileBytes int64 = 5 << 20
	// MaxSyncAssetsTotalBytes caps total local images and .mh bytes packed into one archive.
	MaxSyncAssetsTotalBytes int64 = 32 << 20
	// MaxSyncAssetScanEntries caps total filesystem entries visited when collecting sync assets.
	MaxSyncAssetScanEntries = 50_000
	// MaxSyncAssetCandidates caps the number of candidate asset files collected per pass.
	MaxSyncAssetCandidates = 10_000
)

var syncMediaExtensions = map[string]bool{
	".mh":   true,
	".png":  true,
	".jpg":  true,
	".jpeg": true,
	".gif":  true,
	".webp": true,
	".svg":  true,
	".bmp":  true,
	".avif": true,
	".ico":  true,
}

// CollectWorkspaceRichAndMedia gathers workspace .mh rich notes and local image assets
// safely under root while skipping hidden paths, build/dependency directories, symlinks,
// and files exceeding entry or byte caps.
func CollectWorkspaceRichAndMedia(root string, maxFileBytes, maxTotalBytes int64) (map[string][]byte, error) {
	return CollectWorkspaceRichAndMediaContext(context.Background(), root, maxFileBytes, maxTotalBytes)
}

// CollectWorkspaceRichAndMediaContext is the context-aware variant of CollectWorkspaceRichAndMedia.
func CollectWorkspaceRichAndMediaContext(ctx context.Context, root string, maxFileBytes, maxTotalBytes int64) (map[string][]byte, error) {
	return collectWorkspaceRichAndMedia(ctx, root, maxFileBytes, maxTotalBytes, MaxSyncAssetScanEntries, MaxSyncAssetCandidates)
}

func collectWorkspaceRichAndMedia(ctx context.Context, root string, maxFileBytes, maxTotalBytes int64, maxScanEntries, maxCandidates int) (map[string][]byte, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if root == "" {
		return nil, nil
	}
	if maxFileBytes <= 0 {
		maxFileBytes = MaxSyncAssetFileBytes
	}
	if maxTotalBytes <= 0 {
		maxTotalBytes = MaxSyncAssetsTotalBytes
	}
	if maxScanEntries <= 0 {
		maxScanEntries = MaxSyncAssetScanEntries
	}
	if maxCandidates <= 0 {
		maxCandidates = MaxSyncAssetCandidates
	}
	var candidates []string
	visited := 0
	err := filepath.WalkDir(root, func(fullPath string, d fs.DirEntry, walkErr error) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if walkErr != nil {
			return nil
		}
		if fullPath == root {
			return nil
		}
		name := d.Name()
		if strings.HasPrefix(name, ".") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		// Never traverse or pack symlinks.
		if d.Type()&os.ModeSymlink != 0 {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			if workspace.ShouldSkipDir(name) {
				return filepath.SkipDir
			}
			visited++
			if visited > maxScanEntries {
				return fs.SkipAll
			}
			return nil
		}
		visited++
		if visited > maxScanEntries || len(candidates) >= maxCandidates {
			return fs.SkipAll
		}
		if !syncMediaExtensions[strings.ToLower(filepath.Ext(name))] {
			return nil
		}
		rel, err := filepath.Rel(root, fullPath)
		if err != nil {
			return nil
		}
		clean := filepath.Clean(rel)
		if !filepath.IsLocal(clean) {
			return nil
		}
		candidates = append(candidates, clean)
		return nil
	})
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	sort.Strings(candidates)

	dir, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	defer dir.Close()

	files := make(map[string][]byte)
	var totalBytes int64
	for _, rel := range candidates {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		f, err := dir.Open(rel)
		if err != nil {
			continue
		}
		info, statErr := f.Stat()
		if statErr != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > maxFileBytes {
			_ = f.Close()
			continue
		}
		if totalBytes+info.Size() > maxTotalBytes {
			_ = f.Close()
			continue
		}
		data, readErr := io.ReadAll(io.LimitReader(f, maxFileBytes+1))
		_ = f.Close()
		if readErr != nil || int64(len(data)) == 0 || int64(len(data)) > maxFileBytes || totalBytes+int64(len(data)) > maxTotalBytes {
			continue
		}
		totalBytes += int64(len(data))
		archivePath := "workspace/" + filepath.ToSlash(rel)
		if validArchiveName(archivePath) {
			files[archivePath] = data
		}
	}
	return files, nil
}
