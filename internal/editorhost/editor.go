package editorhost

import "errors"

var (
	ErrInvalidSize  = errors.New("editor size must be positive")
	ErrEditorClosed = errors.New("editor instance is closed")
)

// Mode is the host-neutral editing presentation mode. Rendering remains the
// responsibility of the Viva adapter, while the mode is persisted here so a
// nativeView and the standalone shell share the same lifecycle contract.
type Mode uint8

const (
	ModeSource Mode = iota + 1
	ModeRendered
	ModeSplit
)

// Size is a logical view size in points.
type Size struct {
	Width  int
	Height int
}

// Editor owns one document and the minimum lifecycle state needed by an
// embedded view. It deliberately contains no Viva types.
type Editor struct {
	host     Host
	document *Document
	mode     Mode
	size     Size
	closed   bool
}

func OpenEditor(host Host, path string) (*Editor, error) {
	document, err := host.Open(path)
	if err != nil {
		return nil, err
	}
	return NewEditor(host, document), nil
}

func NewEditor(host Host, document *Document) *Editor {
	return &Editor{host: host, document: document, mode: ModeRendered}
}

func (editor *Editor) Document() *Document {
	if editor == nil {
		return nil
	}
	return editor.document
}

func (editor *Editor) Mode() Mode {
	if editor == nil || editor.mode == 0 {
		return ModeSource
	}
	return editor.mode
}

func (editor *Editor) SetMode(mode Mode) error {
	if err := editor.ensureOpen(); err != nil {
		return err
	}
	if mode < ModeSource || mode > ModeSplit {
		return errors.New("unknown editor mode")
	}
	if editor.mode != mode {
		editor.mode = mode
		editor.host.Invalidate()
	}
	return nil
}

func (editor *Editor) Size() Size {
	if editor == nil {
		return Size{}
	}
	return editor.size
}

func (editor *Editor) Resize(size Size) error {
	if err := editor.ensureOpen(); err != nil {
		return err
	}
	if size.Width <= 0 || size.Height <= 0 {
		return ErrInvalidSize
	}
	if editor.size != size {
		editor.size = size
		editor.host.Invalidate()
	}
	return nil
}

func (editor *Editor) ApplyEdit(start, end int, replacement string) error {
	if err := editor.ensureOpen(); err != nil {
		return err
	}
	if err := editor.document.ApplyEdit(start, end, replacement); err != nil {
		return err
	}
	editor.host.Invalidate()
	return nil
}

func (editor *Editor) Save() error {
	if err := editor.ensureOpen(); err != nil {
		return err
	}
	if err := editor.document.Save(); err != nil {
		return err
	}
	editor.host.Invalidate()
	return nil
}

func (editor *Editor) Close() error {
	if editor == nil || editor.closed {
		return nil
	}
	if err := editor.document.Close(); err != nil {
		return err
	}
	editor.closed = true
	editor.host.Invalidate()
	return nil
}

func (editor *Editor) ensureOpen() error {
	if editor == nil || editor.closed || editor.document == nil {
		return ErrEditorClosed
	}
	return nil
}
