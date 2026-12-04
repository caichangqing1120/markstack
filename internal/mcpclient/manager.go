package mcpclient

import (
	"context"
	"errors"
	"maps"
	"reflect"
	"slices"
	"sync"

	"markstack/internal/aiclient"
)

type managedSource struct {
	cfg       aiclient.MCPServerConfig
	ctx       context.Context
	cancel    context.CancelFunc
	mu        sync.Mutex
	opening   chan struct{}
	client    Client
	closeOnce sync.Once
}

func newSource(cfg aiclient.MCPServerConfig) *managedSource {
	ctx, cancel := context.WithCancel(context.Background())
	cfg.Args = slices.Clone(cfg.Args)
	cfg.Env, cfg.Headers = maps.Clone(cfg.Env), maps.Clone(cfg.Headers)
	return &managedSource{cfg: cfg, ctx: ctx, cancel: cancel}
}

func (source *managedSource) connection(ctx context.Context) (Client, error) {
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		source.mu.Lock()
		if source.ctx.Err() != nil {
			source.mu.Unlock()
			return nil, errClosed
		}
		if client := source.client; client != nil && client.(interface{ alive() bool }).alive() {
			source.mu.Unlock()
			return client, nil
		}
		if opening := source.opening; opening != nil {
			source.mu.Unlock()
			select {
			case <-opening:
				continue
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-source.ctx.Done():
				return nil, errClosed
			}
		}
		source.opening = make(chan struct{})
		previous := source.client
		source.client = nil
		source.mu.Unlock()
		if previous != nil {
			previous.Close()
		}
		return source.open(ctx)
	}
}

func (source *managedSource) open(ctx context.Context) (Client, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(source.ctx, cancel)
	defer stop()
	var client Client
	var err error
	switch source.cfg.Transport {
	case "stdio":
		client, err = newStdio(ctx, source.cfg)
	case "http":
		client, err = newHTTP(ctx, source.cfg)
	default:
		err = errors.New("invalid external MCP transport")
	}
	source.mu.Lock()
	defer source.mu.Unlock()
	defer func() {
		close(source.opening)
		source.opening = nil
	}()
	if err != nil {
		return nil, err
	}
	if source.ctx.Err() != nil {
		client.Close()
		return nil, errClosed
	}
	if ctx.Err() != nil {
		client.Close()
		return nil, ctx.Err()
	}
	source.client = client
	return client, nil
}

func (source *managedSource) close() {
	source.closeOnce.Do(func() {
		source.cancel()
		source.mu.Lock()
		client, opening := source.client, source.opening
		source.client = nil
		source.mu.Unlock()
		if client != nil {
			client.Close()
		}
		if opening != nil {
			<-opening
		}
	})
}

type Manager struct {
	lifecycle sync.Mutex
	mu        sync.Mutex
	sources   map[string]*managedSource
	order     []string
	tests     map[*managedSource]bool
	closed    bool
}

func (manager *Manager) Sync(servers []aiclient.MCPServerConfig) {
	manager.lifecycle.Lock()
	defer manager.lifecycle.Unlock()
	manager.mu.Lock()
	if manager.closed {
		manager.mu.Unlock()
		return
	}
	sources := make(map[string]*managedSource)
	var order []string
	for _, cfg := range servers {
		if !cfg.Enabled || cfg.ID == "" || sources[cfg.ID] != nil {
			continue
		}
		current := manager.sources[cfg.ID]
		if current != nil && reflect.DeepEqual(current.cfg, cfg) {
			sources[cfg.ID] = current
			delete(manager.sources, cfg.ID)
		} else {
			sources[cfg.ID] = newSource(cfg)
		}
		order = append(order, cfg.ID)
	}
	removed := manager.sources
	manager.sources, manager.order = sources, order
	manager.mu.Unlock()
	for _, source := range removed {
		source.close()
	}
}

func (manager *Manager) ListAllResources(ctx context.Context) ([]Resource, error) {
	manager.mu.Lock()
	sources := make([]*managedSource, 0, len(manager.order))
	for _, id := range manager.order {
		sources = append(sources, manager.sources[id])
	}
	manager.mu.Unlock()
	var resources []Resource
	var failures []error
	for _, source := range sources {
		if ctx.Err() != nil {
			return resources, ctx.Err()
		}
		items, err := source.list(ctx)
		if err != nil {
			failures = append(failures, err)
			continue
		}
		for _, item := range items {
			item.ServerID, item.ServerName = source.cfg.ID, source.cfg.Name
			resources = append(resources, item)
		}
	}
	return resources, errors.Join(failures...)
}

func (source *managedSource) list(ctx context.Context) ([]Resource, error) {
	client, err := source.connection(ctx)
	if err != nil {
		return nil, err
	}
	return client.ListResources(ctx)
}

func (manager *Manager) ReadResource(ctx context.Context, serverID, uri string) (ResourceContent, error) {
	manager.mu.Lock()
	source := manager.sources[serverID]
	manager.mu.Unlock()
	if source == nil {
		return ResourceContent{}, errors.New("external MCP resource source is unavailable")
	}
	client, err := source.connection(ctx)
	if err != nil {
		return ResourceContent{}, err
	}
	return client.ReadResource(ctx, uri)
}

func (manager *Manager) TestServer(ctx context.Context, cfg aiclient.MCPServerConfig) (int, error) {
	manager.mu.Lock()
	if manager.closed {
		manager.mu.Unlock()
		return 0, errClosed
	}
	source := newSource(cfg)
	if manager.tests == nil {
		manager.tests = make(map[*managedSource]bool)
	}
	manager.tests[source] = true
	manager.mu.Unlock()
	defer func() {
		source.close()
		manager.mu.Lock()
		delete(manager.tests, source)
		manager.mu.Unlock()
	}()
	resources, err := source.list(ctx)
	return len(resources), err
}

func (manager *Manager) Shutdown() {
	manager.lifecycle.Lock()
	defer manager.lifecycle.Unlock()
	manager.mu.Lock()
	manager.closed = true
	sources, tests := manager.sources, manager.tests
	manager.sources, manager.order, manager.tests = nil, nil, nil
	manager.mu.Unlock()
	for _, source := range sources {
		source.close()
	}
	for source := range tests {
		source.close()
	}
}
