package updater

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// CommandRunner executes a local system utility for bundle verification or signing.
type CommandRunner func(name string, args ...string) error

func defaultCommandRunner(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	if out, err := cmd.CombinedOutput(); err != nil {
		msg := strings.TrimSpace(string(out))
		if msg != "" {
			return fmt.Errorf("%s %s: %w: %s", name, strings.Join(args, " "), err, msg)
		}
		return fmt.Errorf("%s %s: %w", name, strings.Join(args, " "), err)
	}
	return nil
}

func isRegularDir(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.Mode()&os.ModeSymlink == 0 && info.IsDir()
}

func isMacOSBundleRoot(path string) bool {
	if !isRegularDir(path) {
		return false
	}
	if filepath.Ext(path) == ".app" {
		return true
	}
	// Viva ApplyPatch stages macOS delta payloads directly inside viva-payload-*
	// containing Contents/Info.plist and Contents/MacOS without a .app suffix.
	plistInfo, err := os.Lstat(filepath.Join(path, "Contents", "Info.plist"))
	if err != nil || plistInfo.Mode()&os.ModeSymlink != 0 || !plistInfo.Mode().IsRegular() {
		return false
	}
	return isRegularDir(filepath.Join(path, "Contents", "MacOS"))
}

// PrepareMacOSAppBundle clears any leftover quarantine xattr on a staged macOS bundle
// directory (either *.app or a Viva delta payload root containing Contents/Info.plist)
// and verifies its code signature, applying an ad-hoc signature (`--sign -`) only when
// the bundle is unsigned or its signature was invalidated by delta patching.
// Rejects symlinks and non-bundle paths so a tampered payload cannot redirect signing.
func PrepareMacOSAppBundle(bundlePath string, run CommandRunner) error {
	if bundlePath == "" || !isMacOSBundleRoot(bundlePath) {
		return fmt.Errorf("invalid macOS app bundle path: %q", bundlePath)
	}
	if run == nil {
		run = defaultCommandRunner
	}
	_ = run("xattr", "-dr", "com.apple.quarantine", bundlePath)
	if err := run("codesign", "--verify", "--deep", "--strict", bundlePath); err == nil {
		return nil
	}
	if err := run("codesign", "--force", "--deep", "--timestamp=none", "--sign", "-", bundlePath); err != nil {
		return fmt.Errorf("ad-hoc re-sign %s: %w", filepath.Base(bundlePath), err)
	}
	if err := run("codesign", "--verify", "--deep", "--strict", bundlePath); err != nil {
		return fmt.Errorf("verify ad-hoc signature %s: %w", filepath.Base(bundlePath), err)
	}
	return nil
}

// findStagedPayloadBundles locates regular macOS bundle roots at payloadPath itself
// (e.g. viva-payload-* delta directory) or immediate *.app subdirectories.
func findStagedPayloadBundles(payloadPath string) ([]string, error) {
	if payloadPath == "" {
		return nil, nil
	}
	info, err := os.Lstat(payloadPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return nil, nil
	}
	if isMacOSBundleRoot(payloadPath) {
		return []string{payloadPath}, nil
	}
	entries, err := os.ReadDir(payloadPath)
	if err != nil {
		return nil, err
	}
	var found []string
	for _, entry := range entries {
		candidate := filepath.Join(payloadPath, entry.Name())
		if filepath.Ext(entry.Name()) == ".app" && isMacOSBundleRoot(candidate) {
			found = append(found, candidate)
		}
	}
	return found, nil
}
