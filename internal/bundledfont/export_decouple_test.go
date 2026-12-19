package bundledfont_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"markstack/internal/bundledfont"
	"markstack/internal/exportdocx"
	"markstack/internal/exportpdf"
	"markstack/internal/exportpng"
)

func TestH10ConcurrentMultiFormatExportPreservesReadOnlyFont(t *testing.T) {
	shared, err := bundledfont.Load()
	if err != nil {
		t.Fatalf("bundledfont.Load: %v", err)
	}
	delegated, err := exportpdf.BundledFont()
	if err != nil {
		t.Fatalf("exportpdf.BundledFont: %v", err)
	}
	if len(shared) == 0 || len(shared) != len(delegated) || &shared[0] != &delegated[0] {
		t.Fatalf("exportpdf.BundledFont did not delegate to bundledfont.Load singleton")
	}

	sample := []byte("# 跨平台中文导出测试\n\n" +
		"包含繁简字符、全角标点「引号」、长文排版与行内公式 $E=mc^2$。\n\n" +
		"```mermaid\nflowchart LR\n  写作 --> 排版 --> 出版\n```\n")

	const goroutines = 6
	var wg sync.WaitGroup
	errCh := make(chan error, goroutines*3)
	for range goroutines {
		wg.Add(3)
		go func() {
			defer wg.Done()
			font, err := exportpdf.BundledFont()
			if err != nil {
				errCh <- err
				return
			}
			out, err := exportpdf.RenderMarkdown(sample, nil, font)
			if err != nil {
				errCh <- err
				return
			}
			if !bytes.HasPrefix(out, []byte("%PDF-")) {
				errCh <- errInvalidFormat("pdf")
			}
		}()
		go func() {
			defer wg.Done()
			out, err := exportdocx.RenderMarkdown(sample, nil)
			if err != nil {
				errCh <- err
				return
			}
			if !bytes.HasPrefix(out, []byte("PK")) {
				errCh <- errInvalidFormat("docx")
			}
		}()
		go func() {
			defer wg.Done()
			out, err := exportpng.RenderMarkdown(sample, nil)
			if err != nil {
				errCh <- err
				return
			}
			if !bytes.HasPrefix(out, []byte("\x89PNG\r\n\x1a\n")) {
				errCh <- errInvalidFormat("png")
			}
		}()
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatalf("concurrent multi-format export failed: %v", err)
	}

	after := sha256.Sum256(shared)
	if actual := hex.EncodeToString(after[:]); actual != bundledfont.Digest {
		t.Fatalf("shared bundled font bytes were mutated during export: sha256=%s want=%s", actual, bundledfont.Digest)
	}
}

type errInvalidFormat string

func (e errInvalidFormat) Error() string { return "invalid " + string(e) + " output header" }

func TestH25ExportDocxAndExportPNGDoNotDependOnExportPDF(t *testing.T) {
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	for _, pkg := range []string{"./internal/exportdocx", "./internal/exportpng"} {
		cmd := exec.Command("go", "list", "-deps", pkg)
		cmd.Dir = repoRoot
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("go list -deps %s failed: %v\n%s", pkg, err, out)
		}
		hasBundledFont := false
		for _, dep := range strings.Fields(string(out)) {
			if dep == "markstack/internal/exportpdf" || strings.HasPrefix(dep, "markstack/internal/exportpdf/") {
				t.Fatalf("package %s must not depend on exportpdf in production, found %q", pkg, dep)
			}
			if dep == "markstack/internal/bundledfont" {
				hasBundledFont = true
			}
		}
		if !hasBundledFont {
			t.Fatalf("package %s does not depend on markstack/internal/bundledfont", pkg)
		}
	}
}
