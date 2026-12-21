package desktopintegration

import (
	"crypto/rand"
	"errors"
	"testing"

	"golang.org/x/sys/windows/registry"
)

func TestWindowsMarkdownDefaultCandidate(t *testing.T) {
	base := "Software\\MarkStackTest-" + rand.Text()
	root, _, err := registry.CreateKey(registry.CURRENT_USER, base, registry.ALL_ACCESS)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		var clear func(registry.Key)
		clear = func(k registry.Key) {
			names, _ := k.ReadSubKeyNames(-1)
			for _, name := range names {
				if sub, e := registry.OpenKey(k, name, registry.ALL_ACCESS); e == nil {
					clear(sub)
					sub.Close()
					registry.DeleteKey(k, name)
				}
			}
		}
		clear(root)
		root.Close()
		registry.DeleteKey(registry.CURRENT_USER, base)
	}()
	exe := "C:\\应用 程序\\markstack.exe"
	icon := "C:\\我的设置\\Markdown.ico"
	md := "Software\\Classes\\.md"
	key, _, err := registry.CreateKey(root, md, registry.ALL_ACCESS)
	if err != nil {
		t.Fatal(err)
	}
	if err := key.SetStringValue("", "Existing.Editor"); err != nil {
		t.Fatal(err)
	}
	key.Close()
	legacy, _, err := registry.CreateKey(root, "Software\\Classes\\.csv\\OpenWithProgids", registry.ALL_ACCESS)
	if err != nil {
		t.Fatal(err)
	}
	defer legacy.Close()
	for _, id := range []string{"MarkStack.Document", "Existing.CSV"} {
		if err := legacy.SetStringValue(id, ""); err != nil {
			t.Fatal(err)
		}
	}
	for range 2 {
		if err := registerFileTypes(root, exe, icon); err != nil {
			t.Fatal(err)
		}
	}
	check := func(path, key, want string) {
		t.Helper()
		k, err := registry.OpenKey(root, path, registry.READ)
		if err != nil {
			t.Fatal(err)
		}
		defer k.Close()
		got, _, err := k.GetStringValue(key)
		if err != nil || got != want {
			t.Fatalf("%s/%s = %q want %q: %v", path, key, got, want, err)
		}
	}
	check(md, "", "Existing.Editor")
	check("Software\\RegisteredApplications", "MarkStack", "Software\\MarkStack\\Capabilities")
	check("Software\\MarkStack\\Capabilities\\FileAssociations", ".md", "MarkStack.Document")
	check(md+"\\OpenWithProgids", "MarkStack.Document", "")
	check("Software\\Classes\\MarkStack.Document\\DefaultIcon", "", "\""+icon+"\",0")
	check("Software\\Classes\\MarkStack.Document\\shell\\open\\command", "", "\""+exe+"\" \"%1\"")
	check("Software\\MarkStack\\Capabilities\\FileAssociations", ".csv", "MarkStack.Table")
	check("Software\\Classes\\.csv\\OpenWithProgids", "MarkStack.Table", "")
	check("Software\\Classes\\.csv\\OpenWithProgids", "Existing.CSV", "")
	if _, _, err := legacy.GetStringValue("MarkStack.Document"); !errors.Is(err, registry.ErrNotExist) {
		t.Fatalf("legacy Markdown candidate still registered for CSV: %v", err)
	}
}
