package chromestate

// ScrollFocus keeps a scroll gesture bound to the editor and document that
// had focus. A virtualized editor may disappear for several frames.
type ScrollFocus[E comparable] struct {
	focused  bool
	owner    E
	document int
}

// Observe records focus before any toolbar or overlay handles the frame.
func (f *ScrollFocus[E]) Observe(focused, otherFocused bool) {
	if otherFocused {
		f.Cancel()
	}
	f.focused = focused
}

func (f *ScrollFocus[E]) Begin(editor E, document int) {
	if f.focused {
		f.owner, f.document = editor, document
	}
}

func (f *ScrollFocus[E]) Cancel() { *f = ScrollFocus[E]{} }

func (f *ScrollFocus[E]) Pending() bool {
	var zero E
	return f.owner != zero
}

// Restore asks for focus only while the original owner is visible and
// nothing else is focused. Wait for the last glide frame before settling.
func (f *ScrollFocus[E]) Restore(editor E, document int, visible, gliding bool) bool {
	if !f.Pending() {
		return false
	}
	if f.owner != editor || f.document != document {
		f.Cancel()
		return false
	}
	if visible && f.focused && !gliding {
		*f = ScrollFocus[E]{focused: true}
	}
	return visible && !f.focused
}
