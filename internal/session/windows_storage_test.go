package session

import (
	"path/filepath"
	"runtime"
	"testing"
)

func TestWindowsPrivateSessionStoresRoundTrip(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows reports ACL permissions through its own filesystem model")
	}
	root := filepath.Join(t.TempDir(), "MarkStack")
	recovery := RecoveryStore{Path: filepath.Join(root, "recovery.json")}
	draft := RecoverySnapshot{Version: 1, ActiveID: 1, Drafts: []RecoveryDraft{{ID: 1, Title: "未命名.md", Body: "修改", Saved: "", Newline: "\r\n"}}}
	if err := recovery.Save(draft); err != nil {
		t.Fatal(err)
	}
	if loaded, err := recovery.Load(); err != nil || len(loaded.Drafts) != 1 || loaded.Drafts[0].Body != "修改" {
		t.Fatalf("recovery round trip = %+v, %v", loaded, err)
	}
	manifest := SessionStore{Path: filepath.Join(root, "session.json")}
	if err := manifest.Save(SessionManifest{Version: 1, ActiveID: 1, Tabs: []SessionTab{{ID: 1, Dirty: true}}}); err != nil {
		t.Fatal(err)
	}
	if loaded, err := manifest.Load(); err != nil || len(loaded.Tabs) != 1 {
		t.Fatalf("session round trip = %+v, %v", loaded, err)
	}
	recent := RecentStore{Path: filepath.Join(root, "recent.json")}
	state := RecentState{Version: 1, Files: []string{filepath.Join(root, "note.md")}}
	if err := recent.Save(state); err != nil {
		t.Fatal(err)
	}
	if loaded, err := recent.Load(); err != nil || len(loaded.Files) != 1 {
		t.Fatalf("recent round trip = %+v, %v", loaded, err)
	}
}
