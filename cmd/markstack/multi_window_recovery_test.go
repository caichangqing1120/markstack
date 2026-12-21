//go:build darwin || linux || windows

package main

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"

	"markstack/cmd/markstack/editoradapter"
	"markstack/internal/session"
)

func TestDetachedWindowsRecoverNamedAndNestedUntitledDrafts(t *testing.T) {
	primary, store := newPrimaryWithRecovery(t)
	file := filepath.Join(t.TempDir(), "note.md")
	if err := os.WriteFile(file, []byte("\xef\xbb\xbfdisk\r\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if !primary.openFile(file) {
		t.Fatalf("open note: %s", primary.message)
	}
	child := openRecoveryTestWindow(t, primary)
	named := child.session.Current()
	child.session.NewDocument()
	nested := openRecoveryTestWindow(t, child)

	primary.session.Current().Replace("primary\r\n")
	named.Replace("child\r\n")
	nested.session.Current().Replace("nested untitled")
	(app.TextEvent{Kind: app.TextSetMarked, Text: "ni", MarkedSelection: app.TextRange{End: 2}}).Apply(editoradapter.Native(nested.session.Current().Editor))

	for _, state := range []*model{primary, child} {
		if err := state.flushRecovery(); err != nil {
			t.Fatal(err)
		}
	}
	// The nested window must write as a result of a frame, before close or flush.
	var canvas gfx.Canvas
	driver, err := app.NewDriver(newConfig(nested), &canvas)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Close)
	deadline := time.Now().Add(5 * time.Second)
	drafts := recoveryDraftsOnDisk(t, store)
	for len(drafts) < 3 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
		drafts = recoveryDraftsOnDisk(t, store)
	}
	if len(drafts) != 3 {
		t.Fatalf("journaled drafts = %v, want primary, child, and nested", drafts)
	}
	driver.Close()
	if draft := drafts["child\r\n"]; draft.Path != file || draft.Newline != "\r\n" || !draft.BOM {
		t.Errorf("named draft lost path or byte format: %+v", draft)
	}
	if draft, ok := drafts["nested untitled"]; !ok || draft.Path != "" {
		t.Errorf("nested untitled draft missing or included preedit: %+v", drafts)
	}
	if _, ok := drafts["primary\r\n"]; !ok {
		t.Errorf("child overwrote primary journal: %+v", drafts)
	}
	if data, err := os.ReadFile(file); err != nil || string(data) != "\xef\xbb\xbfdisk\r\n" {
		t.Fatalf("journal changed source data: %q, %v", data, err)
	}

	// Release the original writers before starting a new application with the same recovery state.
	for _, state := range []*model{nested, child, primary} {
		state.shutdownBackground()
		if err := state.stopRecovery(); err != nil {
			t.Fatal(err)
		}
	}
	corruptPath := store.Path + detachedRecoverySuffix + "22222222222222222222222222.json"
	if err := os.WriteFile(corruptPath, []byte("{malformed"), 0600); err != nil {
		t.Fatal(err)
	}
	assertDetachedRecoveryRestart(t, store, "primary\r\n", "child\r\n", "nested untitled")
	if data, err := os.ReadFile(corruptPath); err != nil || string(data) != "{malformed" {
		t.Fatalf("startup changed corrupt journal: %q, %v", data, err)
	}
}

func TestDetachedWindowCloseClearsOnlyItsJournal(t *testing.T) {
	for _, decision := range []struct {
		name string
		kind session.Decision
	}{{"discard", session.Discard}, {"save", session.Save}} {
		t.Run(decision.name, func(t *testing.T) {
			primary, store := newPrimaryWithRecovery(t)
			closing := openRecoveryTestWindow(t, primary)
			parent := openRecoveryTestWindow(t, primary)
			survivor := openRecoveryTestWindow(t, parent)
			primary.session.Current().Replace("primary draft")
			closing.session.Current().Replace("closing draft")
			survivor.session.Current().Replace("surviving draft")
			for _, state := range []*model{primary, closing, survivor} {
				if err := state.flushRecovery(); err != nil {
					t.Fatal(err)
				}
			}
			if _, ok := recoveryDraftsOnDisk(t, store)["closing draft"]; !ok {
				t.Fatal("draft was never journaled before close")
			}

			path := filepath.Join(t.TempDir(), "saved.md")
			closing.requestClose(closing.shutdownBackground)
			closing.resolveWithSavePicker(decision.kind, func(app.SaveFileOptions) (string, error) { return path, nil })
			if !modelIsClosed(closing) {
				t.Fatalf("window should close: %s", closing.message)
			}
			if decision.kind == session.Save {
				if data, err := os.ReadFile(path); err != nil || string(data) != "closing draft" {
					t.Fatalf("saved draft = %q, err = %v", data, err)
				}
			}
			primary.shutdownBackground()
			if err := primary.stopRecovery(); err != nil {
				t.Fatal(err)
			}
			parent.shutdownBackground()
			survivor.session.Current().Replace("edited after primary stopped")
			if err := survivor.flushRecovery(); err != nil {
				t.Fatal(err)
			}
			drafts := recoveryDraftsOnDisk(t, store)
			if len(drafts) != 2 || drafts["primary draft"].Body == "" || drafts["edited after primary stopped"].Body == "" {
				t.Errorf("drafts after close and primary shutdown = %v, want primary and surviving drafts", drafts)
			}
		})
	}
}

func newPrimaryWithRecovery(t *testing.T) (*model, session.RecoveryStore) {
	t.Helper()
	state := newModel()
	store := session.RecoveryStore{Path: filepath.Join(t.TempDir(), "private", "recovery.json")}
	if err := state.enableRecovery(store); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		state.shutdownBackground()
		if err := state.stopRecovery(); err != nil {
			t.Error(err)
		}
	})
	return state, store
}

func openRecoveryTestWindow(t *testing.T, parent *model) *model {
	t.Helper()
	count := len(parent.runtime.detachedWindows)
	parent.openActiveTabInNewWindow()
	if len(parent.runtime.detachedWindows) != count+1 {
		t.Fatalf("open detached window: %s", parent.message)
	}
	child := parent.runtime.detachedWindows[count].state
	t.Cleanup(child.shutdownBackground)
	return child
}

func recoveryDraftsOnDisk(t *testing.T, store session.RecoveryStore) map[string]session.RecoveryDraft {
	t.Helper()
	drafts := make(map[string]session.RecoveryDraft)
	err := filepath.WalkDir(filepath.Dir(store.Path), func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() || filepath.Ext(path) != ".json" {
			return err
		}
		snapshot, err := (session.RecoveryStore{Path: path}).Load()
		for _, draft := range snapshot.Drafts {
			drafts[draft.Body] = draft
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return drafts
}

func assertDetachedRecoveryRestart(t *testing.T, store session.RecoveryStore, want ...string) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("VIVA_HEADLESS", "1")
	t.Setenv("MARKSTACK_TEST_DETACHED_RECOVERY_APP", "1")
	t.Setenv("MARKSTACK_RECOVERY_PATH", store.Path)
	t.Setenv("MARKSTACK_SESSION_PATH", filepath.Join(dir, "session.json"))
	t.Setenv("MARKSTACK_SETTINGS_PATH", filepath.Join(dir, "settings.json"))
	t.Setenv("MARKSTACK_RECENT_PATH", filepath.Join(dir, "recents.json"))
	t.Setenv("MARKSTACK_SYNC_CONFIG_PATH", filepath.Join(dir, "sync.json"))
	t.Setenv("MARKSTACK_AI_CONFIG_PATH", filepath.Join(dir, "ai.json"))
	t.Setenv("MARKSTACK_IMAGEHOST_PATH", filepath.Join(dir, "images.json"))
	t.Setenv("MARKSTACK_MCP_RUNTIME_PATH", filepath.Join(dir, "mcp.json"))

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestDetachedRecoveryAppProcess$")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = stdin.Close()
		if err := cmd.Wait(); err != nil {
			t.Errorf("recovery application: %v\n%s", err, &stderr)
		}
	}()
	reader := bufio.NewReader(stdout)
	read := func() string {
		line, err := reader.ReadString('\n')
		if err != nil || !strings.HasPrefix(line, "ok") {
			t.Fatalf("recovery application returned %q, %v", line, err)
		}
		return line
	}
	if line := read(); !strings.Contains(line, fmt.Sprintf("windows=%d ", len(want))) {
		t.Fatalf("startup = %q, want %d total windows", line, len(want))
	}
	send := func(command string) string {
		if _, err := fmt.Fprintln(stdin, command); err != nil {
			t.Fatal(err)
		}
		return read()
	}
	sourceMode := "key ctrl+alt+1"
	if runtime.GOOS == "darwin" {
		sourceMode = "key cmd+alt+1"
	}
	got := make([]string, 0, len(want))
	for i := range want {
		send(fmt.Sprintf("window %d", i+1))
		send(sourceMode)
		line := send("editor")
		value, _, _ := strings.Cut(strings.TrimPrefix(line, "ok value="), " selection=")
		body, err := strconv.Unquote(value)
		if err != nil {
			t.Fatalf("restored editor state = %q", line)
		}
		got = append(got, body)
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("restored editor texts = %q, want %q", got, want)
	}

}

func TestDetachedRecoveryAppProcess(t *testing.T) {
	if os.Getenv("MARKSTACK_TEST_DETACHED_RECOVERY_APP") != "1" {
		return
	}
	app.UseApplicationRunner(headless.RunApplication)
	os.Args = os.Args[:1]
	if err := runMain(); err != nil {
		t.Fatal(err)
	}
}
