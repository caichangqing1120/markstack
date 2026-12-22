package publication

import (
	"path/filepath"
	"testing"

	"markstack/internal/session"
	"markstack/internal/workspace"
)

func TestProfileMovesWithItsDocument(t *testing.T) {
	base := t.TempDir()
	store := &session.PreferencesStore{Path: filepath.Join(base, "private", "settings.json")}
	prefs := session.DefaultPreferences()
	settings := DefaultSettings(prefs)
	settings.Target = DOCX
	from, to := filepath.Join(base, "drafts"), filepath.Join(base, "book")
	doc := &session.Document{Path: filepath.Join(from, "章.md"), Kind: workspace.MarkdownKind}
	if err := SaveProfile(store, doc, settings); err != nil {
		t.Fatal(err)
	}
	MoveProfiles(store, from, to, []workspace.Node{{Path: doc.Path}})
	if got := LoadProfile(store, prefs, doc); got != DefaultSettings(prefs) {
		t.Fatalf("old profile: %+v", got)
	}
	doc.Path = filepath.Join(to, "章.md")
	if got := LoadProfile(store, prefs, doc); got.Target != DOCX {
		t.Fatalf("moved profile: %+v", got)
	}
}

func TestProofCoordinatesPreserveRepeatedAndUnmappedLines(t *testing.T) {
	got := ProofSourceOffsets([]int{0, 3, 3, -1}, []byte("AB\nCD\n"), "中文\nCD\n")
	if len(got) != 4 || got[0] != 0 || got[1] != 7 || got[2] != 7 || got[3] != -1 {
		t.Fatalf("offsets=%v", got)
	}
	f := ProofFindings{Issues: []Issue{{Kind: "task"}}, OmittedPageIssues: 2}
	if f.FindingCount() != 3 {
		t.Fatal("truncated proof lost omitted issues")
	}
}
