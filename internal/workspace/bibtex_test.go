package workspace

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBibTeXLoadAndExpandCitations(t *testing.T) {
	root := t.TempDir()
	bib := `@article{vaswani2017,
  title = {Attention Is All You Need},
  author = {Vaswani, Ashish and Shazeer, Noam and Parmar, Niki and Uszkoreit, Jakob},
  journal = {NeurIPS},
  year = {2017}
}
@book{knuth1984,
  title = "The {TeX}book",
  author = "Donald E. Knuth",
  publisher = "Addison-Wesley",
  year = 1984
}
`
	if err := os.WriteFile(filepath.Join(root, "refs.bib"), []byte(bib), 0o644); err != nil {
		t.Fatal(err)
	}
	entries, err := LoadWorkspaceBibTeX(root)
	if err != nil || len(entries) != 2 {
		t.Fatalf("LoadWorkspaceBibTeX got %d entries, err=%v", len(entries), err)
	}

	md := "# 论文综述\n\n排版系统参考 [@knuth1984]，现代架构见 [@vaswani2017; @knuth1984]。\n\n```\n[@vaswani2017]\n```\n"
	expanded := string(ExpandCitations([]byte(md), entries, "参考文献"))
	if !strings.Contains(expanded, "排版系统参考 [1]，现代架构见 [2, 1]。") {
		t.Fatalf("unexpected inline numbering:\n%s", expanded)
	}
	if !strings.Contains(expanded, "```\n[@vaswani2017]\n```") {
		t.Fatalf("fenced code citation should remain literal:\n%s", expanded)
	}
	if !strings.Contains(expanded, "## 参考文献") || !strings.Contains(expanded, "1. Donald E. Knuth. *The TeXbook*.") || !strings.Contains(expanded, "2. Vaswani, Ashish et al. *Attention Is All You Need*. NeurIPS. 2017.") {
		t.Fatalf("missing bibliography entries:\n%s", expanded)
	}
}
