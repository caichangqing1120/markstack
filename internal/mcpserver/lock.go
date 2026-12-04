package mcpserver

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"markstack/internal/privatefile"
)

const (
	lockName  = "mcp-server.lock"
	guardName = ".mcp-server.guard"
)

var (
	ErrServerAlreadyRunning = errors.New("another MarkStack MCP server is already running")
	ErrLock                 = errors.New("could not access the private MCP server lock")
)

type lockRecord struct {
	PID   int    `json:"pid"`
	Token string `json:"token"`
}

func acquireLock(dir string, pid int, token string) error {
	root, err := privatefile.OpenRoot(dir, true)
	if err != nil {
		return ErrLock
	}
	defer root.Close()
	return withLockGuard(root, func() error {
		return acquireLockAt(root, lockRecord{PID: pid, Token: token})
	})
}

func acquireLockAt(root *os.Root, record lockRecord) error {
	data, err := json.Marshal(record)
	if err != nil {
		return ErrLock
	}
	if err := privatefile.WriteNew(root, lockName, data); err == nil {
		return nil
	} else if !errors.Is(err, os.ErrExist) {
		return fmt.Errorf("%w: create: %v", ErrLock, err)
	}
	prior, err := readLock(root)
	if err == nil && processAlive(prior.PID) {
		return ErrServerAlreadyRunning
	}
	if err != nil && !errors.Is(err, ErrLock) && !errors.Is(err, privatefile.ErrTooLarge) && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("%w: read: %v", ErrLock, err)
	}
	if err := root.Remove(lockName); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("%w: remove: %v", ErrLock, err)
	}
	if err := privatefile.WriteNew(root, lockName, data); err != nil {
		if errors.Is(err, os.ErrExist) {
			return ErrServerAlreadyRunning
		}
		return fmt.Errorf("%w: retry: %v", ErrLock, err)
	}
	return nil
}

func readLock(root *os.Root) (lockRecord, error) {
	data, err := privatefile.Read(root, lockName, maxRuntimeBytes)
	if err != nil {
		return lockRecord{}, err
	}
	var record lockRecord
	if json.Unmarshal(data, &record) != nil || !validPID(record.PID) || record.Token == "" {
		return lockRecord{}, ErrLock
	}
	return record, nil
}

func replaceLock(root *os.Root, record lockRecord) error {
	data, err := json.Marshal(record)
	if err != nil || privatefile.Replace(root, lockName, data) != nil {
		return ErrLock
	}
	return nil
}

func withLockGuard(root *os.Root, action func() error) error {
	if info, err := root.Lstat(guardName); err == nil && !info.Mode().IsRegular() {
		return ErrLock
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return ErrLock
	}
	file, err := root.OpenFile(guardName, os.O_RDWR, 0600)
	if errors.Is(err, os.ErrNotExist) {
		file, err = root.OpenFile(guardName, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
		if errors.Is(err, os.ErrExist) || errors.Is(err, os.ErrNotExist) {
			file, err = root.OpenFile(guardName, os.O_RDWR, 0600)
		}
	}
	if err != nil {
		return fmt.Errorf("%w: open guard: %v", ErrLock, err)
	}
	defer file.Close()
	info, infoErr := root.Lstat(guardName)
	opened, fileErr := file.Stat()
	if infoErr != nil || fileErr != nil || !info.Mode().IsRegular() || !os.SameFile(info, opened) {
		return fmt.Errorf("%w: inspect guard: %v %v", ErrLock, infoErr, fileErr)
	}
	if err := lockGuard(file); err != nil {
		return fmt.Errorf("%w: acquire guard: %v", ErrLock, err)
	}
	defer unlockGuard(file)
	return action()
}
