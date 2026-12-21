package workspace

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"image/png"

	"os"
	"path"
	"path/filepath"
	"strings"
	"unicode"
)

const maxAssetBytes = 20 << 20

var (
	ErrAssetTooLarge        = errors.New("local image is too large")
	ErrAssetContentConflict = errors.New("image asset already exists with different content")
	ErrAssetChanged         = errors.New("local image changed while being read")
)

func PNGAssetPath(data []byte) string {
	digest := sha256.Sum256(data)
	return "assets/" + hex.EncodeToString(digest[:]) + ".png"
}

func WritePNGAsset(documentPath, savedLocation string, data []byte) (string, error) {
	return writePNGAsset(documentPath, savedLocation, data, nil)
}

func writePNGAsset(documentPath, savedLocation string, data []byte, beforeOpen func(string)) (string, error) {
	if len(data) > maxAssetBytes {
		return "", ErrAssetTooLarge
	}
	configuration, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return "", err
	}
	if configuration.Width <= 0 || configuration.Height <= 0 || configuration.Width > 4096 || configuration.Height > 4096 || configuration.Width > (8<<20)/configuration.Height {
		return "", ErrAssetTooLarge
	}
	if _, err := png.Decode(bytes.NewReader(data)); err != nil {
		return "", err
	}
	location, err := CanonicalLocation(documentPath)
	if err != nil || savedLocation == "" || location != savedLocation {
		return "", ErrOutsideWorkspace
	}
	documentInfo, err := os.Lstat(documentPath)
	if err != nil || !documentInfo.Mode().IsRegular() {
		return "", ErrOutsideWorkspace
	}
	directory := filepath.Dir(savedLocation)
	directoryInfo, err := os.Lstat(directory)
	if err != nil || !directoryInfo.IsDir() || directoryInfo.Mode()&os.ModeSymlink != 0 {
		return "", ErrOutsideWorkspace
	}
	if beforeOpen != nil {
		beforeOpen("document")
	}
	root, err := os.OpenRoot(directory)
	if err != nil {
		return "", ErrOutsideWorkspace
	}
	defer root.Close()
	opened, err := root.Open(".")
	if err != nil {
		return "", ErrOutsideWorkspace
	}
	openedInfo, err := opened.Stat()
	opened.Close()
	if err != nil || !os.SameFile(directoryInfo, openedInfo) {
		return "", ErrOutsideWorkspace
	}
	currentInfo, err := root.Lstat(filepath.Base(documentPath))
	if err != nil || !os.SameFile(documentInfo, currentInfo) {
		return "", ErrOutsideWorkspace
	}
	if err := root.Mkdir("assets", 0755); err != nil && !errors.Is(err, os.ErrExist) {
		return "", err
	}
	assetsInfo, err := root.Lstat("assets")
	if err != nil || !assetsInfo.IsDir() || assetsInfo.Mode()&os.ModeSymlink != 0 {
		return "", ErrOutsideWorkspace
	}
	if beforeOpen != nil {
		beforeOpen("assets")
	}
	assets, err := root.OpenRoot("assets")
	if err != nil {
		return "", ErrOutsideWorkspace
	}
	defer assets.Close()
	opened, err = assets.Open(".")
	if err != nil {
		return "", ErrOutsideWorkspace
	}
	openedInfo, err = opened.Stat()
	opened.Close()
	if err != nil || !os.SameFile(assetsInfo, openedInfo) {
		return "", ErrOutsideWorkspace
	}
	relative := PNGAssetPath(data)
	name := strings.TrimPrefix(relative, "assets/")
	readExisting := func() (string, error) {
		info, err := assets.Lstat(name)
		if err != nil || !info.Mode().IsRegular() {
			return "", ErrOutsideWorkspace
		}
		if info.Size() != int64(len(data)) {
			return "", ErrAssetContentConflict
		}
		existing, err := assets.ReadFile(name)
		if err != nil {
			return "", ErrOutsideWorkspace
		}
		if !bytes.Equal(existing, data) {
			return "", ErrAssetContentConflict
		}
		return relative, nil
	}
	file, err := assets.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if err != nil {
		if _, statErr := assets.Lstat(name); errors.Is(err, os.ErrExist) || statErr == nil {
			return readExisting()
		}
		return "", err
	}
	if _, err := file.Write(data); err != nil {
		file.Close()
		assets.Remove(name)
		return "", err
	}
	if err := file.Sync(); err != nil {
		file.Close()
		assets.Remove(name)
		return "", err
	}
	if err := file.Close(); err != nil {
		assets.Remove(name)
		return "", err
	}
	return relative, nil
}

func ReadAsset(workspaceRoot, documentPath, savedLocation, relative string) ([]byte, error) {
	data, _, err := readAsset(workspaceRoot, documentPath, savedLocation, relative, maxAssetBytes, nil)
	return data, err
}

// ReadAssetWithPath reads a relative asset and reports the verified absolute
// path it resolved to.
func ReadAssetWithPath(workspaceRoot, documentPath, savedLocation, relative string) ([]byte, string, error) {
	data, resolved, _, err := readAssetWithInfo(workspaceRoot, documentPath, savedLocation, relative, maxAssetBytes, nil)
	return data, resolved, err
}

// ReadAssetWithInfo reads a relative asset and returns the opened handle's
// file identity together with the bytes it supplied.
func ReadAssetWithInfo(workspaceRoot, documentPath, savedLocation, relative string) ([]byte, string, os.FileInfo, error) {
	return readAssetWithInfo(workspaceRoot, documentPath, savedLocation, relative, maxAssetBytes, nil)
}

// ProbeAsset applies the same path and file identity checks without loading
// image contents. Batch repair uses it to skip working relative references.
func ProbeAsset(workspaceRoot, documentPath, savedLocation, relative string) error {
	_, _, _, err := readAssetWithInfo(workspaceRoot, documentPath, savedLocation, relative, 0, nil)
	return err
}

// ProbeAssetWithPath applies the same checks as ProbeAsset and returns the
// verified absolute path without reading image contents.
func ProbeAssetWithPath(workspaceRoot, documentPath, savedLocation, relative string) (string, error) {
	_, resolved, _, err := readAssetWithInfo(workspaceRoot, documentPath, savedLocation, relative, 0, nil)
	return resolved, err
}

// ProbeAssetWithPathInfo applies the same checks as ProbeAssetWithPath and also
// returns the verified handle identity.
func ProbeAssetWithPathInfo(workspaceRoot, documentPath, savedLocation, relative string) (string, os.FileInfo, error) {
	_, resolved, info, err := readAssetWithInfo(workspaceRoot, documentPath, savedLocation, relative, 0, nil)
	return resolved, info, err
}

// AssetProbe is the zero-byte identity result for one document-relative asset.
type AssetProbe struct {
	Resolved string
	Info     os.FileInfo
	Err      error
}

// ProbeAssetsWithPath applies the same path and file identity checks as
// ProbeAssetWithPath to a batch of references. The document authority and the
// asset root handle are validated once for the batch, so a cold render frame
// spends one root walk instead of one per image. Every file still passes the
// unchanged per-component symlink walk and open/SameFile identity check.
func ProbeAssetsWithPath(workspaceRoot, documentPath, savedLocation string, relatives []string) []AssetProbe {
	results := make([]AssetProbe, len(relatives))
	pending := 0
	for i, relative := range relatives {
		if !validRelativeAsset(relative) {
			results[i].Err = ErrOutsideWorkspace
			continue
		}
		pending++
	}
	if pending == 0 {
		return results
	}
	scope, err := newAssetScope(workspaceRoot, documentPath, savedLocation)
	if err != nil {
		for i := range results {
			if results[i].Err == nil {
				results[i].Err = err
			}
		}
		return results
	}
	root, err := scope.open()
	if err != nil {
		for i := range results {
			if results[i].Err == nil {
				results[i].Err = err
			}
		}
		return results
	}
	defer root.Close()
	for i, relative := range relatives {
		if results[i].Err != nil {
			continue
		}
		confined, err := scope.confine(relative)
		if err != nil {
			results[i].Err = err
			continue
		}
		info, err := probeRootAsset(root, confined)
		if err != nil {
			results[i].Err = err
			continue
		}
		results[i].Resolved = filepath.Join(scope.boundary, confined)
		results[i].Info = info
	}
	return results
}

// assetScope is the document authority shared by every relative asset probed
// for one document revision.
type assetScope struct {
	directory    string
	boundary     string
	boundaryInfo os.FileInfo
}

func newAssetScope(workspaceRoot, documentPath, savedLocation string) (assetScope, error) {
	currentLocation, err := CanonicalLocation(documentPath)
	if err != nil || savedLocation == "" || currentLocation != savedLocation {
		return assetScope{}, ErrOutsideWorkspace
	}
	info, err := os.Lstat(documentPath)
	if err != nil || !info.Mode().IsRegular() {
		return assetScope{}, ErrOutsideWorkspace
	}
	documentDirectory := filepath.Dir(savedLocation)
	if !filepath.IsAbs(documentDirectory) {
		return assetScope{}, ErrOutsideWorkspace
	}
	boundary := documentDirectory
	if workspaceRoot != "" {
		canonicalRoot, err := filepath.EvalSymlinks(workspaceRoot)
		if err != nil {
			return assetScope{}, err
		}
		if within, err := filepath.Rel(canonicalRoot, documentDirectory); err == nil && within != ".." && !strings.HasPrefix(within, ".."+string(filepath.Separator)) {
			boundary = canonicalRoot
		}
	}
	boundaryInfo, err := os.Lstat(boundary)
	if err != nil || !boundaryInfo.IsDir() || boundaryInfo.Mode()&os.ModeSymlink != 0 {
		return assetScope{}, ErrOutsideWorkspace
	}
	return assetScope{directory: documentDirectory, boundary: boundary, boundaryInfo: boundaryInfo}, nil
}

func (scope assetScope) confine(relative string) (string, error) {
	target := filepath.Join(scope.directory, filepath.FromSlash(relative))
	confined, err := filepath.Rel(scope.boundary, target)
	if err != nil || confined == ".." || strings.HasPrefix(confined, ".."+string(filepath.Separator)) {
		return "", ErrOutsideWorkspace
	}
	return confined, nil
}

func (scope assetScope) open() (*os.Root, error) {
	root, err := openAssetRoot(scope.boundary)
	if err != nil {
		return nil, err
	}
	opened, err := root.Open(".")
	if err != nil {
		root.Close()
		return nil, ErrOutsideWorkspace
	}
	openedInfo, err := opened.Stat()
	opened.Close()
	if err != nil || !os.SameFile(scope.boundaryInfo, openedInfo) {
		root.Close()
		return nil, ErrOutsideWorkspace
	}
	return root, nil
}

func validRelativeAsset(relative string) bool {
	if relative == "" || path.IsAbs(relative) || path.Clean(relative) != relative || strings.ContainsAny(relative, "\\:") {
		return false
	}
	for _, character := range relative {
		if unicode.IsControl(character) {
			return false
		}
	}
	return true
}

func readAsset(workspaceRoot, documentPath, savedLocation, relative string, limit int64, beforeOpen func()) ([]byte, string, error) {
	data, resolved, _, err := readAssetWithInfo(workspaceRoot, documentPath, savedLocation, relative, limit, beforeOpen)
	return data, resolved, err
}

func readAssetWithInfo(workspaceRoot, documentPath, savedLocation, relative string, limit int64, beforeOpen func()) ([]byte, string, os.FileInfo, error) {
	if !validRelativeAsset(relative) {
		return nil, "", nil, ErrOutsideWorkspace
	}
	scope, err := newAssetScope(workspaceRoot, documentPath, savedLocation)
	if err != nil {
		return nil, "", nil, err
	}
	confined, err := scope.confine(relative)
	if err != nil {
		return nil, "", nil, err
	}
	if beforeOpen != nil {
		beforeOpen()
	}
	root, err := scope.open()
	if err != nil {
		return nil, "", nil, err
	}
	defer root.Close()
	data, info, err := walkRootAsset(root, confined, limit)
	if err != nil {
		return nil, "", nil, err
	}
	return data, filepath.Join(scope.boundary, confined), info, nil
}

// Hidden folders are accepted only for image paths. Reject sensitive metadata,
// credentials and platform-specific name aliases before opening any component.
func imageComponents(relative string) ([]string, error) {
	parts := strings.Split(relative, string(filepath.Separator))
	for i, part := range parts {
		if strings.HasPrefix(part, ".") && i < len(parts)-1 && IsImageExtension(parts[len(parts)-1]) {
			if part == "." || part == ".." || sensitiveAssetComponent(part) {
				return nil, ErrOutsideWorkspace
			}
			part = part[1:]
		}
		if invalidWindowsFileName(part) {
			return nil, ErrOutsideWorkspace
		}
		if _, err := workspaceComponents(part); err != nil {
			return nil, err
		}
	}
	return parts, nil
}

func sensitiveAssetComponent(name string) bool {
	switch strings.ToLower(name) {
	case ".git", ".svn", ".hg", ".ssh", ".gnupg", ".aws", ".azure", ".kube", ".config", ".local", ".docker", ".gcloud", ".secrets", ".env", ".github", ".vscode", ".idea", ".codex", ".claude", ".markstack", ".obsidian", ".password-store", ".terraform", ".npm", ".cache":
		return true
	}
	return strings.HasPrefix(strings.ToLower(name), ".env.")
}
