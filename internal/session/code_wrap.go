package session

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"path/filepath"

	"markstack/internal/privatefile"
)

// Fence options are view metadata. Move them by actual UTF-8 edits, never
// match code by contents (two identical examples can have different options).
type fenceOptions struct {
	editor   Editor
	revision uint64
	choices  map[int]bool
	store    *PreferencesStore
	loaded   bool
	changed  bool
}

type savedFences struct {
	Digest string
	Wrap   map[int]bool
}

func wrapFilename(path string) string {
	return fmt.Sprintf("wrap-%x.json", sha256.Sum256([]byte(filepath.Clean(path))))
}

func (d *Document) syncFences(store *PreferencesStore) *fenceOptions {
	if d.fences == nil || d.fences.editor != d.Editor {
		d.fences = &fenceOptions{editor: d.Editor, revision: d.Editor.TrackEdits()}
	}
	j := d.fences
	if store != nil {
		j.store = store
	}
	if d.Composing() {
		return j
	}
	if !j.loaded && j.store != nil && d.Path != "" {
		j.loaded = true
		if d.Text() == d.saved && !j.changed {
			j.load(d.Path, d.saved)
		}
	}
	if j.revision != d.Editor.TrackEdits() {
		edits, rev, ok := d.Editor.EditsSince(j.revision, nil)
		j.revision = rev
		if !ok {
			j.choices = nil
		}
		if len(j.choices) > 0 {
			shifted := make(map[int]bool, len(j.choices))
			for start, wrap := range j.choices {
				for _, e := range edits {
					if e.Start > start {
						continue
					}
					if e.Start+e.Removed > start {
						start = -1
						break
					}
					start += e.Inserted - e.Removed
				}
				if start >= 0 {
					shifted[start] = wrap
				}
			}
			j.choices = shifted
		}
	}
	return j
}

func (d *Document) CodeWrap(store *PreferencesStore, start int, defaultWrap bool) bool {
	j := d.syncFences(store)
	if wrap, ok := j.choices[start]; ok {
		return wrap
	}
	return defaultWrap
}

func (d *Document) ToggleCodeWrap(store *PreferencesStore, start int, defaultWrap bool) {
	if d.Composing() || start < 0 || start >= len(d.Text()) {
		return
	}
	next := !d.CodeWrap(store, start, defaultWrap)
	j := d.fences
	if next == defaultWrap {
		delete(j.choices, start)
	} else {
		if j.choices == nil {
			j.choices = make(map[int]bool)
		}
		if len(j.choices) >= 128 {
			for k := range j.choices {
				delete(j.choices, k)
				break
			}
		}
		j.choices[start] = next
	}
	j.changed = true
	d.persistFences()
}

func (j *fenceOptions) load(path, src string) {
	root, _, err := j.store.openRoot(false, nil)
	if err != nil || root == nil {
		return
	}
	defer root.Close()
	data, err := privatefile.Read(root, wrapFilename(path), maxPreferencesBytes)
	var saved savedFences
	if err != nil || json.Unmarshal(data, &saved) != nil || len(saved.Wrap) > 128 || saved.Digest != fmt.Sprintf("%x", sha256.Sum256([]byte(src))) {
		return
	}
	for start := range saved.Wrap {
		if start < 0 || start >= len(src) {
			return
		}
	}
	j.choices = saved.Wrap
	j.changed = true
}

func (d *Document) persistFences() {
	if d.fences == nil || d.fences.store == nil || !d.fences.changed || d.Path == "" || d.Composing() || d.ReadOnly() || d.Text() != d.saved {
		return
	}
	j := d.syncFences(nil)
	root, _, err := j.store.openRoot(true, nil)
	if err != nil || root == nil {
		return
	}
	defer root.Close()
	data, err := json.Marshal(savedFences{Digest: fmt.Sprintf("%x", sha256.Sum256([]byte(d.saved))), Wrap: j.choices})
	if err == nil {
		_ = privatefile.Replace(root, wrapFilename(d.Path), data)
	}
}
