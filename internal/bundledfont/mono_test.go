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

	"markstack/assets"
	"markstack/internal/bundledfont"
	"markstack/internal/exportpdf"
)

func TestH31MonoSingletonReadOnlyAndZeroVivaDeps(t *testing.T) {
	reg := bundledfont.MonoRegular()
	bold := bundledfont.MonoBold()
	if len(reg) == 0 || len(bold) == 0 {
		t.Fatalf("expected non-empty JetBrains Mono fonts, got reg=%d bold=%d", len(reg), len(bold))
	}
	if sum := sha256.Sum256(reg); hex.EncodeToString(sum[:]) != bundledfont.MonoRegularDigest {
		t.Fatalf("MonoRegular digest mismatch: %x", sum)
	}
	if sum := sha256.Sum256(bold); hex.EncodeToString(sum[:]) != bundledfont.MonoBoldDigest {
		t.Fatalf("MonoBold digest mismatch: %x", sum)
	}

	// Verify zero duplicate embedding between internal/bundledfont and assets.
	desktopFonts := assets.BundledCodeFonts()
	if len(desktopFonts) != 2 {
		t.Fatalf("assets.BundledCodeFonts() len = %d, want 2", len(desktopFonts))
	}
	if &reg[0] != &desktopFonts[0][0] || &bold[0] != &desktopFonts[1][0] {
		t.Fatal("assets.BundledCodeFonts() does not share backing singleton with internal/bundledfont")
	}

	// Verify MonoCoversRune covers ASCII and excludes CJK / supplementary planes.
	for _, wantCovered := range []rune{' ', 'A', 'z', '0', '_', '{', '}'} {
		if !bundledfont.MonoCoversRune(wantCovered) {
			t.Fatalf("expected JetBrains Mono to cover %q (U+%04X)", wantCovered, wantCovered)
		}
	}
	for _, wantMissing := range []rune{'中', '文', '，', 0x20BB7, -1} {
		if bundledfont.MonoCoversRune(wantMissing) {
			t.Fatalf("expected JetBrains Mono NOT to cover U+%04X", wantMissing)
		}
	}

	// Verify internal/bundledfont has zero dependency on viva or cmd/markstack.
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("go", "list", "-deps", "./internal/bundledfont")
	cmd.Dir = repoRoot
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go list -deps ./internal/bundledfont failed: %v\n%s", err, out)
	}
	for _, dep := range strings.Fields(string(out)) {
		if strings.Contains(dep, "github.com/vivaui/viva") || strings.HasPrefix(dep, "markstack/cmd/") {
			t.Fatalf("internal/bundledfont must not depend on GUI/cmd packages, found %q", dep)
		}
	}

	// 6 concurrent PDF exports containing both code and CJK text.
	primary, err := bundledfont.Load()
	if err != nil {
		t.Fatal(err)
	}
	sample := []byte("# 等宽代码测试\n\n行内代码 `foo中文bar` 与 **`boldCode`**。\n\n```go\n// 中文注释\nfunc main() { println(\"hello\") }\n```\n\n```\nplain ascii + 中文\n```\n")
	const goroutines = 6
	var wg sync.WaitGroup
	errCh := make(chan error, goroutines)
	for range goroutines {
		wg.Add(1)
		go func() {
			defer wg.Done()
			pdfBytes, err := exportpdf.RenderMarkdown(sample, nil, primary)
			if err != nil {
				errCh <- err
				return
			}
			if !bytes.HasPrefix(pdfBytes, []byte("%PDF-")) {
				errCh <- errInvalidFormat("pdf")
				return
			}
			if !bytes.Contains(pdfBytes, []byte("/BaseFont /utf8codemono\n")) {
				errCh <- errInvalidFormat("missing-CodeMono")
				return
			}
			if !bytes.Contains(pdfBytes, []byte("/BaseFont /utf8codemonoB\n")) {
				errCh <- errInvalidFormat("missing-CodeMonoBold")
				return
			}
			if !bytes.Contains(pdfBytes, []byte("/BaseFont /utf8unicode\n")) {
				errCh <- errInvalidFormat("missing-Unicode")
				return
			}
		}()
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatalf("concurrent PDF export failed: %v", err)
	}

	// Verify read-only singleton bytes were not mutated by fpdf.
	if sum := sha256.Sum256(reg); hex.EncodeToString(sum[:]) != bundledfont.MonoRegularDigest {
		t.Fatalf("MonoRegular mutated after concurrent export: %x", sum)
	}
	if sum := sha256.Sum256(bold); hex.EncodeToString(sum[:]) != bundledfont.MonoBoldDigest {
		t.Fatalf("MonoBold mutated after concurrent export: %x", sum)
	}
}
