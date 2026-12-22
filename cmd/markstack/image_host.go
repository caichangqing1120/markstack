package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"

	"markstack/cmd/markstack/vivaapp"

	"markstack/internal/imagehost"
	"markstack/internal/secrets"
	"markstack/internal/session"
)

var (
	settingsImageHostID    = controlTree.ID(page, "settings-image-host")
	imageHostLocalID       = controlTree.ID(page, "image-host-local")
	imageHostHTTPID        = controlTree.ID(page, "image-host-http")
	imageHostS3ID          = controlTree.ID(page, "image-host-s3")
	imageHostModePostID    = controlTree.ID(page, "image-host-method-post")
	imageHostModePutID     = controlTree.ID(page, "image-host-method-put")
	imageHostPathStyleID   = controlTree.ID(page, "image-host-path-style")
	imageHostSaveID        = controlTree.ID(page, "image-host-save")
	imageHostTestID        = controlTree.ID(page, "image-host-test")
	imageHostWriteTestID   = controlTree.ID(page, "image-host-write-test")
	imageHostCustomDirID   = controlTree.ID(page, "image-host-custom-directory")
	imageHostAuthorizeID   = controlTree.ID(page, "image-host-authorize-directory")
	imageHostRemoteID      = controlTree.ID(page, "image-host-remote-images")
	imageHostExportCacheID = controlTree.ID(page, "image-host-export-cache")
	imageHostFallbackID    = controlTree.ID(page, "image-host-local-fallback")
	imageHostLayouts       = controlTree.Sub(page, controlTree.Name("image-host-layouts"))
	imageHostNaming        = controlTree.Sub(page, controlTree.Name("image-host-naming"))
	imageHostPresets       = controlTree.Sub(page, controlTree.Name("image-host-presets"))
	imageHostHTTPEndpoint  = controlTree.ID(page, "image-host-http-endpoint")
	imageHostHTTPFileField = controlTree.ID(page, "image-host-http-file-field")
	imageHostHTTPJSONPath  = controlTree.ID(page, "image-host-http-json-path")
	imageHostHTTPHeaders   = controlTree.ID(page, "image-host-http-headers")
	imageHostS3Endpoint    = controlTree.ID(page, "image-host-s3-endpoint")
	imageHostS3Region      = controlTree.ID(page, "image-host-s3-region")
	imageHostS3Bucket      = controlTree.ID(page, "image-host-s3-bucket")
	imageHostS3AccessKey   = controlTree.ID(page, "image-host-s3-access-key")
	imageHostS3Secret      = controlTree.ID(page, "image-host-s3-secret")
	imageHostS3Prefix      = controlTree.ID(page, "image-host-s3-prefix")
	imageHostS3PublicBase  = controlTree.ID(page, "image-host-s3-public-base")
)

type imageHostState struct {
	cfg     imagehost.Config
	store   *imagehost.ConfigStore
	loadErr error
	form    *imageHostForm
	upload  func(context.Context, imagehost.Config, string, []byte, string) (string, error)
	test    func(context.Context, imagehost.Config) error
	paste   *pendingImagePaste
	batch   *imageImportBatch
	publish panelScan[publishCopyResult]
}

type imageHostForm struct {
	local             imagehost.LocalConfig
	autoLocalFallback bool
	testWrites        bool
	previewTime       time.Time
	mode              imagehost.Mode
	credentialMode    string
	method            string
	pathStyle         bool
	fields            map[gfx.ID]*vivaapp.TextInput
	feedback          string
	scan              panelScan[struct{}]
}

var (
	errImageHostHeaders = errors.New("custom headers must be a JSON object with string values")
	errImageHostIME     = errors.New("finish composing text first")
)

func (state *imageHostState) loadImageHost() {
	if os.Getenv("VIVA_HEADLESS") == "1" && os.Getenv("MARKSTACK_IMAGEHOST_PATH") == "" {
		return
	}
	store, err := imagehost.DefaultStore()
	if err == nil {
		err = state.enableImageHost(store)
	}
	state.loadErr = err
}

func (state *imageHostState) enableImageHost(store imagehost.ConfigStore) error {
	if store.Secrets == nil {
		store.Secrets = applicationSecretStore()
	}
	state.store = &store
	state.cfg, state.loadErr = store.Load()
	return state.loadErr
}

func (state *model) initImageHostForm() {
	state.runtime.desktop.ensureCredentialsReady(state)
	cfg := state.imageHost.cfg
	if cfg.Mode == "" {
		cfg = imagehost.DefaultConfig()
	}
	headers := ""
	if len(cfg.HTTP.Headers) > 0 {
		data, _ := json.Marshal(cfg.HTTP.Headers)
		headers = string(data)
	}
	form := &imageHostForm{local: cfg.Local, autoLocalFallback: cfg.AutoLocalFallback, previewTime: time.Now(), mode: cfg.Mode, credentialMode: cfg.CredentialMode, method: cfg.HTTP.Method, pathStyle: cfg.S3.PathStyle, fields: make(map[gfx.ID]*vivaapp.TextInput)}
	form.local.AuthorizedRoots = append([]string(nil), cfg.Local.AuthorizedRoots...)
	for id, value := range map[gfx.ID]string{
		imageHostHTTPEndpoint: cfg.HTTP.Endpoint, imageHostHTTPFileField: cfg.HTTP.FileField,
		imageHostHTTPJSONPath: cfg.HTTP.JSONPath, imageHostHTTPHeaders: headers,
		imageHostS3Endpoint: cfg.S3.Endpoint, imageHostS3Region: cfg.S3.Region,
		imageHostS3Bucket: cfg.S3.Bucket, imageHostS3AccessKey: cfg.S3.AccessKeyID,
		imageHostS3Secret: cfg.S3.SecretAccessKey, imageHostS3Prefix: cfg.S3.PathPrefix,
		imageHostS3PublicBase: cfg.S3.PublicBaseURL,
		imageHostCustomDirID:  cfg.Local.CustomDirectory,
	} {
		form.fields[id] = &vivaapp.TextInput{Editor: text.NewEditor(value)}
	}
	if err := state.imageHost.loadErr; err != nil {
		form.feedback = state.imageHostErrorText(err)
	}
	state.imageHost.form = form
}

func (host *imageHostState) closeForm() {
	if host.form != nil {
		host.form.scan.stop()
		host.form = nil
	}
}

func (form *imageHostForm) configuration(saved imagehost.Config) (imagehost.Config, error) {
	if saved.Mode == "" {
		saved = imagehost.DefaultConfig()
	}
	for _, field := range form.fields {
		if _, composing := field.Editor.Composition(); composing {
			return imagehost.Config{}, errImageHostIME
		}
	}
	value := func(id gfx.ID) string { return strings.TrimSpace(form.fields[id].Editor.CommittedString()) }
	saved.Mode = form.mode
	saved.Local = form.local
	saved.Local.CustomDirectory = value(imageHostCustomDirID)
	saved.AutoLocalFallback = form.autoLocalFallback
	saved.CredentialMode = form.credentialMode
	switch form.mode {
	case imagehost.ModeHTTP:
		saved.HTTP = imagehost.HTTPConfig{Endpoint: value(imageHostHTTPEndpoint), Method: form.method, FileField: value(imageHostHTTPFileField), JSONPath: value(imageHostHTTPJSONPath)}
		if input := value(imageHostHTTPHeaders); input != "" {
			if err := json.Unmarshal([]byte(input), &saved.HTTP.Headers); err != nil || saved.HTTP.Headers == nil {
				return imagehost.Config{}, errImageHostHeaders
			}
		}
	case imagehost.ModeS3:
		saved.S3 = imagehost.S3Config{
			Endpoint: value(imageHostS3Endpoint), Region: value(imageHostS3Region), Bucket: value(imageHostS3Bucket),
			AccessKeyID: value(imageHostS3AccessKey), SecretAccessKey: value(imageHostS3Secret), PathPrefix: value(imageHostS3Prefix),
			PublicBaseURL: value(imageHostS3PublicBase), PathStyle: form.pathStyle,
		}
	}
	return saved, saved.Validate()
}

func (state *model) saveImageHost() {
	host := &state.imageHost
	form := host.form
	cfg, err := form.configuration(host.cfg)
	var warning error
	if err == nil {
		if host.store == nil {
			err = imagehost.ErrWriteStore
		} else {
			err = host.store.Save(cfg)
			if errors.Is(err, secrets.ErrCleanup) {
				warning, err = err, nil
			}
			if err == nil {
				if cfg.CredentialMode == secrets.ModeSession {
					cfg.CredentialRefs = nil
				} else {
					cfg, err = host.store.Load()
				}
			}
		}
	}
	if err != nil {
		form.feedback = state.imageHostErrorText(err)
	} else {
		host.cfg = cfg
		state.media.markdownBlocks = nil
		clearPreviewImageTargetCache(&state.media)
		host.loadErr = warning
		form.feedback = state.local("图片上传设置已保存", "Image upload settings saved")
		if errors.Is(host.loadErr, secrets.ErrCleanup) {
			form.feedback = state.local("配置已保存，但旧凭据清理失败", "Configuration saved; obsolete credential cleanup failed")
		}
	}
	state.invalidator.Invalidate()
}

func (state *model) testImageHost() {
	runImageHostTest(state, false)
}

func runImageHostTest(state *model, writes bool) {
	form := state.imageHost.form
	cfg, err := form.configuration(state.imageHost.cfg)
	if err != nil {
		form.feedback = state.imageHostErrorText(err)
		return
	}
	test := state.imageHost.test
	if cfg.Mode == imagehost.ModeHTTP {
		writes = true
	}
	if test == nil {
		if cfg.Mode == imagehost.ModeS3 && !writes {
			test = imagehost.ProbeConnection
		} else {
			test = imagehost.TestConnection
			writes = true
		}
	}
	form.testWrites = writes
	form.feedback = state.local("正在检查存储桶访问…", "Checking bucket access…")
	if writes {
		form.feedback = state.local("正在上传测试图片（会创建对象）…", "Uploading a test image (creates an object)…")
	}
	form.scan.start(state.invalidator.Invalidate, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, test(ctx, cfg)
	})
}

func (state *model) drainImageHost() {
	if form := state.imageHost.form; form != nil {
		if result, ready := form.scan.receive(); ready {
			form.feedback = state.local("测试上传成功", "Test upload succeeded")
			if !form.testWrites {
				form.feedback = state.local("存储桶访问检查通过；未测试写入权限", "Bucket access succeeded; upload permission was not tested")
			}
			if result.err != nil {
				form.feedback = state.imageHostErrorText(result.err)
			}
		}
	}
	state.drainImagePaste()
	drainImageImport(state)
	drainPublishCopy(state)
}

func (state *model) imageHostErrorText(err error) string {
	if message := credentialFailureText(state.local, err); message != "" {
		return message
	}
	var status imagehost.StatusError
	local := state.local
	switch {
	case errors.As(err, &status):
		return local("上传服务器拒绝请求：HTTP ", "Upload server rejected request: HTTP ") + strconv.Itoa(int(status))
	case errors.Is(err, imagehost.ErrTimeout):
		return local("上传超时，请检查网络", "Upload timed out; check your connection")
	case errors.Is(err, imagehost.ErrNetwork):
		return local("无法连接上传服务，请检查地址和网络", "Couldn't connect to the upload server; check the endpoint and network")
	case errors.Is(err, imagehost.ErrUnsafeURL), errors.Is(err, imagehost.ErrResponse):
		return local("上传服务未返回安全链接，请检查响应和 JSON 路径", "No safe URL returned; check the server response and JSON path")
	case errors.Is(err, imagehost.ErrConfig):
		return local("图片上传配置无效，请检查地址、参数和凭证", "Invalid image upload settings; check the endpoint, options and credentials")
	case errors.Is(err, errImageHostHeaders):
		return local("请求头必须为值全为字符串的 JSON 对象", "Headers must be a JSON object with string values")
	case errors.Is(err, errImageHostIME):
		return local("请先完成输入法组合", "Finish composing text first")
	case errors.Is(err, imagehost.ErrLocalAuthorization):
		return local("请先选择并授权自定义图片文件夹", "Select and authorize the custom image directory first")
	case errors.Is(err, imagehost.ErrUnsafeStore):
		return local("图片上传配置路径或权限不安全", "Image upload settings path or permissions are unsafe")
	case errors.Is(err, imagehost.ErrCorruptStore):
		return local("图片上传配置无效或过大，未覆盖原文件", "Image upload settings are invalid or too large; original file kept")
	case errors.Is(err, imagehost.ErrReadStore), errors.Is(err, imagehost.ErrWriteStore):
		return local("无法读取或保存私有图片上传配置", "Couldn't read or save private image upload settings")
	default:
		return local("上传失败，请检查图片上传配置", "Upload failed; check image upload settings")
	}
}

func (view settingsView) imageHostRows() int {
	if form := view.state.imageHost.form; form != nil {
		switch form.mode {
		case imagehost.ModeHTTP:
			return 10
		case imagehost.ModeS3:
			return 15
		}
	}
	return 11
}

func (view settingsView) paintImageHost(bounds ui.Rect) {
	state := view.state
	form := state.imageHost.form
	if form == nil {
		return
	}
	local := state.local
	busy := form.scan.ready != nil
	view.paintCredentialStorage(bounds, imageCredentialIDs, form.credentialMode, len(state.imageHost.cfg.CredentialRefs) != 0, state.imageHost.loadErr, !busy, false, func(mode string) { form.credentialMode = mode })
	bounds.Y += view.credentialStorageHeight() + view.groupGap()
	rows := view.imageHostRows()
	mode := form.mode
	card := view.group(bounds, local("图片上传", "Image upload"), rows)
	view.segments(view.row(card, 0, local("保存方式", "Storage"), 288), string(mode), []settingOption{
		{imageHostLocalID, string(imagehost.ModeLocal), local("本地保存", "Local"), ""},
		{imageHostHTTPID, string(imagehost.ModeHTTP), local("自定义上传", "Custom HTTP"), ""},
		{imageHostS3ID, string(imagehost.ModeS3), local("对象存储 S3", "S3 / OSS"), ""},
	}, !busy, func(value string) {
		if form.mode != imagehost.Mode(value) {
			form.mode = imagehost.Mode(value)
			form.feedback = ""
			state.settings.scroll = 0
			state.invalidator.Invalidate()
		}
	})
	field := func(id gfx.ID, index int, label, placeholder string, secure bool) {
		area := view.row(card, index, label, min(float32(288), card.Width-192))
		input := form.fields[id].Editor
		focused := view.canvas.Focused() == id
		value := input.CommittedString()
		inputTheme := view.theme
		inputTheme.Metrics.FontSizeM = state.preferences.UISize(12)
		inputTheme.Input = view.palette.borderControl
		components.PaintInput(view.canvas, inputTheme, area, components.InputSnapshot{
			ID: id, Label: label, Placeholder: placeholder, Value: value, Secure: secure,
			Focused: focused, Disabled: busy, PlatformEditing: focused && value != "", ShowCaret: focused && value == "",
		})
	}
	switch mode {
	case imagehost.ModeHTTP:
		field(imageHostHTTPEndpoint, 1, local("上传地址", "Upload endpoint"), "https://", false)
		view.segments(view.row(card, 2, local("请求方法", "HTTP method"), settingsShortControl), form.method, []settingOption{
			{imageHostModePostID, "POST", "POST", ""}, {imageHostModePutID, "PUT", "PUT", ""},
		}, !busy, func(value string) { form.method = value })
		field(imageHostHTTPFileField, 3, local("文件字段", "File field"), "file", false)
		field(imageHostHTTPJSONPath, 4, local("响应 JSON 路径", "Response JSON path"), "data.url", false)
		field(imageHostHTTPHeaders, 5, local("请求头（隐藏）", "Headers (hidden)"), `{"Header":"value"}`, true)
	case imagehost.ModeS3:
		var presets []settingOption
		for index, preset := range []string{"aws", "r2", "oss", "cos", "minio"} {
			presets = append(presets, settingOption{imageHostPresets.At(index), preset, strings.ToUpper(preset), ""})
		}
		view.segments(view.row(card, 1, local("厂商预填", "Provider preset"), 288), "", presets, !busy, func(preset string) {
			current := imagehost.S3Config{Endpoint: form.fields[imageHostS3Endpoint].Editor.CommittedString(), Region: form.fields[imageHostS3Region].Editor.CommittedString()}
			chosen, err := imagehost.ApplyS3Preset(current, preset)
			if err != nil {
				form.feedback = state.imageHostErrorText(err)
				return
			}
			form.pathStyle = chosen.PathStyle
			form.fields[imageHostS3Endpoint].Editor = text.NewEditor(chosen.Endpoint)
			form.fields[imageHostS3Region].Editor = text.NewEditor(chosen.Region)
			form.fields[imageHostS3PublicBase].Editor = text.NewEditor("")
			form.feedback = local("请填写本账号的域名、区域、存储桶和公开 URL；预填不代表厂商实测兼容", "Set your account endpoint, region, bucket and public URL; presets do not prove provider compatibility")
		})
		field(imageHostS3Endpoint, 2, local("上传地址", "Upload endpoint"), "https://", false)
		field(imageHostS3Region, 3, local("区域", "Region"), "us-east-1", false)
		field(imageHostS3Bucket, 4, local("存储桶", "Bucket"), "", false)
		field(imageHostS3AccessKey, 5, "Access Key ID", "", true)
		field(imageHostS3Secret, 6, "Secret Access Key", "", true)
		field(imageHostS3Prefix, 7, local("对象前缀", "Object prefix"), "images/", false)
		field(imageHostS3PublicBase, 8, local("公开 URL 前缀", "Public URL base"), "https://", false)
		label := local("使用路径式地址", "Use path-style URLs")
		if view.switchControl(imageHostPathStyleID, view.row(card, 9, label, 48), label, form.pathStyle, !busy) {
			form.pathStyle = !form.pathStyle
		}
		view.value(view.row(card, 10, local("访问测试", "Access test"), 288), local("HEAD 不创建对象；写入测试会创建 PNG", "HEAD creates no object; write test creates a PNG"))
	default:
		layout := form.local.Layout
		if layout == "" {
			layout = imagehost.LayoutAssets
		}
		view.segments(view.row(card, 1, local("保存目录", "Directory layout"), 288), string(layout), []settingOption{
			{imageHostLayouts.At(0), string(imagehost.LayoutAssets), "assets/", ""},
			{imageHostLayouts.At(1), string(imagehost.LayoutDocument), local("按文档", "Per note"), ""},
			{imageHostLayouts.At(2), string(imagehost.LayoutDated), local("年月", "Year/month"), ""},
			{imageHostLayouts.At(3), string(imagehost.LayoutCustom), local("自定义", "Custom"), ""},
		}, !busy, func(value string) { form.local.Layout = imagehost.LocalLayout(value) })
		naming := form.local.Naming
		if naming == "" {
			naming = imagehost.NamingHash
		}
		options := []settingOption{{imageHostNaming.At(0), string(imagehost.NamingHash), local("内容哈希", "Hash"), ""}, {imageHostNaming.At(1), string(imagehost.NamingDateHash), local("日期+哈希", "Date+hash"), ""}, {imageHostNaming.At(2), string(imagehost.NamingUUID), "UUID", ""}, {imageHostNaming.At(3), string(imagehost.NamingOriginal), local("原文件名", "Original"), ""}, {imageHostNaming.At(4), string(imagehost.NamingTimestamp), local("时间戳", "Timestamp"), ""}, {imageHostNaming.At(5), string(imagehost.NamingDocument), local("文档前缀", "Note prefix"), ""}}
		view.segments(view.row(card, 2, local("文件命名", "Image name"), 288), string(naming), options[:3], !busy, func(value string) { form.local.Naming = imagehost.MediaNaming(value) })
		view.segments(view.row(card, 3, "", 288), string(naming), options[3:], !busy, func(value string) { form.local.Naming = imagehost.MediaNaming(value) })
		field(imageHostCustomDirID, 4, local("自定义目录", "Custom directory"), "images/", false)
		view.button(imageHostAuthorizeID, local("选择并授权文件夹", "Choose and authorize folder"), view.row(card, 5, local("绝对目录授权", "Absolute directory access"), 260), false, !busy && layout == imagehost.LayoutCustom, func() {
			selected, err := vivaapp.OpenDirectory(vivaapp.OpenDirectoryOptions{Title: local("授权图片保存与读取文件夹", "Authorize image storage and reading")})
			if errors.Is(err, vivaapp.ErrCanceled) {
				return
			}
			if err != nil {
				form.feedback = err.Error()
				return
			}
			selected, err = filepath.EvalSymlinks(selected)
			if err != nil {
				form.feedback = err.Error()
				return
			}
			known := false
			for _, root := range form.local.AuthorizedRoots {
				if root == selected {
					known = true
					break
				}
			}
			if !known {
				if len(form.local.AuthorizedRoots) >= 16 {
					form.feedback = local("已授权目录最多 16 个", "At most 16 image directories may be authorized")
					return
				}
				form.local.AuthorizedRoots = append(form.local.AuthorizedRoots, selected)
			}
			form.fields[imageHostCustomDirID].Editor = text.NewEditor(selected)
			form.feedback = local("文件夹已选择；保存后仅授予图片读取、导入和备份权限", "Folder selected; saving grants image reading, import and backup access")
		})
		previewCfg := form.local
		previewCfg.CustomDirectory = strings.TrimSpace(form.fields[imageHostCustomDirID].Editor.CommittedString())
		documentPath := "note.md"
		if current := state.session.Current(); current != nil && current.Path != "" {
			documentPath = current.Path
		}
		name := "image.png"
		if previewCfg.Naming == imagehost.NamingUUID {
			previewCfg.Naming = imagehost.NamingOriginal
			name = "xxxxxxxx-xxxx-4xxx-8xxx-xxxxxxxxxxxx.png"
		}
		preview := local("请先保存文档", "Save the document first")
		if target, err := previewCfg.Target(documentPath, name, []byte("image-preview"), form.previewTime); err == nil {
			preview = filepath.ToSlash(filepath.Join(target.AuthorizedRoot, target.Directory, target.Filename))
		} else {
			preview = state.imageHostErrorText(err)
		}
		view.value(view.row(card, 6, local("新图片路径预览", "New image path preview"), 288), preview)
	}
	label := local("自动加载远程图片", "Automatically load remote images")
	view.toggle(imageHostRemoteID, view.row(card, rows-4, label, 48), label, state.preferences.AllowRemoteImages, func(next *session.Preferences) {
		next.AllowRemoteImages = !next.AllowRemoteImages
		state.media.markdownBlocks = nil
	})
	label = local("导出嵌入已缓存远图（不联网）", "Embed cached remote images in exports (offline)")
	view.toggle(imageHostExportCacheID, view.row(card, rows-3, label, 48), label, state.preferences.ExportCachedRemoteImages, func(next *session.Preferences) { next.ExportCachedRemoteImages = !next.ExportCachedRemoteImages })
	label = local("上传失败后自动保存到本地", "Automatically save failed uploads locally")
	if view.switchControl(imageHostFallbackID, view.row(card, rows-2, label, 48), label, form.autoLocalFallback, !busy) {
		form.autoLocalFallback = !form.autoLocalFallback
	}
	save, test := local("保存", "Save"), local("测试上传（创建图片）", "Test upload (creates image)")
	if mode == imagehost.ModeS3 {
		test = local("测试访问", "Test access")
	}
	width := float32(214)
	if mode == imagehost.ModeS3 {
		width = 350
	}
	actions := view.row(card, rows-1, "", width)
	view.button(imageHostTestID, test, ui.Rect{X: actions.X, Y: actions.Y, Width: 122, Height: actions.Height}, false, !busy && mode != imagehost.ModeLocal, state.testImageHost)
	if mode == imagehost.ModeS3 {
		view.button(imageHostWriteTestID, local("测试写入（创建对象）", "Test write (creates object)"), ui.Rect{X: actions.X + 130, Y: actions.Y, Width: 132, Height: actions.Height}, false, !busy, func() { runImageHostTest(state, true) })
		actions.X += 138
	}
	actions.X, actions.Width = actions.X+130, 84
	view.button(imageHostSaveID, save, actions, true, !busy, state.saveImageHost)
}
