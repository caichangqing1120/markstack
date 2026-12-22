package session

import (
	"crypto/sha256"
	"os"
	"strings"
	"unicode/utf8"

	"markstack/internal/workspace"
)

func (session *Session) RecoverySnapshot() RecoverySnapshot {
	return session.RecoverySnapshotWithPatch(0, "", Patch{})
}

// RecoverySnapshotWithPatch projects a pending edit onto the recovery copy.
// No editor history, saved bytes or live encoding map is changed. A stale or
// unrepresentable patch leaves the ordinary recovery snapshot intact.
func (session *Session) RecoverySnapshotWithPatch(id int, base string, patch Patch) RecoverySnapshot {
	snapshot := RecoverySnapshot{Version: recoveryVersion, Root: session.Root}
	for _, document := range session.Tabs {
		pending := id != 0 && document.ID == id && session.Current() == document && !document.ReadOnly() &&
			document.CommittedText() == base && patch.Start <= patch.End &&
			sourceBoundary(base, patch.Start) && sourceBoundary(base, patch.End) &&
			utf8.ValidString(patch.Text) && !strings.ContainsAny(patch.Text, "\x00\r\n") &&
			document.FitsSavedSize(len(base)-(patch.End-patch.Start)+len(patch.Text))
		if !document.Dirty() && !pending {
			continue
		}
		draft := RecoveryDraft{
			ID: document.ID, Path: document.Path, Title: document.Title,
			Body: document.Editor.CommittedString(), Saved: document.saved, BOM: document.snapshot.BOM, Newline: document.Newline(), SavedNewline: document.savedNewline(),
		}
		draft.Encoding, draft.EncodingExplicit = document.Encoding(), document.EncodingExplicit()
		if draft.Encoding != workspace.EncodingUTF8 {
			if document.SyncEncoding() == nil && document.encoding.source != nil && document.encoding.committed == draft.Body {
				source := document.encoding.source.State()
				draft.Source = &source
			} else {
				draft.SourceUnavailable = true
			}
		}
		if document.Path != "" {
			if document.recoveryConflict {
				draft.DiskExists, draft.DiskSHA256, draft.DiskLocation = document.recoveryExists, document.recoveryBaseline, document.recoveryLocation
			} else if document.snapshot.Exists() {
				draft.DiskExists, draft.DiskSHA256, draft.DiskLocation = true, document.SnapshotSHA256(), document.snapshot.Location()
			}
		}
		if pending {
			projected := draft
			patch = trimSavedPatch(base, patch)
			projected.Body = base[:patch.Start] + patch.Text + base[patch.End:]
			if draft.Source != nil {
				provenance, err := workspace.RestoreSourceMapWithBOMPolicy(*draft.Source, base, draft.Encoding, draft.BOM)
				if err == nil {
					_, err = provenance.Splice(patch.Start, patch.End, workspace.NewSourceFragments(len(patch.Text)))
				}
				if err == nil {
					source := provenance.State()
					projected.Source = &source
				} else {
					projected = draft
				}
			}
			if projected.Body == projected.Saved && !validRecoveryDraft(projected) {
				continue
			}
			draft = projected
		}
		snapshot.Drafts = append(snapshot.Drafts, draft)
		if session.Current() == document {
			snapshot.ActiveID = document.ID
		}
	}
	if snapshot.ActiveID == 0 && len(snapshot.Drafts) > 0 {
		snapshot.ActiveID = snapshot.Drafts[0].ID
	}
	return snapshot
}

func (session *Session) RestoreRecovery(snapshot RecoverySnapshot) error {
	return session.RestoreRecoveryWithOptions(snapshot, RestoreManifestOptions{})
}

func (session *Session) RestoreRecoveryWithOptions(snapshot RecoverySnapshot, opts RestoreManifestOptions) error {
	if err := validateRecovery(snapshot); err != nil {
		return err
	}
	if len(snapshot.Drafts) == 0 {
		return nil
	}
	tabs := make([]*Document, 0, len(snapshot.Drafts))
	active, nextID := 0, 0
	for index, draft := range snapshot.Drafts {
		savedNewline := draft.SavedNewline
		if savedNewline == "" {
			savedNewline = draft.Newline
		}
		editor := newEditor(draft.Body)
		editor.MoveTo(0, false)
		kind := workspace.KindOf(draft.Path)
		if draft.Path == "" {
			kind = workspace.KindOf(draft.Title)
			if kind == workspace.UnsupportedKind {
				kind = workspace.MarkdownKind
			}
		} else if kind == workspace.UnsupportedKind {
			return ErrCorruptRecovery
		}
		document := &Document{
			ID: draft.ID, Path: draft.Path, Title: draft.Title, Kind: kind, Editor: editor, saved: draft.Saved,
			snapshot:       workspace.Snapshot{Path: draft.Path, BOM: draft.BOM, Newline: savedNewline, Encoding: draft.Encoding, EncodingExplicit: draft.EncodingExplicit},
			recoveryExists: draft.DiskExists, recoveryBaseline: draft.DiskSHA256, recoveryLocation: draft.DiskLocation,
		}
		document.initViewHistory()
		if draft.Path != "" {
			location, locationErr := workspace.CanonicalLocation(draft.Path)
			if locationErr == nil && draft.DiskExists && location == draft.DiskLocation {
				var (
					current workspace.Snapshot
					err     error
				)
				if draft.Encoding != workspace.EncodingUTF8 || draft.EncodingExplicit {
					current, err = workspace.LoadAs(draft.Path, draft.Encoding)
					current.EncodingExplicit = draft.EncodingExplicit
				} else {
					current, err = workspace.Load(draft.Path)
				}
				if err == nil && sha256.Sum256(current.Bytes) == draft.DiskSHA256 && current.Location() == draft.DiskLocation {
					// Bytes alone cannot distinguish a BOM from an inserted U+FEFF.
					if (draft.Encoding == workspace.EncodingUTF8 || draft.Encoding == workspace.EncodingUTF16LE || draft.Encoding == workspace.EncodingUTF16BE) && !draft.BOM && current.BOM && "\ufeff"+current.Text == draft.Saved {
						current.Text, current.BOM = draft.Saved, false
					}
					if current.Text != draft.Saved || current.BOM != draft.BOM {
						return ErrCorruptRecovery
					}
					if current.Newline != savedNewline {
						if strings.ContainsAny(current.Text, "\r\n") {
							return ErrCorruptRecovery
						}
						// Line-free baseline bytes cannot reveal the newline; keep the saved preference.
						current.Newline = savedNewline
					}
					document.snapshot = current
					document.snapshotSHA256Done = false
				} else {
					document.recoveryConflict = true
				}
			} else {
				document.recoveryConflict = true
			}
		}
		if draft.Encoding != workspace.EncodingUTF8 {
			if draft.SourceUnavailable {
				document.encoding = encodingJournal{editor: document.Editor, err: workspace.ErrSourceProvenance}
			} else {
				provenance, err := workspace.RestoreSourceMapWithBOMPolicy(*draft.Source, draft.Body, draft.Encoding, draft.BOM)
				if err != nil {
					return ErrCorruptRecovery
				}
				document.initializeEncoding(provenance)
			}
		}
		document.markDirtyBaseline()
		if draft.SavedNewline != "" && draft.Newline != savedNewline {
			document.initLineEndingHistory(draft.Newline)
		}
		tabs = append(tabs, document)
		if draft.ID == snapshot.ActiveID {
			active = index
		}
		nextID = max(nextID, draft.ID)
	}
	var nodes []workspace.Node
	root := snapshot.Root
	if root != "" {
		if info, err := os.Lstat(root); err == nil && info.Mode().IsDir() {
			if !opts.DeferWorkspaceScan {
				nodes, err = workspace.Scan(root)
				if err != nil {
					root = ""
				}
			}
		} else {
			root = ""
		}
	}
	session.Root, session.Nodes = root, nodes
	session.Tabs, session.Active, session.nextID = tabs, active, nextID
	session.pending = nil
	return nil
}
