package mcpserver

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

// reservePreferredTestListener holds a port outside the OS ephemeral ranges
// and verifies the following port is free, so parallel test binaries cannot
// steal the fixed restart port between shutdown and rebind.
func reservePreferredTestListener(t *testing.T) net.Listener {
	t.Helper()
	start := 20000 + (os.Getpid()*2)%5000
	for candidate := start; candidate < 26000; candidate += 2 {
		listener, err := net.Listen("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(candidate)))
		if err != nil {
			continue
		}
		next, err := net.Listen("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(candidate+1)))
		if err != nil {
			listener.Close()
			continue
		}
		next.Close()
		return listener
	}
	t.Fatal("no free port pair in the non-ephemeral test range")
	return nil
}

func TestStartPreferredAvoidsOccupiedPortAndHonorsLock(t *testing.T) {
	listener := reservePreferredTestListener(t)
	defer listener.Close()
	port := listener.Addr().(*net.TCPAddr).Port
	path := filepath.Join(t.TempDir(), "private", "mcp-runtime.json")
	if _, err := Start(port, path, nil); !errors.Is(err, ErrListen) {
		t.Fatalf("strict start error = %v", err)
	}
	server, actual, switched, err := StartPreferred(port, path, nil)
	if err != nil || actual == port || !switched {
		t.Fatalf("preferred start = %d, %v, %v", actual, switched, err)
	}
	defer server.Shutdown(context.Background())
	if _, _, _, err := StartPreferred(port, path, nil); !errors.Is(err, ErrServerAlreadyRunning) {
		t.Fatalf("second start error = %v", err)
	}
	if err := server.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	server, bound, switched, err := StartPreferred(actual, path, nil)
	if err != nil || bound != actual || switched {
		t.Fatalf("fixed restart = %d, %v, %v", bound, switched, err)
	}
	defer server.Shutdown(context.Background())
}
