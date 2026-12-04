package aiclient

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

func cliBaseEnv() []string {
	environment := make([]string, 0, 32)
	for _, entry := range os.Environ() {
		key, value, found := strings.Cut(entry, "=")
		if !found || strings.ContainsAny(value, "\r\n\x00") {
			continue
		}
		if proxyOrCA(key) {
			environment = append(environment, entry)
			continue
		}
		upper := strings.ToUpper(key)
		if runtime.GOOS == "windows" {
			switch upper {
			case "SYSTEMROOT", "WINDIR", "USERPROFILE", "APPDATA", "LOCALAPPDATA", "TEMP", "TMP", "PATHEXT", "COMSPEC":
				environment = append(environment, entry)
				continue
			}
		} else if strings.HasPrefix(key, "XDG_") {
			environment = append(environment, entry)
			continue
		} else if key != upper {
			continue
		}
		switch upper {
		case "PATH", "HOME", "USER", "LOGNAME", "LANG", "LC_ALL", "TMPDIR":
			environment = append(environment, entry)
		}
	}
	return environment
}

func cliEnvironment(overrides, isolation map[string]string) []string {
	env := cliBaseEnv()
	set := func(key, value string) {
		env = slices.DeleteFunc(env, func(entry string) bool {
			name, _, _ := strings.Cut(entry, "=")
			return strings.EqualFold(key, name)
		})
		env = append(env, key+"="+value)
	}
	dirs := slices.DeleteFunc(cliSearchDirs(), func(dir string) bool { return !filepath.IsAbs(dir) })
	set("PATH", strings.Join(dirs, string(os.PathListSeparator)))
	for key, value := range overrides {
		if proxyOrCA(key) {
			key = strings.ToUpper(key)
			set(key, value)
			if runtime.GOOS != "windows" && strings.HasSuffix(key, "_PROXY") {
				env = append(env, strings.ToLower(key)+"="+value)
			}
		}
	}
	for key, value := range isolation {
		set(key, value)
	}
	return env
}
