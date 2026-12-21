package mcpbridge

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"markstack/internal/mcpserver"
	"markstack/internal/workspace"
)

func TestH95MCPBridge(t *testing.T) {
	t.Run("read-only-write-tool-gating", func(t *testing.T) {
		all := ToolsFor(true)
		if len(all) != 13 {
			t.Fatalf("all tools = %d", len(all))
		}
		ro := ToolsFor(false)
		if len(ro) != ReadOnlyToolCount {
			t.Fatalf("read-only tools = %d", len(ro))
		}
		for _, tool := range ro {
			if IsWriteTool(tool.Name) {
				t.Fatalf("write tool exposed in read-only mode: %s", tool.Name)
			}
		}
		writeTools := 0
		for _, tool := range all {
			if IsWriteTool(tool.Name) {
				writeTools++
			}
		}
		if writeTools != 4 {
			t.Fatalf("write tools = %d, want 4", writeTools)
		}
		if len(Resources) != 3 || Resources[0].URI != ActiveURI {
			t.Fatalf("resources = %+v", Resources)
		}
		if schema := Schema(Object{"x": Type("string")}, "x"); schema["type"] != "object" || schema["required"] == nil {
			t.Fatalf("schema = %+v", schema)
		}
	})

	t.Run("read-workspace-file-version-rejects-toctou-swap", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "note.md")
		if err := os.WriteFile(path, []byte("original"), 0o600); err != nil {
			t.Fatal(err)
		}
		root, err := os.OpenRoot(dir)
		if err != nil {
			t.Fatal(err)
		}
		defer root.Close()
		info, err := root.Lstat("note.md")
		if err != nil {
			t.Fatal(err)
		}
		raw, err := ReadWorkspaceFileVersion(root, "note.md", info)
		if err != nil || string(raw) != "original" {
			t.Fatalf("read = %q, %v", raw, err)
		}
		// Replace the file so the expected stat no longer matches.
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("swapped"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := ReadWorkspaceFileVersion(root, "note.md", info); err == nil {
			t.Fatal("TOCTOU swap accepted")
		} else if !strings.Contains(err.Error(), workspace.ErrConflict.Error()) && err != workspace.ErrConflict {
			t.Fatalf("unexpected swap error: %v", err)
		}
		// Directory is rejected as non-regular.
		if _, err := ReadWorkspaceFileVersion(root, ".", info); err == nil {
			t.Fatal("directory accepted")
		}
	})

	t.Run("helpers", func(t *testing.T) {
		if got, cut := TextLimit("中文abc", 4); got != "中" || !cut {
			t.Fatalf("TextLimit = %q %v", got, cut)
		}
		if VisiblePath("../x.md") || VisiblePath(".hidden/a.md") || !VisiblePath("sub/a.md") {
			t.Fatal("VisiblePath mismatch")
		}
		if len(NewRequestID()) != 32 {
			t.Fatal("request id length")
		}
		if !SameConfigPath("a", "a") {
			t.Fatal("same path mismatch")
		}
		var runtime Runtime
		runtime.StopServer(nil)
		if err := runtime.StartServer(0, filepath.Join(t.TempDir(), "rt"), nil, ""); err == nil {
			t.Fatal("nil handler should fail")
		}
		_ = mcpserver.ErrServerAlreadyRunning
	})
}
