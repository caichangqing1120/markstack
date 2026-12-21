package command

import (
	"bytes"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/text"
	_ "markstack/cmd/markstack/editoradapter"
	"markstack/internal/richedit"
	"markstack/internal/session"
)

func check(t *testing.T, src string, r Result, want string) string {
	t.Helper()
	if r.Err != nil {
		t.Fatal(r.Err)
	}
	next := string(Apply([]byte(src), r.Patches))
	if next != want {
		t.Fatalf("got %q\nwant %q", next, want)
	}
	if e := r.Sel.Validate(next); e != nil {
		t.Fatal(e)
	}
	return next
}
func TestReplaceEntitiesAcrossLeavesAndCleanEmpty(t *testing.T) {
	src := `<p data-x='keep'>A &amp;<b class='bold'>B&lt;中</b><i title="yes">C&#x1f600;</i>D</p><!-- untouched -->`
	r := ReplaceBlockRange([]byte(src), 0, len("A &"), len("A &B<中C"), "<&", "\n")
	check(t, src, r, `<p data-x='keep'>A &amp;<b class='bold'>&lt;&amp;</b><i title="yes">&#x1f600;</i>D</p><!-- untouched -->`)
	r = ReplaceBlockRange([]byte(src), 0, len("A &"), len("A &B<中"), "", "\n")
	check(t, src, r, `<p data-x='keep'>A &amp;<i title="yes">C&#x1f600;</i>D</p><!-- untouched -->`)
	for _, raw := range []string{"&amp;", "&#38;", "&#x26;", "&lt;", "&quot;", "&#128512;", "&NotEqualTilde;"} {
		decoded := richedit.Parse([]byte("<p>" + raw + "</p>")).Blocks[0].Visible
		for off := 0; off <= len(decoded); off++ {
			pos, ok := richedit.RawOffsetAtVisible(raw, decoded, off)
			if ok && (pos < 0 || pos > len(raw)) {
				t.Fatal("bad entity mapping")
			}
		}
	}
}
func TestMultilineSplitSelectionAndMerge(t *testing.T) {
	for _, nl := range []string{"\n", "\r\n"} {
		src := `<p class='keep'>ab<b title='x'>cd</b>ef</p>` + nl + `<!--keep-->`
		r := InsertHTMLMultiline([]byte(src), 0, 1, 0, 5, "<x>\r\n中&", nl)
		check(t, src, r, `<p class='keep'>a&lt;x&gt;</p>`+nl+`<p>中&amp;f</p>`+nl+`<!--keep-->`)
		r = Split([]byte(src), 0, 1, 0, 5, nl)
		next := check(t, src, r, `<p class='keep'>a</p>`+nl+`<p>f</p>`+nl+`<!--keep-->`)
		check(t, next, MergeBackward([]byte(next), 1, nl), `<p class='keep'>af</p>`+nl+`<!--keep-->`)
	}
	for _, tc := range []struct{ src, want string }{
		{`<h2 id='keep'>ab</h2>`, `<h2 id='keep'>aX</h2>` + "\r\n" + `<p>Yb</p>`},
		{`<ul><li>ab</li><li>tail</li></ul>`, `<ul><li>aX</li>` + "\r\n" + `<li>Yb</li><li>tail</li></ul>`},
		{`<table><tr><td>ab</td></tr></table>`, `<table><tr><td>aX<br>Yb</td></tr></table>`},
	} {
		check(t, tc.src, InsertHTMLMultiline([]byte(tc.src), 0, 1, 0, 1, "X\nY", "\r\n"), tc.want)
	}
}
func TestEmptyParagraphAndCellMultiline(t *testing.T) {
	check(t, `<p><br></p>`, InsertHTMLMultiline([]byte(`<p><br></p>`), 0, 0, 0, 0, "X\nY", "\r\n"), "<p>X</p>\r\n<p>Y</p>")
	src := `<table><tr><td><br></td></tr></table>`
	next := check(t, src, InsertHTMLMultiline([]byte(src), 0, 0, 0, 0, "X\nY", "\r\n"), `<table><tr><td>X<br>Y</td></tr></table>`)
	check(t, next, ReplaceBlockRange([]byte(next), 0, 1, 2, "", "\r\n"), `<table><tr><td>XY</td></tr></table>`)
}

func TestCrossStyledSiblingDeletionAndProtectedGaps(t *testing.T) {
	src := `<p id='first'>a<b>bc</b></p>` + "\r\n" + `<h2>middle</h2>` + "\r\n" + `<p class='last'><i>de</i>f</p><!--tail-->`
	check(t, src, DeleteRange([]byte(src), 0, 2, 2, 1, "\r\n"), `<p id='first'>a<b>b</b><i>e</i>f</p><!--tail-->`)
	for _, gap := range []string{"<!--keep-->", "<custom data-x='keep'>opaque</custom>", "</li></ul><p>"} {
		s := `<p>a</p>` + gap + `<p>b</p>`
		r := DeleteRange([]byte(s), 0, 0, len(richedit.Parse([]byte(s)).Blocks)-1, 1, "\n")
		if r.Err == nil || len(r.Patches) > 0 {
			t.Fatalf("unsafe gap accepted %q", gap)
		}
	}
}
func TestInlineToggleAndLinkAttributes(t *testing.T) {
	src := `<p data-z='keep'>a<b class='bold'>bc</b><i>de</i>f</p><!--tail-->`
	r := ToggleHTMLInline([]byte(src), 0, 1, 5, "bold", "\n")
	if r.Err != nil {
		t.Fatal(r.Err)
	}
	next := string(Apply([]byte(src), r.Patches))
	b := richedit.Parse([]byte(next)).Blocks[0]
	if b.Visible != "abcdef" {
		t.Fatal(next)
	}
	for _, l := range b.Leaves {
		if strings.ContainsAny(l.Visible, "bcde") && !l.Bold {
			t.Fatalf("not bold: %q", next)
		}
	}
	r = ToggleHTMLInline([]byte(next), 0, 1, 5, "bold", "\n")
	if r.Err != nil {
		t.Fatal(r.Err)
	}
	for _, l := range richedit.Parse(Apply([]byte(next), r.Patches)).Blocks[0].Leaves {
		if strings.ContainsAny(l.Visible, "bcde") && l.Bold {
			t.Fatal("toggle did not remove bold")
		}
	}
	src = `<p>x<a class='keep' title="tip" href='https://old.test'>a&amp;b</a>z</p>`
	r = SetHTMLLink([]byte(src), 0, 1, 4, "https://new.test/?x=1&y=2", "\n")
	next = string(Apply([]byte(src), r.Patches))
	if r.Err != nil || !strings.Contains(next, `class='keep' title="tip" href="https://new.test/?x=1&amp;y=2"`) {
		t.Fatalf("link attrs lost: %q %v", next, r.Err)
	}
	if SetHTMLLink([]byte(src), 0, 1, 4, "javascript:bad()", "\n").Err == nil {
		t.Fatal("unsafe link accepted")
	}
}
func TestTableLastCellRowCommand(t *testing.T) {
	src := `<table><tr><td>A</td><td>B</td></tr></table><!-- keep -->`
	check(t, src, InsertTableRow([]byte(src), 1, "\r\n"), `<table><tr><td>A</td><td>B</td></tr>`+"\r\n"+`<tr><td><br></td><td><br></td></tr></table><!-- keep -->`)
}

func TestCorpusRandomCommandHistoryAndUntouchedBytes(t *testing.T) {
	files, e := filepath.Glob("../testdata/*.mh")
	if e != nil || len(files) == 0 {
		t.Fatal("missing corpus")
	}
	for _, file := range files {
		raw, e := os.ReadFile(file)
		if e != nil {
			t.Fatal(e)
		}
		for _, nl := range []string{"\n", "\r\n"} {
			t.Run(filepath.Base(file)+nl, func(t *testing.T) {
				t.Setenv("MARKSTACK_RECOVERY_PATH", filepath.Join(t.TempDir(), "recovery"))
				t.Setenv("MARKSTACK_SESSION_PATH", filepath.Join(t.TempDir(), "session"))
				source := normalized(string(raw), nl)
				source = strings.TrimPrefix(source, "\ufeff")
				original := "\ufeff" + source + nl + `<p data-random='  keep  '>A&amp;<b title='bold'>中B</b>C</p>` + nl + `<!-- unknown untouched -->` + `<custom data-exact='&amp;  x'>opaque</custom>`
				path := filepath.Join(t.TempDir(), "random.mh")
				if e := os.WriteFile(path, []byte(original), 0600); e != nil {
					t.Fatal(e)
				}
				s := session.New()
				d, e := s.Open(path)
				if e != nil {
					t.Fatal(e)
				}
				initial := d.Text()
				states := []string{initial}
				rng := rand.New(rand.NewSource(821))
				base := strings.Index(initial, `<p data-random=`)
				suffix := nl + `<!-- unknown untouched -->` + `<custom data-exact='&amp;  x'>opaque</custom>`
				for step := 0; step < 24; step++ {
					src := []byte(d.Text())
					doc := richedit.Parse(src)
					index := -1
					for i, b := range doc.Blocks {
						if b.Start == base {
							index = i
							break
						}
					}
					if index < 0 {
						t.Fatal("random target lost")
					}
					b := doc.Blocks[index]
					bounds := []int{0}
					for at := range b.Visible {
						if at > 0 {
							bounds = append(bounds, at)
						}
					}
					bounds = append(bounds, len(b.Visible))
					a, z := bounds[rng.Intn(len(bounds))], bounds[rng.Intn(len(bounds))]
					if a > z {
						a, z = z, a
					}
					var r Result
					switch rng.Intn(7) {
					case 0:
						r = ToggleHTMLInline(src, index, a, z, "italic", nl)
					case 1:
						r = SetHTMLLink(src, index, a, z, "https://example.test/?a=1&b=2", nl)
					case 4:
						r = InsertHTMLMultiline(src, index, a, index, z, "X<&\n中", nl)
					case 5:
						r = Split(src, index, a, index, z, nl)
					case 6:
						if index+1 < len(doc.Blocks) && doc.Blocks[index+1].Start < strings.Index(string(src), suffix) {
							r = DeleteRange(src, index, a, index+1, 0, nl)
						} else {
							r = ReplaceBlockRange(src, index, a, z, "", nl)
						}

					default:
						value := []string{"中", "<&", "", "😀"}[rng.Intn(4)]
						r = ReplaceBlockRange(src, index, a, z, value, nl)
					}
					if r.Err != nil {
						continue
					}
					next := Apply(src, r.Patches)
					if !bytes.Equal(src[:base], next[:base]) || !strings.HasSuffix(string(next), suffix) {
						t.Fatal("untouched bytes changed")
					}
					if len(r.Patches) == 0 {
						continue
					}
					patches := make([]session.Patch, len(r.Patches))
					for i, p := range r.Patches {
						patches[i] = session.Patch{Start: p.Start, End: p.End, Text: p.Text}
					}
					if e := d.ApplyPatches(patches, text.Range{}, text.Range{}); e != nil {
						t.Fatal(e)
					}
					if d.Text() != string(next) {
						t.Fatal("patch result mismatch")
					}
					states = append(states, d.Text())
				}
				if len(states) < 5 {
					t.Fatal("insufficient successful commands")
				}
				for i := len(states) - 2; i >= 0; i-- {
					if !d.Editor.Undo() || d.Text() != states[i] {
						t.Fatalf("undo step %d", i)
					}
				}
				if d.Editor.CanUndo() {
					t.Fatal("multiple history units per command")
				}
				for i := 1; i < len(states); i++ {
					if !d.Editor.Redo() || d.Text() != states[i] {
						t.Fatalf("redo step %d", i)
					}
				}
				if e := s.Save(s.Active, ""); e != nil {
					t.Fatal(e)
				}
				saved, e := os.ReadFile(path)
				if e != nil || !bytes.Equal(saved, append([]byte("\ufeff"), []byte(d.Text())...)) {
					t.Fatal("BOM/save mismatch")
				}
			})
		}
	}
}

func BenchmarkHTMLCommand(b *testing.B) {
	for _, size := range []int{10 * 1024, 100 * 1024} {
		src := []byte(`<p>A&amp;<b title='keep'>中文</b>tail</p>` + strings.Repeat("<p>untouched paragraph</p>\r\n", size/28) + `<custom data-x=' keep '>opaque</custom>`)
		b.Run(fmt.Sprint(size)+"/replace", func(b *testing.B) {
			b.ReportAllocs()
			for range b.N {
				r := ReplaceBlockRange(src, 0, 1, len("A&中"), "新<&", "\r\n")
				if r.Err != nil {
					b.Fatal(r.Err)
				}
			}
		})
		b.Run(fmt.Sprint(size)+"/paste100", func(b *testing.B) {
			b.ReportAllocs()
			value := strings.Repeat("新<&\n", 100)
			for range b.N {
				r := InsertHTMLMultiline(src, 0, 1, 0, len("A&中"), value, "\r\n")
				if r.Err != nil {
					b.Fatal(r.Err)
				}
			}
		})
	}
}
