package aiclient

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"markstack/internal/childprocess"
)

type cliRun struct {
	cfg        Config
	executable cliExecutable
	root       string
	work       string
	isolation  map[string]string
	secrets    []string
	settings   string
	mcp        string
	qoderScope string
	openV2     bool
	codexMCP   string
}

type boundedCLIOutput struct {
	bytes.Buffer
	limit    int
	exceeded bool
}

func (output *boundedCLIOutput) Write(data []byte) (int, error) {
	remaining := max(0, output.limit-output.Len())
	output.exceeded = output.exceeded || len(data) > remaining
	output.Buffer.Write(data[:min(len(data), remaining)])
	return len(data), nil
}

func (output *boundedCLIOutput) ReadFrom(reader io.Reader) (int64, error) {
	return io.Copy(struct{ io.Writer }{output}, reader)
}

func waitCLI(ctx context.Context, command *exec.Cmd) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	command.WaitDelay = 2 * time.Second
	terminate, err := childprocess.Start(command)
	if err != nil {
		return err
	}
	kill := sync.OnceFunc(terminate)
	stop := context.AfterFunc(ctx, kill)
	defer stop()
	defer kill()
	err = command.Wait()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}

func (run *cliRun) command(args []string) *exec.Cmd {
	argv := append(append([]string(nil), run.executable.prefix...), args...)
	command := exec.Command(run.executable.path, argv...)
	command.Dir = run.work
	command.Env = cliEnvironment(run.cfg.CLIEnv, run.isolation)
	return command
}

func (run *cliRun) capture(ctx context.Context, args []string) ([]byte, error) {
	return run.captureLimited(ctx, 8*time.Second, 1<<20, args)
}

func (run *cliRun) captureLimited(ctx context.Context, timeout time.Duration, limit int, args []string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	command := run.command(args)
	output := boundedCLIOutput{limit: limit}
	stderr := boundedCLIOutput{limit: 64 << 10}
	command.Stdout, command.Stderr = &output, &stderr
	err := waitCLI(ctx, command)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if output.exceeded {
		return nil, errCLIIncompatible
	}
	if err != nil {
		diagnostic := output.String() + "\n" + stderr.String()
		return []byte(diagnostic), classifyCLIError(diagnostic)
	}
	if len(bytes.TrimSpace(output.Bytes())) == 0 && stderr.Len() != 0 {
		return stderr.Bytes(), nil
	}
	return output.Bytes(), nil
}

func classifyCLIError(message string) error {
	message = strings.ToLower(message)
	for _, marker := range []string{"not logged in", "login required", "login_required", "please log in", "not authenticated", "authentication required", "run /login", "missing api key", "no api key", "unauthorized", "invalid api key"} {
		if strings.Contains(message, marker) {
			return errCLILogin
		}
	}
	return errCLIIncompatible
}

func setupCLIRun(ctx context.Context, cfg Config) (*cliRun, func(), error) {
	if os.Getenv("VIVA_HEADLESS") == "1" && os.Getenv("MARKSTACK_AI_CONFIG_PATH") == "" && os.Getenv("MARKSTACK_MCP_RUNTIME_PATH") == "" {
		return nil, nil, errCLIIncompatible
	}
	executable, err := resolveCLI(cfg.Provider, cfg.CLIPath)
	if err != nil {
		return nil, nil, err
	}
	root, err := os.MkdirTemp("", "markstack-ai-")
	if err != nil {
		return nil, nil, errCLIIncompatible
	}
	cleanup := func() { _ = os.RemoveAll(root) }
	run := &cliRun{cfg: cfg, executable: executable, root: root, work: filepath.Join(root, "work")}
	if err := os.Mkdir(run.work, 0700); err != nil {
		cleanup()
		return nil, nil, errCLIIncompatible
	}
	if err := run.prepare(ctx); err != nil {
		cleanup()
		return nil, nil, safeAIError(ctx, err, append(cfg.Secrets(), run.secrets...))
	}
	if err := run.probe(ctx); err != nil {
		cleanup()
		return nil, nil, safeAIError(ctx, err, append(cfg.Secrets(), run.secrets...))
	}
	return run, cleanup, nil
}

func runCLI(ctx context.Context, cfg Config, req ChatRequest, onDelta func(string), test bool) (err error) {
	ctx, cancel := context.WithTimeout(ctx, time.Duration(min(max(cfg.TimeoutSeconds, 90), 300))*time.Second)
	defer cancel()
	if !test {
		reportProgress(req.OnProgress, StreamProgress{Stage: StageConnecting})
	}
	run, cleanup, err := setupCLIRun(ctx, cfg)
	if err != nil {
		return err
	}
	defer cleanup()
	defer func() { err = safeAIError(ctx, err, append(cfg.Secrets(), run.secrets...)) }()
	if test {
		return run.checkLogin(ctx)
	}
	reportProgress(req.OnProgress, StreamProgress{Stage: StageThinking})
	return run.stream(ctx, req, onDelta)
}

func (run *cliRun) stream(ctx context.Context, req ChatRequest, onDelta func(string)) error {
	streamCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	args, stdin := run.chatCommand(req)
	command := run.command(args)
	if stdin != "" {
		command.Stdin = strings.NewReader(stdin)
	}
	reader, writer := io.Pipe()
	defer reader.Close()
	stderr := boundedCLIOutput{limit: 64 << 10}
	command.Stdout, command.Stderr = writer, &stderr
	done := make(chan error, 1)
	go func() {
		waitErr := waitCLI(streamCtx, command)
		writer.Close()
		done <- waitErr
	}()
	parseErr := readCLIEventsWithProgress(reader, run.cfg.Provider, onDelta, req.OnProgress)
	if parseErr != nil && !errors.Is(parseErr, io.ErrUnexpectedEOF) {
		cancel()
	}
	reader.Close()
	waitErr := <-done
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if errors.Is(parseErr, ErrResponseTooLarge) || errors.Is(parseErr, errCLILogin) || errors.Is(parseErr, errCLIForbiddenTool) {
		return parseErr
	}
	if waitErr != nil || parseErr != nil {
		return classifyCLIError(stderr.String())
	}
	return nil
}
