package mcpserver

import (
	"context"
	"errors"
	"net"
	"path/filepath"
	"testing"
)

func TestStartPreferredAvoidsOccupiedPortAndHonorsLock(t *testing.T) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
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
