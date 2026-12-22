// Package mcpbridge holds the pure Go local MCP server runtime, tool/resource
// definitions, workspace file version reads and embedding provider wiring.
package mcpbridge

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"markstack/internal/aiclient"
	"markstack/internal/mcpclient"
	"markstack/internal/mcpserver"
	"markstack/internal/workspace"
)

// Runtime holds the local MCP server and external MCP client runtime state.
var ErrNilMCPHandler = errors.New("MCP handler is required")

type Runtime struct {
	ClientManager *mcpclient.Manager
	Server        *mcpserver.Server
	ServerErr     string
	PortNotice    string
	RuntimePath   string
	Started       bool
}

// SameConfigPath reports whether two paths refer to the same file.
func SameConfigPath(first, second string) bool {
	firstAbs, firstErr := filepath.Abs(first)
	secondAbs, secondErr := filepath.Abs(second)
	if firstErr == nil && secondErr == nil && strings.EqualFold(firstAbs, secondAbs) {
		return true
	}
	firstInfo, firstErr := os.Stat(first)
	secondInfo, secondErr := os.Stat(second)
	return firstErr == nil && secondErr == nil && os.SameFile(firstInfo, secondInfo)
}

// StartServer starts the local server when none is running.
func (r *Runtime) StartServer(port int, runtimePath string, handler mcpserver.Handler, configPath string) error {
	if handler == nil {
		return ErrNilMCPHandler
	}
	if r.Server != nil {
		return mcpserver.ErrServerAlreadyRunning
	}
	if configPath != "" && SameConfigPath(configPath, runtimePath) {
		return errors.New("MCP runtime path must be separate from the AI configuration")
	}
	server, err := mcpserver.Start(port, runtimePath, handler)
	if err == nil {
		r.Server, r.RuntimePath = server, runtimePath
	}
	return err
}

// StartPreferred starts at preferredPort, falling back to an available port
// and reporting switched when the port changed.
func (r *Runtime) StartPreferred(preferredPort int, runtimePath string, handler mcpserver.Handler, configPath string) (actual int, switched bool, err error) {
	if handler == nil {
		return 0, false, ErrNilMCPHandler
	}
	if configPath != "" && SameConfigPath(configPath, runtimePath) {
		return 0, false, errors.New("MCP runtime path must be separate from the AI configuration")
	}
	server, actual, switched, err := mcpserver.StartPreferred(preferredPort, runtimePath, handler)
	if err != nil {
		return 0, false, err
	}
	r.Server, r.RuntimePath = server, runtimePath
	return actual, switched, nil
}

// StopServer shuts down the running server and clears runtime fields.
func (r *Runtime) StopServer(redact func(error) string) {
	if r.Server == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := r.Server.Shutdown(ctx); err != nil {
		if redact != nil {
			r.ServerErr = redact(err)
		} else {
			r.ServerErr = err.Error()
		}
	}
	r.Server = nil
	r.RuntimePath = ""
}

// SyncWorkspaceEmbeddingProvider configures the workspace embedding provider
// from the AI client configuration and environment overrides.
func SyncWorkspaceEmbeddingProvider(cfg aiclient.Config) {
	embedEndpoint := strings.TrimSpace(os.Getenv("MARKSTACK_EMBEDDING_ENDPOINT"))
	embedModel := strings.TrimSpace(os.Getenv("MARKSTACK_EMBEDDING_MODEL"))
	provider := strings.ToLower(strings.TrimSpace(cfg.Provider))
	if embedEndpoint == "" {
		base := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
		switch provider {
		case "ollama":
			if base == "" {
				base = "http://127.0.0.1:11434"
			}
			embedEndpoint = base + "/api/embed"
			if embedModel == "" {
				embedModel = "nomic-embed-text"
			}
		case "openai":
			if embedModel != "" {
				if base == "" {
					base = "https://api.openai.com/v1"
				}
				embedEndpoint = base + "/embeddings"
			}
		case "gemini":
			if embedModel != "" {
				if base == "" {
					base = "https://generativelanguage.googleapis.com/v1beta"
				}
				embedEndpoint = base
			}
		}
	}
	if embedEndpoint == "" || embedModel == "" {
		workspace.SetEmbeddingProvider(nil)
		return
	}
	ecfg := aiclient.EmbeddingConfig{
		Provider: provider,
		Endpoint: embedEndpoint,
		Model:    embedModel,
		APIKey:   cfg.APIKey,
	}
	workspace.SetEmbeddingProvider(func(ctx context.Context, texts []string) (string, [][]float32, error) {
		vecs, err := aiclient.EmbedTexts(ctx, ecfg, texts)
		return ecfg.Provider + ":" + ecfg.Model, vecs, err
	})
}
