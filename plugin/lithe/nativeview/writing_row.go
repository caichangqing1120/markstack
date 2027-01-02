package main

// A host input has its own history. Retire the cell when a different
// paragraph occupies the same visual row or a new editing session starts.
type writingRow struct {
	rich   any
	text   string
	active bool
	ready  bool
}
