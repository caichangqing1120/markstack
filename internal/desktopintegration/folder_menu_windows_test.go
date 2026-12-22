package desktopintegration

import (
	"crypto/rand"
	"testing"

	"golang.org/x/sys/windows/registry"
)

func TestWindowsFolderMenuRoundTrip(t *testing.T) {
	// A private test key. Never modify Explorer's actual shell verbs.
	base := "Software\\MarkStackTest-" + rand.Text()
	root, _, err := registry.CreateKey(registry.CURRENT_USER, base, registry.ALL_ACCESS)
	if err != nil {
		t.Fatal(err)
	}
	defer registry.DeleteKey(registry.CURRENT_USER, base)
	defer root.Close()
	const exe = "C:\\Program Files\\墨栈\\markstack.exe"
	verbs := []folderVerb{{"Folder", "%1"}, {"Background", "%V"}}
	defer func() {
		registry.DeleteKey(root, "Background\\other")
		for _, verb := range verbs {
			verb.remove(root)
		}
	}()
	for _, enabled := range []bool{true, true, false, false} {
		if err := updateFolderMenu(root, verbs, exe, "用墨栈打开", enabled); err != nil {
			t.Fatal(err)
		}
		for _, verb := range verbs {
			key, err := registry.OpenKey(root, verb.path+"\\command", registry.QUERY_VALUE)
			if !enabled {
				if err != registry.ErrNotExist {
					t.Fatalf("unexpected key after disable: %v", err)
				}
				continue
			}
			if err != nil {
				t.Fatal(err)
			}
			got, _, err := key.GetStringValue("")
			key.Close()
			if err != nil || got != "\""+exe+"\" \""+verb.argument+"\\.\"" {
				t.Fatalf("command=%q err=%v", got, err)
			}
		}
	}
	// If the second verb contains another application's subkey, preserve the
	// whole tree and restore the first verb, including its original label.
	if err = updateFolderMenu(root, verbs, exe, "MarkStack", true); err != nil {
		t.Fatal(err)
	}
	const otherKey = "Background\\other"
	other, _, err := registry.CreateKey(root, otherKey, registry.ALL_ACCESS)
	if err != nil {
		t.Fatal(err)
	}
	other.Close()
	if err = updateFolderMenu(root, verbs, exe, "MarkStack", false); err == nil {
		t.Fatal("unowned subkey ignored")
	}
	if err = registry.DeleteKey(root, otherKey); err != nil {
		t.Fatal(err)
	}
	for _, verb := range verbs {
		if label, err := verb.read(root, exe); err != nil || label != "MarkStack" {
			t.Fatalf("incomplete rollback of %s: %q %v", verb.path, label, err)
		}
	}
	if err = updateFolderMenu(root, verbs, exe, "MarkStack", false); err != nil {
		t.Fatal(err)
	}
	// An unrelated existing entry must survive a conflicting install, and
	// the first entry must not be left enabled on its own.
	foreign, _, err := registry.CreateKey(root, "Background", registry.ALL_ACCESS)
	if err != nil {
		t.Fatal(err)
	}
	defer registry.DeleteKey(root, "Background")
	defer foreign.Close()
	if err = foreign.SetStringValue("", "Other"); err != nil {
		t.Fatal(err)
	}
	if err = updateFolderMenu(root, verbs, exe, "MarkStack", true); err == nil {
		t.Fatal("replaced unrelated verb")
	}
	if label, _, _ := foreign.GetStringValue(""); label != "Other" {
		t.Fatal("changed unrelated value")
	}
	if _, err = registry.OpenKey(root, "Folder", registry.QUERY_VALUE); err != registry.ErrNotExist {
		t.Fatal("partial install")
	}
}
