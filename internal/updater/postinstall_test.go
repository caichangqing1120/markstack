package updater

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestPrepareMacOSAppBundlePreservesValidSignature(t *testing.T) {
	appDir := filepath.Join(t.TempDir(), "MarkStack.app")
	if err := os.MkdirAll(appDir, 0o755); err != nil {
		t.Fatal(err)
	}
	var calls []string
	run := func(name string, args ...string) error {
		calls = append(calls, name+" "+strings.Join(args, " "))
		return nil
	}
	if err := PrepareMacOSAppBundle(appDir, run); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := []string{
		"xattr -dr com.apple.quarantine " + appDir,
		"codesign --verify --deep --strict " + appDir,
	}
	if !reflect.DeepEqual(calls, want) {
		t.Fatalf("calls = %v, want %v", calls, want)
	}
}

func TestPrepareMacOSAppBundleResignsWhenVerificationFails(t *testing.T) {
	appDir := filepath.Join(t.TempDir(), "MarkStack.app")
	if err := os.MkdirAll(appDir, 0o755); err != nil {
		t.Fatal(err)
	}
	var calls []string
	verifyCount := 0
	run := func(name string, args ...string) error {
		calls = append(calls, name+" "+strings.Join(args, " "))
		if name == "xattr" {
			return errors.New("no such xattr")
		}
		if name == "codesign" && len(args) > 0 && args[0] == "--verify" {
			verifyCount++
			if verifyCount == 1 {
				return errors.New("code object is not signed at all")
			}
		}
		return nil
	}
	if err := PrepareMacOSAppBundle(appDir, run); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(calls) != 4 || !strings.Contains(calls[2], "--force --deep --timestamp=none --sign -") {
		t.Fatalf("expected ad-hoc re-sign and re-verify sequence, got %v", calls)
	}
}

func TestPrepareMacOSAppBundleRejectsNonBundleAndSymlink(t *testing.T) {
	tmp := t.TempDir()
	plainDir := filepath.Join(tmp, "MarkStack")
	if err := os.MkdirAll(plainDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := PrepareMacOSAppBundle(plainDir, nil); err == nil {
		t.Fatal("expected error for non-.app directory")
	}
	realApp := filepath.Join(tmp, "Real.app")
	if err := os.MkdirAll(realApp, 0o755); err != nil {
		t.Fatal(err)
	}
	linkApp := filepath.Join(tmp, "Link.app")
	if err := os.Symlink(realApp, linkApp); err == nil {
		if err := PrepareMacOSAppBundle(linkApp, nil); err == nil {
			t.Fatal("expected error for symlinked .app bundle")
		}
	}
	stage := filepath.Join(tmp, "viva-payload-1")
	stagedApp := filepath.Join(stage, "MarkStack.app")
	if err := os.MkdirAll(stagedApp, 0o755); err != nil {
		t.Fatal(err)
	}
	bundles, err := findStagedAppBundles(stage)
	if err != nil || len(bundles) != 1 || bundles[0] != stagedApp {
		t.Fatalf("findStagedAppBundles = (%v, %v), want [%s]", bundles, err, stagedApp)
	}
}
