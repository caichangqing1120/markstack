package imagehost

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestS3PresetsKeepAccountCredentialsAndRequireActualConfiguration(t *testing.T) {
	for _, preset := range []string{"aws", "r2", "oss", "cos", "minio"} {
		cfg, err := ApplyS3Preset(S3Config{AccessKeyID: "id", SecretAccessKey: "secret", Bucket: "account-bucket", PublicBaseURL: "https://old-cdn.example"}, preset)
		if err != nil || cfg.Endpoint == "" || cfg.Region == "" || cfg.AccessKeyID != "id" || cfg.SecretAccessKey != "secret" || cfg.Bucket != "account-bucket" || cfg.PublicBaseURL != "" {
			t.Fatalf("%s preset lost account data or retained an unrelated public URL: %+v %v", preset, cfg, err)
		}
	}
}

func TestS3ProbeIsSignedHeadAndNeverCreatesAnObject(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Mode = ModeS3
	cfg.S3.Endpoint, cfg.S3.Bucket, cfg.S3.AccessKeyID, cfg.S3.SecretAccessKey = "https://store.example", "bucket", "id", "secret"
	for _, pathStyle := range []bool{true, false} {
		cfg.S3.PathStyle = pathStyle
		sender := uploader{transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
			if request.Method != http.MethodHead || request.Body != nil || !strings.HasPrefix(request.Header.Get("Authorization"), "AWS4-HMAC-SHA256") || strings.Contains(request.URL.Path, "markstack-upload-test") {
				t.Fatalf("probe writes an object or lacks signature: %+v", request)
			}
			if pathStyle && request.URL.Path != "/bucket" || !pathStyle && request.URL.Host != "bucket.store.example" {
				t.Fatalf("wrong bucket address: %s", request.URL)
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("")), Header: http.Header{}}, nil
		})}
		if err := sender.probeConnection(t.Context(), cfg); err != nil {
			t.Fatal(err)
		}
	}
}
