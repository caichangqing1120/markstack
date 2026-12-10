package imagehost

import (
	"context"
	"net"
	"net/http"
	"net/url"
	"time"

	"markstack/internal/sysproxy"
)

// ProbeConnection performs a signed HeadBucket. It creates no object and only
// proves that this endpoint accepts a read/access probe, not upload permission.
func ProbeConnection(ctx context.Context, cfg Config) error {
	return (uploader{}).probeConnection(ctx, cfg)
}

func (sender uploader) probeConnection(ctx context.Context, cfg Config) error {
	cfg = cfg.normalized()
	if cfg.Mode != ModeS3 {
		return configError("the read-only probe is available for S3 storage")
	}
	if err := cfg.Validate(); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, uploadTimeout)
	defer cancel()
	endpoint, _ := url.Parse(cfg.S3.Endpoint)
	if cfg.S3.PathStyle {
		appendS3Path(endpoint, cfg.S3.Bucket)
	} else {
		host := cfg.S3.Bucket + "." + endpoint.Hostname()
		if port := endpoint.Port(); port != "" {
			host = net.JoinHostPort(host, port)
		}
		endpoint.Host = host
		if endpoint.Path == "" {
			endpoint.Path = "/"
		}
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodHead, endpoint.String(), nil)
	if err != nil {
		return ErrConfig
	}
	request.Header.Set("Content-Type", "application/octet-stream")
	signS3(request, cfg.S3, sha256Hex(nil), time.Now())
	transport := sender.transport
	if transport == nil {
		owned := sysproxy.NewTransport()
		defer owned.CloseIdleConnections()
		transport = owned
	}
	client := http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := client.Do(request)
	if err != nil {
		return networkError(err)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return StatusError(response.StatusCode)
	}
	return nil
}
