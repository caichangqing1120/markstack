package main

import (
	"context"

	"markstack/cmd/markstack/vivaapp"
)

func (state *model) exportManuscriptWithPicker(asDOCX bool, pick func(vivaapp.SaveFileOptions) (string, error)) error {
	mb := &state.panels.manuscriptBinder
	snap, canceled, err := mb.prepareExportSnapshot(state, asDOCX, pick)
	if err != nil || canceled {
		return err
	}
	outcome := snap.execute(context.Background())
	return mb.applyExportOutcome(state, snap, outcome)
}
