package main

import (
	"errors"
	"fmt"
	"net/url"
	"path"
	"path/filepath"
	"strings"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"markstack/internal/workspace"
)

var assetControls = controlTree.Sub(page, controlTree.Name("document-assets"))

func paintDocumentAssets(state *model, canvas *gfx.Canvas, palette colors, box ui.Rect) {
	a := state.media.manager.documentAssets
	locked := state.mode == readMode || a.document.ReadOnly()
	label := func(value string, y float32) {
		canvas.Label(ellipsize(canvas, value, box.Width-48, state.uiSize(13)), ui.Rect{X: box.X + 22, Y: box.Y + y, Width: box.Width - 44, Height: 28}, gfx.TextStyle{Size: state.uiSize(13), Color: palette.ink})
	}
	button := func(id int, caption string, x, y, w float32, disabled bool, action func() error) {
		paintStyledButton(canvas, assetControls.At(id), caption, "", gfx.Icon{}, ui.Rect{X: box.X + x, Y: box.Y + y, Width: w, Height: 30}, btnSecondary, false, disabled, palette, func() {
			if err := action(); err != nil && !errors.Is(err, app.ErrCanceled) {
				a.status = assetErrorText(state, err)
			}
		})
	}
	button(1, state.local("关闭", "Close"), box.Width-96, 13, 74, false, func() error { state.media.closeMediaManager(); return nil })
	canvas.SetInitialFocus(assetControls.At(1))
	canvas.SetEscapeTarget(assetControls.At(1))
	label(fmt.Sprintf(state.local("文内图片（%d 处引用）", "Article images (%d references)"), len(a.refs)), 15)
	if a.bundleScan.ready != nil {
		label(a.status, 70)
		button(5, state.local("取消", "Cancel"), 22, 120, 100, false, func() error { a.bundleScan.stop(); a.inspect(state); return nil })
		return
	}
	if a.changes != nil {
		label(fmt.Sprintf(state.local("确认修改当前文档 · %d/%d", "Review changes to this article · %d/%d"), a.previewIndex+1, len(a.changes)), 65)
		change := a.changes[a.previewIndex]
		label(change.from, 108)
		label("→ "+change.target, 145)
		button(2, "‹", 22, 192, 48, a.previewIndex == 0, func() error { a.previewIndex--; return nil })
		button(3, "›", 82, 192, 48, a.previewIndex+1 >= len(a.changes), func() error { a.previewIndex++; return nil })
		button(4, state.local("确认", "Confirm"), 150, 192, 96, locked, func() error { return a.apply(state) })
		button(5, state.local("取消", "Cancel"), 260, 192, 96, false, func() error { a.changes = nil; a.inspect(state); return nil })
		label(a.status, 240)
		return
	}
	empty := len(a.refs) == 0
	if !empty {
		r := a.refs[a.index]
		label(fmt.Sprintf("%d / %d    %s", a.index+1, len(a.refs), r.Alt), 62)
		label(r.Destination, 94)
	} else {
		label(state.local("此文档没有图片引用", "This article has no image references"), 62)
	}
	label(a.status, 128)
	button(2, state.local("上一张", "Previous"), 22, 176, 90, empty || a.index == 0, func() error { a.index--; a.inspect(state); return nil })
	button(3, state.local("下一张", "Next"), 120, 176, 90, empty || a.index+1 == len(a.refs), func() error { a.index++; a.inspect(state); return nil })
	button(6, state.local("定位", "Locate"), 218, 176, 85, empty, func() error {
		if err := a.check(state); err != nil {
			return err
		}
		r := a.refs[a.index]
		state.media.closeMediaManager()
		if locked {
			state.focusMarkdownSource(r.Start, r.Start, false)
		} else {
			state.revealSourceLocation(r.Start, r.End, state.local("文内图片", "Article image"))
		}
		return nil
	})
	button(7, state.local("重试", "Retry"), 311, 176, 82, false, func() error {
		state.media.markdownBlocks = nil
		clearPreviewImageTargetCache(&state.media)
		openDocumentAssets(state)
		b := state.media.manager.documentAssets
		if b != nil && len(b.refs) > a.index {
			if b.path == a.path && b.document == a.document {
				b.priorPath, b.priorLocation = a.priorPath, a.priorLocation
			}
			b.index = a.index
			b.inspect(state)
		}
		return nil
	})
	button(8, state.local("打开目录", "Show in folder"), 401, 176, 122, a.resolved == "", func() error {
		if err := a.check(state); err != nil {
			return err
		}
		a.inspect(state)
		if a.resolved != "" {
			revealPathWithToast(state, a.resolved)
		}
		return nil
	})
	button(9, state.local("重选图片", "Choose image"), 22, 222, 128, empty || isRemoteImage(a.refs[a.index].Destination) || locked, func() error {
		files, err := app.OpenFiles(app.OpenFileOptions{Title: state.local("重选图片", "Choose image")})
		if err != nil || len(files) != 1 {
			return err
		}
		return a.prepare(state, map[string]string{a.refs[a.index].Destination: files[0]}, false)
	})
	button(10, state.local("批量重连", "Reconnect folder"), 158, 222, 148, empty || locked, func() error {
		directory, err := app.OpenDirectory(app.OpenDirectoryOptions{Title: state.local("选择含同名图片的文件夹", "Choose folder containing matching images")})
		if err != nil || directory == "" {
			return err
		}
		access := a.currentAccess(state)
		picks := map[string]string{}
		for _, r := range a.refs {
			if isRemoteImage(r.Destination) {
				continue
			}
			if _, _, _, err := access.read(r.Destination); err == nil {
				continue
			}
			decoded, err := url.PathUnescape(r.Destination)
			if err != nil {
				continue
			}
			name := path.Base(strings.ReplaceAll(decoded, `\`, "/"))
			if workspace.ValidateName(name) != nil {
				continue
			}
			picked := filepath.Join(directory, name)
			if _, _, _, err := readMarkdownImageAsset(picked); err == nil {
				picks[r.Destination] = picked
			}
		}
		return a.prepare(state, picks, false)
	})
	button(11, state.local("复制归集", "Collect copies"), 314, 222, 130, empty || locked, func() error { return a.prepare(state, nil, true) })
	button(12, state.local("保存便携包", "Save ZIP package"), 22, 268, 165, false, func() error {
		target, err := app.SaveFile(app.SaveFileOptions{Title: state.local("创建便携文章包", "Create portable article package"), SuggestedName: strings.TrimSuffix(filepath.Base(a.path), filepath.Ext(a.path)) + ".zip", DefaultExtension: "zip"})
		if err != nil || target == "" {
			return err
		}
		return a.startBundle(state, target)
	})
	rows := int((box.Height - 326) / 32)
	if rows > 0 {
		start := a.index / rows * rows
		for i := start; i < min(len(a.refs), start+rows); i++ {
			row := a.refs[i]
			caption := fmt.Sprintf("%d   %s   %s", i+1, row.Alt, row.Destination)
			button(20+i-start, ellipsize(canvas, caption, box.Width-74, state.uiSize(12)), 22, 314+float32(i-start)*32, box.Width-44, false, func() error { a.index = i; a.inspect(state); return nil })
		}
	}

}
