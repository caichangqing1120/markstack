package aiclient

import (
	"bufio"
	"context"
	"encoding/base64"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestProxyConnectPinsTargetAndIsolatesCredentials(t *testing.T) {
	for _, name := range []string{"HTTP_PROXY", "http_proxy", "HTTPS_PROXY", "https_proxy", "ALL_PROXY", "all_proxy", "NO_PROXY", "no_proxy"} {
		t.Setenv(name, "")
	}
	target := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS.ServerName != "target.example" || r.Host != "target.example" {
			t.Errorf("target identity changed: SNI=%q Host=%q", r.TLS.ServerName, r.Host)
		}
		if r.Header.Get("Authorization") != "Bearer endpoint-fixture-token" || r.Header.Get("Proxy-Authorization") != "" {
			t.Error("proxy and target credentials were mixed")
		}
		io.WriteString(w, "target-response")
	}))
	defer target.Close()
	var connects atomic.Int32
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		connects.Add(1)
		if r.Method != http.MethodConnect || r.Host != "8.8.8.8:443" {
			t.Errorf("proxy target was not the validated IP: %s %s", r.Method, r.Host)
		}
		wantAuth := "Basic " + base64.StdEncoding.EncodeToString([]byte("proxy-user:proxy-fixture-token"))
		if r.Header.Get("Proxy-Authorization") != wantAuth || r.Header.Get("Authorization") != "" {
			t.Error("CONNECT leaked or omitted credentials")
		}
		connection, buffered, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		defer connection.Close()
		upstream, err := net.Dial("tcp", target.Listener.Addr().String())
		if err != nil {
			t.Error(err)
			return
		}
		defer upstream.Close()
		buffered.WriteString("HTTP/1.1 200 Connection Established\r\n\r\n")
		buffered.Flush()
		go io.Copy(connection, upstream)
		io.Copy(upstream, buffered)
	}))
	defer proxy.Close()
	proxyURL, _ := url.Parse(proxy.URL)
	proxyURL.User = url.UserPassword("proxy-user", "proxy-fixture-token")
	t.Setenv("HTTPS_PROXY", proxyURL.String())
	client, err := newSafeHTTPClientWith(time.Second, 0, "https://target.example/file", false,
		func(context.Context, string) ([]net.IPAddr, error) {
			return []net.IPAddr{{IP: net.ParseIP("8.8.8.8")}}, nil
		},
		func(ctx context.Context, network, address string) (net.Conn, error) {
			if address != proxy.Listener.Addr().String() {
				return nil, errors.New("request bypassed fixture proxy")
			}
			return (&net.Dialer{}).DialContext(ctx, network, address)
		})
	if err != nil {
		t.Fatal(err)
	}
	defer client.CloseIdleConnections()
	// The fixture certificate does not cover target.example; all traffic is confined to the two local servers.
	client.Transport.(*endpointTransport).TLSClientConfig.InsecureSkipVerify = true
	request, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, "https://target.example/file", nil)
	request.Header.Set("Authorization", "Bearer endpoint-fixture-token")
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil || string(body) != "target-response" || connects.Load() != 1 {
		t.Fatalf("proxied response=%q connects=%d err=%v", body, connects.Load(), err)
	}
}

func TestProxyNeverReceivesForbiddenDNSAnswers(t *testing.T) {
	for _, name := range []string{"HTTP_PROXY", "http_proxy", "HTTPS_PROXY", "https_proxy", "ALL_PROXY", "all_proxy", "NO_PROXY", "no_proxy"} {
		t.Setenv(name, "")
	}
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:7890")
	client, err := newSafeHTTPClientWith(time.Second, 0, "https://target.example/file", false,
		func(context.Context, string) ([]net.IPAddr, error) {
			return []net.IPAddr{{IP: net.ParseIP("8.8.8.8")}, {IP: net.ParseIP("10.0.0.1")}}, nil
		},
		func(context.Context, string, string) (net.Conn, error) {
			t.Error("proxy was contacted before validating all target DNS answers")
			return nil, errors.New("forbidden dial")
		})
	if err != nil {
		t.Fatal(err)
	}
	defer client.CloseIdleConnections()
	if _, err := client.Get("https://target.example/file"); err == nil || !strings.Contains(err.Error(), "forbidden") {
		t.Fatalf("mixed public/private DNS accepted: %v", err)
	}
}

func TestProxySocks5AuthenticatesAndUsesValidatedAddress(t *testing.T) {
	for _, name := range []string{"HTTP_PROXY", "http_proxy", "HTTPS_PROXY", "https_proxy", "ALL_PROXY", "all_proxy", "NO_PROXY", "no_proxy"} {
		t.Setenv(name, "")
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	done := make(chan error, 1)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			done <- err
			return
		}
		defer conn.Close()
		conn.SetDeadline(time.Now().Add(2 * time.Second))
		reader := bufio.NewReader(conn)
		header := make([]byte, 2)
		if _, err := io.ReadFull(reader, header); err != nil {
			done <- err
			return
		}
		methods := make([]byte, int(header[1]))
		if _, err := io.ReadFull(reader, methods); err != nil {
			done <- err
			return
		}
		conn.Write([]byte{5, 2})
		if _, err := io.ReadFull(reader, header); err != nil {
			done <- err
			return
		}
		username := make([]byte, int(header[1]))
		io.ReadFull(reader, username)
		length, _ := reader.ReadByte()
		password := make([]byte, int(length))
		io.ReadFull(reader, password)
		if string(username) != "proxy-user" || string(password) != "proxy-fixture-token" {
			done <- errors.New("SOCKS authentication did not use configured credentials")
			return
		}
		conn.Write([]byte{1, 0})
		request := make([]byte, 10)
		if _, err := io.ReadFull(reader, request); err != nil {
			done <- err
			return
		}
		if string(request) != string([]byte{5, 1, 0, 1, 8, 8, 8, 8, 1, 187}) {
			done <- errors.New("SOCKS delegated target DNS instead of passing the validated IPv4 address")
			return
		}
		conn.Write([]byte{5, 0, 0, 1, 127, 0, 0, 1, 0, 0})
		done <- nil
	}()
	t.Setenv("ALL_PROXY", "socks5://proxy-user:proxy-fixture-token@"+listener.Addr().String())
	client, err := newSafeHTTPClientWith(time.Second, 0, "https://target.example/file", false,
		func(context.Context, string) ([]net.IPAddr, error) {
			return []net.IPAddr{{IP: net.ParseIP("8.8.8.8")}}, nil
		},
		func(ctx context.Context, network, address string) (net.Conn, error) {
			if address != listener.Addr().String() {
				return nil, errors.New("request bypassed fixture SOCKS proxy")
			}
			return (&net.Dialer{}).DialContext(ctx, network, address)
		})
	if err != nil {
		t.Fatal(err)
	}
	defer client.CloseIdleConnections()
	connection, err := client.Transport.(*endpointTransport).DialContext(t.Context(), "tcp", "target.example:443")
	if err != nil {
		t.Fatal(err)
	}
	connection.Close()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestProxyMalformedReplyCannotEchoProxyCredentials(t *testing.T) {
	for _, name := range []string{"HTTP_PROXY", "http_proxy", "HTTPS_PROXY", "https_proxy", "ALL_PROXY", "all_proxy", "NO_PROXY", "no_proxy"} {
		t.Setenv(name, "")
	}
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		connection, buffered, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		defer connection.Close()
		buffered.WriteString("BAD_REPLY proxy-fixture-token\r\n\r\n")
		buffered.Flush()
	}))
	defer proxy.Close()
	proxyURL, _ := url.Parse(proxy.URL)
	proxyURL.User = url.UserPassword("proxy-user", "proxy-fixture-token")
	t.Setenv("HTTPS_PROXY", proxyURL.String())
	client, err := newSafeHTTPClientWith(time.Second, 0, "https://target.example/file", false,
		func(context.Context, string) ([]net.IPAddr, error) {
			return []net.IPAddr{{IP: net.ParseIP("8.8.8.8")}}, nil
		},
		func(ctx context.Context, network, address string) (net.Conn, error) {
			if address != proxy.Listener.Addr().String() {
				return nil, errors.New("request bypassed fixture proxy")
			}
			return (&net.Dialer{}).DialContext(ctx, network, address)
		})
	if err != nil {
		t.Fatal(err)
	}
	defer client.CloseIdleConnections()
	if _, err := client.Get("https://target.example/file"); err == nil || strings.Contains(err.Error(), "proxy-fixture-token") {
		t.Fatalf("proxy credential echoed through a malformed response: %v", err)
	}
}
