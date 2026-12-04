package mcpclient

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"mime"
	"net/http"

	"markstack/internal/aiclient"
)

type httpClient struct {
	resourceClient
	http     *http.Client
	ctx      context.Context
	cancel   context.CancelFunc
	endpoint string
	token    string
	headers  map[string]string
	secrets  []string
	session  string
	protocol string
}

func newHTTP(ctx context.Context, cfg aiclient.MCPServerConfig) (*httpClient, error) {
	if err := cfg.ValidateOverrides(); err != nil {
		return nil, err
	}
	endpoint, _, err := aiclient.ValidateEndpointURL(cfg.URL, true)
	if err != nil {
		return nil, errors.New(aiclient.RedactError(err, cfg.Secrets()...))
	}
	timeout := requestTimeout(cfg.TimeoutSeconds)
	transport, err := aiclient.NewSafeHTTPClient(timeout, endpoint.String(), true)
	if err != nil {
		return nil, errors.New(aiclient.RedactError(err, cfg.Secrets()...))
	}
	check := transport.CheckRedirect
	transport.CheckRedirect = func(request *http.Request, previous []*http.Request) error {
		if err := check(request, previous); err != nil {
			return err
		}
		if request.Method != http.MethodPost {
			return errors.New("MCP redirect must preserve POST")
		}
		if len(cfg.Headers) != 0 && (request.URL.Host != endpoint.Host || request.URL.Scheme != endpoint.Scheme) {
			return errors.New("external MCP custom headers cannot cross origins")
		}
		return nil
	}
	lifetime, cancel := context.WithCancel(context.Background())
	client := &httpClient{http: transport, ctx: lifetime, cancel: cancel, endpoint: endpoint.String(), token: cfg.BearerToken,
		headers: maps.Clone(cfg.Headers), secrets: cfg.Secrets()}
	client.resourceClient = resourceClient{call: client.exchange, timeout: timeout}
	if err := client.initialize(ctx, func(version string) { client.protocol = version }); err != nil {
		client.Close()
		return nil, err
	}
	return client, nil
}

func (client *httpClient) Close() error {
	client.cancel()
	client.http.CloseIdleConnections()
	return nil
}

func (client *httpClient) alive() bool { return client.ctx.Err() == nil }

func (client *httpClient) exchange(ctx context.Context, rpc rpcRequest) (_ json.RawMessage, err error) {
	defer func() {
		if err != nil {
			message := aiclient.RedactError(err, client.secrets...)
			if message != err.Error() {
				err = errors.New(message)
			}
		}
	}()
	if !client.alive() {
		return nil, errClosed
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(client.ctx, cancel)
	defer stop()
	data, err := json.Marshal(rpc)
	if err != nil {
		return nil, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, client.endpoint, bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json, text/event-stream")
	for name, value := range client.headers {
		request.Header.Set(name, value)
	}
	if client.token != "" {
		request.Header.Set("Authorization", "Bearer "+client.token)
	}
	if client.session != "" {
		request.Header.Set("Mcp-Session-Id", client.session)
	}
	if client.protocol != "" {
		request.Header.Set("MCP-Protocol-Version", client.protocol)
	}
	response, err := client.http.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if rpc.ID == 0 && (response.StatusCode == http.StatusAccepted || response.StatusCode == http.StatusNoContent || response.StatusCode == http.StatusOK) {
		return nil, nil
	}
	if response.StatusCode != http.StatusOK {
		if response.StatusCode == http.StatusNotFound && client.session != "" {
			client.Close()
		}
		return nil, fmt.Errorf("external MCP endpoint returned HTTP %d", response.StatusCode)
	}
	if rpc.Method == "initialize" {
		client.session = response.Header.Get("Mcp-Session-Id")
	}
	media, _, _ := mime.ParseMediaType(response.Header.Get("Content-Type"))
	if media == "text/event-stream" {
		return readHTTPEvent(response.Body, rpc.ID)
	}
	data, err = io.ReadAll(io.LimitReader(response.Body, maxFrameBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxFrameBytes {
		return nil, errors.New("external MCP response exceeds 4 MiB")
	}
	return responseResult(data, rpc.ID)
}

func readHTTPEvent(body io.Reader, id uint64) (json.RawMessage, error) {
	scanner := bufio.NewScanner(io.LimitReader(body, maxFrameBytes+1))
	scanner.Buffer(make([]byte, 64<<10), maxFrameBytes+1)
	var data bytes.Buffer
	for scanner.Scan() {
		line := scanner.Bytes()
		if bytes.HasPrefix(line, []byte("data:")) {
			data.Write(bytes.TrimSpace(line[len("data:"):]))
			data.WriteByte('\n')
		}
		if len(line) != 0 || data.Len() == 0 {
			continue
		}
		var envelope rpcResponse
		if json.Unmarshal(data.Bytes(), &envelope) == nil && envelope.ID == id {
			return responseResult(data.Bytes(), id)
		}
		data.Reset()
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	if data.Len() != 0 {
		var envelope rpcResponse
		if json.Unmarshal(data.Bytes(), &envelope) == nil && envelope.ID == id {
			return responseResult(data.Bytes(), id)
		}
	}
	return nil, errors.New("external MCP event stream ended without a response")
}
