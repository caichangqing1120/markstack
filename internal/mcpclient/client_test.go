package mcpclient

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
	"net/http/httptest"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"markstack/internal/aiclient"
)

const testURI = "memo://example"

func TestHelperProcess(t *testing.T) {
	args := os.Args
	if len(args) < 2 || args[len(args)-2] != "--" {
		return
	}
	mode := args[len(args)-1]
	if endpoint, leaf := strings.CutPrefix(mode, "leaf="); leaf {
		connection, err := net.DialTimeout("tcp", endpoint, 2*time.Second)
		if err != nil {
			os.Exit(8)
		}
		io.Copy(io.Discard, connection)
		os.Exit(0)
	}
	for _, entry := range os.Environ() {
		name, _, _ := strings.Cut(entry, "=")
		if mode == "env" && name == "GITHUB_TOKEN" && os.Getenv(name) == "external-stdio-fixture" {
			continue
		}
		if !regexp.MustCompile(`(?i)^(PATH|SystemRoot|WINDIR|LANG|LC_ALL|HOME|USERPROFILE)$`).MatchString(name) {
			os.Exit(2)
		}
	}
	if mode == "env" && os.Getenv("GITHUB_TOKEN") != "external-stdio-fixture" {
		os.Exit(10)
	}
	if entries, err := os.ReadDir("."); err != nil || len(entries) != 0 {
		os.Exit(3)
	}
	if info, err := os.Stat("."); err != nil || runtime.GOOS != "windows" && info.Mode().Perm() != 0700 {
		os.Exit(4)
	}
	io.WriteString(os.Stderr, strings.Repeat("x", 300<<10))
	if endpoint, wrapper := strings.CutPrefix(mode, "wrapper="); wrapper {
		child := exec.Command(args[0], "-test.run=^TestHelperProcess$", "--", "leaf="+endpoint)
		if err := child.Start(); err != nil {
			os.Exit(9)
		}
		go child.Wait()
	}
	reader := bufio.NewReader(os.Stdin)
	for {
		data, framed, err := readFrame(reader)
		if err != nil {
			os.Exit(0)
		}
		if (mode == "framed") != framed {
			os.Exit(5)
		}
		var request rpcRequest
		if json.Unmarshal(data, &request) != nil {
			os.Exit(6)
		}
		if mode == "timeout" && request.Method == "resources/read" {
			io.Copy(io.Discard, reader)
			os.Exit(0)
		}
		result := fixtureResult(request.Method, request.Params)
		if result == nil {
			if request.Method != "notifications/initialized" {
				os.Exit(7)
			}
			continue
		}
		response, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": request.ID, "result": result})
		if framed {
			fmt.Fprintf(os.Stdout, "Content-Length: %d\r\n\r\n", len(response))
			os.Stdout.Write(response)
		} else {
			fmt.Fprintln(os.Stdout, string(response))
		}
	}
}

func TestExternalStdioEnvironmentOverrides(t *testing.T) {
	command, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cfg := aiclient.MCPServerConfig{Command: command, Args: []string{"-test.run=^TestHelperProcess$", "--", "env"}, TimeoutSeconds: 5}
	for _, key := range []string{"LD_PRELOAD", "DYLD_INSERT_LIBRARIES", "path", "node_options", "MARKSTACK_AI_CONFIG_PATH"} {
		cfg.Env = map[string]string{key: "fixture-value"}
		if client, err := newStdio(t.Context(), cfg); err == nil {
			client.Close()
			t.Fatalf("accepted dangerous stdio environment key %s", key)
		}
	}
	cfg.Env = map[string]string{"GITHUB_TOKEN": "external-stdio-fixture"}
	client, err := newStdio(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	if resources, err := client.ListResources(t.Context()); err != nil || len(resources) != 1 {
		t.Fatalf("unexpected resources %v, %v", resources, err)
	}
}

func TestExternalHTTPHeadersValidatedSentAndRedacted(t *testing.T) {
	const secret = "external-http-header-fixture"
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Header.Get("X-Fixture") != secret {
			t.Error("missing custom MCP header")
		}
		var rpc rpcRequest
		if json.NewDecoder(request.Body).Decode(&rpc) != nil {
			t.Error("invalid request")
		}
		if rpc.Method == "notifications/initialized" {
			writer.WriteHeader(http.StatusAccepted)
			return
		}
		result := map[string]any{"jsonrpc": "2.0", "id": rpc.ID}
		if rpc.Method == "initialize" {
			result["result"] = fixtureResult("initialize", nil)
		} else {
			result["error"] = map[string]any{"code": -32000, "message": "failed with " + secret}
		}
		json.NewEncoder(writer).Encode(result)
	}))
	defer server.Close()
	cfg := aiclient.MCPServerConfig{URL: server.URL, Headers: map[string]string{"aUtHoRiZaTiOn": secret}}
	if _, err := newHTTP(t.Context(), cfg); err == nil || strings.Contains(err.Error(), secret) {
		t.Fatal("reserved header accepted or leaked")
	}
	cfg.Headers = map[string]string{"X-Fixture": secret}
	client, err := newHTTP(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	if _, err := client.ListResources(t.Context()); err == nil || strings.Contains(err.Error(), secret) {
		t.Fatal("custom header leaked or external error ignored")
	}
}

func TestStdioClosesWrapperDescendant(t *testing.T) {
	listener, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	listener.SetDeadline(time.Now().Add(5 * time.Second))
	command, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	client, err := newStdio(t.Context(), aiclient.MCPServerConfig{Command: command, Args: []string{"-test.run=^TestHelperProcess$", "--", "wrapper=" + listener.Addr().String()}, TimeoutSeconds: 5})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	connection, err := listener.AcceptTCP()
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	client.Close()
	connection.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, err := connection.Read(make([]byte, 1)); err == nil || errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("wrapper descendant did not exit: %v", err)
	}
}

func fixtureResult(method string, params any) any {
	switch method {
	case "initialize":
		return map[string]any{"protocolVersion": "2024-11-05", "capabilities": map[string]any{"resources": struct{}{}}}
	case "resources/list":
		return map[string]any{"resources": []Resource{{URI: testURI, Name: "Test"}}}
	case "resources/read":
		fields, _ := params.(map[string]any)
		uri, _ := fields["uri"].(string)
		mime := "text/plain; charset=utf-8"
		if uri == "memo://binary" {
			mime = "application/octet-stream"
		}
		return map[string]any{"contents": []ResourceContent{{URI: uri, MIMEType: mime, Text: strings.Repeat("中", MaxResourceBytes/3+2)}}}
	}
	return nil
}

func TestStdioResourcesAndReaping(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "top-secret")
	t.Setenv("NOT_IN_WHITELIST", "top-secret")
	command, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"ndjson", "framed", "timeout"} {
		t.Run(mode, func(t *testing.T) {
			client, err := newStdio(t.Context(), aiclient.MCPServerConfig{Command: command, Args: []string{"-test.run=^TestHelperProcess$", "--", mode}, TimeoutSeconds: 2})
			if err != nil {
				t.Fatal(err)
			}
			defer client.Close()
			if resources, err := client.ListResources(t.Context()); err != nil || len(resources) != 1 || resources[0].URI != testURI {
				t.Fatalf("list: %+v %v", resources, err)
			}
			if mode == "timeout" {
				if _, err := client.ReadResource(t.Context(), testURI); err == nil || !strings.Contains(err.Error(), "deadline exceeded") {
					t.Fatalf("timeout: %v", err)
				}
			} else {
				content, err := client.ReadResource(t.Context(), testURI)
				if err != nil || !content.Truncated || !utf8.ValidString(content.Text) || len(content.Text) != MaxResourceBytes-2 {
					t.Fatalf("bounded text: bytes=%d, truncated=%t, %v", len(content.Text), content.Truncated, err)
				}
				if _, err := client.ReadResource(t.Context(), "memo://binary"); err == nil {
					t.Fatal("accepted binary resource")
				}
				client.Close()
			}
			select {
			case <-client.exited:
			default:
				t.Fatal("process was not reaped")
			}
			if info, err := os.Stat(client.dir); !os.IsNotExist(err) {
				t.Fatalf("temporary directory retained: %v %v", info, err)
			}
			if client.stderr.Len() != 64<<10 {
				t.Fatalf("stderr capture: %d", client.stderr.Len())
			}
		})
	}
}

func TestHTTPResourcesAndCredentials(t *testing.T) {
	const secret = "fake-external-bearer"
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		var rpc rpcRequest
		json.NewDecoder(request.Body).Decode(&rpc)
		if request.Header.Get("Authorization") != "Bearer "+secret {
			t.Error("missing bearer token")
		}
		if rpc.Method == "initialize" {
			writer.Header().Set("Mcp-Session-Id", "sample-session")
		} else if request.Header.Get("Mcp-Session-Id") != "sample-session" || request.Header.Get("MCP-Protocol-Version") != "2024-11-05" {
			t.Error("missing session or negotiated version")
		}
		if rpc.Method == "notifications/initialized" {
			writer.WriteHeader(http.StatusAccepted)
			return
		}
		if request.URL.Query().Has("redirect") {
			http.Redirect(writer, request, "http://localhost:1/", http.StatusTemporaryRedirect)
			return
		}
		response := map[string]any{"jsonrpc": "2.0", "id": rpc.ID}
		if request.URL.Query().Has("fail") {
			response["error"] = map[string]any{"code": -1, "message": "denied " + secret}
		} else if result := fixtureResult(rpc.Method, rpc.Params); result != nil {
			response["result"] = result
		} else {
			t.Errorf("unexpected method %q", rpc.Method)
		}
		json.NewEncoder(writer).Encode(response)
	}))
	defer server.Close()
	manager := new(Manager)
	defer manager.Shutdown()
	cfg := aiclient.MCPServerConfig{ID: "one", Name: "Example", Transport: "http", URL: server.URL, Enabled: true, BearerToken: secret, TimeoutSeconds: 2}
	manager.Sync([]aiclient.MCPServerConfig{cfg})
	if resources, err := manager.ListAllResources(t.Context()); err != nil || len(resources) != 1 || resources[0].ServerID != cfg.ID {
		t.Fatalf("list: %+v %v", resources, err)
	}
	if content, err := manager.ReadResource(t.Context(), cfg.ID, testURI); err != nil || !content.Truncated {
		t.Fatalf("read: %v", err)
	}
	for _, endpoint := range []string{server.URL + "?fail=1", server.URL + "?redirect=1", "https://10.0.0.1"} {
		cfg.URL = endpoint
		if _, err := manager.TestServer(t.Context(), cfg); err == nil || strings.Contains(err.Error(), secret) {
			t.Fatalf("unsafe endpoint/error: %v", err)
		}
	}
	manager.Sync(nil)
	if _, err := manager.ReadResource(t.Context(), cfg.ID, testURI); err == nil {
		t.Fatal("removed source remained available")
	}
}

func TestResourceContextLimits(t *testing.T) {
	items := []ResourceContent{
		{Text: "first"}, {Text: "second"}, {Text: strings.Repeat("中", MaxTotalContextBytes)}, {Text: "must-not-include"},
	}
	delimiter, block, err := FormatContext(items)
	other, _, otherErr := FormatContext(items)
	if err != nil || otherErr != nil || delimiter == other || !regexp.MustCompile(`^<<<MS_REF_[0-9a-f]{32}>>>>$`).MatchString(delimiter) {
		t.Fatalf("invalid delimiters %q, %q (%v, %v)", delimiter, other, err, otherErr)
	}
	if len(block) > MaxTotalContextBytes || strings.Contains(block, "must-not-include") || !strings.Contains(block, "second") || !strings.Contains(block, "untrusted") || !utf8.ValidString(block) || strings.Count(block, delimiter) != 6 {
		t.Fatal("context exceeded its bounds or lacked isolation")
	}
	for _, content := range []ResourceContent{{MIMEType: "image/png", Text: "text"}, {Text: "zero\x00"}, {Text: string([]byte{0xff})}} {
		if _, _, err := FormatContext([]ResourceContent{content}); err == nil {
			t.Fatal("accepted nontext context")
		}
	}
}

func TestStdioFrameBound(t *testing.T) {
	reader := bufio.NewReader(bytes.NewBufferString("Content-Length: 4194305\r\n\r\n"))
	if _, _, err := readFrame(reader); err == nil {
		t.Fatal("accepted oversized frame")
	}
}

func TestManagerClosesDisabledProcess(t *testing.T) {
	command, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	manager := new(Manager)
	defer manager.Shutdown()
	configs := []aiclient.MCPServerConfig{{ID: "example", Enabled: true, Transport: "stdio", Command: command, Args: []string{"-test.run=^TestHelperProcess$", "--", "ndjson"}}}
	manager.Sync(configs)
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	if _, err := manager.ListAllResources(ctx); err != nil {
		t.Fatal(err)
	}
	client := manager.sources["example"].client.(*stdioClient)
	configs[0].Enabled = false
	manager.Sync(configs)
	select {
	case <-client.exited:
	default:
		t.Fatal("manager did not reap disabled source")
	}
}
