package workspace

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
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

// H45: Front-matter-stripped word counts, academic gbt7714/apa citation styles,
// OpenBuffers overrides, and atomic symlink-safe SUMMARY.md persistence.
func TestH45BinderWordCountAcademicCitationsAndManifestPersistence(t *testing.T) {
	t.Run("DiscoverBinderChaptersWithInfo strips front matter from word counts", func(t *testing.T) {
		root := t.TempDir()
		if err := os.MkdirAll(filepath.Join(root, "chapters"), 0o755); err != nil {
			t.Fatal(err)
		}
		ch1 := "---\ntitle: Ignored Front Matter Words Here\ntags: [alpha, beta, gamma, delta]\nauthor: Nobody Counted\n---\n\n# 序章\n\n中文四字 hello world\n"
		ch2 := "# Chapter Two\n\nThree English words\n"
		if err := os.WriteFile(filepath.Join(root, "chapters/01-cn.md"), []byte(ch1), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "chapters/02-en.md"), []byte(ch2), 0o644); err != nil {
			t.Fatal(err)
		}

		info, err := DiscoverBinderChaptersWithInfo(root)
		if err != nil {
			t.Fatalf("DiscoverBinderChaptersWithInfo failed: %v", err)
		}
		if info.HasManifest || info.ManifestFile != "" || len(info.Chapters) != 2 {
			t.Fatalf("unexpected binder info: %+v", info)
		}
		// ch1 body: "# 序章\n\n中文四字 hello world\n" -> CJK: 序章中文四字 (6), Latin: hello, world (2) => 8 words.
		if info.Chapters[0].WordCount != 8 || info.Chapters[0].CJKCount != 6 {
			t.Fatalf("ch1 counts got words=%d cjk=%d, want 8/6", info.Chapters[0].WordCount, info.Chapters[0].CJKCount)
		}
		// ch2 body: "# Chapter Two\n\nThree English words\n" -> 5 Latin words, 0 CJK.
		if info.Chapters[1].WordCount != 5 || info.Chapters[1].CJKCount != 0 {
			t.Fatalf("ch2 counts got words=%d cjk=%d, want 5/0", info.Chapters[1].WordCount, info.Chapters[1].CJKCount)
		}
		if info.TotalWords != 13 || info.TotalCJK != 6 {
			t.Fatalf("totals got words=%d cjk=%d, want 13/6", info.TotalWords, info.TotalCJK)
		}
	})

	t.Run("CompileManuscriptWithOptions selects gbt7714 for zh and apa for en in academic preset and honors OpenBuffers", func(t *testing.T) {
		root := t.TempDir()
		bib := "@article{paper2025, title={Native Typography}, author={Alice Smith}, journal={Publishing Journal}, year={2025}}\n"
		if err := os.WriteFile(filepath.Join(root, "refs.bib"), []byte(bib), 0o644); err != nil {
			t.Fatal(err)
		}
		zhPath := filepath.Join(root, "01-zh.md")
		enPath := filepath.Join(root, "02-en.md")
		if err := os.WriteFile(zhPath, []byte("# 第一章\n\n磁盘旧正文 [@paper2025]。\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(enPath, []byte("# Introduction\n\nEnglish manuscript body referencing [@paper2025].\n"), 0o644); err != nil {
			t.Fatal(err)
		}

		zhChapters := []BinderChapter{{RelSlash: "01-zh.md", Title: "第一章", Included: true}}
		zhCompiled, err := CompileManuscriptWithOptions(root, zhChapters, CompileManuscriptOptions{
			BookTitle: "中文学术专著",
			Preset:    "academic",
			OpenBuffers: map[string]string{
				zhPath: "# 第一章\n\n内存未保存草稿引用 [@paper2025]。\n",
			},
		})
		if err != nil {
			t.Fatalf("CompileManuscriptWithOptions(zh) failed: %v", err)
		}
		zhText := string(zhCompiled)
		if !strings.Contains(zhText, "内存未保存草稿引用 [1]。") || strings.Contains(zhText, "磁盘旧正文") {
			t.Fatalf("OpenBuffers did not override disk content:\n%s", zhText)
		}
		if !strings.Contains(zhText, "## 参考文献") || !strings.Contains(zhText, "Native Typography[J]. Publishing Journal, 2025.") {
			t.Fatalf("expected GB/T 7714 bibliography in academic zh manuscript:\n%s", zhText)
		}

		enChapters := []BinderChapter{{RelSlash: "02-en.md", Title: "Introduction", Included: true}}
		enCompiled, err := CompileManuscriptWithOptions(root, enChapters, CompileManuscriptOptions{
			BookTitle: "English Academic Monograph",
			Preset:    "academic",
		})
		if err != nil {
			t.Fatalf("CompileManuscriptWithOptions(en) failed: %v", err)
		}
		enText := string(enCompiled)
		if !strings.Contains(enText, "## References") || !strings.Contains(enText, "Alice Smith. (2025). *Native Typography*. Publishing Journal.") {
			t.Fatalf("expected APA bibliography in academic en manuscript:\n%s", enText)
		}
	})

	t.Run("SaveBinderManifest writes atomically, rejects non-whitelist and symlinks, and round-trips order", func(t *testing.T) {
		root := t.TempDir()
		if err := os.MkdirAll(filepath.Join(root, "parts"), 0o755); err != nil {
			t.Fatal(err)
		}
		_ = os.WriteFile(filepath.Join(root, "parts/01 alpha.md"), []byte("# 第一节 Alpha\n\n正文一。\n"), 0o644)
		_ = os.WriteFile(filepath.Join(root, "parts/02-beta.md"), []byte("# 第二节 Beta\n\n正文二。\n"), 0o644)
		_ = os.WriteFile(filepath.Join(root, "parts/03-draft.md"), []byte("# 草稿\n\n未勾选。\n"), 0o644)

		// Whitelist enforcement.
		for _, bad := range []string{"../SUMMARY.md", "parts/SUMMARY.md", "other.md", "/tmp/SUMMARY.md"} {
			if err := SaveBinderManifest(root, bad, "Book", nil); !errors.Is(err, ErrOutsideWorkspace) {
				t.Fatalf("SaveBinderManifest(%q) err=%v, want ErrOutsideWorkspace", bad, err)
			}
		}

		// Save custom order (beta before alpha, draft excluded).
		desired := []BinderChapter{
			{RelSlash: "parts/02-beta.md", Title: "第二节 Beta", Included: true},
			{RelSlash: "parts/01 alpha.md", Title: "第一节 Alpha", Included: true},
			{RelSlash: "parts/03-draft.md", Title: "草稿", Included: false},
		}
		if err := SaveBinderManifest(root, "SUMMARY.md", "我的工程书稿", desired); err != nil {
			t.Fatalf("SaveBinderManifest failed: %v", err)
		}

		// Verify no leftover temp files.
		entries, err := os.ReadDir(root)
		if err != nil {
			t.Fatal(err)
		}
		for _, entry := range entries {
			if strings.HasPrefix(entry.Name(), ".markstack-binder-") {
				t.Fatalf("leftover temp manifest file: %s", entry.Name())
			}
		}

		// Re-discover must restore exact order and inclusion.
		info, err := DiscoverBinderChaptersWithInfo(root)
		if err != nil {
			t.Fatalf("re-discover failed: %v", err)
		}
		if !info.HasManifest || info.ManifestFile != "SUMMARY.md" || len(info.Chapters) != 3 {
			t.Fatalf("unexpected re-discovered binder info: %+v", info)
		}
		if info.Chapters[0].RelSlash != "parts/02-beta.md" || !info.Chapters[0].Included ||
			info.Chapters[1].RelSlash != "parts/01 alpha.md" || !info.Chapters[1].Included ||
			info.Chapters[2].RelSlash != "parts/03-draft.md" || info.Chapters[2].Included {
			t.Fatalf("round-trip order/inclusion mismatch: %+v", info.Chapters)
		}

		// Symlink escape refusal.
		if runtime.GOOS != "windows" {
			outsideDir := t.TempDir()
			outsideFile := filepath.Join(outsideDir, "secret.md")
			if err := os.WriteFile(outsideFile, []byte("DO NOT OVERWRITE"), 0o644); err != nil {
				t.Fatal(err)
			}
			linkPath := filepath.Join(root, "_binder.md")
			if err := os.Symlink(outsideFile, linkPath); err != nil {
				t.Fatal(err)
			}
			if err := SaveBinderManifest(root, "_binder.md", "Attack", desired); !errors.Is(err, ErrConflict) {
				t.Fatalf("SaveBinderManifest symlink target err=%v, want ErrConflict", err)
			}
			gotOutside, err := os.ReadFile(outsideFile)
			if err != nil || string(gotOutside) != "DO NOT OVERWRITE" {
				t.Fatalf("symlink target was modified: %q err=%v", gotOutside, err)
			}
		}
	})
}
