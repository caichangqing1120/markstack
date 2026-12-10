package aiclient

import (
	"context"
	"encoding/base64"
	"net"
	"net/url"

	"markstack/internal/sysproxy"
)

func dialProxy(ctx context.Context, proxyURL *url.URL, target string, dial func(context.Context, string, string) (net.Conn, error)) (_ net.Conn, err error) {
	defer func() {
		if err != nil && proxyURL.User != nil {
			credential, _ := proxyURL.User.Password()
			encoded := base64.StdEncoding.EncodeToString([]byte(proxyURL.User.Username() + ":" + credential))
			err = safeAIError(ctx, err, []string{credential, proxyURL.User.String(), encoded})
		}
	}()
	return sysproxy.DialProxy(ctx, proxyURL, target, dial)
}
