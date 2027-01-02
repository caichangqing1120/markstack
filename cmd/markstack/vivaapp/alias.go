//go:build !darwin || cgo

// Package vivaapp re-exports the Viva application shell API that MarkStack uses.
// Every native build that links Viva's window backend sees these as aliases of
// github.com/vivaui/viva/app, so behaviour is unchanged. The cgo-less darwin
// build uses the pure-Go stand-ins in nocgo.go instead: Viva's darwin backend
// requires cgo, and this layer keeps the application code compiling without it.
package vivaapp

import (
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/app/iconpng"
	"github.com/vivaui/viva/text"

	"markstack/internal/session"
)

type (
	Application          = app.Application
	Appearance           = app.Appearance
	Color                = app.Color
	Config               = app.Config
	Delivery             = app.Delivery
	DocumentIdentity     = app.DocumentIdentity
	FileFilter           = app.FileFilter
	GlobalShortcut       = app.GlobalShortcut
	Invalidator          = app.Invalidator
	JumpList             = app.JumpList
	JumpListTask         = app.JumpListTask
	Menu                 = app.Menu
	MenuBarItem          = app.MenuBarItem
	OpenDirectoryOptions = app.OpenDirectoryOptions
	OpenFileOptions      = app.OpenFileOptions
	SaveFileOptions      = app.SaveFileOptions
	TextCommand          = app.TextCommand
	TextEvent            = app.TextEvent
	TextInput            = app.TextInput
	TextInputContext     = app.TextInputContext
	TextMenuLabels       = app.TextMenuLabels
	TextRange            = app.TextRange
	TextState            = app.TextState
	Window               = app.Window
	WindowControlsStyle  = app.WindowControlsStyle
	WindowIcon           = app.WindowIcon
)

const (
	AppearanceDark    = app.AppearanceDark
	AppearanceLight   = app.AppearanceLight
	AppearanceUnknown = app.AppearanceUnknown

	TextCancelComposition                   = app.TextCancelComposition
	TextCommandEvent                        = app.TextCommandEvent
	TextDeleteBackward                      = app.TextDeleteBackward
	TextDeleteForward                       = app.TextDeleteForward
	TextDeleteToLineEnd                     = app.TextDeleteToLineEnd
	TextDeleteToLineStart                   = app.TextDeleteToLineStart
	TextDeleteWordBackward                  = app.TextDeleteWordBackward
	TextDeleteWordForward                   = app.TextDeleteWordForward
	TextInsert                              = app.TextInsert
	TextInsertLineBreak                     = app.TextInsertLineBreak
	TextInsertNewline                       = app.TextInsertNewline
	TextInsertTab                           = app.TextInsertTab
	TextMoveDocumentEnd                     = app.TextMoveDocumentEnd
	TextMoveDocumentEndAndModifySelection   = app.TextMoveDocumentEndAndModifySelection
	TextMoveDocumentStart                   = app.TextMoveDocumentStart
	TextMoveDocumentStartAndModifySelection = app.TextMoveDocumentStartAndModifySelection
	TextMoveLeft                            = app.TextMoveLeft
	TextMoveLeftAndModifySelection          = app.TextMoveLeftAndModifySelection
	TextMoveLineEnd                         = app.TextMoveLineEnd
	TextMoveLineEndAndModifySelection       = app.TextMoveLineEndAndModifySelection
	TextMoveLineStart                       = app.TextMoveLineStart
	TextMoveLineStartAndModifySelection     = app.TextMoveLineStartAndModifySelection
	TextMoveRight                           = app.TextMoveRight
	TextMoveRightAndModifySelection         = app.TextMoveRightAndModifySelection
	TextMoveWordLeft                        = app.TextMoveWordLeft
	TextMoveWordLeftAndModifySelection      = app.TextMoveWordLeftAndModifySelection
	TextMoveWordRight                       = app.TextMoveWordRight
	TextMoveWordRightAndModifySelection     = app.TextMoveWordRightAndModifySelection
	TextPaste                               = app.TextPaste
	TextPasteNoText                         = app.TextPasteNoText
	TextRedo                                = app.TextRedo
	TextSelectAll                           = app.TextSelectAll
	TextSetMarked                           = app.TextSetMarked
	TextSetSelection                        = app.TextSetSelection
	TextUndo                                = app.TextUndo
	TextUnmark                              = app.TextUnmark

	WindowCustomTitlebar = app.WindowCustomTitlebar
)

var (
	ErrCanceled    = app.ErrCanceled
	ErrUnsupported = app.ErrUnsupported
)

func AddRecentDocument(path string) error { return app.AddRecentDocument(path) }

func ClipboardImagePNG() ([]byte, error) { return app.ClipboardImagePNG() }

func ClipboardText() (string, error) { return app.ClipboardText() }

func DecodeFit(data []byte, limit int) (WindowIcon, error) { return iconpng.DecodeFit(data, limit) }

func FontTraits() session.FontTraits {
	infos := app.FontFamilyInfos()
	traits := make(session.FontTraits, len(infos))
	for _, info := range infos {
		traits[info.Name] = session.FontInfo{IsMonospace: info.IsMonospace, IsSymbol: info.IsSymbol, SupportsCJK: info.SupportsCJK}
	}
	return traits
}

func SetInterfaceFontFallbacks(families ...string) bool {
	return app.SetInterfaceFontFallbacks(families...)
}
func SetTextLanguage(language string) bool { return app.SetTextLanguage(language) }

func FontFamilies() []string { return app.FontFamilies() }

func OpenDirectory(options OpenDirectoryOptions) (string, error) {
	return app.OpenDirectory(options)
}

func OpenFiles(options OpenFileOptions) ([]string, error) { return app.OpenFiles(options) }

func OpenPath(path string) error { return app.OpenPath(path) }

func OpenURL(target string) error { return app.OpenURL(target) }

func PreferredLanguages() []string { return app.PreferredLanguages() }

func RegisterFont(data []byte) (string, func(), error) { return app.RegisterFont(data) }

func RegisterGlobalShortcut(s GlobalShortcut, pressed func()) (func(), error) {
	return app.RegisterGlobalShortcut(s, pressed)
}

func RevealPath(path string) error { return app.RevealPath(path) }

func RunApplication(start func(*Application) error) error { return app.RunApplication(start) }

func SaveFile(options SaveFileOptions) (string, error) { return app.SaveFile(options) }

func SetClipboardHTML(html, alt string) error { return app.SetClipboardHTML(html, alt) }

func SetClipboardText(value string) error { return app.SetClipboardText(value) }

func SetInterfaceFontFamily(family string) bool { return app.SetInterfaceFontFamily(family) }

func SetNativeAppearance(appearance Appearance) { app.SetNativeAppearance(appearance) }

func SetSensitiveClipboardText(value string) (func() (bool, error), error) {
	return app.SetSensitiveClipboardText(value)
}

func SystemAppearance() Appearance { return app.SystemAppearance() }

func TextStateOf(editor *text.Editor) TextState { return app.TextStateOf(editor) }

func WatchSystemAppearance(changed func()) func() { return app.WatchSystemAppearance(changed) }
