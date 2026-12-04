package aiclient

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

var (
	errCLIMissing         = errors.New("cli: not_installed")
	errCLILogin           = errors.New("cli: login_required")
	errCLIIncompatible    = errors.New("cli: incompatible")
	errCLIManagedSettings = errors.New("cli: incompatible (Claude managed settings can enable hooks or plugins)")
)

type cliExecutable struct {
	path   string
	prefix []string
}

func CLIExecutablePath(provider, customPath string) (string, error) {
	executable, err := resolveCLI(provider, customPath)
	if len(executable.prefix) != 0 {
		return executable.prefix[0], err
	}
	return executable.path, err
}

func resolveCLI(provider, customPath string) (cliExecutable, error) {
	name := cliExecutableName(provider)
	if name == "" || !validCLIPath(customPath) {
		return cliExecutable{}, errCLIIncompatible
	}
	if customPath == "" {
		return lookupCLI(name, cliSearchDirs())
	}
	if strings.HasPrefix(customPath, "~/") || strings.HasPrefix(customPath, "~\\") {
		home, err := os.UserHomeDir()
		if err != nil {
			return cliExecutable{}, errCLIMissing
		}
		customPath = filepath.Join(home, customPath[2:])
	}
	absolute, err := filepath.Abs(customPath)
	if err != nil {
		return cliExecutable{}, errCLIMissing
	}
	if info, err := os.Stat(absolute); err == nil && info.IsDir() {
		return lookupCLI(name, []string{absolute})
	}
	return resolveCLIFile(absolute)
}

func lookupCLI(name string, directories []string) (cliExecutable, error) {
	for _, dir := range directories {
		if !filepath.IsAbs(dir) {
			continue
		}
		for _, candidate := range cliCandidates(name) {
			if executable, err := resolveCLIFile(filepath.Join(dir, candidate)); err == nil {
				return executable, nil
			}
		}
	}
	return cliExecutable{}, errCLIMissing
}
