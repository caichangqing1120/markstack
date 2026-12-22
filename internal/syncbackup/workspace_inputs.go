package syncbackup

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"markstack/internal/workspace"
)

// CollectInputs adds the requested workspace files to the settings snapshot.
// A skipped but still existing baseline entry must never become a deletion.
func CollectInputs(ctx context.Context, rootPath string, cfg Config, files map[string][]byte, baseline map[string]string) (map[string][]byte, error) {
	if files == nil {
		files = make(map[string][]byte)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if cfg.SyncWorkspace && rootPath != "" {
		incomplete, err := workspace.ScanReferenceFiles(ctx, rootPath, false, func(file workspace.ReferenceFile) error {
			files["workspace/"+file.Relative] = file.Source
			return nil
		})
		if err != nil {
			return nil, err
		}
		if incomplete {
			return nil, errors.New("workspace scan is incomplete; synchronization was not started")
		}
	}
	if cfg.SyncMediaAndRich && rootPath != "" {
		extra, err := CollectWorkspaceRichAndMedia(rootPath, MaxSyncAssetFileBytes, MaxSyncAssetsTotalBytes)
		if err != nil {
			return nil, err
		}
		for name, data := range extra {
			if _, exists := files[name]; !exists {
				files[name] = data
			}
		}
	}
	var opened *os.Root
	for name := range baseline {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !cfg.IncludesPath(name) {
			continue
		}
		if _, collected := files[name]; collected {
			continue
		}
		rel, isWorkspace := strings.CutPrefix(name, "workspace/")
		if !isWorkspace {
			return nil, fmt.Errorf("sync input unavailable: %s", name)
		}
		if rootPath == "" {
			continue
		}
		if opened == nil {
			root, err := os.OpenRoot(rootPath)
			if err != nil {
				return nil, err
			}
			defer root.Close()
			opened = root
		}
		_, err := opened.Lstat(filepath.FromSlash(rel))
		if err == nil {
			return nil, fmt.Errorf("sync input was skipped: %s", name)
		}
		if !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
	}
	return files, nil
}
