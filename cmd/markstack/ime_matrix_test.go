//go:build vivahead

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
)

type imeStep struct {
	Preedit string
	Caret   int
	Commit  string
	Cancel  bool
}

func TestHeadlessIMEMatrix(t *testing.T) {
	contexts := []struct {
		name string
		doc  string
	}{
		{"paragraph", "普通段落内容。\n"},
		{"heading", "# 章节标题\n"},
		{"bullet", "- 列表条目\n"},
		{"task", "- [ ] 待办事项\n"},
		{"blockquote", "> 引用段落\n"},
		{"table", "| 列一 | 列二 |\n| --- | --- |\n| 单元格 | 数值 |\n"},
		{"codeblock", "```go\nfunc main() {}\n```\n"},
		{"footnote", "正文引用[^1]。\n\n[^1]: 脚注说明\n"},
		{"frontmatter", "---\ntitle: 测试\n---\n\n正文。\n"},
		{"inlinemath", "公式 $a + b = c$ 后继续。\n"},
	}

	scenarios := []struct {
		name  string
		steps []imeStep
		want  string
	}{
		{"normal_pinyin", []imeStep{{Preedit: "ni", Caret: 2}, {Preedit: "nihao", Caret: 5}, {Commit: "你好"}}, "你好"},
		{"consecutive_commit", []imeStep{{Preedit: "mo", Caret: 2}, {Commit: "墨"}, {Preedit: "zhan", Caret: 4}, {Commit: "栈"}}, "墨栈"},
		{"candidate_switch", []imeStep{{Preedit: "shuru", Caret: 5}, {Preedit: "输入", Caret: 2}, {Commit: "输入法"}}, "输入法"},
		{"esc_cancel", []imeStep{{Preedit: "quxiao", Caret: 6}, {Cancel: true}}, ""},
		{"blur_during_preedit", []imeStep{{Preedit: "shijiao", Caret: 7}, {Cancel: true}}, ""},
	}

	modes := []struct {
		name string
		mode viewMode
	}{
		{"source", editMode},
		{"rendered", renderedMode},
	}

	tmpDir := t.TempDir()
	state, hs, driver, _ := openV05HeadlessSession(t, 1120, 740)
	t.Cleanup(state.shutdownBackground)

	for _, mode := range modes {
		for _, ctx := range contexts {
			for _, sc := range scenarios {
				t.Run(mode.name+"/"+ctx.name+"/"+sc.name, func(t *testing.T) {
					path := filepath.Join(tmpDir, mode.name+"-"+ctx.name+"-"+sc.name+".md")
					if err := os.WriteFile(path, []byte(ctx.doc), 0o644); err != nil {
						t.Fatal(err)
					}
					if _, err := state.session.Open(path); err != nil {
						t.Fatal(err)
					}
					doc := state.session.Current()
					state.mode = mode.mode
					state.resetDocumentView()
					_ = hs.Frame()

					ed := doc.Editor
					ed.MoveTo(ed.RuneCount(), false)
					before := doc.Text()

					for _, st := range sc.steps {
						switch {
						case st.Preedit != "":
							if mode.mode == editMode {
								_, _ = state.onMarkdownSourceTextEvent(app.TextEvent{Kind: app.TextSetMarked, Text: st.Preedit})
							} else {
								ed.SetMarkedText(st.Preedit, ed.Selection())
							}
							// Uncommitted preedit MUST NEVER reach disk, even when autosave attempts to save!
							state.saveActive(false)
							diskBytes, err := os.ReadFile(path)
							if err != nil {
								t.Fatal(err)
							}
							if strings.Contains(string(diskBytes), st.Preedit) && !strings.Contains(before, st.Preedit) {
								t.Fatalf("uncommitted preedit %q leaked to disk: %q", st.Preedit, string(diskBytes))
							}
							// External disk change during preedit must not corrupt composition or panic.
							if sc.name == "candidate_switch" {
								state.observeDisk(doc, false)
							}
						case st.Cancel:
							if mode.mode == editMode {
								_, _ = state.onMarkdownSourceTextEvent(app.TextEvent{Kind: app.TextCancelComposition})
							} else {
								ed.CancelComposition()
							}
						case st.Commit != "":
							if mode.mode == editMode {
								_, _ = state.onMarkdownSourceTextEvent(app.TextEvent{Kind: app.TextInsert, Text: st.Commit})
							} else {
								ed.Insert(st.Commit)
							}
						}
					}

					_ = driver.Snapshot()
					got := doc.Text()
					want := before + sc.want
					if got != want {
						t.Fatalf("after IME scenario got %q, want %q", got, want)
					}
					if ed.Caret() < 0 || ed.Caret() > ed.RuneCount() {
						t.Fatalf("invalid caret %d (runeCount=%d)", ed.Caret(), ed.RuneCount())
					}
					if sc.want != "" {
						// Save committed text succeeds cleanly.
						state.saveActive(false)
						saved, err := os.ReadFile(path)
						if err != nil || string(saved) != want {
							t.Fatalf("saved disk text = %q (err=%v), want %q", string(saved), err, want)
						}
					}
					// Undo restores cleanly without panic.
					for range 4 {
						if doc.Text() == before || !ed.CanUndo() {
							break
						}
						ed.Undo()
					}
					if doc.Text() != before {
						t.Fatalf("undo failed to restore %q, got %q", before, doc.Text())
					}
				})
			}
		}
	}
}
