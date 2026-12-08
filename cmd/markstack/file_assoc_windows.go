//go:build windows

package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
)

func canRegisterOSFileAssociations() bool { return true }

// registerOSFileAssociations registers MarkStack under HKCU\Software\Classes
// (per-user, zero UAC, zero code-signing requirement) for Markdown & CSV/TSV files.
func registerOSFileAssociations() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	exe, err = filepath.Abs(exe)
	if err != nil {
		return err
	}
	progID := "MarkStack.Document"
	openCmd := fmt.Sprintf(`"%s" "%%1"`, exe)
	iconSpec := fmt.Sprintf(`"%s",0`, exe)

	entries := [][3]string{
		{`HKCU\Software\Classes\` + progID, "", "MarkStack Markdown Document"},
		{`HKCU\Software\Classes\` + progID + `\DefaultIcon`, "", iconSpec},
		{`HKCU\Software\Classes\` + progID + `\shell\open\command`, "", openCmd},
	}
	for _, ext := range []string{".md", ".markdown", ".mdx", ".mdown", ".csv", ".tsv"} {
		entries = append(entries,
			[3]string{`HKCU\Software\Classes\` + ext + `\OpenWithProgids`, progID, ""},
		)
	}
	for _, item := range entries {
		args := []string{"add", item[0], "/f"}
		if item[1] == "" {
			args = append(args, "/ve", "/t", "REG_SZ", "/d", item[2])
		} else {
			args = append(args, "/v", item[1], "/t", "REG_SZ", "/d", item[2])
		}
		cmd := exec.Command("reg.exe", args...)
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
		if out, runErr := cmd.CombinedOutput(); runErr != nil {
			return fmt.Errorf("reg add %s: %w (%s)", item[0], runErr, string(out))
		}
	}
	return nil
}
