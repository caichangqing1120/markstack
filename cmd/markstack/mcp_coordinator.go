package main

// mcpCoordinator encapsulates local MCP server lifecycle, MCP tool/resource
// execution, workspace export approval, and the external MCP resource picker.
// Host interactions flow through state's subsystem fields (mcp, ai, session,
// preferences, runtime, panels, aiChat, and invalidator).
type mcpCoordinator struct {
	state *model
}

func (state *model) mcpCoord() mcpCoordinator {
	return mcpCoordinator{state: state}
}
