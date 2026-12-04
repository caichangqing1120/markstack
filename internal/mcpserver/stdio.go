package mcpserver

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const maxFrameBytes = 4 << 20

var errStdioFrame = errors.New("invalid or oversized MCP stdio frame")

func RunStdioBridge(ctx context.Context, stdin io.Reader, stdout, stderr io.Writer, runtimePath string) error {
	transport := &http.Transport{DialContext: (&net.Dialer{Timeout: time.Second}).DialContext}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 60 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	if closer, ok := stdin.(io.ReadCloser); ok {
		stop := context.AfterFunc(ctx, func() { closer.Close() })
		defer stop()
	}
	reader := bufio.NewReader(stdin)
	writer := bufio.NewWriter(stdout)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		frame, framed, err := readFrame(reader)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			fmt.Fprintln(stderr, errStdioFrame)
			return errStdioFrame
		}
		if !framed && len(bytes.TrimSpace(frame)) == 0 {
			continue
		}
		response := bridgeRequest(ctx, client, runtimePath, frame)
		if len(response) == 0 {
			continue
		}
		if err := writeFrame(writer, response, framed); err != nil {
			return err
		}
		if flusher, ok := stdout.(interface{ Flush() error }); ok {
			if err := flusher.Flush(); err != nil {
				return err
			}
		}
	}
}

func readFrame(reader *bufio.Reader) ([]byte, bool, error) {
	line, err := readFrameLine(reader, maxFrameBytes+2)
	if err != nil {
		return nil, false, err
	}
	if !isFrameHeaderLine(line) {
		line = bytes.TrimSuffix(line, []byte("\n"))
		line = bytes.TrimSuffix(line, []byte("\r"))
		if len(line) > maxFrameBytes {
			return nil, false, errStdioFrame
		}
		return line, false, nil
	}
	size, hasLength, err := parseFrameHeaders(reader, line)
	if err != nil || !hasLength {
		return nil, true, errStdioFrame
	}
	frame := make([]byte, int(size))
	if _, err := io.ReadFull(reader, frame); err != nil {
		return nil, true, errStdioFrame
	}
	return frame, true, nil
}

func isFrameHeaderLine(line []byte) bool {
	return len(line) <= 1024 && bytes.HasSuffix(line, []byte("\r\n")) &&
		(hasHeaderPrefix(line, "Content-Length:") || hasHeaderPrefix(line, "Content-Type:"))
}

func hasHeaderPrefix(line []byte, prefix string) bool {
	return len(line) >= len(prefix) && bytes.EqualFold(line[:len(prefix)], []byte(prefix))
}

func parseFrameHeaders(reader *bufio.Reader, first []byte) (uint64, bool, error) {
	var size uint64
	var hasLength bool
	line := first
	for count := 0; count < 16; count++ {
		if len(line) > 1024 || !bytes.HasSuffix(line, []byte("\r\n")) {
			return 0, false, errStdioFrame
		}
		if hasHeaderPrefix(line, "Content-Length:") {
			if hasLength {
				return 0, false, errStdioFrame
			}
			parsed, err := strconv.ParseUint(strings.TrimSpace(string(line[len("Content-Length:"):])), 10, 32)
			if err != nil || parsed > maxFrameBytes {
				return 0, false, errStdioFrame
			}
			size, hasLength = parsed, true
		} else if !bytes.Contains(line, []byte(":")) {
			return 0, false, errStdioFrame
		}
		next, err := readFrameLine(reader, 1024)
		if err != nil {
			return 0, false, errStdioFrame
		}
		if bytes.Equal(next, []byte("\r\n")) {
			return size, hasLength, nil
		}
		line = next
	}
	return 0, false, errStdioFrame
}

func readFrameLine(reader *bufio.Reader, limit int) ([]byte, error) {
	var line []byte
	for {
		part, err := reader.ReadSlice('\n')
		if len(line)+len(part) > limit {
			return nil, errStdioFrame
		}
		line = append(line, part...)
		switch err {
		case bufio.ErrBufferFull:
			continue
		case io.EOF:
			if len(line) != 0 {
				return line, nil
			}
		}
		return line, err
	}
}

func bridgeRequest(ctx context.Context, client *http.Client, path string, data []byte) []byte {
	rpcRequest, rpcErr := parseRequest(data)
	if rpcErr != nil {
		return bridgeError(nil, rpcErr)
	}
	failed := func(code int) []byte {
		if len(rpcRequest.ID) == 0 {
			return nil
		}
		return bridgeError(rpcRequest.ID, NewError(code))
	}
	record, err := readRuntime(path)
	if err != nil || !processAlive(record.PID) {
		return failed(CodeUnreachable)
	}
	endpoint := "http://127.0.0.1:" + strconv.Itoa(record.Port) + "/mcp"
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(data))
	if err != nil {
		return failed(CodeInternalError)
	}
	request.Header.Set("Authorization", "Bearer "+record.Token)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json")
	response, err := client.Do(request)
	if err != nil {
		return failed(CodeUnreachable)
	}
	defer response.Body.Close()
	switch response.StatusCode {
	case http.StatusAccepted:
		return nil
	case http.StatusUnauthorized:
		return failed(CodeUnreachable)
	case http.StatusOK:
		body, err := io.ReadAll(io.LimitReader(response.Body, maxFrameBytes+1))
		if err != nil || len(body) > maxFrameBytes || !json.Valid(body) {
			return failed(CodeInternalError)
		}
		if len(rpcRequest.ID) == 0 {
			return nil
		}
		return bytes.TrimSpace(body)
	default:
		return failed(CodeInternalError)
	}
}

func bridgeError(id json.RawMessage, failure *RPCError) []byte {
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	encoder.Encode(Response{JSONRPC: "2.0", ID: id, Error: failure})
	return bytes.TrimSpace(out.Bytes())
}

func writeFrame(writer *bufio.Writer, data []byte, framed bool) error {
	if framed {
		if _, err := fmt.Fprintf(writer, "Content-Length: %d\r\n\r\n", len(data)); err != nil {
			return err
		}
	}
	if _, err := writer.Write(data); err != nil {
		return err
	}
	if !framed {
		if err := writer.WriteByte('\n'); err != nil {
			return err
		}
	}
	return writer.Flush()
}
