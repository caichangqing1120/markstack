package main

import (
	"encoding/json"
	"maps"
	"sync"

	"github.com/Lithe-IDEA/Lithe-core-rust/shared/plugins/sdk/go/lithe"
	"markstack/internal/editorhost/protocol"
)

// A watch follows the host document, not a single showing of the editor.
// Switching away and back reuses it. The host ends it on document close.
type watchKey struct {
	workspace, document string
	generation          uint64
}

type documentWatches struct {
	mu     sync.Mutex
	host   *lithe.Host
	active map[watchKey]*lithe.Subscription
}

func (w *documentWatches) follow(ctx lithe.WorkspaceContext, id string) error {
	key := watchKey{ctx.ID(), id, ctx.Generation()}
	w.mu.Lock()
	defer w.mu.Unlock()
	if sub := w.active[key]; sub != nil && !sub.IsDisposed() {
		return nil
	}
	for k, v := range w.active {
		if v.IsDisposed() {
			delete(w.active, k)
		}
	}
	if len(w.active) >= 128 {
		return problem("limit")
	}
	sub, err := w.host.Documents().Watch(ctx, map[string]any{"documentID": id})
	if err != nil {
		return err
	}
	w.active[key] = sub
	go w.forward(ctx, key, sub)
	return nil
}

func (w *documentWatches) forward(ctx lithe.WorkspaceContext, key watchKey, sub *lithe.Subscription) {
	defer w.release(key, sub)
	for {
		msg, ok := sub.Recv()
		if !ok {
			return
		}
		var event struct {
			Document *summary `json:"document"`
			Closed   bool     `json:"closed"`
		}
		if json.Unmarshal(msg.Event(), &event) != nil {
			continue
		}
		e := protocol.DocumentEvent{ID: key.document, Closed: event.Closed}
		if !e.Closed {
			d := event.Document
			if d == nil || d.ID != key.document || d.Version < 0 {
				continue
			}
			e.Version, e.Dirty, e.ReadOnly = d.Version, d.Dirty, d.ReadOnly
		}
		// Inactive tabs coalesce notifications by topic. Give each document a
		// distinct topic and never put paths or buffer contents on the wire.
		_, err := w.host.Views().Notify(protocol.DocumentTopic+"."+key.document, e, &ctx)
		if e.Closed || err != nil && reason(err) == "closed" {
			return
		}
	}
}

// A workspace can expire without sending a final document event. Check only
// subscriptions that predate this query, so a concurrent open is unaffected.
func (w *documentWatches) contextsChanged(_ json.RawMessage) error {
	w.mu.Lock()
	before := maps.Clone(w.active)
	w.mu.Unlock()
	if len(before) == 0 {
		return nil
	}
	raw, err := w.host.Workspace().ListContexts()
	if err != nil {
		return err
	}
	var result struct{ Contexts []lithe.WorkspaceContext }
	if json.Unmarshal(raw, &result) != nil || result.Contexts == nil {
		return problem("failed")
	}
	for key, sub := range before {
		live := false
		for _, ctx := range result.Contexts {
			if key.workspace == ctx.ID() && key.generation == ctx.Generation() {
				live = true
				break
			}
		}
		if !live {
			w.release(key, sub)
		}
	}
	return nil
}

func (w *documentWatches) release(key watchKey, sub *lithe.Subscription) {
	w.mu.Lock()
	owned := w.active[key] == sub
	if owned {
		delete(w.active, key)
	}
	w.mu.Unlock()
	if owned {
		_ = sub.Dispose()
	}
}
