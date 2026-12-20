package session

import "github.com/vivaui/viva/text"

const (
	maxCachedPatchTextBytes = 1 << 20
	textPatchCacheSlots     = 2
)

// textPatchCacheEntry remembers one applied typing patch and the full source
// text it produced, so a repeated or inverse edit can reuse the string instead
// of copying the whole document again.
type textPatchCacheEntry struct {
	parent string
	patch  Patch
	result string
}

// documentTextCache keeps the last full source text for an editor revision.
// The native editor rebuilds its whole cached string after every edit; the
// document cache answers Text/CommittedText from the applied patch instead.
type documentTextCache struct {
	editor  *text.Editor
	rev     uint64
	text    string
	valid   bool
	entries [textPatchCacheSlots]textPatchCacheEntry
	count   int
	next    int
}

func (cache *documentTextCache) lookup(before string, patch Patch) (string, bool) {
	for i := 0; i < cache.count; i++ {
		entry := &cache.entries[(cache.next-1-i+len(cache.entries))%len(cache.entries)]
		if entry.parent == before && entry.patch == patch {
			return entry.result, true
		}
		if entry.result != before {
			continue
		}
		start, end := entry.patch.Start, entry.patch.End
		if start < 0 || end < start || end > len(entry.parent) {
			continue
		}
		if patch.Start == start && patch.End == start+len(entry.patch.Text) && patch.Text == entry.parent[start:end] {
			return entry.parent, true
		}
	}
	return "", false
}

func (cache *documentTextCache) remember(before string, patch Patch, result string) {
	if len(result) > maxCachedPatchTextBytes {
		return
	}
	cache.entries[cache.next] = textPatchCacheEntry{parent: before, patch: patch, result: result}
	cache.next = (cache.next + 1) % len(cache.entries)
	if cache.count < len(cache.entries) {
		cache.count++
	}
}

func (document *Document) cachedText() string {
	editor := document.Editor
	if editor == nil {
		return ""
	}
	rev := editor.TrackEdits()
	cache := &document.textCache
	if cache.valid && cache.editor == editor && cache.rev == rev {
		return cache.text
	}
	value := editor.String()
	cache.editor, cache.rev, cache.text, cache.valid = editor, rev, value, true
	return value
}

// CommittedText returns the text before marked input. It matches
// Editor.CommittedString without forcing the native editor to rebuild its full
// text cache after an ordinary typing patch.
func (document *Document) CommittedText() string {
	_ = document.SyncEncoding()
	if document.Editor == nil {
		return ""
	}
	if _, composing := document.Editor.Composition(); composing {
		return document.Editor.CommittedString()
	}
	return document.cachedText()
}

// recordTypingText caches the source produced by an applied typing patch.
func (document *Document) recordTypingText(before string, patch Patch) {
	editor := document.Editor
	if editor == nil || patch.Start < 0 || patch.End < patch.Start || patch.End > len(before) {
		return
	}
	cache := &document.textCache
	result, ok := cache.lookup(before, patch)
	if !ok {
		result = before[:patch.Start] + patch.Text + before[patch.End:]
	}
	cache.remember(before, patch, result)
	cache.editor, cache.rev, cache.text, cache.valid = editor, editor.TrackEdits(), result, true
}
