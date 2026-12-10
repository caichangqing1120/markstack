package aiclient

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"time"

	"golang.org/x/net/proxy"
)

type proxyForwardDialer struct {
	dial func(context.Context, string, string) (net.Conn, error)
}

func (forward proxyForwardDialer) Dial(network, address string) (net.Conn, error) {
	return forward.dial(context.Background(), network, address)
}

func (forward proxyForwardDialer) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	return forward.dial(ctx, network, address)
}

func dialProxy(ctx context.Context, proxyURL *url.URL, target string, dial func(context.Context, string, string) (net.Conn, error)) (_ net.Conn, err error) {
	defer func() {
		if err != nil && proxyURL.User != nil {
			credential, _ := proxyURL.User.Password()
			encoded := base64.StdEncoding.EncodeToString([]byte(proxyURL.User.Username() + ":" + credential))
			err = safeAIError(ctx, err, []string{credential, proxyURL.User.String(), encoded})
		}
	}()
	port := proxyURL.Port()
	if port == "" {
		port = "80"
		if proxyURL.Scheme == "https" {
			port = "443"
		}
		if proxyURL.Scheme == "socks5" {
			port = "1080"
		}
	}
	address := net.JoinHostPort(proxyURL.Hostname(), port)
	if proxyURL.Scheme == "socks5" {
		var auth *proxy.Auth
		if proxyURL.User != nil {
			password, _ := proxyURL.User.Password()
			auth = &proxy.Auth{User: proxyURL.User.Username(), Password: password}
		}
		socks, err := proxy.SOCKS5("tcp", address, auth, proxyForwardDialer{dial: dial})
		if err != nil {
			return nil, err
		}
		return socks.(proxy.ContextDialer).DialContext(ctx, "tcp", target)
	}
	connection, err := dial(ctx, "tcp", address)
	if err != nil {
		return nil, err
	}
	ok := false
	defer func() {
		if !ok {
			connection.Close()
		}
	}()
	rawConnection := connection
	stop := context.AfterFunc(ctx, func() { rawConnection.Close() })
	defer stop()
	if deadline, exists := ctx.Deadline(); exists {
		connection.SetDeadline(deadline)
	}
	if proxyURL.Scheme == "https" {
		secured := tls.Client(connection, &tls.Config{ServerName: proxyURL.Hostname(), MinVersion: tls.VersionTLS12})
		if err := secured.HandshakeContext(ctx); err != nil {
			return nil, err
		}
		connection = secured
	}
	request := &http.Request{Method: http.MethodConnect, URL: &url.URL{Opaque: target}, Host: target, Header: make(http.Header)}
	if proxyURL.User != nil {
		password, _ := proxyURL.User.Password()
		value := base64.StdEncoding.EncodeToString([]byte(proxyURL.User.Username() + ":" + password))
		request.Header.Set("Proxy-Authorization", "Basic "+value)
	}
	if err := request.Write(connection); err != nil {
		return nil, err
	}
	reader := bufio.NewReader(io.LimitReader(connection, (64<<10)+1))
	response, err := http.ReadResponse(reader, request)
	if err != nil {
		return nil, fmt.Errorf("invalid proxy CONNECT response: %w", err)
	}
	if response.StatusCode == http.StatusProxyAuthRequired {
		return nil, errors.New("proxy authentication failed (HTTP 407)")
	}
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("proxy CONNECT failed (HTTP %d)", response.StatusCode)
	}
	connection.SetDeadline(time.Time{})
	ok = true
	return &proxyConnection{Conn: connection, reader: io.MultiReader(reader, connection)}, nil
}

type proxyConnection struct {
	net.Conn
	reader io.Reader
}

func (connection *proxyConnection) Read(data []byte) (int, error) {
	return connection.reader.Read(data)
}
