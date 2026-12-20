package main

import (
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"

	"markstack/internal/session"
)

const detachedRecoverySuffix = ".window-"

func restoreDetachedWindows(state *model) {
	base := state.persistence.recovery.BasePath()
	if base == "" {
		return
	}
	dir := filepath.Dir(base)
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	if err == nil {
		prefix := filepath.Base(base) + detachedRecoverySuffix
		for _, entry := range entries {
			name := entry.Name()
			if strings.HasPrefix(name, prefix) && strings.HasSuffix(name, ".json") {
				if restoreErr := restoreDetachedWindow(state, filepath.Join(dir, name)); restoreErr != nil {
					err = errors.Join(err, fmt.Errorf("%s: %w", name, restoreErr))
				}
			}
		}
	}
	if err != nil {
		state.persistence.recovery.JoinLoadErr(err)
		log.Printf("detached recovery: %v", err)
		state.invalidator.Invalidate()
	}
}

func restoreDetachedWindow(state *model, path string) error {
	child := newDetachedWindowModel(state)
	if err := child.enableRecovery(session.RecoveryStore{Path: path}); err != nil {
		child.shutdownBackground()
		return err
	}
	if len(child.persistence.recovery.Last().Drafts) == 0 {
		child.shutdownBackground()
		return nil
	}
	if child.session.Root != "" {
		resetTreeForWorkspace(child)
	}
	return attachDetachedWindow(state, child, child.session.Current().Title)
}
