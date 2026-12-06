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

func TestPrepareMacOSAppBundleSupportsDeltaPayloadDirAndResigns(t *testing.T) {
	// Viva ApplyPatch produces viva-payload-* without .app suffix containing Contents/{Info.plist,MacOS}.
	payloadDir := filepath.Join(t.TempDir(), "viva-payload-delta")
	if err := os.MkdirAll(filepath.Join(payloadDir, "Contents", "MacOS"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(payloadDir, "Contents", "Info.plist"), []byte("<plist/>"), 0o644); err != nil {
		t.Fatal(err)
	}
	bundles, err := findStagedPayloadBundles(payloadDir)
	if err != nil || len(bundles) != 1 || bundles[0] != payloadDir {
		t.Fatalf("findStagedPayloadBundles(delta) = (%v, %v), want [%s]", bundles, err, payloadDir)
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
				return errors.New("invalid signature after binary patch")
			}
		}
		return nil
	}
	if err := PrepareMacOSAppBundle(payloadDir, run); err != nil {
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
		t.Fatal("expected error for non-bundle directory")
	}
	zipFile := filepath.Join(tmp, "markstack.zip")
	if err := os.WriteFile(zipFile, []byte("zip"), 0o644); err != nil {
		t.Fatal(err)
	}
	if bundles, err := findStagedPayloadBundles(zipFile); err != nil || len(bundles) != 0 {
		t.Fatalf("expected zip file ignored, got (%v, %v)", bundles, err)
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
}
