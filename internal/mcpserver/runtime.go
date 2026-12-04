package mcpserver

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"markstack/internal/privatefile"
)

const maxRuntimeBytes = 4096

var ErrRuntime = errors.New("MCP runtime information is unavailable")

type runtimeRecord struct {
	PID   int    `json:"pid"`
	Token string `json:"token"`
	Port  int    `json:"port"`
}

func DefaultRuntimePath() (string, error) {
	if path := os.Getenv("MARKSTACK_MCP_RUNTIME_PATH"); path != "" {
		return path, nil
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", ErrRuntime
	}
	return filepath.Join(base, "MarkStack", "mcp-runtime.json"), nil
}

func RuntimeEnabled() bool {
	return os.Getenv("VIVA_HEADLESS") != "1" || os.Getenv("MARKSTACK_MCP_RUNTIME_PATH") != ""
}

func splitRuntimePath(path string) (string, string, error) {
	directory, name, err := privatefile.SplitPath(path)
	if err != nil || strings.EqualFold(name, lockName) || strings.EqualFold(name, guardName) || strings.EqualFold(name, "ai.json") {
		return "", "", ErrRuntime
	}
	return directory, name, nil
}

func newToken() (string, error) {
	var random [32]byte
	if _, err := rand.Read(random[:]); err != nil {
		return "", ErrRuntime
	}
	return hex.EncodeToString(random[:]), nil
}

func readRuntime(path string) (runtimeRecord, error) {
	directory, name, err := splitRuntimePath(path)
	if err != nil {
		return runtimeRecord{}, ErrRuntime
	}
	root, err := privatefile.OpenRoot(directory, false)
	if err != nil {
		return runtimeRecord{}, ErrRuntime
	}
	defer root.Close()
	return readRuntimeAt(root, name)
}

func readRuntimeAt(root *os.Root, name string) (runtimeRecord, error) {
	data, err := privatefile.Read(root, name, maxRuntimeBytes)
	if err != nil {
		return runtimeRecord{}, err
	}
	var record runtimeRecord
	if json.Unmarshal(data, &record) != nil || !validPID(record.PID) || record.Port < 1024 || record.Port > 65535 || len(record.Token) != 64 || strings.ToLower(record.Token) != record.Token {
		return runtimeRecord{}, ErrRuntime
	}
	if _, err := hex.DecodeString(record.Token); err != nil {
		return runtimeRecord{}, ErrRuntime
	}
	return record, nil
}

func writeRuntime(root *os.Root, name string, record runtimeRecord) error {
	data, err := json.Marshal(record)
	if err != nil || privatefile.Replace(root, name, data) != nil {
		return ErrRuntime
	}
	return nil
}

func validPID(pid int) bool { return pid > 0 && int64(pid) <= 1<<31-1 }
