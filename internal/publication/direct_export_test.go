package publication

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"markstack/internal/workspace"
)

func TestDirectExportHonorsCancellationAndProtectsTemplates(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "out.html")
	source := []byte("# Draft\r\n")
	req := DirectExport{DocKind: workspace.MarkdownKind, Source: source, TargetPath: path, Templates: TemplateGuard{prefix: "protected"}}
	var rendered, writes int
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	worker := ExportWorker{
		Render: func(_ context.Context, _ DirectExport, body []byte, _ func(string) ([]byte, error)) ([]byte, string, error) {
			rendered++
			if string(body) != string(source) {
				t.Fatalf("mutated source %q", body)
			}
			cancel()
			return []byte("result"), "suffix", nil
		},
		Write: func(_ context.Context, _ string, _ []byte) workspace.ExportWriteResult {
			writes++
			return workspace.ExportWriteResult{State: workspace.ExportCommitted}
		},
	}
	out := req.Execute(ctx, worker)
	if out.WriteRes.State != workspace.ExportUncommitted || !out.CanceledBeforeCommit || !errors.Is(out.WriteRes.Err, context.Canceled) || rendered != 1 || writes != 0 {
		t.Fatalf("post-render cancellation %+v", out)
	}
	out = req.Execute(ctx, worker)
	if rendered != 1 || writes != 0 || !out.CanceledBeforeCommit {
		t.Fatal("ran a canceled worker", out)
	}
	if err := os.WriteFile(path, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	req.Templates.files = []string{path}
	out = req.Execute(t.Context(), worker)
	if out.WriteRes.Err == nil || writes != 0 || out.RenderErr != nil {
		t.Fatalf("overwrote template %+v", out)
	}
	req.Templates.files = nil
	out = req.Execute(t.Context(), worker)
	if out.WriteRes.State != workspace.ExportCommitted || out.MsgSuffix != "suffix" || writes != 1 {
		t.Fatal(out)
	}
}
