package aiclient

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestValidateEndpointURL(t *testing.T) {
	for _, raw := range []string{"", "file:///etc/hosts", "http://example.com", "https://user@example.com", "https://example.com?q=1&Access%54oken=wrong", "https://example.com?apiKEY=wrong", "https://example.com?client_secret=wrong", "https://example.com?bad=%XX"} {
		if _, _, err := ValidateEndpointURL(raw, true); err == nil {
			t.Errorf("accepted endpoint %q", raw)
		}
	}
	for _, raw := range []string{"http://localhost:8080", "http://127.0.0.1", "http://[::1]"} {
		if _, loopback, err := ValidateEndpointURL(raw, true); err != nil || !loopback {
			t.Errorf("loopback endpoint %q: %v", raw, err)
		}
		if _, _, err := ValidateEndpointURL(raw, false); err == nil {
			t.Errorf("accepted loopback HTTP without opt-in: %q", raw)
		}
	}
}

func TestGuardedDialChecksAllAnswersAndPinsIP(t *testing.T) {
	for _, address := range []string{"169.254.169.254", "10.0.0.1", "127.0.0.1", "::1", "100.64.0.1", "0.0.0.0", "::", "fe80::1", "fd00::1", "224.0.0.1"} {
		lookup := func(context.Context, string) ([]net.IPAddr, error) {
			return []net.IPAddr{{IP: net.ParseIP("1.1.1.1")}, {IP: net.ParseIP(address)}}, nil
		}
		never := func(context.Context, string, string) (net.Conn, error) {
			t.Fatalf("dialed with forbidden DNS answer %q", address)
			return nil, nil
		}
		if _, err := guardedDial(context.Background(), "tcp", "example.com:443", lookup, never); err == nil {
			t.Errorf("accepted IP %s", address)
		}
	}
	lookup := func(context.Context, string) ([]net.IPAddr, error) {
		return []net.IPAddr{{IP: net.ParseIP("8.8.8.8")}}, nil
	}
	wantErr := errors.New("dial attempted")
	dial := func(_ context.Context, _, address string) (net.Conn, error) {
		if address != "8.8.8.8:443" {
			t.Fatalf("did not pin IP: %s", address)
		}
		return nil, wantErr
	}
	if _, err := guardedDial(context.Background(), "tcp", "example.com:443", lookup, dial); !errors.Is(err, wantErr) {
		t.Fatalf("dial result: %v", err)
	}
	if _, err := guardedDial(context.Background(), "tcp", "localhost:443", lookup, dial); err == nil || errors.Is(err, wantErr) {
		t.Fatalf("loopback hostname resolved outside loopback: %v", err)
	}
}

func TestRedirectAndErrorRedaction(t *testing.T) {
	client, err := NewSafeHTTPClient(time.Second, "https://localhost:1234/start", true)
	if err != nil {
		t.Fatal(err)
	}
	initial, _ := http.NewRequest(http.MethodGet, "https://localhost:1234/start", nil)
	for _, raw := range []string{"https://example.com", "https://localhost:4321", "http://localhost:1234", "https://localhost:1234/?Token=sensitive"} {
		target, _ := url.Parse(raw)
		if err := client.CheckRedirect(&http.Request{URL: target}, []*http.Request{initial}); err == nil {
			t.Errorf("allowed redirect to %s", raw)
		}
	}
	next, _ := http.NewRequest(http.MethodGet, "https://localhost:1234/next", nil)
	if err := client.CheckRedirect(next, []*http.Request{initial, initial, initial}); err != nil {
		t.Fatal(err)
	}
	if err := client.CheckRedirect(next, []*http.Request{initial, initial, initial, initial}); err == nil {
		t.Fatal("allowed a fourth redirect")
	}
	message := RedactError(errors.New("request rejected private-key: Bearer first-secret\nX-API-Key: \"two words\"\n{\"x-api-key\":\"json-key\"}"), "private-key", "")
	for _, secret := range []string{"private-key", "first-secret", "two words", "json-key"} {
		if strings.Contains(message, secret) {
			t.Errorf("error leaked a credential: %q", message)
		}
	}
	if !strings.Contains(message, "request rejected") {
		t.Fatalf("lost safe context: %q", message)
	}
}

func TestGuardedDialBlocksThisNetworkAndNAT64(t *testing.T) {
	dial := func(context.Context, string, string) (net.Conn, error) {
		return nil, errors.New("dial should not run")
	}
	for _, rawIP := range []string{"0.1.2.3", "64:ff9b::169.254.169.254", "64:ff9b:1::10.0.0.1"} {
		ip := net.ParseIP(rawIP)
		lookup := func(context.Context, string) ([]net.IPAddr, error) {
			return []net.IPAddr{{IP: ip}}, nil
		}
		if _, err := guardedDial(context.Background(), "tcp", "example.com:443", lookup, dial); err == nil {
			t.Errorf("guardedDial allowed forbidden IP %s", rawIP)
		}
	}
}

func TestStreamingHTTPClientBoundsDNSAndMultiIPDialByDialTimeout(t *testing.T) {
	const budget = 50 * time.Millisecond

	// 1. Slow DNS lookup with clientTimeout == 0 must still time out within dialTimeout.
	slowLookupClient, err := newSafeHTTPClientWith(0, budget, "https://example.com/v1/chat", false,
		func(ctx context.Context, _ string) ([]net.IPAddr, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		},
		func(context.Context, string, string) (net.Conn, error) {
			t.Fatal("dial should not run after DNS timeout")
			return nil, nil
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	et := slowLookupClient.Transport.(*endpointTransport)
	t0 := time.Now()
	if _, err := et.Transport.DialContext(context.Background(), "tcp", "example.com:443"); err == nil {
		t.Fatal("expected DNS timeout error")
	}
	if elapsed := time.Since(t0); elapsed > 500*time.Millisecond {
		t.Fatalf("DNS lookup was not bounded by dialTimeout: took %v", elapsed)
	}

	// 2. Multiple blackholed public IPs must share a single dialTimeout budget rather than K * dialTimeout.
	multiIPClient, err := newSafeHTTPClientWith(0, budget, "https://example.com/v1/chat", false,
		func(context.Context, string) ([]net.IPAddr, error) {
			return []net.IPAddr{
				{IP: net.ParseIP("8.8.8.8")},
				{IP: net.ParseIP("8.8.4.4")},
				{IP: net.ParseIP("1.1.1.1")},
				{IP: net.ParseIP("1.0.0.1")},
			}, nil
		},
		func(ctx context.Context, _, _ string) (net.Conn, error) {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(35 * time.Millisecond):
				return nil, errors.New("simulated blackhole")
			}
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	etMulti := multiIPClient.Transport.(*endpointTransport)
	t1 := time.Now()
	if _, err := etMulti.Transport.DialContext(context.Background(), "tcp", "example.com:443"); err == nil {
		t.Fatal("expected multi-IP dial timeout error")
	}
	if elapsed := time.Since(t1); elapsed > 500*time.Millisecond {
		t.Fatalf("multi-IP dial multiplied dialTimeout: took %v", elapsed)
	}
}
