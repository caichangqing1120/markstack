package session

import (
	"errors"
	"path/filepath"
	"slices"

	"markstack/internal/workspace"
)

func (session *Session) Pending() *Confirmation {
	if session.pending == nil {
		return nil
	}
	for _, document := range session.Tabs {
		if session.NeedsConfirmation(document) {
			return &Confirmation{Action: session.pending.action, Document: document}
		}
	}
	return nil
}
func (session *Session) NeedsConfirmation(document *Document) bool {
	if session.pending == nil || document == nil || session.indexOf(document) < 0 {
		return false
	}
	if session.pending.action == CloseTab && session.Tabs[session.pending.index] != document {
		return false
	}
	if approval, approved := session.pending.approved[document]; approved && approval.editor == document.Editor && approval.body == document.Editor.CommittedString() {
		return false
	}
	return document.Dirty() || session.hasPendingComposition(document) || session.pending.pendingCompositions[document]
}
func (session *Session) RequestClose(index int) bool {
	if index < 0 || index >= len(session.Tabs) || session.pending != nil {
		return false
	}
	if session.Tabs[index].Dirty() || session.Tabs[index].Composing() {
		session.pending = &transition{action: CloseTab, index: index, approved: make(map[*Document]confirmationApproval)}
		return false
	}
	if doc := session.Tabs[0]; len(session.Tabs) == 1 && doc.Path == "" && doc.Kind == workspace.MarkdownKind && doc.Text() == "" {
		return true
	}
	session.close(index)
	return true
}
func (session *Session) close(index int) {
	session.Tabs = slices.Delete(session.Tabs, index, index+1)
	if session.Active >= len(session.Tabs) {
		session.Active = len(session.Tabs) - 1
	} else if session.Active > index {
		session.Active--
	}
	if len(session.Tabs) == 0 {
		session.NewDocument()
	}
}
func (session *Session) RequestWorkspace(root string) (bool, error) {
	if session.pending != nil {
		return false, errors.New("another transition is pending")
	}
	root, err := filepath.Abs(root)
	if err != nil {
		return false, err
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return false, err
	}
	nodes, err := workspace.Scan(root)
	if err != nil {
		return false, err
	}
	if root == session.Root {
		session.Nodes = nodes
		return true, nil
	}
	transition := &transition{action: SwitchWorkspace, root: root, nodes: nodes, approved: make(map[*Document]confirmationApproval)}
	session.pending = transition
	if session.Pending() != nil {
		return false, nil
	}
	session.apply()
	return true, nil
}
func (session *Session) CloseWorkspace() (bool, error) {
	if session.pending != nil {
		return false, errors.New("another transition is pending")
	}
	if session.Root == "" && len(session.Nodes) == 0 {
		return false, nil
	}
	session.Root = ""
	session.Nodes = nil
	return true, nil
}
func (session *Session) RequestQuit() bool {
	return session.RequestQuitWithPending(nil)
}
func (session *Session) RequestQuitWithPending(projectedComposition func(*Document) bool) bool {
	if session.pending != nil {
		return false
	}
	next := &transition{action: Quit, approved: make(map[*Document]confirmationApproval), projectedComposition: projectedComposition}
	if projectedComposition != nil {
		next.pendingCompositions = make(map[*Document]bool)
		for _, document := range session.Tabs {
			if projectedComposition(document) {
				next.pendingCompositions[document] = true
			}
		}
	}
	session.pending = next
	if session.Pending() != nil {
		return false
	}
	session.pending = nil
	return true
}
func (session *Session) Resolve(decision Decision, saveAsPath string) (bool, error) {
	confirmation := session.Pending()
	if confirmation == nil {
		return false, errors.New("no confirmation is pending")
	}
	if decision == Cancel {
		session.pending = nil
		return false, nil
	}
	if decision == Save {
		index := session.indexOf(confirmation.Document)
		if err := session.Save(index, saveAsPath); err != nil {
			return false, err
		}
	} else if decision != Discard {
		return false, errors.New("invalid confirmation choice")
	}
	session.pending.approved[confirmation.Document] = confirmationApproval{editor: confirmation.Document.Editor, body: confirmation.Document.Editor.CommittedString()}
	if session.Pending() != nil {
		return false, nil
	}
	session.apply()
	return true, nil
}
func (session *Session) indexOf(document *Document) int {
	for index, candidate := range session.Tabs {
		if candidate == document {
			return index
		}
	}
	return -1
}
func (session *Session) apply() {
	transition := session.pending
	session.pending = nil
	switch transition.action {
	case CloseTab:
		session.close(transition.index)
	case SwitchWorkspace:
		session.Root = transition.root
		session.Nodes = transition.nodes
		session.Tabs = nil
		session.nextID = 0
		session.NewDocument()
	}
}
