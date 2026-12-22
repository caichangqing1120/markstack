package publication

import (
	"bytes"
	"testing"

	"markstack/internal/session"
)

func TestRenderWithoutWindowUsesOnlySnapshot(t *testing.T) {
	prefs := session.DefaultPreferences()
	opts := DefaultSettings(prefs)
	opts.Target = HTML
	source := "# 测试\n\ntext\n"
	job := Build{Source: source, Original: source, Title: "chapter", Options: opts, Prefs: prefs}
	output, err := job.Render(t.Context())
	if err != nil || !bytes.Contains(output.Data, []byte("测试")) || job.Source != source {
		t.Fatalf("render: bytes=%d err=%v", len(output.Data), err)
	}
}
