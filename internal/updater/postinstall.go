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

// PrepareMacOSAppBundle clears any leftover quarantine xattr on an extracted .app bundle
// and verifies its code signature, applying an ad-hoc signature (`--sign -`) only when
// the bundle is unsigned or its signature was invalidated by delta patching.
// Rejects symlinks and non-.app paths so a tampered payload cannot redirect signing.
func PrepareMacOSAppBundle(appPath string, run CommandRunner) error {
	if appPath == "" || filepath.Ext(appPath) != ".app" {
		return fmt.Errorf("invalid macOS app bundle path: %q", appPath)
	}
	info, err := os.Lstat(appPath)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return fmt.Errorf("macOS app bundle must be a regular directory: %q", appPath)
	}
	if run == nil {
		run = defaultCommandRunner
	}
	// Quarantine removal is best-effort: xattr exits non-zero when no attribute is set.
	_ = run("xattr", "-dr", "com.apple.quarantine", appPath)
	if err := run("codesign", "--verify", "--deep", "--strict", appPath); err == nil {
		return nil
	}
	if err := run("codesign", "--force", "--deep", "--timestamp=none", "--sign", "-", appPath); err != nil {
		return fmt.Errorf("ad-hoc re-sign %s: %w", filepath.Base(appPath), err)
	}
	if err := run("codesign", "--verify", "--deep", "--strict", appPath); err != nil {
		return fmt.Errorf("verify ad-hoc signature %s: %w", filepath.Base(appPath), err)
	}
	return nil
}

// findStagedAppBundles returns regular .app bundle directories located at artifactPath
// itself or directly inside a staged payload directory (never following symlinks).
func findStagedAppBundles(artifactPath string) ([]string, error) {
	if artifactPath == "" {
		return nil, nil
	}
	info, err := os.Lstat(artifactPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return nil, nil
	}
	if filepath.Ext(artifactPath) == ".app" {
		return []string{artifactPath}, nil
	}
	entries, err := os.ReadDir(artifactPath)
	if err != nil {
		return nil, err
	}
	var found []string
	for _, entry := range entries {
		if filepath.Ext(entry.Name()) != ".app" {
			continue
		}
		candidate := filepath.Join(artifactPath, entry.Name())
		cinfo, cerr := os.Lstat(candidate)
		if cerr != nil || cinfo.Mode()&os.ModeSymlink != 0 || !cinfo.IsDir() {
			continue
		}
		found = append(found, candidate)
	}
	return found, nil
}
