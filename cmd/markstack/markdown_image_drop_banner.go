package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"markstack/internal/editing"
	"markstack/internal/imagecodec"
	mdcommand "markstack/internal/markdownedit/command"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

const (
	maxDropImageBytes  = imagecodec.MaxBytes
	maxDropImageDim    = 8192
	maxDropImagePixels = 24 << 20
)

func isSupportedDropImage(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".svg":
		return true
	default:
		return false
	}
}
func sanitizeMarkdownImageAlt(path string) string {
	base := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	clean := strings.Map(func(r rune) rune {
		switch r {
		case '\r', '\n', '[', ']', '(', ')', 0:
			return -1
		default:
			return r
		}
	}, base)
	clean = strings.TrimSpace(clean)
	if clean == "" {
		return "图片"
	}
	return clean
}
func readMarkdownImageFile(path string) ([]byte, string, error) {
	data, alt, _, err := readMarkdownImageAsset(path)
	return data, alt, err
}
func readMarkdownImageAsset(path string) ([]byte, string, string, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, "", "", err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return nil, "", "", workspace.ErrOutsideWorkspace
	}
	if !info.Mode().IsRegular() || info.Size() > maxDropImageBytes {
		return nil, "", "", workspace.ErrAssetTooLarge
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, "", "", err
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return nil, "", "", workspace.ErrOutsideWorkspace
	}
	data, err := io.ReadAll(io.LimitReader(file, maxDropImageBytes+1))
	if err != nil {
		return nil, "", "", err
	}
	if len(data) > maxDropImageBytes {
		return nil, "", "", workspace.ErrAssetTooLarge
	}
	alt := sanitizeMarkdownImageAlt(path)
	_, format, err := imagecodec.Decode(data)
	if err != nil {
		return nil, "", "", err
	}
	switch format {
	case "png":
		return data, alt, ".png", nil
	case "jpeg":
		return data, alt, ".jpg", nil
	case "gif":
		return data, alt, ".gif", nil
	case "webp", "svg":
		return data, alt, "." + format, nil
	}
	return nil, "", "", errors.New("unsupported image format")
}
func validImageDimensions(w, h int) bool {
	return w > 0 && h > 0 && w <= maxDropImageDim && h <= maxDropImageDim && w <= maxDropImagePixels/h
}
func imageMimeForExt(ext string) string {
	switch strings.ToLower(ext) {
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	case ".svg":
		return "image/svg+xml"
	default:
		return "image/png"
	}
}
func localImageAssetPath(data []byte, ext string) string {
	ext = strings.ToLower(ext)
	if ext == "" || ext == ".png" {
		return workspace.PNGAssetPath(data)
	}
	if ext == ".jpeg" {
		ext = ".jpg"
	}
	digest := sha256.Sum256(data)
	return "assets/" + hex.EncodeToString(digest[:]) + ext
}
func writeLocalImageAsset(documentPath, savedLocation string, data []byte, ext string) (string, error) {
	if len(data) > maxDropImageBytes {
		return "", workspace.ErrAssetTooLarge
	}
	ext = strings.ToLower(ext)
	if ext == "" || ext == ".png" {
		cfg, err := png.DecodeConfig(bytes.NewReader(data))
		if err != nil {
			return "", err
		}
		if !validImageDimensions(cfg.Width, cfg.Height) {
			return "", workspace.ErrAssetTooLarge
		}
		if cfg.Width <= 4096 && cfg.Height <= 4096 && cfg.Width <= (8<<20)/cfg.Height {
			return workspace.WritePNGAsset(documentPath, savedLocation, data)
		}
		if _, err := png.Decode(bytes.NewReader(data)); err != nil {
			return "", err
		}
		ext = ".png"
	}
	if ext == ".jpeg" {
		ext = ".jpg"
	}
	location, err := workspace.CanonicalLocation(documentPath)
	if err != nil || savedLocation == "" || location != savedLocation {
		return "", workspace.ErrOutsideWorkspace
	}
	docInfo, err := os.Lstat(documentPath)
	if err != nil || !docInfo.Mode().IsRegular() {
		return "", workspace.ErrOutsideWorkspace
	}
	dir := filepath.Dir(savedLocation)
	dirInfo, err := os.Lstat(dir)
	if err != nil || !dirInfo.IsDir() || dirInfo.Mode()&os.ModeSymlink != 0 {
		return "", workspace.ErrOutsideWorkspace
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", workspace.ErrOutsideWorkspace
	}
	defer root.Close()
	opened, err := root.Open(".")
	if err != nil {
		return "", workspace.ErrOutsideWorkspace
	}
	openedInfo, err := opened.Stat()
	opened.Close()
	if err != nil || !os.SameFile(dirInfo, openedInfo) {
		return "", workspace.ErrOutsideWorkspace
	}
	curInfo, err := root.Lstat(filepath.Base(documentPath))
	if err != nil || !os.SameFile(docInfo, curInfo) {
		return "", workspace.ErrOutsideWorkspace
	}
	if err := root.Mkdir("assets", 0755); err != nil && !errors.Is(err, os.ErrExist) {
		return "", err
	}
	assetsInfo, err := root.Lstat("assets")
	if err != nil || !assetsInfo.IsDir() || assetsInfo.Mode()&os.ModeSymlink != 0 {
		return "", workspace.ErrOutsideWorkspace
	}
	assets, err := root.OpenRoot("assets")
	if err != nil {
		return "", workspace.ErrOutsideWorkspace
	}
	defer assets.Close()
	opened, err = assets.Open(".")
	if err != nil {
		return "", workspace.ErrOutsideWorkspace
	}
	openedInfo, err = opened.Stat()
	opened.Close()
	if err != nil || !os.SameFile(assetsInfo, openedInfo) {
		return "", workspace.ErrOutsideWorkspace
	}
	relative := localImageAssetPath(data, ext)
	name := strings.TrimPrefix(relative, "assets/")
	file, err := assets.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if err != nil {
		if existingInfo, statErr := assets.Lstat(name); errors.Is(err, os.ErrExist) || statErr == nil {
			if statErr != nil || !existingInfo.Mode().IsRegular() {
				return "", workspace.ErrOutsideWorkspace
			}
			if existingInfo.Size() != int64(len(data)) {
				return "", workspace.ErrAssetContentConflict
			}
			existing, readErr := assets.ReadFile(name)
			if readErr != nil {
				return "", workspace.ErrOutsideWorkspace
			}
			if !bytes.Equal(existing, data) {
				return "", workspace.ErrAssetContentConflict
			}
			return relative, nil
		}
		return "", err
	}
	if _, err := file.Write(data); err != nil {
		file.Close()
		_ = assets.Remove(name)
		return "", err
	}
	if err := file.Sync(); err != nil {
		file.Close()
		_ = assets.Remove(name)
		return "", err
	}
	if err := file.Close(); err != nil {
		_ = assets.Remove(name)
		return "", err
	}
	return relative, nil
}
func (state *imageHostState) clearImagePaste() {
	if state.batch != nil {
		state.batch.stop()
		state.batch = nil
	}
	if pending := state.paste; pending != nil {
		pending.scan.stop()
		state.paste = nil
	}
}
func (state *model) paintImagePasteBanner(canvas *gfx.Canvas, theme ui.Theme, palette colors, bounds ui.Rect) ui.Rect {
	if state.imageHost.batch != nil {
		return paintImageImportBanner(state, canvas, theme, palette, bounds)
	}
	pending := state.imageHost.paste
	if pending == nil {
		return bounds
	}
	document := state.session.Current()
	original := pending.originalPosition(document)
	ready := pending.scan.ready == nil
	canInsert := document != nil && document.Path != "" && document.Kind == workspace.MarkdownKind && !document.ReadOnly() &&
		(original || state.mode == editMode || state.mode == splitMode) && state.pendingCompositionFocus().IsZero()
	local := state.local
	action := local("保存到本地", "Save Locally")
	if pending.remoteURL != "" {
		action = local("插入已上传图片", "Insert Uploaded Image")
	}
	if !original {
		if pending.remoteURL == "" {
			action = local("保存到此处", "Save Locally Here")
		} else {
			action = local("插入到此处", "Insert Here")
		}
	}
	label := pending.feedback
	dismiss := local("放弃", "Discard")
	if !ready {
		dismiss = local("取消", "Cancel")
	} else if !canInsert {
		label += local(" · 需在已保存的 Markdown 源码中插入", " · Open a saved Markdown source to insert")
	}
	bg, line := palette.selected.WithAlpha(0.55), palette.accent.WithAlpha(0.22)
	if ready && pending.remoteURL == "" {
		bg, line = palette.warningBg, palette.warning.WithAlpha(0.28)
	}
	height, labelWidth, actionsY := float32(38), bounds.Width-260, bounds.Y+5
	if bounds.Width < 580 && ready {
		height, labelWidth, actionsY = 68, bounds.Width-28, bounds.Y+33
	} else if !ready {
		labelWidth = bounds.Width - 100
	}
	canvas.Fill(ui.Rect{X: bounds.X, Y: bounds.Y, Width: bounds.Width, Height: height}, bg)
	canvas.Fill(ui.Rect{X: bounds.X, Y: bounds.Y + height - 1, Width: bounds.Width, Height: 1}, line)
	view := settingsView{state: state, canvas: canvas, theme: theme, palette: palette}
	view.label(label, ui.Rect{X: bounds.X + 14, Y: bounds.Y + 4, Width: labelWidth, Height: 28}, 12, gfx.WeightMedium, palette.ink)
	dismissBounds := ui.Rect{X: bounds.X + bounds.Width - 82, Y: actionsY, Width: 70, Height: 28}
	if ready {
		paintStyledButton(canvas, imagePasteActionID, action, "", gfx.Icon{}, ui.Rect{X: dismissBounds.X - 160, Y: actionsY, Width: 152, Height: 28}, btnPrimary, false, !canInsert, palette, state.applyImagePaste)
	}
	paintStyledButton(canvas, imagePasteDiscardID, dismiss, "", gfx.Icon{}, dismissBounds, btnSecondary, false, false, palette, state.imageHost.clearImagePaste)
	bounds.Y += height
	bounds.Height = max(0, bounds.Height-height)
	return bounds
}
func pasteLocalMarkdownImageWithExt(document *session.Document, start, end int, image []byte, ext string, rendered bool) error {
	if ext == "" || ext == ".png" {
		return pasteLocalMarkdownImage(document, start, end, image, rendered)
	}
	source := document.Text()
	markup := "![图片](" + localImageAssetPath(image, ext) + ")"
	candidate := markdownImageCommand(document, start, end, markup, rendered)
	if candidate.Err != nil {
		return candidate.Err
	}
	if !document.FitsSavedSize(len(source) - (end - start) + len(markup)) {
		return fmt.Errorf("插入图片后文档超过 %d MiB", workspace.MaxDocumentSize>>20)
	}
	if err := writeClipboardImageAsset(document, image, ext); err != nil {
		return err
	}
	if err := document.VerifyDisk(); err != nil {
		return err
	}
	return applyMarkdownImageCommand(document, start, end, candidate)
}
func writeClipboardImageAsset(document *session.Document, image []byte, ext string) error {
	_, err := writeLocalImageAsset(document.Path, document.SavedLocation(), image, ext)
	if errors.Is(err, workspace.ErrAssetContentConflict) {
		return errors.New("同名图片文件已存在，内容不同")
	}
	return err
}
func writeClipboardPNGAsset(document *session.Document, image []byte) error {
	return writeClipboardImageAsset(document, image, ".png")
}

// Rendered image insertion uses the same paired-marker repairs as text paste.
// Source/split insertion retains its literal source-range contract.
func markdownImageCommand(d *session.Document, start, end int, markup string, rendered bool) mdcommand.Result {
	before := editing.TextSelection(start, end)
	if rendered {
		return mdcommand.InsertMarkdown([]byte(d.Text()), before, markup, d.Newline())
	}
	return mdcommand.Result{Patches: []mdcommand.Patch{{Start: start, End: end, Text: markup}}, Sel: editing.TextSelection(start+len(markup), start+len(markup))}
}
func applyMarkdownImageCommand(d *session.Document, start, end int, r mdcommand.Result) error {
	if r.Err != nil {
		return r.Err
	}
	source := d.Text()
	next := mdcommand.Apply([]byte(source), r.Patches)
	if !d.FitsSavedSize(len(next)) {
		return fmt.Errorf("插入图片后文档超过 %d MiB", workspace.MaxDocumentSize>>20)
	}
	patches := make([]session.Patch, len(r.Patches))
	for i, p := range r.Patches {
		patches[i] = session.Patch{Start: p.Start, End: p.End, Text: p.Text}
	}
	return d.ApplyPatches(patches, sourceRuneRange(source, editing.TextSelection(start, end)), sourceRuneRange(string(next), r.Sel))
}
