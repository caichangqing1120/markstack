package main

import (
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"markstack/cmd/markstack/vivaapp"

	"markstack/internal/privatefile"
	"markstack/internal/session"
	"markstack/internal/workspace"
)

// The snapshot writer coalesces updates for 250 ms. Carry immutable strings
// alongside the metadata so only a snapshot actually written hashes its edits.
type sessionSave struct {
	manifest session.SessionManifest
	sources  map[int]string
}

var (
	sessionManifestBuildCalls     atomic.Uint64
	sessionManifestDeepEqualCalls atomic.Uint64
)

type manifestFastKey struct {
	valid           bool
	root            string
	tabCount        int
	activeDocID     int
	activeEditRev   uint64
	activeCaret     int
	activeComposing bool
	activeDirty     bool
	mode            viewMode
	previewScroll   float32
	sourceScroll    float32
	quitDiscarded   bool
	dirtySeq        uint64
	tabsDigest      uint64
	foldsDigest     uint64
}

type sessionWriter struct {
	*snapshotWriter[sessionSave]
	history  *navHistoryState
	lastKey  manifestFastKey
	dirtySeq uint64
}

func (writer *sessionWriter) markDirty() {
	if writer != nil {
		writer.dirtySeq++
	}
}

func mixFNVUint64(h, v uint64) uint64 {
	const prime = 1099511628211
	for i := 0; i < 8; i++ {
		h ^= uint64(byte(v >> (i * 8)))
		h *= prime
	}
	return h
}

func mixFNVString(h uint64, s string) uint64 {
	const prime = 1099511628211
	h = mixFNVUint64(h, uint64(len(s)))
	for i := 0; i < len(s); i++ {
		h ^= uint64(s[i])
		h *= prime
	}
	return h
}

func (writer *sessionWriter) buildFastKey(state *model) manifestFastKey {
	key := manifestFastKey{
		valid:         true,
		root:          state.session.Root,
		tabCount:      len(state.session.Tabs),
		mode:          state.mode,
		previewScroll: max(0, state.previewScroll),
		sourceScroll:  max(0, state.source.ScrollY()),
		quitDiscarded: state.persistence.quitDiscarded,
		dirtySeq:      writer.dirtySeq,
	}
	const offset64 = 14695981039346656037
	tabsH := uint64(offset64)
	for _, tab := range state.session.Tabs {
		if tab == nil {
			tabsH = mixFNVUint64(tabsH, 0)
			continue
		}
		tabsH = mixFNVUint64(tabsH, uint64(tab.ID))
		tabsH = mixFNVString(tabsH, tab.Path)
		tabsH = mixFNVString(tabsH, tab.Title)
		encFlags := uint64(tab.Encoding()) << 2
		if tab.EncodingExplicit() {
			encFlags |= 1
		}
		if tab.Dirty() {
			encFlags |= 2
		}
		tabsH = mixFNVUint64(tabsH, encFlags)
		if tab.Editor != nil {
			tabsH = mixFNVUint64(tabsH, uint64(tab.Editor.Caret()))
			tabsH = mixFNVUint64(tabsH, tab.Editor.TrackEdits())
		}
	}
	key.tabsDigest = tabsH

	foldsH := uint64(offset64)
	foldsH = mixFNVUint64(foldsH, uint64(len(state.navHistory.closed)))
	if len(state.navHistory.closed) > 0 {
		foldsH = mixFNVString(foldsH, state.navHistory.closed[0].Path)
	}
	if current := state.session.Current(); current != nil {
		key.activeDocID = current.ID
		key.activeComposing = state.documentComposing(current)
		key.activeDirty = current.Dirty()
		if current.Editor != nil {
			key.activeEditRev = current.Editor.TrackEdits()
			key.activeCaret = current.Editor.Caret()
		}
		if state.mode == renderedMode && state.rich.active && state.rich.documentID == current.ID && state.rich.input != nil {
			key.activeCaret = state.rich.block.Start ^ (state.rich.input.Caret() << 16)
		}
		if v := state.navHistory.views[current]; v != nil {
			foldsH = mixFNVUint64(foldsH, uint64(len(v.position.Folded)))
			for _, f := range v.position.Folded {
				foldsH = mixFNVUint64(foldsH, uint64(f))
			}
			foldsH = mixFNVUint64(foldsH, uint64(len(v.position.Edits)))
			if len(v.position.Edits) > 0 {
				foldsH = mixFNVUint64(foldsH, uint64(v.position.Edits[0]))
			}
		}
	}
	key.foldsDigest = foldsH
	return key
}

func newSessionWriter(save func(session.SessionManifest) error, wake *vivaapp.Invalidator) *sessionWriter {
	write := func(snapshot sessionSave) error {
		manifest := snapshot.manifest
		if len(snapshot.sources) > 0 {
			manifest.Tabs = slices.Clone(manifest.Tabs)
			for i := range manifest.Tabs {
				tab := &manifest.Tabs[i]
				if source, ok := snapshot.sources[tab.ID]; ok && tab.View != nil {
					view := *tab.View
					view.Digest = viewDigest(source)
					tab.View = &view
				}
			}
		}
		return save(manifest)
	}
	return &sessionWriter{snapshotWriter: newSnapshotWriter(write, wake)}
}

func (writer *sessionWriter) Schedule(manifest session.SessionManifest) uint64 {
	snapshot := sessionSave{manifest: manifest}
	if writer.history != nil {
		for doc, view := range writer.history.views {
			if view.position.Digest == "" && view.position.Mode != "" {
				if snapshot.sources == nil {
					snapshot.sources = make(map[int]string)
				}
				snapshot.sources[doc.ID] = view.source
				view.changed = false
			}
		}
	}
	return writer.snapshotWriter.Schedule(snapshot)
}

// A short title is easy to guess from a plain hash. Keep its key separate
// from the manifest and omit this optional anchor when local storage fails.
func sessionHeadingKey(store session.SessionStore) []byte {
	dir, name, err := privatefile.SplitPath(store.Path)
	if err != nil {
		return nil
	}
	root, err := privatefile.OpenRoot(dir, true)
	if err != nil {
		return nil
	}
	defer root.Close()
	name += ".view-key"
	const keySize = 32
	key, err := privatefile.Read(root, name, keySize)
	if errors.Is(err, os.ErrNotExist) {
		key = make([]byte, keySize)
		if _, err = rand.Read(key); err != nil {
			return nil
		}
		err = privatefile.WriteNew(root, name, key)
		if errors.Is(err, os.ErrExist) {
			key, err = privatefile.Read(root, name, keySize)
		}
	}
	if err != nil || len(key) != keySize {
		return nil
	}
	return key
}

func (state *model) enableSessionManifest(store session.SessionStore, restore bool) error {
	manifest, err := store.Load()
	if err != nil {
		return err
	}
	blank := state.preferences.StartupBehavior == "blank"
	state.navHistory.headingKey = sync.OnceValue(func() []byte { return sessionHeadingKey(store) })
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
		warnings, err := state.session.RestoreManifestWithOptions(manifest, session.RestoreManifestOptions{
			DeferWorkspaceScan: state.runtime.desktop.deferWorkspaceScan,
		})
		if err != nil {
			return err
		}
		message := state.message
		for _, doc := range state.session.Tabs {
			for _, tab := range manifest.Tabs {
				if tab.View != nil && doc.ID == tab.ID && doc.Path == tab.Path {
					if view := state.navHistory.bind(doc, nil); view != nil {
						view.restore(*tab.View, &state.navHistory)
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
	state.persistence.sessionWriter.history = &state.navHistory
	state.persistence.sessionWriter.lastKey = state.persistence.sessionWriter.buildFastKey(state)
	populated := state.persistence.sessionLast.Root != "" || len(state.persistence.sessionLast.Tabs) > 0 || len(state.persistence.sessionLast.ClosedViews) > 0
	if blank || !restore && populated && !reflect.DeepEqual(manifest, state.persistence.sessionLast) {
		state.persistence.sessionWriter.Schedule(state.persistence.sessionLast)
	}
	return nil
}

func (state *model) currentSessionManifest() session.SessionManifest {
	sessionManifestBuildCalls.Add(1)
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
	writer := state.persistence.sessionWriter
	if writer == nil {
		return
	}
	anyNavViewChanged := false
	for _, view := range state.navHistory.views {
		if view.changed && view.position.Mode != "" {
			anyNavViewChanged = true
			break
		}
	}
	key := writer.buildFastKey(state)
	if !anyNavViewChanged && writer.lastKey.valid && key == writer.lastKey {
		return
	}
	manifest := state.currentSessionManifest()
	changed := anyNavViewChanged
	if !changed {
		for _, view := range state.navHistory.views {
			if view.changed && view.position.Mode != "" {
				changed = true
				break
			}
		}
	}
	writer.lastKey = writer.buildFastKey(state)
	sessionManifestDeepEqualCalls.Add(1)
	if !changed && reflect.DeepEqual(manifest, state.persistence.sessionLast) {
		return
	}
	state.persistence.sessionLast = manifest
	writer.Schedule(manifest)
}

func (state *model) flushSessionManifest() error {
	if state.persistence.sessionWriter == nil {
		return nil
	}
	state.persistence.sessionWriter.lastKey.valid = false
	state.scheduleSessionManifest()
	return state.persistence.sessionWriter.Flush()
}

func (state *model) stopSessionManifest() error {
	if state.persistence.sessionWriter == nil {
		return nil
	}
	state.persistence.sessionWriter.lastKey.valid = false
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
