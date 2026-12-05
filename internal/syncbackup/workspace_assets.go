package syncbackup

import (
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const (
	// MaxSyncAssetFileBytes caps each synced local image or .mh file to keep archives fast.
	MaxSyncAssetFileBytes int64 = 5 << 20
	// MaxSyncAssetsTotalBytes caps total local images and .mh bytes packed into one archive.
	MaxSyncAssetsTotalBytes int64 = 32 << 20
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
// safely under root while skipping hidden paths, symlinks, and files exceeding byte caps.
func CollectWorkspaceRichAndMedia(root string, maxFileBytes, maxTotalBytes int64) (map[string][]byte, error) {
	if root == "" {
		return nil, nil
	}
	if maxFileBytes <= 0 {
		maxFileBytes = MaxSyncAssetFileBytes
	}
	if maxTotalBytes <= 0 {
		maxTotalBytes = MaxSyncAssetsTotalBytes
	}
	var candidates []string
	err := filepath.WalkDir(root, func(fullPath string, d fs.DirEntry, walkErr error) error {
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
			return nil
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
	sort.Strings(candidates)

	dir, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	defer dir.Close()

	files := make(map[string][]byte)
	var totalBytes int64
	for _, rel := range candidates {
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
