// Package assetledger tracks image rename history, pending renames with
// reverse-pair cancellation, deferred rollbacks, authorized asset backup
// projections and pure repair planning helpers.
package assetledger

import (
	"os"

	"markstack/internal/workspace"
)

// RenameEdit records one document image rename and its before/after hashes.
type RenameEdit struct {
	Before, After [32]byte
	DocumentPath  string
	From, To      string
	File          os.FileInfo
}

// RollbackDocument identifies a document whose pending renames must be undone.
type RollbackDocument struct {
	ID            int
	Path          string
	SavedLocation string
}

// Ledger holds per-document rename history, pending renames and deferred
// rollbacks.
type Ledger struct {
	Renames           map[int][]RenameEdit
	Pending           map[int][]RenameEdit
	DeferredRollbacks []any
}

// AppendHistory appends edit to the bounded per-document history (256 max).
func (l *Ledger) AppendHistory(documentID int, edit RenameEdit) {
	if l.Renames == nil {
		l.Renames = make(map[int][]RenameEdit)
	}
	items := l.Renames[documentID]
	const limit = 256
	if len(items) >= limit {
		copy(items, items[len(items)-limit+1:])
		clear(items[limit-1:])
		items = items[:limit-1]
	}
	l.Renames[documentID] = append(items, edit)
}

// History returns a copy of a document's rename history.
func (l *Ledger) History(documentID int) []RenameEdit {
	return append([]RenameEdit(nil), l.Renames[documentID]...)
}

// RecordPending appends a pending rename, cancelling an immediately preceding
// reverse rename (A→B followed by B→A) so net disk state stays unchanged.
func (l *Ledger) RecordPending(documentID int, edit RenameEdit) {
	if l.Pending == nil {
		l.Pending = make(map[int][]RenameEdit)
	}
	pending := l.Pending[documentID]
	if n := len(pending); n > 0 {
		last := pending[n-1]
		if last.DocumentPath == edit.DocumentPath && last.From == edit.To && last.To == edit.From {
			pending = pending[:n-1]
			if len(pending) == 0 {
				delete(l.Pending, documentID)
			} else {
				l.Pending[documentID] = pending
			}
			return
		}
	}
	l.Pending[documentID] = append(pending, edit)
}

// PendingFor returns a copy of pending renames for a document.
func (l *Ledger) PendingFor(documentID int) []RenameEdit {
	return append([]RenameEdit(nil), l.Pending[documentID]...)
}

// CommitPending drops pending renames for a saved document.
func (l *Ledger) CommitPending(documentID int) { delete(l.Pending, documentID) }

// ForgetDocument drops pending renames and history for a document.
func (l *Ledger) ForgetDocument(documentID int) {
	delete(l.Pending, documentID)
	delete(l.Renames, documentID)
}

// RollbackPending reverses pending renames for doc in reverse order on disk
// and drops its pending/history records.
func (l *Ledger) RollbackPending(root string, doc RollbackDocument) error {
	pending := l.Pending[doc.ID]
	delete(l.Pending, doc.ID)
	delete(l.Renames, doc.ID)
	var firstErr error
	for index := len(pending) - 1; index >= 0; index-- {
		edit := pending[index]
		if edit.DocumentPath == "" || doc.Path != edit.DocumentPath {
			continue
		}
		if _, err := workspace.RenameImageAsset(root, doc.Path, doc.SavedLocation, edit.To, edit.From, edit.File); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// DeferRollback records a discarded document for later rollback.
func (l *Ledger) DeferRollback(document any) {
	l.DeferredRollbacks = append(l.DeferredRollbacks, document)
}

// ClearDeferredRollbacks drops all deferred rollbacks.
func (l *Ledger) ClearDeferredRollbacks() { l.DeferredRollbacks = nil }

// TakeDeferredRollbacks returns and clears deferred rollbacks.
func (l *Ledger) TakeDeferredRollbacks() []any {
	items := l.DeferredRollbacks
	l.DeferredRollbacks = nil
	return items
}
