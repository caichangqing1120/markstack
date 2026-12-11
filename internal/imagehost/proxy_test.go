package imagehost

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"

	"markstack/internal/sysproxy"
)

func imageProxyEnvironment(t *testing.T) {
	t.Helper()
	for _, key := range []string{"HTTP_PROXY", "http_proxy", "HTTPS_PROXY", "https_proxy", "ALL_PROXY", "all_proxy", "NO_PROXY", "no_proxy"} {
		t.Setenv(key, "")
	}
}

// The resolver and all socket dials are confined to task-owned loopback servers.
func imageProxyDNS(t *testing.T) *atomic.Int32 {
	t.Helper()
	server, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	done := make(chan struct{})
	go func() {
		defer close(done)
		buffer := make([]byte, 4096)
		for {
			n, address, err := server.ReadFrom(buffer)
			if err != nil {
				return
			}
			var query dnsmessage.Message
			if err := query.Unpack(buffer[:n]); err != nil || len(query.Questions) != 1 {
				t.Error("invalid fixture DNS question")
				return
			}
			calls.Add(1)
			question := query.Questions[0]
			response := dnsmessage.Message{Header: dnsmessage.Header{ID: query.ID, Response: true, RecursionAvailable: true}, Questions: query.Questions}
			if question.Type == dnsmessage.TypeA {
				response.Answers = []dnsmessage.Resource{{Header: dnsmessage.ResourceHeader{Name: question.Name, Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET, TTL: 1}, Body: &dnsmessage.AResource{A: [4]byte{10, 20, 30, 40}}}}
			}
			raw, err := response.Pack()
			if err != nil {
				t.Error(err)
				return
			}
			_, _ = server.WriteTo(raw, address)
		}
	}()
	previous := net.DefaultResolver
	net.DefaultResolver = &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "udp", server.LocalAddr().String())
	}}
	t.Cleanup(func() { net.DefaultResolver = previous; server.Close(); <-done })
	return &calls
}

func imageProxyPipe(client net.Conn, reader io.Reader, target string) {
	defer client.Close()
	upstream, err := net.Dial("tcp", target)
	if err != nil {
		return
	}
	defer upstream.Close()
	finished := make(chan struct{})
	go func() { _, _ = io.Copy(client, upstream); close(finished) }()
	_, _ = io.Copy(upstream, reader)
	upstream.Close()
	<-finished
}

func imageConnectProxy(t *testing.T, target string, requests *atomic.Int32, stalled chan struct{}) string {
	t.Helper()
	var handlers sync.WaitGroup
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handlers.Add(1)
		defer handlers.Done()
		requests.Add(1)
		if r.Method != http.MethodConnect || r.Host != "10.20.30.40:443" {
			t.Errorf("CONNECT delegated target DNS: %s %s", r.Method, r.Host)
		}
		want := "Basic " + base64.StdEncoding.EncodeToString([]byte("proxy-user:proxy-fixture-key"))
		if r.Header.Get("Proxy-Authorization") != want || r.Header.Get("Authorization") != "" {
			t.Error("CONNECT mixed image-host and proxy credentials")
		}
		conn, buffered, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		if stalled != nil {
			defer conn.Close()
			close(stalled)
			_ = conn.SetReadDeadline(time.Now().Add(time.Second))
			if _, err := buffered.ReadByte(); err == nil {
				t.Error("canceled CONNECT remained open")
			} else if failure, ok := err.(net.Error); ok && failure.Timeout() {
				t.Error("canceled CONNECT waited for the server timeout instead of closing")
			}
			return
		}
		_, _ = buffered.WriteString("HTTP/1.1 200 Connection Established\r\n\r\n")
		_ = buffered.Flush()
		imageProxyPipe(conn, buffered, target)
	}))
	t.Cleanup(func() {
		server.Close()
		// Server.Close does not wait for hijacked connections.
		handlers.Wait()
	})
	parsed, _ := url.Parse(server.URL)
	parsed.User = url.UserPassword("proxy-user", "proxy-fixture-key")
	return parsed.String()
}

func imageSOCKSProxy(t *testing.T, target string, requests *atomic.Int32) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	t.Cleanup(func() { listener.Close(); <-done })
	go func() {
		defer close(done)
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(3 * time.Second))
		reader := bufio.NewReader(conn)
		header := make([]byte, 2)
		if _, err := io.ReadFull(reader, header); err != nil {
			return
		}
		methods := make([]byte, int(header[1]))
		_, _ = io.ReadFull(reader, methods)
		_, _ = conn.Write([]byte{5, 2})
		if _, err := io.ReadFull(reader, header); err != nil {
			return
		}
		user := make([]byte, int(header[1]))
		_, _ = io.ReadFull(reader, user)
		length, _ := reader.ReadByte()
		key := make([]byte, int(length))
		_, _ = io.ReadFull(reader, key)
		if string(user) != "proxy-user" || string(key) != "proxy-fixture-key" {
			t.Error("SOCKS credentials were not isolated")
		}
		_, _ = conn.Write([]byte{1, 0})
		request := make([]byte, 4)
		if _, err := io.ReadFull(reader, request); err != nil {
			return
		}
		var host string
		if request[3] == 1 {
			ip := make([]byte, 4)
			_, _ = io.ReadFull(reader, ip)
			host = net.IP(ip).String()
		} else if request[3] == 3 {
			n, _ := reader.ReadByte()
			name := make([]byte, int(n))
			_, _ = io.ReadFull(reader, name)
			host = string(name)
		}
		port := make([]byte, 2)
		_, _ = io.ReadFull(reader, port)
		requests.Add(1)
		if host != "10.20.30.40" || binary.BigEndian.Uint16(port) != 443 {
			t.Errorf("SOCKS delegated target DNS: %s:%d", host, binary.BigEndian.Uint16(port))
		}
		_, _ = conn.Write([]byte{5, 0, 0, 1, 127, 0, 0, 1, 0, 0})
		_ = conn.SetDeadline(time.Time{})
		imageProxyPipe(conn, reader, target)
	}()
	return "socks5://" + url.UserPassword("proxy-user", "proxy-fixture-key").String() + "@" + listener.Addr().String()
}

func TestImageHostProxyPinsPrivateTargetAndPreservesIdentity(t *testing.T) {
	for _, check := range []struct {
		name, mode            string
		probe, bypass, cancel bool
	}{
		{"connect-upload", "connect", false, false, false}, {"connect-head", "connect", true, false, false},
		{"socks-upload", "socks", false, false, false}, {"socks-head", "socks", true, false, false}, {"no-proxy-private", "connect", false, true, false}, {"connect-cancel", "connect", false, false, true},
	} {
		t.Run(check.name, func(t *testing.T) {
			imageProxyEnvironment(t)
			dnsCalls := imageProxyDNS(t)
			var targetCalls, proxyCalls, directCalls atomic.Int32
			target := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				targetCalls.Add(1)
				if r.Host != "images.fixture.invalid" || r.TLS.ServerName != "images.fixture.invalid" || r.Header.Get("Proxy-Authorization") != "" {
					t.Errorf("target identity/credentials changed: host=%s sni=%s", r.Host, r.TLS.ServerName)
				}
				if check.probe {
					if r.Method != http.MethodHead || !strings.HasPrefix(r.Header.Get("Authorization"), "AWS4-HMAC-SHA256") {
						t.Error("probe lost HEAD/signature")
					}
				} else {
					if r.Method != http.MethodPost || r.Header.Get("Authorization") != "Bearer image-fixture-key" {
						t.Error("upload lost method/credentials")
					}
				}
				_, _ = io.Copy(io.Discard, r.Body)
				_, _ = io.WriteString(w, "https://cdn.example/image.png")
			}))
			t.Cleanup(target.Close)
			var stalled chan struct{}
			if check.cancel {
				stalled = make(chan struct{})
			}
			proxyURL := imageConnectProxy(t, target.Listener.Addr().String(), &proxyCalls, stalled)
			if check.mode == "socks" {
				proxyURL = imageSOCKSProxy(t, target.Listener.Addr().String(), &proxyCalls)
			}
			t.Setenv("ALL_PROXY", proxyURL)
			if check.bypass {
				t.Setenv("NO_PROXY", "images.fixture.invalid")
			}
			proxyAddress := strings.Split(strings.TrimPrefix(strings.Split(proxyURL, "@")[1], "//"), "/")[0]
			previous := http.DefaultTransport
			base := previous.(*http.Transport).Clone()
			// Both endpoints and every permitted dial are local test fixtures.
			base.TLSClientConfig = &tls.Config{InsecureSkipVerify: true}
			base.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
				if address == "10.20.30.40:443" {
					directCalls.Add(1)
					address = target.Listener.Addr().String()
				} else if address != proxyAddress {
					return nil, fmt.Errorf("unexpected unpinned dial %s", address)
				}
				return (&net.Dialer{}).DialContext(ctx, network, address)
			}
			http.DefaultTransport = base
			t.Cleanup(func() { http.DefaultTransport = previous; base.CloseIdleConnections() })
			cfg := Config{Mode: ModeHTTP, HTTP: HTTPConfig{Endpoint: "https://images.fixture.invalid/upload", Headers: map[string]string{"Authorization": "Bearer image-fixture-key"}}}
			if check.cancel {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				go func() {
					select {
					case <-stalled:
						cancel()
					case <-ctx.Done():
					}
				}()
				if _, err := Upload(ctx, cfg, "photo.png", []byte("fixture"), "image/png"); !errors.Is(err, ErrCanceled) {
					t.Fatalf("canceled CONNECT upload: %v", err)
				}
				if targetCalls.Load() != 0 || proxyCalls.Load() != 1 || dnsCalls.Load() == 0 {
					t.Fatal("canceled tunnel reached the target or skipped local resolution")
				}
				return
			}
			if check.probe {
				cfg = DefaultConfig()
				cfg.Mode = ModeS3
				cfg.S3.Endpoint = "https://images.fixture.invalid"
				cfg.S3.Bucket = "fixture-bucket"
				cfg.S3.AccessKeyID = "fixture-id"
				cfg.S3.SecretAccessKey = "image-" + "fixture-key"
				cfg.S3.PathStyle = true
				if err := ProbeConnection(t.Context(), cfg); err != nil {
					t.Fatal(err)
				}
			} else if got, err := Upload(t.Context(), cfg, "photo.png", []byte("fixture"), "image/png"); err != nil || got != "https://cdn.example/image.png" {
				t.Fatalf("upload=%q err=%v", got, err)
			}
			if targetCalls.Load() != 1 || dnsCalls.Load() == 0 {
				t.Fatalf("target calls=%d local DNS=%d", targetCalls.Load(), dnsCalls.Load())
			}
			if check.bypass && (proxyCalls.Load() != 0 || directCalls.Load() != 1) || !check.bypass && proxyCalls.Load() != 1 {
				t.Fatalf("proxy=%d direct=%d bypass=%v", proxyCalls.Load(), directCalls.Load(), check.bypass)
			}
		})
	}
}

func TestImageHostLoopbackHTTPKeepsDirectBehavior(t *testing.T) {
	imageProxyEnvironment(t)
	t.Setenv("HTTP_PROXY", "http://127.0.0.1:1")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "https://cdn.example/local.png")
	}))
	t.Cleanup(server.Close)
	cfg := Config{Mode: ModeHTTP, HTTP: HTTPConfig{Endpoint: server.URL}}
	if got, err := Upload(t.Context(), cfg, "local.png", []byte("fixture"), "image/png"); err != nil || got != "https://cdn.example/local.png" {
		t.Fatalf("loopback upload=%q err=%v", got, err)
	}
}

func TestImageProxyCleanupJoinsConnection(t *testing.T) {
	for _, mode := range []string{"connect", "socks"} {
		t.Run(mode, func(t *testing.T) {
			imageProxyDNS(t)
			target := httptest.NewServer(http.NotFoundHandler())
			t.Cleanup(target.Close)
			var requests atomic.Int32
			var address string
			if mode == "connect" {
				address = imageConnectProxy(t, target.Listener.Addr().String(), &requests, nil)
			} else {
				address = imageSOCKSProxy(t, target.Listener.Addr().String(), &requests)
			}
			proxyURL, err := url.Parse(address)
			if err != nil {
				t.Fatal(err)
			}
			connection, err := sysproxy.DialProxy(t.Context(), proxyURL, "10.20.30.40:443", (&net.Dialer{}).DialContext)
			if err != nil {
				t.Fatal(err)
			}
			// Teardown must join the tunnel even when no request follows the handshake.
			connection.Close()
		})
	}
}
