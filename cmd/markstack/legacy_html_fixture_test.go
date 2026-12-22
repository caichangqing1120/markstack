package main

func (state *model) newRichHTML() {
	state.chrome.fileMenuOpen = false
	document := state.session.NewRichHTML()
	state.retainSingleDocumentTabs()
	state.mode = renderedMode
	state.resetDocumentView()
	state.html.sync(document)
	state.focusRequest = state.activateHTMLLeafAt(0, 0).Focus
	state.invalidator.Invalidate()
}
