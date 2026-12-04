package mcpserver

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

type testHandler struct{}

func (testHandler) HandleMCP(_ context.Context, method string, _ json.RawMessage) (any, *RPCError) {
	return TextResult(method, false), nil
}

func startTestServer(t *testing.T, path string) *Server {
	t.Helper()
	server, err := Start(0, path, testHandler{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { server.Shutdown(context.Background()) })
	return server
}

func sendRequest(t *testing.T, server *Server, token, body string, change func(*http.Request)) (int, string) {
	t.Helper()
	request, err := http.NewRequest(http.MethodPost, server.URL(), strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Authorization", "Bearer "+token)
	if change != nil {
		change(request)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	data, err := io.ReadAll(response.Body)
	if err != nil || response.Header.Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("response read or CORS failure: %v", err)
	}
	return response.StatusCode, string(data)
}

func TestProtocolVersionsAndIDs(t *testing.T) {
	for _, version := range []string{"2024-11-05", "2025-03-26"} {
		for _, id := range []string{`"request"`, `"\u0061"`, `9007199254740993`, `1e2`, `null`} {
			body := fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"method":"initialize","params":{"protocolVersion":%q}}`, id, version)
			response, notification := Handle(context.Background(), []byte(body), testHandler{})
			data, err := json.Marshal(response)
			if err != nil || notification || response.Error != nil || string(response.ID) != id || !bytes.Contains(data, []byte(`"capabilities":{"resources":{},"tools":{}}`)) || !bytes.Contains(data, []byte(version)) {
				t.Fatalf("initialize returned %s (%v)", data, err)
			}
		}
	}
	for body, code := range map[string]int{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"future"}}`: CodeInvalidParams,
		`[{"jsonrpc":"2.0","method":"ping","id":1}]`:                                           CodeInvalidRequest,
		`{"jsonrpc":"2.0","id":[],"method":"ping"}`:                                            CodeInvalidRequest,
		`{"jsonrpc":"2.0","id":1,"method":"unknown"}`:                                          CodeMethodNotFound,
		`{`: CodeParseError,
	} {
		result, notification := Handle(context.Background(), []byte(body), testHandler{})
		if notification || result.Error == nil || result.Error.Code != code {
			t.Errorf("request %s returned %+v", body, result)
		}
	}
	for _, raw := range []string{"1.5", "1.0", "1e0", "null", `"1"`, "9223372036854775808"} {
		if _, err := DecodeInt(json.RawMessage(raw)); err == nil {
			t.Errorf("decoded invalid integer %s", raw)
		}
	}
}

const pingRequest = `{"jsonrpc":"2.0","id":1,"method":"ping"}`
const initializedNotification = `{"jsonrpc":"2.0","method":"notifications/initialized"}`

func TestHTTPGuardsAndRateLimit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "private", "mcp-runtime.json")
	server := startTestServer(t, path)
	record, err := readRuntime(path)
	if err != nil {
		t.Fatal(err)
	}
	port := fmt.Sprint(record.Port)
	for _, test := range []struct {
		name string
		want int
		edit func(*http.Request)
	}{
		{"remote host", 403, func(req *http.Request) { req.Host = "example.invalid:" + port }},
		{"wrong port", 403, func(req *http.Request) { req.Host = "localhost:1" }},
		{"valid loopback host", 200, func(req *http.Request) { req.Host = "[::1]:" + port }},
		{"null origin", 403, func(req *http.Request) { req.Header.Set("Origin", "null") }},
		{"foreign origin", 403, func(req *http.Request) { req.Header.Set("Origin", "http://example.invalid:"+port) }},
		{"valid origin", 200, func(req *http.Request) { req.Header.Set("Origin", "http://localhost:"+port) }},
		{"no bearer", 401, func(req *http.Request) { req.Header.Del("Authorization") }},
		{"invalid bearer", 401, func(req *http.Request) { req.Header.Set("Authorization", "Bearer wrong") }},
		{"SSE only", 406, func(req *http.Request) { req.Header.Set("Accept", "text/event-stream; q=1") }},
		{"SSE and JSON", 200, func(req *http.Request) { req.Header.Set("Accept", "text/event-stream, application/json") }},
		{"wrong path", 404, func(req *http.Request) { req.URL.Path = "/elsewhere" }},
		{"wrong method", 405, func(req *http.Request) { req.Method = http.MethodGet }},
	} {
		t.Run(test.name, func(t *testing.T) {
			if status, _ := sendRequest(t, server, record.Token, pingRequest, test.edit); status != test.want {
				t.Fatalf("HTTP %d, want %d", status, test.want)
			}
		})
	}
	if status, body := sendRequest(t, server, record.Token, initializedNotification, nil); status != 202 || body != "" {
		t.Fatalf("notification returned %d %q", status, body)
	}
	if status, _ := sendRequest(t, server, record.Token, strings.Repeat(" ", (2<<20)+1), nil); status != 413 {
		t.Fatalf("oversized body returned %d", status)
	}
	for index := range 20 {
		status, _ := sendRequest(t, server, record.Token, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"search_workspace"}}`, nil)
		if status == 429 {
			return
		}
		if status != 200 {
			t.Fatalf("request %d returned %d", index, status)
		}
	}
	t.Fatal("expensive requests were not rate-limited")
}

func TestLockRecoveryOwnershipAndTokenRotation(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "private")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "mcp-runtime.json")
	lockPath := filepath.Join(dir, lockName)
	if err := os.WriteFile(lockPath, []byte(`{"pid":2147483647,"token":"stale"}`), 0600); err != nil {
		t.Fatal(err)
	}
	server := startTestServer(t, path)
	before, err := readRuntime(path)
	if err != nil || before.PID != os.Getpid() || len(before.Token) != 64 {
		t.Fatalf("runtime not published: %v", err)
	}
	lockBytes, _ := os.ReadFile(lockPath)
	if _, err := Start(0, path, testHandler{}); !errors.Is(err, ErrServerAlreadyRunning) {
		t.Fatalf("live lock returned %v", err)
	}
	after, err := readRuntime(path)
	currentLock, _ := os.ReadFile(lockPath)
	if err != nil || before != after || !bytes.Equal(lockBytes, currentLock) {
		t.Fatal("live lock collision changed owner files")
	}
	if err := server.ResetToken(); err != nil {
		t.Fatal(err)
	}
	after, err = readRuntime(path)
	if err != nil || before.Token == after.Token {
		t.Fatalf("runtime token did not rotate: %v", err)
	}
	if runtime.GOOS != "windows" {
		for _, name := range []string{path, lockPath} {
			info, err := os.Stat(name)
			if err != nil || info.Mode().Perm() != 0600 {
				t.Fatalf("private file mode: %v", err)
			}
		}
	}
	if status, _ := sendRequest(t, server, before.Token, pingRequest, nil); status != 401 {
		t.Fatalf("old bearer returned %d", status)
	}
	if status, _ := sendRequest(t, server, after.Token, pingRequest, nil); status != 200 {
		t.Fatalf("new bearer returned %d", status)
	}
	other := strings.Repeat("b", 64)
	foreign := []byte(fmt.Sprintf(`{"pid":%d,"token":%q,"port":%d}`, os.Getpid(), other, after.Port))
	if err := os.WriteFile(lockPath, foreign, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, foreign, 0600); err != nil {
		t.Fatal(err)
	}
	server.Shutdown(context.Background())
	for _, name := range []string{path, lockPath} {
		if data, err := os.ReadFile(name); err != nil || !bytes.Equal(data, foreign) {
			t.Fatalf("shutdown changed another owner's file: %v", err)
		}
	}
}

func TestConcurrentStaleLockAndPortCollision(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "private")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "mcp-runtime.json")
	if err := os.WriteFile(filepath.Join(dir, lockName), []byte(`damaged`), 0600); err != nil {
		t.Fatal(err)
	}
	var workers sync.WaitGroup
	winners := make(chan *Server, 8)
	for range cap(winners) {
		workers.Go(func() {
			server, err := Start(0, path, testHandler{})
			if err == nil {
				winners <- server
			} else if !errors.Is(err, ErrServerAlreadyRunning) {
				t.Errorf("start: %v", err)
			}
		})
	}
	workers.Wait()
	close(winners)
	if len(winners) != 1 {
		t.Errorf("got %d winners", len(winners))
	}
	for server := range winners {
		server.Shutdown(context.Background())
	}
	for _, name := range []string{path, filepath.Join(dir, lockName)} {
		if _, err := os.Stat(name); !os.IsNotExist(err) {
			t.Fatalf("owner file survives shutdown: %v", err)
		}
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	if _, err := Start(listener.Addr().(*net.TCPAddr).Port, path, testHandler{}); !errors.Is(err, ErrListen) {
		t.Fatalf("port collision: %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("runtime should not be published: %v", err)
	}
}

func TestStdioBridgeFramesAndUnreachable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "private", "mcp-runtime.json")
	server := startTestServer(t, path)
	framedPing := fmt.Sprintf("Content-Length: %d\r\n\r\n%s", len(pingRequest), pingRequest)
	input := initializedNotification + "\n" + framedPing + pingRequest + "\n"
	var output, diagnostics bytes.Buffer
	if err := RunStdioBridge(context.Background(), strings.NewReader(input), &output, &diagnostics, path); err != nil {
		t.Fatal(err)
	}
	reader := bufio.NewReader(&output)
	for _, framed := range []bool{true, false} {
		data, actualFramed, err := readFrame(reader)
		if err != nil || framed != actualFramed || !bytes.Contains(data, []byte(`"id":1`)) {
			t.Fatalf("bad bridge frame %t %s: %v", actualFramed, data, err)
		}
	}
	if _, err := reader.ReadByte(); err != io.EOF || diagnostics.Len() != 0 {
		t.Fatalf("unexpected notification response or log: %v %q", err, &diagnostics)
	}
	server.Shutdown(context.Background())
	if err := RunStdioBridge(context.Background(), strings.NewReader(initializedNotification+"\n"+pingRequest+"\n"), &output, &diagnostics, path); err != nil {
		t.Fatal(err)
	}
	if strings.Count(output.String(), "\n") != 1 || !strings.Contains(output.String(), `"code":-32002`) || !strings.Contains(output.String(), `"id":1`) {
		t.Fatalf("unreachable response: %q", &output)
	}
}

func TestInitializeSupports20250618AndMultiHeaderStdio(t *testing.T) {
	req := `{"jsonrpc":"2.0","id":7,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}`
	resp, notification := Handle(context.Background(), []byte(req), testHandler{})
	if notification || resp.Error != nil {
		t.Fatalf("2025-06-18 initialize failed: %+v", resp.Error)
	}
	result, _ := resp.Result.(map[string]any)
	if result["protocolVersion"] != "2025-06-18" {
		t.Fatalf("unexpected protocolVersion: %v", result["protocolVersion"])
	}
	multiHeader := fmt.Sprintf("Content-Type: application/vscode-jsonrpc; charset=utf-8\r\nContent-Length: %d\r\n\r\n%s", len(pingRequest), pingRequest)
	frame, framed, err := readFrame(bufio.NewReader(strings.NewReader(multiHeader)))
	if err != nil || !framed || string(frame) != pingRequest {
		t.Fatalf("multi-header frame failed: framed=%t err=%v frame=%q", framed, err, frame)
	}
}
