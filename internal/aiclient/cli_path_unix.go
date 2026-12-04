//go:build !windows

package aiclient

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

var loginCLIPath = sync.OnceValue(func() string {
	shell := os.Getenv("SHELL")
	if !filepath.IsAbs(shell) {
		return ""
	}
	script := `printf '\nMARKSTACK_PATH=%s\n' "$PATH"`
	if filepath.Base(shell) == "fish" {
		script = `printf '\nMARKSTACK_PATH=%s\n' (string join : $PATH)`
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	command := exec.Command(shell, "-l", "-c", script)
	command.Env = cliBaseEnv()
	output := boundedCLIOutput{limit: 64 << 10}
	command.Stdout = &output
	if waitCLI(ctx, command) != nil || output.exceeded {
		return ""
	}
	_, result, found := strings.Cut(output.String(), "\nMARKSTACK_PATH=")
	if !found {
		return ""
	}
	path, _, _ := strings.Cut(result, "\n")
	return path
})

func cliCandidates(name string) []string { return []string{name} }

func resolveCLIFile(path string) (cliExecutable, error) {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0111 == 0 {
		return cliExecutable{}, errCLIMissing
	}
	return cliExecutable{path: path}, nil
}

func cliSearchDirs() []string {
	dirs := filepath.SplitList(os.Getenv("PATH"))
	if os.Getenv("VIVA_HEADLESS") != "1" {
		dirs = append(dirs, filepath.SplitList(loginCLIPath())...)
	}
	if home, err := os.UserHomeDir(); err == nil {
		for _, dir := range []string{".local/bin", ".opencode/bin", ".npm-global/bin", ".bun/bin", "bin"} {
			dirs = append(dirs, filepath.Join(home, dir))
		}
	}
	return append(dirs, "/opt/homebrew/bin", "/usr/local/bin", "/usr/bin", "/bin")
}
