package aiclient

import (
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var cliShimEntry = regexp.MustCompile(`(?i)(?:%~dp0|%dp0%)[\\/]+(node_modules[\\/][a-z0-9@_./\\-]+\.(?:[cm]?js|exe))(?:["\s]|$)`)

func cliCandidates(name string) []string {
	return []string{name + ".exe", name + ".cmd", name + ".bat"}
}

func cliSearchDirs() []string {
	dirs := filepath.SplitList(os.Getenv("PATH"))
	if appData := os.Getenv("APPDATA"); appData != "" {
		dirs = append(dirs, filepath.Join(appData, "npm"))
	}
	return dirs
}

func resolveCLIFile(path string) (cliExecutable, error) {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return cliExecutable{}, errCLIMissing
	}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".exe":
		return cliExecutable{path: path}, nil
	case ".cmd", ".bat":
		return resolveCLIShim(path)
	default:
		return cliExecutable{}, errCLIIncompatible
	}
}

func resolveCLIShim(path string) (cliExecutable, error) {
	file, err := os.Open(path)
	if err != nil {
		return cliExecutable{}, errCLIMissing
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, 16<<10))
	if err != nil {
		return cliExecutable{}, errCLIIncompatible
	}
	for _, match := range cliShimEntry.FindAllStringSubmatch(string(data), -1) {
		entry := filepath.Clean(match[1])
		if !strings.HasPrefix(strings.ToLower(entry), `node_modules\`) {
			continue
		}
		entry = filepath.Join(filepath.Dir(path), entry)
		if info, err := os.Stat(entry); err != nil || !info.Mode().IsRegular() {
			continue
		}
		if strings.EqualFold(filepath.Ext(entry), ".exe") {
			return cliExecutable{path: entry}, nil
		}
		for _, dir := range append([]string{filepath.Dir(path)}, cliSearchDirs()...) {
			if !filepath.IsAbs(dir) {
				continue
			}
			node := filepath.Join(dir, "node.exe")
			if info, err := os.Stat(node); err == nil && info.Mode().IsRegular() {
				return cliExecutable{path: node, prefix: []string{entry}}, nil
			}
		}
	}
	return cliExecutable{}, errCLIIncompatible
}
