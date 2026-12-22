package markdownmedia

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"

	"markstack/internal/imagecodec"
	"markstack/internal/workspace"
)

type Access struct {
	Root, Path, Saved string
	Roots             []string
}

func (access Access) Read(destination string) (data []byte, resolved, ext string, err error) {
	data, resolved, err = ReadImageAt(access.Root, access.Path, access.Saved, destination, access.Roots)
	if err != nil {
		return nil, "", "", err
	}
	_, format, err := imagecodec.Decode(data)
	if err != nil {
		return nil, "", "", err
	}
	return data, resolved, "." + format, nil
}

func (access Access) Load(from, picked string) ([]byte, string, error) {
	var data []byte
	var ext string
	var err error
	if picked != "" {
		data, _, ext, err = ReadImageAsset(picked)
	} else {
		data, _, ext, err = access.Read(from)
	}
	if err != nil {
		return nil, "", fmt.Errorf("%s: %w", from, err)
	}
	return data, LocalImageAssetPath(data, ext), nil
}

// URI decoding happens before the root-bounded reader, never instead of its
// containment checks. An encoded parent traversal cannot gain new authority.
func ReadImageAt(root, documentPath, savedLocation, destination string, roots []string) ([]byte, string, error) {
	data, resolved, _, err := ReadImageAtWithInfo(root, documentPath, savedLocation, destination, roots)
	return data, resolved, err
}

func ReadImageAtWithInfo(root, documentPath, savedLocation, destination string, roots []string) ([]byte, string, os.FileInfo, error) {
	return (Access{Root: root, Path: documentPath, Saved: savedLocation, Roots: roots}).ResolveImageWithInfo(destination, false)
}

func (access Access) ResolveImage(destination string, probe bool) ([]byte, string, error) {
	data, resolved, _, err := access.ResolveImageWithInfo(destination, probe)
	return data, resolved, err
}

func (access Access) ResolveImageWithInfo(destination string, probe bool) ([]byte, string, os.FileInfo, error) {
	if workspace.IsFileURI(destination) {
		if probe {
			resolved, info, err := workspace.ProbeFileImageWithPathInfo(access.Path, access.Saved, destination, access.Roots)
			return nil, resolved, info, err
		}
		return workspace.ReadFileImageWithInfo(access.Path, access.Saved, destination, access.Roots)
	}
	destination = LocalImageKey(destination)
	read := func(candidate string) ([]byte, string, os.FileInfo, error) {
		data, resolved, info, err := access.documentOrVaultAssetWithInfo(candidate, probe)
		if errors.Is(err, workspace.ErrOutsideWorkspace) && len(access.Roots) > 0 {
			if probe {
				resolved, info, probeErr := workspace.ProbeAuthorizedAssetWithPathInfo(access.Path, access.Saved, candidate, access.Roots)
				return nil, resolved, info, probeErr
			}
			return workspace.ReadAuthorizedAssetWithInfo(access.Path, access.Saved, candidate, access.Roots)
		}
		return data, resolved, info, err
	}
	data, resolved, info, err := read(destination)
	if err == nil {
		return data, resolved, info, nil
	}
	decoded, decodeErr := url.PathUnescape(destination)
	for strings.HasPrefix(decoded, "./") {
		decoded = strings.TrimPrefix(decoded, "./")
	}
	rawParents := destination
	decodedParents := decoded
	for strings.HasPrefix(rawParents, "../") && strings.HasPrefix(decodedParents, "../") {
		rawParents = strings.TrimPrefix(rawParents, "../")
		decodedParents = strings.TrimPrefix(decodedParents, "../")
	}
	if decodeErr == nil && decoded != destination && path.Clean(decoded) == decoded && !strings.HasPrefix(decodedParents, "../") {
		return read(decoded)
	}
	return data, resolved, info, err
}

func (access Access) documentOrVaultAssetWithInfo(destination string, probe bool) ([]byte, string, os.FileInfo, error) {
	root, documentPath, savedLocation := access.Root, access.Path, access.Saved
	if documentPath == "" {
		return nil, "", nil, os.ErrNotExist
	}
	load := func(relative string) ([]byte, string, os.FileInfo, error) {
		if probe {
			resolved, info, err := workspace.ProbeAssetWithPathInfo(root, documentPath, savedLocation, relative)
			return nil, resolved, info, err
		}
		return workspace.ReadAssetWithInfo(root, documentPath, savedLocation, relative)
	}
	data, resolved, info, err := load(destination)
	if err == nil {
		return data, resolved, info, nil
	}
	if root == "" {
		return nil, "", nil, err
	}
	boundary, fromRel := workspace.DocumentReferenceRoot(root, documentPath)
	if boundary != root {
		return nil, "", nil, err
	}
	resolvedRel, ok := workspace.ResolveWikiLinkTarget(root, fromRel, destination)
	if !ok || resolvedRel == "" {
		return nil, "", nil, err
	}
	absTarget := filepath.Join(root, filepath.FromSlash(resolvedRel))
	relFromDoc, relTargetErr := filepath.Rel(filepath.Dir(documentPath), absTarget)
	if relTargetErr != nil {
		return nil, "", nil, err
	}
	data, resolved, info, readErr := load(filepath.ToSlash(relFromDoc))
	if readErr != nil {
		return nil, "", nil, readErr
	}
	if resolved == "" {
		resolved = absTarget
	}
	return data, resolved, info, nil
}

func IsRemoteImage(destination string) bool {
	return strings.HasPrefix(strings.ToLower(destination), "https:") || strings.HasPrefix(strings.ToLower(destination), "http:")
}
