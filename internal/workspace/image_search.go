package workspace

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
)

var ErrImageSearchIncomplete = errors.New("image search incomplete")

// UniqueImagePaths returns exact filename matches. An empty value denotes a
// duplicate. Never infer uniqueness from a partial directory listing.
func UniqueImagePaths(ctx context.Context, documentPath, savedLocation string, roots []string, names map[string]bool) (map[string]string, error) {
	if err := boundAssetDocument(documentPath, savedLocation); err != nil {
		return nil, err
	}
	matches := make(map[string]string)
	visited := map[string]bool{}
	remaining := 20000
	var visit func(*os.Root, string, int) error
	visit = func(dir *os.Root, location string, depth int) error {
		if visited[location] {
			return nil
		}
		visited[location] = true
		if depth > 40 {
			return ErrImageSearchIncomplete
		}
		f, err := dir.Open(".")
		if err != nil {
			return ErrImageSearchIncomplete
		}
		defer f.Close()
		for {
			if err := ctx.Err(); err != nil {
				return err
			}
			entries, err := f.ReadDir(128)
			if err == io.EOF {
				return nil
			}
			remaining -= len(entries)
			if err != nil || remaining < 0 {
				return ErrImageSearchIncomplete
			}
			for _, entry := range entries {
				name := entry.Name()
				if strings.HasPrefix(name, ".") || entry.Type()&(os.ModeSymlink|os.ModeIrregular) != 0 {
					continue
				}
				full := filepath.Join(location, name)
				if entry.IsDir() {
					child, err := openImageSubdir(dir, name)
					if err != nil {
						return ErrImageSearchIncomplete
					}
					err = visit(child, full, depth+1)
					child.Close()
					if err != nil {
						return err
					}
				} else if names[name] && entry.Type().IsRegular() && IsImageExtension(name) {
					if prev, ok := matches[name]; ok && prev != full {
						matches[name] = ""
					} else {
						matches[name] = full
					}
				}
			}
		}
	}
	for _, boundary := range append([]string{filepath.Dir(savedLocation)}, roots...) {
		if unsafeAssetRoot(boundary) || !filepath.IsAbs(boundary) || filepath.Clean(boundary) != boundary {
			continue
		}
		boundary = physicalSystemPath(boundary)
		root, err := openAssetRoot(boundary)
		if err != nil {
			return nil, ErrImageSearchIncomplete
		}
		err = visit(root, boundary, 0)
		root.Close()
		if err != nil {
			return nil, err
		}
	}
	return matches, nil
}
