package session

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"markstack/internal/liststyle"
	"markstack/internal/privatefile"
)

// The file name and digest deliberately contain neither document path nor
// prose. Only known, bounded choices for this exact saved content can load.
type listSnapshot struct {
	Digest string             `json:"digest"`
	Groups []liststyle.Choice `json:"groups"`
}

func (j *listJournal) location(path string, write bool) (*os.Root, string, error) {
	root, _, err := j.store.openRoot(write, nil)
	if err != nil {
		return nil, "", err
	}
	name := fmt.Sprintf("lists-%x.json", sha256.Sum256([]byte(filepath.Clean(path))))
	return root, name, nil
}
func (j *listJournal) load(path string) {
	root, name, err := j.location(path, false)
	if err != nil || root == nil {
		return
	}
	defer root.Close()
	data, err := privatefile.Read(root, name, maxPreferencesBytes)
	if err != nil {
		return
	}
	var snapshot listSnapshot
	if json.Unmarshal(data, &snapshot) != nil ||
		snapshot.Digest != fmt.Sprintf("%x", sha256.Sum256([]byte(j.view.Source))) ||
		len(snapshot.Groups) != len(j.view.Groups) {
		return
	}
	for i, c := range snapshot.Groups {
		if c.ID == "" || !liststyle.Valid(c.ID, j.view.Groups[i].Ordered) || c.Continue && (j.view.Next(i) < 0 || j.view.Items[j.view.Groups[i].First].Number != j.view.Next(i)) {
			return
		}
	}
	j.view.Choices = snapshot.Groups
	j.changed = true
}

// Presentation metadata has its own failure channel. A completed document
// save must never be reported as failed because of a private settings file.
func (d *Document) TakeListSaveWarning() bool {
	if d == nil || d.lists == nil || !d.lists.saveWarning {
		return false
	}
	d.lists.saveWarning = false
	return true
}

func (d *Document) persistLists() {
	j := d.lists
	if j == nil || j.store == nil || !j.changed || d.Path == "" || d.ReadOnly() || d.Composing() || d.Text() != d.saved {
		return
	}
	d.refreshListView(nil)
	j.saveWarning = j.save(d.Path) != nil
}

func (j *listJournal) save(path string) error {
	root, name, err := j.location(path, true)
	if err != nil {
		return err
	}
	defer root.Close()
	payload, err := json.Marshal(listSnapshot{fmt.Sprintf("%x", sha256.Sum256([]byte(j.view.Source))), j.view.Choices})
	if err != nil {
		return err
	}
	if len(payload) > maxPreferencesBytes {
		return privatefile.ErrTooLarge
	}
	return privatefile.Replace(root, name, payload)
}
