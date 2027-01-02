//go:build darwin && !cgo

package vivaapp

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"math"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/window"

	"markstack/internal/session"
)

// Viva's macOS window backend is implemented in Objective-C and requires cgo.
// A CGO_ENABLED=0 darwin build cannot link it, so this file provides pure-Go
// stand-ins for the shell API: the application code compiles, the text-input
// types stay the real window package types, and the native-only operations
// report ErrUnsupported.

type (
	Appearance       = window.Appearance
	TextCommand      = window.TextCommand
	TextEvent        = window.TextEvent
	TextInput        = window.TextInput
	TextInputContext = window.TextInputContext
	TextMenuLabels   = gfx.TextMenuLabels
	TextRange        = window.TextRange
	TextState        = window.TextState
)

const (
	AppearanceDark    = window.AppearanceDark
	AppearanceLight   = window.AppearanceLight
	AppearanceUnknown = window.AppearanceUnknown

	TextCancelComposition                   = window.TextCancelComposition
	TextCommandEvent                        = window.TextCommandEvent
	TextDeleteBackward                      = window.TextDeleteBackward
	TextDeleteForward                       = window.TextDeleteForward
	TextDeleteToLineEnd                     = window.TextDeleteToLineEnd
	TextDeleteToLineStart                   = window.TextDeleteToLineStart
	TextDeleteWordBackward                  = window.TextDeleteWordBackward
	TextDeleteWordForward                   = window.TextDeleteWordForward
	TextInsert                              = window.TextInsert
	TextInsertLineBreak                     = window.TextInsertLineBreak
	TextInsertNewline                       = window.TextInsertNewline
	TextInsertTab                           = window.TextInsertTab
	TextMoveDocumentEnd                     = window.TextMoveDocumentEnd
	TextMoveDocumentEndAndModifySelection   = window.TextMoveDocumentEndAndModifySelection
	TextMoveDocumentStart                   = window.TextMoveDocumentStart
	TextMoveDocumentStartAndModifySelection = window.TextMoveDocumentStartAndModifySelection
	TextMoveLeft                            = window.TextMoveLeft
	TextMoveLeftAndModifySelection          = window.TextMoveLeftAndModifySelection
	TextMoveLineEnd                         = window.TextMoveLineEnd
	TextMoveLineEndAndModifySelection       = window.TextMoveLineEndAndModifySelection
	TextMoveLineStart                       = window.TextMoveLineStart
	TextMoveLineStartAndModifySelection     = window.TextMoveLineStartAndModifySelection
	TextMoveRight                           = window.TextMoveRight
	TextMoveRightAndModifySelection         = window.TextMoveRightAndModifySelection
	TextMoveWordLeft                        = window.TextMoveWordLeft
	TextMoveWordLeftAndModifySelection      = window.TextMoveWordLeftAndModifySelection
	TextMoveWordRight                       = window.TextMoveWordRight
	TextMoveWordRightAndModifySelection     = window.TextMoveWordRightAndModifySelection
	TextPaste                               = window.TextPaste
	TextPasteNoText                         = window.TextPasteNoText
	TextRedo                                = window.TextRedo
	TextSelectAll                           = window.TextSelectAll
	TextSetMarked                           = window.TextSetMarked
	TextSetSelection                        = window.TextSetSelection
	TextUndo                                = window.TextUndo
	TextUnmark                              = window.TextUnmark
)

var (
	ErrUnsupported = errors.New("app: system integration is unsupported on this platform")
	ErrCanceled    = errors.New("app: operation canceled")
)

type WindowMode uint8

const (
	WindowTitled WindowMode = iota
	WindowFrameless
	WindowCustomTitlebar
	WindowPanel
	WindowNotification
)

type Color struct {
	Red   float64
	Green float64
	Blue  float64
	Alpha float64
}

type WindowControlsStyle struct {
	Foreground, Hover, Pressed gfx.Color
}

type WindowIcon struct {
	Size         int
	RGBA         []byte
	ResourcePath string
}

type DocumentIdentity struct {
	Path   string
	Edited bool
}

type FileFilter struct {
	Name    string
	Pattern string
}

type OpenFileOptions struct {
	InitialDirectory string
	Title            string
	Filters          []FileFilter
	AllowMultiple    bool
	ShowHiddenFiles  bool
}

type OpenDirectoryOptions struct {
	Title            string
	InitialDirectory string
	ShowHiddenFiles  bool
}

type SaveFileOptions struct {
	Title            string
	SuggestedName    string
	DefaultExtension string
	Filters          []FileFilter
}

type GlobalShortcut struct {
	Modifiers gfx.Modifiers
	Key       string
}

type JumpListTask struct {
	Title     string
	Arguments []string
}

type JumpList struct {
	Tasks  []JumpListTask
	Recent bool
}

type Menu struct {
	Title string
	Items []MenuBarItem
}

type MenuBarItem struct {
	Title     string
	Separator bool
	Disabled  bool
	Checked   bool
	Shortcut  keymap.Chord
	Submenu   []MenuBarItem
	OnSelect  func() gfx.EventResult
}

type Invalidator struct{}

func (*Invalidator) Invalidate() {}

type Delivery struct{}

func (*Delivery) Post(update func()) bool { return false }

type Config struct {
	Title             string
	Class             string
	Icon              WindowIcon
	Width             int
	Height            int
	MinWidth          int
	MinHeight         int
	WindowMode        WindowMode
	TitlebarHeight    float32
	WindowControls    func() WindowControlsStyle
	WindowBorderColor func() Color
	Tree              *gfx.Tree
	Paint             func(canvas *gfx.Canvas, size gfx.Size)
	OnWake            func()
	TextInput         window.TextInputProvider
	TextMenu          *TextMenuLabels
	Invalidator       *Invalidator
	Delivery          *Delivery
	OnPointer         func(event gfx.PointerEvent) gfx.EventResult
	OnKey             func(event gfx.KeyEvent) gfx.EventResult
	OnShortcut        func(event gfx.KeyEvent) gfx.EventResult
	CaptureMenuKeys   func() bool
	OnScroll          func(event gfx.ScrollEvent) gfx.EventResult
	OnFileDrop        func(event gfx.FileDropEvent) gfx.EventResult
	OnActivate        func()
	OnDeactivate      func() gfx.EventResult
	OnCloseRequest    func(allow func())
	OnClosed          func()
}

type Application struct{}

func (*Application) OpenWindow(Config, *gfx.Canvas) (*Window, error) {
	return nil, ErrUnsupported
}

func (*Application) Quit() {}

func (*Application) SetDockMenu([]MenuBarItem) error { return ErrUnsupported }

func (*Application) SetJumpList(JumpList) error { return ErrUnsupported }

func (*Application) SetMenuBar([]Menu) error { return ErrUnsupported }

func (*Application) OnOpenFiles(func([]string)) {}

func (*Application) OnQuitRequest(func(func())) {}

func (*Application) OnReopen(func()) {}

func (*Application) Delivery() *Delivery { return &Delivery{} }

type Window struct{}

func (*Window) SetTitle(string) error { return ErrUnsupported }

func (*Window) SetDocumentIdentity(DocumentIdentity) error { return ErrUnsupported }

func (*Window) Closed() bool { return true }

func (*Window) Show() {}

func (*Window) Minimize() error { return ErrUnsupported }

func AddRecentDocument(string) error { return ErrUnsupported }

func ClipboardImagePNG() ([]byte, error) { return nil, ErrUnsupported }

func ClipboardText() (string, error) { return "", ErrUnsupported }

func FontTraits() session.FontTraits           { return nil }
func SetInterfaceFontFallbacks(...string) bool { return false }
func SetTextLanguage(string) bool              { return false }

func FontFamilies() []string { return nil }

func OpenDirectory(OpenDirectoryOptions) (string, error) { return "", ErrUnsupported }

func OpenFiles(OpenFileOptions) ([]string, error) { return nil, ErrUnsupported }

func OpenPath(string) error { return ErrUnsupported }

func OpenURL(string) error { return ErrUnsupported }

func PreferredLanguages() []string { return nil }

func RegisterFont([]byte) (string, func(), error) { return "", nil, ErrUnsupported }

func RegisterGlobalShortcut(GlobalShortcut, func()) (func(), error) { return nil, ErrUnsupported }

func RevealPath(string) error { return ErrUnsupported }

func RunApplication(func(*Application) error) error { return ErrUnsupported }

func SaveFile(SaveFileOptions) (string, error) { return "", ErrUnsupported }

func SetClipboardHTML(string, string) error { return ErrUnsupported }

func SetClipboardText(string) error { return ErrUnsupported }

func SetInterfaceFontFamily(string) bool { return false }

func SetNativeAppearance(Appearance) {}

func SetSensitiveClipboardText(string) (func() (bool, error), error) {
	return nil, ErrUnsupported
}

func SystemAppearance() Appearance { return AppearanceUnknown }

func WatchSystemAppearance(func()) func() { return func() {} }

// TextStateOf snapshots editor into the state native text services mirror,
// matching viva/app.TextStateOf.
func TextStateOf(editor *text.Editor) TextState {
	selection := editor.Selection()
	composition, composing := editor.Composition()
	return TextState{
		Value:                editor.String(),
		Selection:            TextRange{Start: selection.Start, End: selection.End},
		SelectionReversed:    selection.Start != selection.End && editor.Caret() == selection.Start,
		Composition:          TextRange{Start: composition.Start, End: composition.End},
		Composing:            composing,
		TentativeComposition: editor.TentativeCompositionEnabled(),
		CompositionIdentity:  editor.TentativeCompositionIdentity(),
	}
}

// DecodeFit decodes a square PNG into a WindowIcon, matching
// viva/app/iconpng.DecodeFit: a picture larger than limit is shrunk by area
// averaging, and one that already fits is left alone.
func DecodeFit(data []byte, limit int) (WindowIcon, error) {
	if limit < 1 || limit > 1024 {
		return WindowIcon{}, fmt.Errorf("iconpng: limit must be between 1 and 1024 pixels, got %d", limit)
	}
	decoded, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return WindowIcon{}, fmt.Errorf("iconpng: %w", err)
	}
	bounds := decoded.Bounds()
	if bounds.Dx() != bounds.Dy() {
		return WindowIcon{}, fmt.Errorf("iconpng: icon must be square, got %dx%d", bounds.Dx(), bounds.Dy())
	}
	picture, ok := decoded.(*image.NRGBA)
	if !ok || picture.Stride != bounds.Dx()*4 || bounds.Min != (image.Point{}) {
		picture = image.NewNRGBA(image.Rect(0, 0, bounds.Dx(), bounds.Dy()))
		draw.Draw(picture, picture.Bounds(), decoded, bounds.Min, draw.Src)
	}
	if bounds.Dx() > limit && bounds.Dx() <= 1024 {
		picture = scaleIcon(picture, limit)
	}
	icon := WindowIcon{Size: picture.Rect.Dx(), RGBA: picture.Pix}
	if bounds.Dx() < 1 || bounds.Dx() > 1024 {
		return WindowIcon{}, fmt.Errorf("iconpng: icon must be between 1 and 1024 pixels, got %d", bounds.Dx())
	}
	return icon, nil
}

func scaleIcon(picture image.Image, size int) *image.NRGBA {
	bounds := picture.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	out := image.NewNRGBA(image.Rect(0, 0, size, size))
	source, isNRGBA := picture.(*image.NRGBA)
	at := func(x, y int) (red, green, blue, alpha float64) {
		x, y = min(max(x, 0), width-1), min(max(y, 0), height-1)
		var pixel [4]uint8
		if isNRGBA {
			copy(pixel[:], source.Pix[source.PixOffset(bounds.Min.X+x, bounds.Min.Y+y):])
		} else {
			r, g, b, a := picture.At(bounds.Min.X+x, bounds.Min.Y+y).RGBA()
			if a != 0 {
				pixel = [4]uint8{uint8(r * 0xffff / a >> 8), uint8(g * 0xffff / a >> 8), uint8(b * 0xffff / a >> 8), uint8(a >> 8)}
			}
		}
		weight := float64(pixel[3])
		return float64(pixel[0]) * weight, float64(pixel[1]) * weight, float64(pixel[2]) * weight, weight
	}
	scaleX, scaleY := float64(width)/float64(size), float64(height)/float64(size)
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			var red, green, blue, alpha, count float64
			if scaleX >= 1 {
				left, right := int(float64(x)*scaleX), max(int(float64(x+1)*scaleX), int(float64(x)*scaleX)+1)
				top, bottom := int(float64(y)*scaleY), max(int(float64(y+1)*scaleY), int(float64(y)*scaleY)+1)
				for sy := top; sy < bottom; sy++ {
					for sx := left; sx < right; sx++ {
						r, g, b, a := at(sx, sy)
						red, green, blue, alpha, count = red+r, green+g, blue+b, alpha+a, count+1
					}
				}
			} else {
				fx, fy := (float64(x)+0.5)*scaleX-0.5, (float64(y)+0.5)*scaleY-0.5
				x0, y0 := int(math.Floor(fx)), int(math.Floor(fy))
				dx, dy := fx-float64(x0), fy-float64(y0)
				for _, tap := range [4]struct {
					x, y   int
					weight float64
				}{{x0, y0, (1 - dx) * (1 - dy)}, {x0 + 1, y0, dx * (1 - dy)}, {x0, y0 + 1, (1 - dx) * dy}, {x0 + 1, y0 + 1, dx * dy}} {
					r, g, b, a := at(tap.x, tap.y)
					red, green, blue, alpha, count = red+r*tap.weight, green+g*tap.weight, blue+b*tap.weight, alpha+a*tap.weight, count+tap.weight
				}
			}
			if alpha == 0 {
				continue
			}
			pixel := out.Pix[(y*size+x)*4:]
			pixel[0] = uint8(red/alpha + 0.5)
			pixel[1] = uint8(green/alpha + 0.5)
			pixel[2] = uint8(blue/alpha + 0.5)
			pixel[3] = uint8(alpha/count + 0.5)
		}
	}
	return out
}
