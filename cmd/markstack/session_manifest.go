package main

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"github.com/vivaui/viva/app"

	"markstack/internal/session"
	"markstack/internal/workspace"
)

type sessionWriter = snapshotWriter[session.SessionManifest]

func newSessionWriter(save func(session.SessionManifest) error, wake *app.Invalidator) *sessionWriter {
	return newSnapshotWriter(save, wake)
}

func (state *model) enableSessionManifest(store session.SessionStore, restore bool) error {
	manifest, err := store.Load()
	if err != nil {
		return err
	}
	blank := state.preferences.StartupBehavior == "blank"
	state.navHistory.closed = slices.Clone(manifest.ClosedViews)
	if blank || !restore {
		for _, tab := range manifest.Tabs {
			if tab.View != nil && !tab.Dirty {
				state.navHistory.rememberClosed(tab.Path, *tab.View)
			}
		}
	}
	if blank {
		manifest.Root = ""
		kept := make([]session.SessionTab, 0, len(manifest.Tabs))
		for _, tab := range manifest.Tabs {
			if tab.Dirty || tab.Path == "" {
				kept = append(kept, tab)
			} else if manifest.ActiveID == tab.ID {
				manifest.ActiveID = 0
			}
		}
		manifest.Tabs = kept
	}
	if restore && (manifest.Root != "" || len(manifest.Tabs) > 0) {
		warnings, err := state.session.RestoreManifest(manifest)
		if err != nil {
			return err
		}
		message := state.message
		for _, doc := range state.session.Tabs {
			for _, tab := range manifest.Tabs {
				if tab.View != nil && doc.ID == tab.ID && doc.Path == tab.Path {
					if view := state.navHistory.bind(doc); view != nil {
						view.restore(*tab.View)
					}
					break
				}
			}
		}
		state.resetDocumentView()
		state.message = message
		if state.session.Root != "" {
			resetTreeForWorkspace(state)
		}
		if state.session.Current().Kind == workspace.RichHTMLKind {
			state.mode = renderedMode
		}
		if len(warnings) > 0 {
			state.message = fmt.Sprintf(state.local("会话恢复跳过 %d 个不可用标签", "Session restore skipped %d unavailable tabs"), len(warnings))
		}
	}
	if !restore && state.session.Current() != nil {
		restoreLongDocument(state)
	}
	state.persistence.sessionLast = state.currentSessionManifest()
	state.persistence.sessionWriter = newSessionWriter(store.Save, &state.invalidator)
	populated := state.persistence.sessionLast.Root != "" || len(state.persistence.sessionLast.Tabs) > 0 || len(state.persistence.sessionLast.ClosedViews) > 0
	if blank || !restore && populated && !reflect.DeepEqual(manifest, state.persistence.sessionLast) {
		state.persistence.sessionWriter.Schedule(state.persistence.sessionLast)
	}
	return nil
}

func (state *model) currentSessionManifest() session.SessionManifest {
	captureLongDocument(state, state.session.Current())
	state.navHistory.collectClosed(state)
	manifest := state.session.Manifest()
	manifest.ClosedViews = slices.Clone(state.navHistory.closed)
	for i := range manifest.Tabs {
		tab := &manifest.Tabs[i]
		for doc, v := range state.navHistory.views {
			if doc.ID == tab.ID && doc.Path == tab.Path && v.position.Mode != "" {
				position := v.snapshot()
				tab.View = &position
				if !doc.Composing() && state.session.Current() == doc {
					tab.Caret = doc.Editor.RuneIndex(position.Offset)
				}
				break
			}
		}
	}
	if !state.persistence.quitDiscarded {
		return manifest
	}
	kept := manifest.Tabs[:0]
	for _, tab := range manifest.Tabs {
		if tab.Dirty {
			if manifest.ActiveID == tab.ID {
				manifest.ActiveID = 0
			}
			continue
		}
		kept = append(kept, tab)
	}
	manifest.Tabs = kept
	return manifest
}

func (state *model) scheduleSessionManifest() {
	if state.runtime.isDetachedWindow {
		return
	}
	if state.persistence.sessionWriter == nil {
		return
	}
	manifest := state.currentSessionManifest()
	if reflect.DeepEqual(manifest, state.persistence.sessionLast) {
		return
	}
	state.persistence.sessionLast = manifest
	state.persistence.sessionWriter.Schedule(manifest)
}

func (state *model) flushSessionManifest() error {
	if state.persistence.sessionWriter == nil {
		return nil
	}
	state.scheduleSessionManifest()
	return state.persistence.sessionWriter.Flush()
}

func (state *model) stopSessionManifest() error {
	if state.persistence.sessionWriter == nil {
		return nil
	}
	state.scheduleSessionManifest()
	err := state.persistence.sessionWriter.Close()
	state.persistence.sessionWriter = nil
	return err
}

func (state *model) drainSessionManifestErrors() {
	if state.persistence.sessionWriter == nil {
		return
	}
	for {
		select {
		case err := <-state.persistence.sessionWriter.errors:
			if err != nil {
				state.message = state.local("会话快照失败：", "Session snapshot failed: ") + err.Error()
			} else if strings.HasPrefix(state.message, state.local("会话快照失败：", "Session snapshot failed: ")) {
				state.message = ""
			}
		default:
			return
		}
	}
}

func defaultSessionStore() (session.SessionStore, error) {
	if path := os.Getenv("MARKSTACK_SESSION_PATH"); path != "" {
		return session.SessionStore{Path: path}, nil
	}
	root, err := os.UserConfigDir()
	if err != nil {
		return session.SessionStore{}, err
	}
	return session.SessionStore{Path: filepath.Join(root, "MarkStack", "session.json")}, nil
}

func sessionManifestEnabled() bool {
	return os.Getenv("VIVA_HEADLESS") != "1" || os.Getenv("MARKSTACK_SESSION_PATH") != ""
}
