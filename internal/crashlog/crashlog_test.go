package crashlog

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRedactHashesPathsAndKeepsGoBasename(t *testing.T) {
	in := `panic reading /Users/alice/Documents/secret-diary.md at /Users/alice/src/markstack/cmd/markstack/main.go:42 and C:\Users\Bob\notes\private.md`
	out := Redact(in)
	for _, leak := range []string{"alice", "Bob", "secret-diary.md", "private.md"} {
		if strings.Contains(out, leak) {
			t.Fatalf("redaction leaked %q in %q", leak, out)
		}
	}
	if !strings.Contains(out, "/main.go:42") {
		t.Fatalf("expected .go basename preserved for stack frame, got %q", out)
	}
	if !strings.Contains(out, "<path:") || !strings.Contains(out, "<src:") {
		t.Fatalf("expected hash placeholders in %q", out)
	}
}

func TestWriteRecoveredPendingAcknowledgeAndCommandRing(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "crashes")
	store, err := NewStoreOnly(dir, Metadata{Version: "1.2.0", Commit: "abc1234", VivaVersion: "v0.6.1"})
	if err != nil {
		t.Fatal(err)
	}
	for i := range 25 {
		store.RecordCommand(fmt.Sprintf("cmd-%02d", i))
	}
	cmds := store.RecentCommands()
	if len(cmds) != maxRecentCommands || cmds[0] != "cmd-05" || cmds[19] != "cmd-24" {
		t.Fatalf("unexpected ring buffer: %v", cmds)
	}

	// Secret text inside panic string value MUST NOT be written verbatim (only panic type is logged).
	path, err := store.WriteRecovered("worker:/Users/alice/secret.md", "TOP SECRET USER PROSE", []byte("goroutine 1:\n/Users/alice/repo/app.go:99\n"))
	if err != nil {
		t.Fatal(err)
	}
	pending := store.PendingReports()
	if len(pending) != 1 || pending[0].Path != path {
		t.Fatalf("pending = %+v", pending)
	}
	content := pending[0].Content
	if strings.Contains(content, "TOP SECRET USER PROSE") || strings.Contains(content, "alice") || strings.Contains(content, "secret.md") {
		t.Fatalf("report leaked user data:\n%s", content)
	}
	if !strings.Contains(content, "cmd-24") || !strings.Contains(content, "1.2.0") || !strings.Contains(content, "/app.go:99") {
		t.Fatalf("report missing metadata:\n%s", content)
	}
	url := BuildGitHubIssueURL("", pending[0])
	if !strings.HasPrefix(url, "https://github.com/caichangqing1120/markstack/issues/new?") || strings.Contains(url, "TOP+SECRET") {
		t.Fatalf("unexpected issue URL: %s", url)
	}
	if err := store.Acknowledge(path); err != nil {
		t.Fatal(err)
	}
	if got := store.PendingReports(); len(got) != 0 {
		t.Fatalf("expected 0 pending after ack, got %+v", got)
	}
	// Empty file ignored.
	empty := filepath.Join(dir, "crash-empty.txt")
	_ = os.WriteFile(empty, nil, 0o600)
	if got := store.PendingReports(); len(got) != 0 {
		t.Fatalf("empty file should not be reported: %+v", got)
	}
}
