package command_test

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/vivaui/viva/text"
	_ "markstack/cmd/markstack/editoradapter"
	"markstack/internal/editing"
	"markstack/internal/markdownedit"
	"markstack/internal/markdownedit/command"
	"markstack/internal/markdownsyntax"
	"markstack/internal/session"
)

func TestCenterHeadingCommandMerge(t *testing.T) {
	const marker = markdownsyntax.CenterHeadingMarker
	for _, nl := range []string{"\n", "\r\n"} {
		for _, closing := range []string{"", " #"} {
			tail := marker + closing
			cases := []struct {
				name, source, want string
				a, b               int
				run                func([]byte, editing.Selection, string) command.Result
			}{
				{"split middle", "# abcd" + tail + "\n\nTail\n", "# ab" + tail + "\n\ncd\n\nTail\n", 4, 4, command.Split},
				{"split end", "# abcd" + tail + "\n\nTail\n", "# abcd" + tail + "\n\n\n\nTail\n", 6, 6, command.Split},
				{"split styled", "# **abcd**" + tail + "\n\nTail\n", "# **ab**" + tail + "\n\n**cd**\n\nTail\n", 6, 6, command.Split},
				{"split start", "# abcd" + tail + "\n\nTail\n", "\n\n# abcd" + tail + "\n\nTail\n", 2, 2, command.Split},
				{"level", "# abcd" + tail + "\n\nTail\n", "### abcd" + tail + "\n\nTail\n", 4, 4, func(s []byte, p editing.Selection, n string) command.Result {
					return command.SetBlockKind(s, p, markdownedit.Heading, 3, n)
				}},
				{"paragraph", "# abcd" + tail + "\n\nTail\n", "abcd\n\nTail\n", 4, 4, func(s []byte, p editing.Selection, n string) command.Result {
					return command.SetBlockKind(s, p, markdownedit.Paragraph, 0, n)
				}},
				{"quote", "# abcd" + tail + "\n\nTail\n", "> abcd\n\nTail\n", 4, 4, func(s []byte, p editing.Selection, n string) command.Result {
					return command.SetBlockKind(s, p, markdownedit.Quote, 0, n)
				}},
				{"insert end", "# abcd" + tail + "\n\nTail\n", "# abcdX" + tail + "\n\nTail\n", 6, 6, func(s []byte, p editing.Selection, n string) command.Result { return command.InsertText(s, p, "X", n) }},
				{"bold", "# abcd" + tail + "\n\nTail\n", "# **abcd**" + tail + "\n\nTail\n", 2, 6, func(s []byte, p editing.Selection, n string) command.Result {
					return command.ToggleInline(s, p, command.Strong, n)
				}},
				{"link", "# abcd" + tail + "\n\nTail\n", "# [abcd](https://example.com)" + tail + "\n\nTail\n", 2, 6, func(s []byte, p editing.Selection, n string) command.Result {
					return command.SetLink(s, p, "https://example.com", n)
				}},
				{"cross style", "# a**bc**d" + tail + "\n\nTail\n", "# **abcd**" + tail + "\n\nTail\n", 2, 10, func(s []byte, p editing.Selection, n string) command.Result {
					return command.ToggleInline(s, p, command.Strong, n)
				}},
				{"delete visible", "# abcd" + tail + "\n\nTail\n", "# " + tail + "\n\nTail\n", 2, 6, command.DeleteRange},
				{"merge paragraph", "# ab" + tail + "\n\ncd\n\nTail\n", "# abcd" + tail + "\n\nTail\n", len("# ab" + tail + "\n\n"), len("# ab" + tail + "\n\n"), command.MergeBackward},
				{"cross delete from heading", "# ab" + tail + "\n\ncd\n\nTail\n", "# ad" + tail + "\n\nTail\n", 3, len("# ab" + tail + "\n\nc"), command.DeleteRange},
				{"cross delete to heading", "ab\n\n# cd" + tail + "\n\nTail\n", "ad\n\nTail\n", 1, len("ab\n\n# c"), command.DeleteRange},
				{"merge centered into paragraph", "ab\n\n# cd" + tail + "\n\nTail\n", "abcd\n\nTail\n", 6, 6, command.MergeBackward},
				{"split selection", "# abcd" + tail + "\n\nTail\n", "# a" + tail + "\n\nd\n\nTail\n", 3, 5, command.Split},
				{"paste multiline", "# abcd" + tail + "\n\nTail\n", "# ab" + tail + "\n\nx\n\ny\n\n# cd\n\nTail\n", 4, 4, func(s []byte, p editing.Selection, n string) command.Result {
					return command.InsertMarkdown(s, p, "x\n\ny", n)
				}},
				{"insert multiline", "# abcd" + tail + "\n\nTail\n", "# ab" + tail + "\n\nx\n\ny\n\n# cd\n\nTail\n", 4, 4, func(s []byte, p editing.Selection, n string) command.Result {
					return command.InsertText(s, p, "x\n\ny", n)
				}},
				{"bold through metadata", "# abcd" + tail + "\n\nTail\n", "# **abcd**" + tail + "\n\nTail\n", 2, len("# abcd" + tail), func(s []byte, p editing.Selection, n string) command.Result {
					return command.ToggleInline(s, p, command.Strong, n)
				}},
				{"indent", "# abcd" + tail + "\n\nTail\n", "  # abcd" + tail + "\n\nTail\n", 4, 4, func(s []byte, p editing.Selection, n string) command.Result { return command.Indent(s, p, 1, n) }},
			}
			for _, tc := range cases {
				t.Run(strings.ReplaceAll(nl, "\r", "CR")+closing+tc.name, func(t *testing.T) {
					src := []byte(strings.ReplaceAll(tc.source, "\n", nl))
					want := []byte(strings.ReplaceAll(tc.want, "\n", nl))
					a := tc.a + strings.Count(tc.source[:tc.a], "\n")*(len(nl)-1)
					b := tc.b + strings.Count(tc.source[:tc.b], "\n")*(len(nl)-1)
					sel := editing.TextSelection(a, b)
					r := tc.run(src, sel, nl)
					if r.Err != nil {
						t.Fatal(r.Err)
					}
					got := command.Apply(src, r.Patches)
					if !bytes.Equal(got, want) {
						t.Fatalf("got %q want %q", got, want)
					}
					if err := r.Sel.Validate(string(got)); err != nil {
						t.Fatal(err)
					}
					for _, in := range markdownedit.ParseInlines(got) {
						if bytes.Contains(got[in.Span.Start:in.Span.End], []byte(marker)) {
							t.Fatalf("alignment became inline style: %+v", in)
						}
					}
					// Every command is one native history unit and preserves the disk BOM.
					path := filepath.Join(t.TempDir(), "center.md")
					disk := append([]byte{0xef, 0xbb, 0xbf}, src...)
					if err := os.WriteFile(path, disk, 0600); err != nil {
						t.Fatal(err)
					}
					sess := session.New()
					d, err := sess.Open(path)
					if err != nil {
						t.Fatal(err)
					}
					d.Editor.ClearHistory()
					var patches []session.Patch
					for _, p := range r.Patches {
						patches = append(patches, session.Patch{Start: p.Start, End: p.End, Text: p.Text})
					}
					before := text.Range{Start: utf8.RuneCount(src[:a]), End: utf8.RuneCount(src[:b])}
					after := text.Range{Start: utf8.RuneCount(got[:r.Sel.Anchor]), End: utf8.RuneCount(got[:r.Sel.Head])}
					if err := d.ApplyPatches(patches, before, after); err != nil {
						t.Fatal(err)
					}
					if !d.Editor.Undo() || d.Text() != string(src) {
						t.Fatalf("undo = %q", d.Text())
					}
					if !d.Editor.Redo() || d.Text() != string(want) {
						t.Fatalf("redo = %q", d.Text())
					}
					if err := sess.Save(sess.Active, ""); err != nil {
						t.Fatal(err)
					}
					saved, err := os.ReadFile(path)
					if err != nil || !bytes.Equal(saved, append([]byte{0xef, 0xbb, 0xbf}, want...)) {
						t.Fatalf("save = %q, %v", saved, err)
					}
				})
			}
		}
	}
}

func TestCenterHeadingParsePathsAndLocator(t *testing.T) {
	for _, source := range []string{
		"# Title" + markdownsyntax.CenterHeadingMarker + "\n\nTail\n",
		"\ufeff## **中文**" + markdownsyntax.CenterHeadingMarker + " #\r\n\r\nTail\r\n",
		"# " + markdownsyntax.CenterHeadingMarker + "\n\nTail\n",
		"  # Title" + markdownsyntax.CenterHeadingMarker + "\n\nTail\n",
	} {
		src := []byte(source)
		blocks := markdownedit.Parse(src)
		projection := markdownedit.ParseProjection(src)
		l := markdownedit.NewLocator(src)
		if !reflect.DeepEqual(blocks, projection.Blocks) {
			t.Fatalf("Parse/Projection mismatch: %+v / %+v", blocks, projection.Blocks)
		}
		if !reflect.DeepEqual(markdownedit.ParseInlines(src), projection.Inlines) {
			t.Fatal("inline parse paths diverge")
		}
		if len(l.Blocks) != 2 || strings.Contains(l.Blocks[0].Visible, "markstack:") {
			t.Fatalf("hidden text leaked: %+v", l.Blocks)
		}
		marker := strings.Index(source, markdownsyntax.CenterHeadingMarker)
		for v := 0; v <= len(l.Blocks[0].Visible); v++ {
			if !utf8.ValidString(l.Blocks[0].Visible[:v]) {
				continue
			}
			s := l.VisibleToSource(0, v)
			if s > marker || l.SourceToVisible(0, s) != v {
				t.Fatalf("locator %d -> %d, marker %d", v, s, marker)
			}
		}
		for _, in := range projection.Inlines {
			if in.Span.Start < marker+len(markdownsyntax.CenterHeadingMarker) && in.Span.End > marker {
				t.Fatalf("hidden alignment became inline: %+v", in)
			}
		}
	}
}

func TestCenterHeadingProtectedOffsetsAndIndent(t *testing.T) {
	source := []byte("  # abc" + markdownsyntax.CenterHeadingMarker + "\n\nTail\n")
	at := bytes.Index(source, []byte(markdownsyntax.CenterHeadingMarker)) + 5
	r := command.InsertText(source, caret(at), "X", "\n")
	if r.Err != nil {
		t.Fatal(r.Err)
	}
	if got := string(command.Apply(source, r.Patches)); got != "  # abcX"+markdownsyntax.CenterHeadingMarker+"\n\nTail\n" {
		t.Fatalf("protected insert = %q", got)
	}
	r = command.Indent(source, caret(6), 1, "\n")
	if r.Err != nil {
		t.Fatal(r.Err)
	}
	next := command.Apply(source, r.Patches)
	if markdownedit.Parse(next)[0].Kind != markdownedit.Heading || strings.Contains(markdownedit.NewLocator(next).Blocks[0].Visible, "markstack:") {
		t.Fatalf("indent exposed metadata: %q", next)
	}
	r = command.SetBlockKind(source, editing.TextSelection(5, len(source)-1), markdownedit.Paragraph, 0, "\n")
	if r.Err != nil {
		t.Fatal(r.Err)
	}
	next = command.Apply(source, r.Patches)
	if strings.Contains(string(next), "markstack:") || r.Sel.Head != len(next)-1 {
		t.Fatalf("multi-block selection drift: %q, %+v", next, r.Sel)
	}
}
