package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRenameRetainsEscapedFragmentsAndSourceBytes(t *testing.T) {
	root := canonicalTestDir(t)
	a := filepath.Join(root, "ref.md")
	old, newPath := filepath.Join(root, "a.md"), filepath.Join(root, "new file.md")
	const start = "\ufeff见 [old]("
	const tail = "#a%20b%29)\r\n\r\n`[code](a.md)`\r\n"
	if err := os.WriteFile(a, []byte(start+"a.md"+tail), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(old, []byte("# a b)\n"), 0600); err != nil {
		t.Fatal(err)
	}
	state, driver := testDriver(t)
	m5OpenWorkspace(t, driver, root)
	if err := os.Rename(old, newPath); err != nil {
		t.Fatal(err)
	}
	state.rewriteWorkspaceMarkdownLinks(old, newPath)
	data, err := os.ReadFile(a)
	if err != nil || string(data) != start+"new%20file.md"+tail {
		t.Fatalf("rewrote fragment or untouched source bytes %q, %v", data, err)
	}
}
