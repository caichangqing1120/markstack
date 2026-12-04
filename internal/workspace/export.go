package workspace

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

var ErrInvalidExport = errors.New("invalid HTML export")
var ErrInvalidPDFExport = errors.New("invalid PDF export")
var ErrInvalidDOCXExport = errors.New("invalid DOCX export")
var ErrInvalidPNGExport = errors.New("invalid PNG export")

func WriteNew(path string, data []byte) error {
	return writeValidatedNew(path, data, validateHTMLExport)
}

func WriteNewPDF(path string, data []byte) error {
	return writeValidatedNew(path, data, validatePDFExport)
}

func WriteNewDOCX(path string, data []byte) error {
	return writeValidatedNew(path, data, validateDOCXExport)
}

// WriteExportHTML writes an exported HTML file, replacing an existing regular file when confirmed by the user.
func WriteExportHTML(path string, data []byte) error {
	return writeValidatedReplace(path, data, validateHTMLExport)
}

// WriteExportPDF writes an exported PDF file, replacing an existing regular file when confirmed by the user.
func WriteExportPDF(path string, data []byte) error {
	return writeValidatedReplace(path, data, validatePDFExport)
}

// WriteExportDOCX writes an exported DOCX file, replacing an existing regular file when confirmed by the user.
func WriteExportDOCX(path string, data []byte) error {
	return writeValidatedReplace(path, data, validateDOCXExport)
}

// WriteExportPNG writes an exported PNG file, replacing an existing regular file when confirmed by the user.
func WriteExportPNG(path string, data []byte) error {
	return writeValidatedReplace(path, data, validatePNGExport)
}

func writeValidatedNew(path string, data []byte, validate func(string, []byte) (string, error)) error {
	absolute, err := validate(path, data)
	if err != nil {
		return err
	}
	if _, err := os.Lstat(absolute); err == nil {
		return ErrConflict
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return writeAtomicNew(absolute, data, 0644)
}

func writeValidatedReplace(path string, data []byte, validate func(string, []byte) (string, error)) error {
	absolute, err := validate(path, data)
	if err != nil {
		return err
	}
	return writeAtomicReplaceRegular(absolute, data)
}

func writeAtomicReplaceRegular(absolute string, data []byte) error {
	info, err := os.Lstat(absolute)
	if err == nil {
		if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
			return ErrConflict
		}
		mode := info.Mode().Perm()
		if mode == 0 {
			mode = 0644
		}
		return writeAtomic(absolute, data, mode)
	}
	if errors.Is(err, os.ErrNotExist) {
		return writeAtomic(absolute, data, 0644)
	}
	return err
}

func validateHTMLExport(path string, data []byte) (string, error) {
	if path == "" || len(data) > 32<<20 || !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		return "", ErrInvalidExport
	}
	extension := strings.ToLower(filepath.Ext(path))
	if extension != ".html" && extension != ".htm" {
		return "", fmt.Errorf("%w: choose an .html target", ErrInvalidExport)
	}
	return filepath.Abs(path)
}

func validatePDFExport(path string, data []byte) (string, error) {
	if path == "" || len(data) > 64<<20 || !bytes.HasPrefix(data, []byte("%PDF-")) || !bytes.HasSuffix(bytes.TrimSpace(data), []byte("%%EOF")) {
		return "", ErrInvalidPDFExport
	}
	if strings.ToLower(filepath.Ext(path)) != ".pdf" {
		return "", fmt.Errorf("%w: choose a .pdf target", ErrInvalidPDFExport)
	}
	return filepath.Abs(path)
}

func validateDOCXExport(path string, data []byte) (string, error) {
	if path == "" || len(data) > 64<<20 || !bytes.HasPrefix(data, []byte("PK\x03\x04")) {
		return "", ErrInvalidDOCXExport
	}
	if strings.ToLower(filepath.Ext(path)) != ".docx" {
		return "", fmt.Errorf("%w: choose a .docx target", ErrInvalidDOCXExport)
	}
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return "", ErrInvalidDOCXExport
	}
	for _, name := range []string{"[Content_Types].xml", "_rels/.rels", "word/document.xml"} {
		part, err := archive.Open(name)
		if err != nil {
			return "", ErrInvalidDOCXExport
		}
		part.Close()
	}
	return filepath.Abs(path)
}

func validatePNGExport(path string, data []byte) (string, error) {
	pngHeader := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}
	if path == "" || len(data) > 64<<20 || !bytes.HasPrefix(data, pngHeader) {
		return "", ErrInvalidPNGExport
	}
	if strings.ToLower(filepath.Ext(path)) != ".png" {
		return "", fmt.Errorf("%w: choose a .png target", ErrInvalidPNGExport)
	}
	return filepath.Abs(path)
}
