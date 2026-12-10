package sysproxy

import (
	"bufio"
	"context"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestProxyCONNECTResponseHeadersRemainBounded(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	done := make(chan struct{})
	go func() {
		defer close(done)
		connection, err := listener.Accept()
		if err != nil {
			return
		}
		defer connection.Close()
		_ = connection.SetDeadline(time.Now().Add(2 * time.Second))
		if _, err := http.ReadRequest(bufio.NewReader(connection)); err != nil {
			return
		}
		_, _ = io.WriteString(connection, "HTTP/1.1 200 Connection Established\r\nX-Padding: "+strings.Repeat("a", 96<<10)+"\r\n\r\n")
	}()
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	proxyURL, _ := url.Parse("http://" + listener.Addr().String())
	connection, err := DialProxy(ctx, proxyURL, "10.20.30.40:443", (&net.Dialer{}).DialContext)
	if connection != nil {
		connection.Close()
	}
	if err == nil || ctx.Err() != nil {
		t.Fatalf("oversized CONNECT headers were accepted or waited for timeout: %v", err)
	}
	<-done
}
