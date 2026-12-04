package mcpserver

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"markstack/internal/privatefile"
)

const maxRequestBytes = 2 << 20

var ErrListen = errors.New("could not bind the MCP loopback port")

type Server struct {
	port        string
	http        *http.Server
	listener    net.Listener
	handler     Handler
	root        *os.Root
	runtimeName string
	cancel      context.CancelFunc
	requests    tokenBucket
	expensive   tokenBucket
	busy        chan struct{}
	digest      atomic.Pointer[[sha256.Size]byte]
	mu          sync.Mutex
	record      runtimeRecord
	lockToken   string
	closed      bool
	closeOnce   sync.Once
	closeErr    error
}

func Start(port int, runtimePath string, handler Handler) (*Server, error) {
	return start(port, runtimePath, handler, false)
}

func StartPreferred(preferredPort int, runtimePath string, handler Handler) (*Server, int, bool, error) {
	server, err := start(preferredPort, runtimePath, handler, true)
	if err != nil {
		return nil, 0, false, err
	}
	actual := server.record.Port
	return server, actual, actual != preferredPort, nil
}

func listenLoopback(port int, preferred bool) (net.Listener, error) {
	listen := func(candidate int) (net.Listener, error) {
		return net.Listen("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(candidate)))
	}
	listener, err := listen(port)
	if !preferred || !addressInUse(err) {
		return listener, err
	}
	for next := port + 1; next <= min(port+32, 65535); next++ {
		listener, err = listen(next)
		if !addressInUse(err) {
			return listener, err
		}
	}
	return listen(0)
}

func addressInUse(err error) bool {
	const windowsAddressInUse = syscall.Errno(10048)
	return errors.Is(err, syscall.EADDRINUSE) || runtime.GOOS == "windows" && errors.Is(err, windowsAddressInUse)
}

func start(port int, runtimePath string, handler Handler, preferred bool) (*Server, error) {
	if port != 0 && (port < 1024 || port > 65535) {
		return nil, ErrListen
	}
	directory, name, err := splitRuntimePath(runtimePath)
	if err != nil {
		return nil, err
	}
	root, err := privatefile.OpenRoot(directory, true)
	if err != nil {
		return nil, ErrRuntime
	}
	token, err := newToken()
	if err != nil {
		root.Close()
		return nil, err
	}
	owner := lockRecord{PID: os.Getpid(), Token: token}
	var listener net.Listener
	var record runtimeRecord
	err = withLockGuard(root, func() error {
		if err := acquireLockAt(root, owner); err != nil {
			return err
		}
		var listenErr error
		listener, listenErr = listenLoopback(port, preferred)
		if listenErr != nil {
			root.Remove(lockName)
			return ErrListen
		}
		record = runtimeRecord{PID: owner.PID, Token: owner.Token, Port: listener.Addr().(*net.TCPAddr).Port}
		if err := writeRuntime(root, name, record); err != nil {
			listener.Close()
			root.Remove(lockName)
			return err
		}
		return nil
	})
	if err != nil {
		root.Close()
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	server := &Server{
		port: strconv.Itoa(record.Port), listener: listener, handler: handler, root: root, runtimeName: name, record: record,
		lockToken: owner.Token, cancel: cancel, busy: make(chan struct{}, 2),
		requests: tokenBucket{capacity: 40, perSec: 20}, expensive: tokenBucket{capacity: 4, perSec: 1},
	}
	digest := sha256.Sum256([]byte(record.Token))
	server.digest.Store(&digest)
	server.http = &http.Server{
		Handler: http.HandlerFunc(server.serveHTTP), ReadHeaderTimeout: 3 * time.Second,
		ReadTimeout: 8 * time.Second, WriteTimeout: 60 * time.Second, IdleTimeout: 15 * time.Second,
		MaxHeaderBytes: 16 << 10, BaseContext: func(net.Listener) context.Context { return ctx },
	}
	go server.http.Serve(listener)
	return server, nil
}

func (server *Server) URL() string { return "http://127.0.0.1:" + server.port + "/mcp" }

func (server *Server) ResetToken() error {
	server.mu.Lock()
	defer server.mu.Unlock()
	if server.closed || server.digest.Load() == nil {
		return ErrRuntime
	}
	return withLockGuard(server.root, func() error {
		prior := lockRecord{PID: os.Getpid(), Token: server.lockToken}
		current, err := readLock(server.root)
		if err != nil || prior != current {
			return ErrLock
		}
		if current, err := readRuntimeAt(server.root, server.runtimeName); err != nil || current != server.record {
			return ErrRuntime
		}
		next := server.record
		token, err := newToken()
		if err != nil {
			return err
		}
		next.Token = token
		if err := replaceLock(server.root, lockRecord{PID: next.PID, Token: next.Token}); err != nil {
			return err
		}
		server.lockToken = next.Token
		if err := writeRuntime(server.root, server.runtimeName, next); err != nil {
			if replaceLock(server.root, prior) == nil {
				server.lockToken = prior.Token
			} else {
				server.digest.Store(nil)
			}
			return err
		}
		server.record = next
		digest := sha256.Sum256([]byte(next.Token))
		server.digest.Store(&digest)
		return nil
	})
}

func (server *Server) Shutdown(ctx context.Context) error {
	server.closeOnce.Do(func() {
		server.mu.Lock()
		defer server.mu.Unlock()
		server.closed = true
		server.cancel()
		server.digest.Store(nil)
		server.closeErr = server.http.Shutdown(ctx)
		server.listener.Close()
		if server.closeErr != nil {
			server.http.Close()
		}
		cleanupErr := withLockGuard(server.root, func() error {
			expected := lockRecord{PID: os.Getpid(), Token: server.lockToken}
			if owner, err := readLock(server.root); err != nil || owner != expected {
				return nil
			}
			var runtimeErr, lockErr error
			if record, err := readRuntimeAt(server.root, server.runtimeName); err == nil && record.PID == expected.PID && record.Token == server.record.Token {
				if err := server.root.Remove(server.runtimeName); err != nil {
					runtimeErr = ErrRuntime
				}
			}
			if err := server.root.Remove(lockName); err != nil {
				lockErr = ErrLock
			}
			return errors.Join(runtimeErr, lockErr)
		})
		server.root.Close()
		server.closeErr = errors.Join(server.closeErr, cleanupErr)
	})
	return server.closeErr
}

func (server *Server) serveHTTP(writer http.ResponseWriter, request *http.Request) {
	if request.URL.EscapedPath() != "/mcp" {
		http.NotFound(writer, request)
		return
	}
	if request.Method != http.MethodPost {
		writer.Header().Set("Allow", http.MethodPost)
		http.Error(writer, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !loopbackHost(request.Host, server.port) || !validOrigin(request.Header.Values("Origin"), server.port) {
		http.Error(writer, "Forbidden", http.StatusForbidden)
		return
	}
	if !server.authorized(request.Header.Values("Authorization")) {
		writer.Header().Set("WWW-Authenticate", "Bearer")
		http.Error(writer, "Unauthorized", http.StatusUnauthorized)
		return
	}
	if sseOnly(request.Header.Values("Accept")) {
		http.Error(writer, "JSON responses only", http.StatusNotAcceptable)
		return
	}
	if !server.requests.allow() {
		rateLimited(writer)
		return
	}
	request.Body = http.MaxBytesReader(writer, request.Body, maxRequestBytes)
	data, err := io.ReadAll(request.Body)
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			http.Error(writer, "Request too large", http.StatusRequestEntityTooLarge)
		} else {
			http.Error(writer, "Could not read request", http.StatusBadRequest)
		}
		return
	}
	rpcRequest, rpcErr := parseRequest(data)
	if rpcErr != nil {
		writeResponse(writer, Response{JSONRPC: "2.0", Error: rpcErr})
		return
	}
	if expensiveRequest(rpcRequest) {
		if !server.expensive.allow() {
			rateLimited(writer)
			return
		}
		select {
		case server.busy <- struct{}{}:
			defer func() { <-server.busy }()
		default:
			rateLimited(writer)
			return
		}
	}
	response, notification := handleRequest(request.Context(), rpcRequest, server.handler)
	if notification {
		writer.WriteHeader(http.StatusAccepted)
		return
	}
	writeResponse(writer, response)
}

func writeResponse(writer http.ResponseWriter, response Response) {
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(response); err != nil {
		out.Reset()
		encoder.Encode(Response{JSONRPC: "2.0", ID: response.ID, Error: NewError(CodeInternalError)})
	}
	writer.Header().Set("Content-Type", "application/json")
	writer.Write(bytes.TrimSpace(out.Bytes()))
}

func (server *Server) authorized(values []string) bool {
	if len(values) != 1 {
		return false
	}
	scheme, token, ok := strings.Cut(values[0], " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return false
	}
	actual := sha256.Sum256([]byte(token))
	expected := server.digest.Load()
	return expected != nil && subtle.ConstantTimeCompare(expected[:], actual[:]) == 1
}

func loopbackHost(host, port string) bool {
	switch strings.ToLower(host) {
	case "127.0.0.1:" + port, "localhost:" + port, "[::1]:" + port:
		return true
	default:
		return false
	}
}

func validOrigin(origins []string, port string) bool {
	if len(origins) == 0 {
		return true
	}
	if len(origins) != 1 || strings.ContainsAny(origins[0], "?#") {
		return false
	}
	origin, err := url.Parse(origins[0])
	return err == nil && (origin.Scheme == "http" || origin.Scheme == "https") && origin.Path == "" && origin.User == nil && loopbackHost(origin.Host, port)
}

func sseOnly(headers []string) bool {
	var sse, jsonOK bool
	for _, header := range headers {
		for item := range strings.SplitSeq(header, ",") {
			mediaType, parameters, err := mime.ParseMediaType(strings.TrimSpace(item))
			if err != nil {
				continue
			}
			if quality, present := parameters["q"]; present {
				if weight, err := strconv.ParseFloat(quality, 64); err != nil || !(weight > 0 && weight <= 1) {
					continue
				}
			}
			switch mediaType {
			case "text/event-stream":
				sse = true
			case "application/json", "*/*":
				jsonOK = true
			}
		}
	}
	return sse && !jsonOK
}

func rateLimited(writer http.ResponseWriter) {
	writer.Header().Set("Retry-After", "1")
	http.Error(writer, "Too many requests", http.StatusTooManyRequests)
}
