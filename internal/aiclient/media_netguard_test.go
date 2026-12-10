package aiclient

import (
	"net/http"
	"testing"
	"time"
)

func TestSafeMediaClientKeepsSignedQueriesAndDeniesPrivateTargets(t *testing.T) {
	for _, raw := range []string{
		"https://images.example.com/photo.webp?token=signed-image&key=asset-key",
		"https://images.example.com:8443/photo.svg?X-Amz-Signature=abc123",
	} {
		parsed, err := ValidateMediaURL(raw)
		if err != nil || parsed.String() != raw {
			t.Fatalf("valid signed image URL changed: %v, %v", parsed, err)
		}
		if _, err := NewSafeMediaHTTPClient(time.Second, raw); err != nil {
			t.Fatal(err)
		}
	}
	for _, raw := range []string{
		"http://images.example.com/photo.png", "https://user:password@images.example.com/photo.png",
		"https://localhost/photo.png", "https://localhost./photo.png", "https://127.0.0.1/photo.png",
		"https://10.0.0.1/photo.png", "https://[::1]/photo.png", "https://[fc00::1]/photo.png",
		"https://100.64.0.1/photo.png", "https://169.254.169.254/latest/meta-data/", "file:///tmp/image.png",
	} {
		if _, err := ValidateMediaURL(raw); err == nil {
			t.Errorf("accepted unsafe remote image URL %s", raw)
		}
	}
	if _, _, err := ValidateEndpointURL("https://api.example.com?key=secret", false); err == nil {
		t.Fatal("media URL policy relaxed the existing AI credential-query contract")
	}
	client, err := NewSafeMediaHTTPClient(time.Second, "https://images.example.com/photo.png?token=signed")
	if err != nil {
		t.Fatal(err)
	}
	request, err := http.NewRequest(http.MethodGet, "https://other.example.com/photo.png", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.Transport.RoundTrip(request); err == nil {
		t.Fatal("a media hop changed host without constructing a newly validated client")
	}
}
