package workspace

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBinderDiscoverAndCompileManuscript(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "chapters"), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(root, "SUMMARY.md"), []byte("# 目录\n- [绪论](chapters/02-intro.md)\n- [架构设计](chapters/01-arch.md)\n"), 0o644)
	_ = os.WriteFile(filepath.Join(root, "chapters/02-intro.md"), []byte("# 绪论\n\n欢迎阅读 [@knuth1984]。\n\n![架构图](../assets/arch.png)\n"), 0o644)
	_ = os.WriteFile(filepath.Join(root, "chapters/01-arch.md"), []byte("# 架构设计\n\n核心数据流章节。\n"), 0o644)
	_ = os.WriteFile(filepath.Join(root, "notes.md"), []byte("# 零散随笔\n"), 0o644)
	_ = os.WriteFile(filepath.Join(root, "refs.bib"), []byte("@book{knuth1984, title={The TeXbook}, author={Donald Knuth}, year={1984}}\n"), 0o644)

	chapters, err := DiscoverBinderChapters(root)
	if err != nil || len(chapters) != 3 {
		t.Fatalf("DiscoverBinderChapters got %d chapters, err=%v", len(chapters), err)
	}
	if chapters[0].RelSlash != "chapters/02-intro.md" || !chapters[0].Included ||
		chapters[1].RelSlash != "chapters/01-arch.md" || !chapters[1].Included ||
		chapters[2].RelSlash != "notes.md" || chapters[2].Included {
		t.Fatalf("unexpected chapter ordering/inclusion: %+v", chapters)
	}

	compiled, err := CompileManuscript(root, chapters, "墨栈技术白皮书", "参考文献")
	if err != nil {
		t.Fatalf("CompileManuscript failed: %v", err)
	}
	text := string(compiled)
	if !strings.Contains(text, "# 墨栈技术白皮书") ||
		!strings.Contains(text, "欢迎阅读 [1]。") ||
		!strings.Contains(text, "![架构图](assets/arch.png)") ||
		!strings.Contains(text, "## 参考文献") ||
		strings.Contains(text, "零散随笔") {
		t.Fatalf("unexpected compiled manuscript:\n%s", text)
	}
}
