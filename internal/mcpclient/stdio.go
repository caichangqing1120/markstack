package mcpclient

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"

	"markstack/internal/aiclient"
	"markstack/internal/childprocess"
)

const maxStderrBytes = 64 << 10

var errFrame = errors.New("invalid or oversized MCP stdio frame")

type stdioFrame struct {
	data   []byte
	framed bool
}

type stdioWrite struct {
	data []byte
	done chan error
}

type stdioClient struct {
	resourceClient
	ctx       context.Context
	cancel    context.CancelFunc
	cmd       *exec.Cmd
	terminate func()
	dir       string
	pipes     []*os.File
	exited    chan struct{}
	readDone  chan struct{}
	frames    chan stdioFrame
	writes    chan stdioWrite
	gate      chan struct{}
	workers   sync.WaitGroup
	closeOnce sync.Once
	framed    bool
	stderr    bytes.Buffer
	secrets   []string
}

func newStdio(ctx context.Context, cfg aiclient.MCPServerConfig) (*stdioClient, error) {
	timeout := requestTimeout(cfg.TimeoutSeconds)
	startup, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	for _, framed := range []bool{false, true} {
		if err := startup.Err(); err != nil {
			return nil, err
		}
		client, err := startStdio(cfg, framed)
		if err != nil {
			return nil, errors.New(aiclient.RedactError(err, cfg.Secrets()...))
		}
		attempt := startup
		stop := func() {}
		if !framed {
			attempt, stop = context.WithTimeout(startup, timeout/2)
		}
		err = client.initialize(attempt, nil)
		stop()
		if err == nil {
			return client, nil
		}
		client.Close()
		if framed {
			return nil, err
		}
	}
	return nil, errClosed
}

func stdioEnvironment() []string {
	environment := make([]string, 0, 7)
	for _, entry := range os.Environ() {
		name, _, _ := strings.Cut(entry, "=")
		if runtime.GOOS == "windows" {
			name = strings.ToUpper(name)
		}
		switch name {
		case "PATH", "SystemRoot", "SYSTEMROOT", "WINDIR", "LANG", "LC_ALL", "HOME", "USERPROFILE":
			if name != "SYSTEMROOT" || runtime.GOOS == "windows" {
				environment = append(environment, entry)
			}
		}
	}
	return environment
}

func startStdio(cfg aiclient.MCPServerConfig, framed bool) (*stdioClient, error) {
	if err := cfg.ValidateOverrides(); err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp("", "markstack-mcp-")
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	command := exec.CommandContext(ctx, cfg.Command, cfg.Args...)
	command.Dir = dir
	command.Env = stdioEnvironment()
	for name, value := range cfg.Env {
		command.Env = append(command.Env, name+"="+value)
	}
	client := &stdioClient{
		ctx: ctx, cancel: cancel, cmd: command, dir: dir,
		exited: make(chan struct{}), readDone: make(chan struct{}), frames: make(chan stdioFrame, 1),
		writes: make(chan stdioWrite), gate: make(chan struct{}, 1), framed: framed, secrets: cfg.Secrets(),
	}
	client.resourceClient = resourceClient{call: client.exchange, timeout: requestTimeout(cfg.TimeoutSeconds)}
	var children []*os.File
	defer func() {
		for _, file := range children {
			file.Close()
		}
		if err != nil {
			cancel()
			for _, file := range client.pipes {
				file.Close()
			}
			os.RemoveAll(dir)
		}
	}()
	pipe := func(childReads bool) (*os.File, *os.File, error) {
		read, write, err := os.Pipe()
		if err != nil {
			return nil, nil, err
		}
		parent, child := read, write
		if childReads {
			parent, child = write, read
		}
		client.pipes = append(client.pipes, parent)
		children = append(children, child)
		return parent, child, nil
	}
	stdin, childIn, err := pipe(true)
	if err != nil {
		return nil, err
	}
	stdout, childOut, err := pipe(false)
	if err != nil {
		return nil, err
	}
	stderr, childErr, err := pipe(false)
	if err != nil {
		return nil, err
	}
	command.Stdin, command.Stdout, command.Stderr = childIn, childOut, childErr
	client.terminate, err = childprocess.Start(command)
	if err != nil {
		return nil, err
	}
	client.workers.Go(func() { client.readOutput(stdout) })
	client.workers.Go(func() { client.writeInput(stdin) })
	client.workers.Go(func() {
		io.CopyN(&client.stderr, stderr, maxStderrBytes)
		io.Copy(io.Discard, stderr)
	})
	go func() {
		command.Wait()
		close(client.exited)
		client.Close()
	}()
	return client, nil
}

func (client *stdioClient) Close() error {
	client.closeOnce.Do(func() {
		client.cancel()
		client.terminate()
		client.cmd.Process.Kill()
		for _, file := range client.pipes {
			file.Close()
		}
		<-client.exited
		client.workers.Wait()
		os.RemoveAll(client.dir)
	})
	return nil
}

func (client *stdioClient) alive() bool { return client.ctx.Err() == nil }

func (client *stdioClient) exchange(ctx context.Context, request rpcRequest) (_ json.RawMessage, err error) {
	defer func() {
		if err != nil {
			message := aiclient.RedactError(err, client.secrets...)
			if message != err.Error() {
				err = errors.New(message)
			}
		}
	}()
	select {
	case client.gate <- struct{}{}:
		defer func() { <-client.gate }()
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-client.ctx.Done():
		return nil, errClosed
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	done := ctx.Done()
	defer func() {
		if ctx.Err() != nil {
			client.Close()
			err = ctx.Err()
		}
	}()
	data, err := json.Marshal(request)
	if err != nil || len(data) > maxFrameBytes {
		return nil, errFrame
	}
	if client.framed {
		data = append(fmt.Appendf(nil, "Content-Length: %d\r\n\r\n", len(data)), data...)
	} else {
		data = append(data, '\n')
	}
	write := stdioWrite{data: data, done: make(chan error, 1)}
	select {
	case client.writes <- write:
	case <-done:
		return nil, ctx.Err()
	case <-client.ctx.Done():
		return nil, errClosed
	}
	select {
	case err := <-write.done:
		if err != nil {
			client.Close()
			return nil, err
		}
	case <-done:
		return nil, ctx.Err()
	case <-client.ctx.Done():
		return nil, errClosed
	}
	if request.ID == 0 {
		return nil, nil
	}
	for {
		select {
		case frame := <-client.frames:
			var envelope struct {
				Method string
				ID     json.RawMessage
			}
			if json.Unmarshal(frame.data, &envelope) == nil && envelope.Method != "" && len(envelope.ID) == 0 {
				continue
			}
			client.framed = frame.framed
			return responseResult(frame.data, request.ID)
		case <-client.readDone:
			client.Close()
			return nil, errors.New("external MCP stdio ended without a response")
		case <-done:
			return nil, ctx.Err()
		case <-client.ctx.Done():
			return nil, errClosed
		}
	}
}

func (client *stdioClient) writeInput(output io.Writer) {
	for {
		select {
		case request := <-client.writes:
			_, err := output.Write(request.data)
			request.done <- err
		case <-client.ctx.Done():
			return
		}
	}
}

func (client *stdioClient) readOutput(input io.Reader) {
	defer close(client.readDone)
	reader := bufio.NewReader(input)
	for {
		data, framed, err := readFrame(reader)
		if err != nil {
			return
		}
		if len(bytes.TrimSpace(data)) == 0 {
			continue
		}
		select {
		case client.frames <- stdioFrame{data: data, framed: framed}:
		case <-client.ctx.Done():
			return
		}
	}
}

func readFrame(reader *bufio.Reader) ([]byte, bool, error) {
	line, err := readLine(reader, maxFrameBytes+2)
	if err != nil {
		return nil, false, err
	}
	if isStdioHeaderLine(line) {
		size, hasLength, err := readStdioHeaders(reader, line)
		if err != nil || !hasLength {
			return nil, true, errFrame
		}
		frame := make([]byte, size)
		_, err = io.ReadFull(reader, frame)
		return frame, true, err
	}
	line = bytes.TrimSuffix(bytes.TrimSuffix(line, []byte("\n")), []byte("\r"))
	if len(line) > maxFrameBytes {
		return nil, false, errFrame
	}
	return line, false, nil
}

func isStdioHeaderLine(line []byte) bool {
	return len(line) <= 1024 && bytes.HasSuffix(line, []byte("\r\n")) &&
		(hasStdioHeaderPrefix(line, "Content-Length:") || hasStdioHeaderPrefix(line, "Content-Type:"))
}

func hasStdioHeaderPrefix(line []byte, prefix string) bool {
	return len(line) >= len(prefix) && bytes.EqualFold(line[:len(prefix)], []byte(prefix))
}

func readStdioHeaders(reader *bufio.Reader, first []byte) (uint64, bool, error) {
	var size uint64
	var hasLength bool
	line := first
	for count := 0; count < 16; count++ {
		if len(line) > 1024 || !bytes.HasSuffix(line, []byte("\r\n")) {
			return 0, false, errFrame
		}
		if hasStdioHeaderPrefix(line, "Content-Length:") {
			if hasLength {
				return 0, false, errFrame
			}
			parsed, err := strconv.ParseUint(string(bytes.TrimSpace(line[len("Content-Length:"):])), 10, 32)
			if err != nil || parsed > maxFrameBytes {
				return 0, false, errFrame
			}
			size, hasLength = parsed, true
		} else if !bytes.Contains(line, []byte(":")) {
			return 0, false, errFrame
		}
		next, err := readLine(reader, 1024)
		if err != nil {
			return 0, false, errFrame
		}
		if bytes.Equal(next, []byte("\r\n")) {
			return size, hasLength, nil
		}
		line = next
	}
	return 0, false, errFrame
}

func readLine(reader *bufio.Reader, limit int) ([]byte, error) {
	var line []byte
	for {
		part, err := reader.ReadSlice('\n')
		if len(part)+len(line) > limit {
			return nil, errFrame
		}
		line = append(line, part...)
		if err == io.EOF && len(line) != 0 {
			return line, nil
		}
		if err != bufio.ErrBufferFull {
			return line, err
		}
	}
}
