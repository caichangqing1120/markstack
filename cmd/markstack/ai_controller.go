package main

// aiController encapsulates AI assistant workflows (copilot actions, streaming,
// prompt bar, chat panel, @-mentions, ghost text, editorial review, model switcher,
// edit/export proposals, and AI/MCP settings forms & probes) out of *model.
//
// It is a zero-allocation value wrapper around *model obtained via state.aiCtrl().
type aiController struct {
	state *model
}

func (state *model) aiCtrl() aiController {
	return aiController{state: state}
}
