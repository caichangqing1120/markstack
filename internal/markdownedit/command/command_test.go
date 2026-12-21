package command_test

import (
	"bytes"
	"math/rand"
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
	"markstack/internal/session"
)

func caret(at int) editing.Selection { return editing.TextSelection(at, at) }

func TestIndentPreservesBackwardsListSelection(t *testing.T) {
	const source = "9) A\r\n10) 文章\r\n11) C\r\n"
	const want = "9) A\r\n   1) 文章\r\n11) C\r\n"
	start := strings.Index(source, "文章")
	sel := editing.TextSelection(start+len("文章"), start)
	result := command.Indent([]byte(source), sel, 1, "\r\n")
	if got := command.Apply([]byte(source), result.Patches); result.Err != nil || string(got) != want {
		t.Fatalf("indent = %q, err=%v", got, result.Err)
	}
	if want[result.Sel.Head:result.Sel.Anchor] != "文章" {
		t.Fatalf("shifted selection = %+v", result.Sel)
	}
}

func TestCommands(t *testing.T) {
	for _, nl := range []string{"\n", "\r\n"} {
		t.Run(strings.ReplaceAll(nl, "\r", "CR"), func(t *testing.T) {
			cases := []struct {
				name, src, want string
				sel             editing.Selection
				run             func([]byte, editing.Selection, string) command.Result
			}{
				{"insert unicode", "中文", "中好文", caret(3), func(s []byte, p editing.Selection, n string) command.Result {
					return command.InsertText(s, p, "好", n)
				}},
				{"replace selection", "alpha\n\nbeta", "aXta", editing.TextSelection(1, 9), func(s []byte, p editing.Selection, n string) command.Result { return command.InsertText(s, p, "X", n) }},
				{"split selection", "abcd", "a\n\nd", editing.TextSelection(1, 3), command.Split},
				{"split heading", "## abcd", "## ab\n\ncd", caret(5), command.Split},
				{"split list", "1. hello world\n\nTail\n", "1. hello\n2. world\n\nTail\n", caret(8), command.Split},
				{"merge", "Left\n\nRight", "LeftRight", caret(6), command.MergeBackward},
				{"merge forward", "Left\n\nRight", "LeftRight", caret(4), command.MergeForward},
				{"merge forward heading", "Left\n\n## Right", "LeftRight", caret(4), command.MergeForward},
				{"merge forward inside inline", "**ab**\n\ncd", "**ab**cd", caret(4), command.MergeForward},
				{"merge forward trailing grapheme", "ab" + "e\u0301", "ab", caret(2), command.MergeForward},
				{"fence", "```go\n\nTail\n", "```go\n\n```\n\nTail\n", caret(5), command.Split},
				{"math", "$$\n\nTail\n", "$$\n\n$$\n\nTail\n", caret(2), command.Split},
				{"paste middle", "abcd\n\nTail\n", "ab\n\n# New\n\nbody\n\ncd\n\nTail\n", caret(2), func(s []byte, p editing.Selection, n string) command.Result {
					return command.InsertMarkdown(s, p, "# New\n\nbody", n)
				}},
				{"paste quote", "> abcd\n\nTail\n", "> abx\n> ycd\n\nTail\n", caret(4), func(s []byte, p editing.Selection, n string) command.Result {
					return command.InsertMarkdown(s, p, "x\ny", n)
				}},
				{"repair pair", "**abcd**\n\nTail\n", "**a**", editing.TextSelection(3, 15), command.DeleteRange},
				{"set heading", "abc\n\nTail\n", "### abc\n\nTail\n", caret(1), func(s []byte, p editing.Selection, n string) command.Result {
					return command.SetBlockKind(s, p, markdownedit.Heading, 3, n)
				}},
			}
			for _, tc := range cases {
				t.Run(tc.name, func(t *testing.T) {
					src := strings.ReplaceAll(tc.src, "\n", nl)
					sel := tc.sel
					sel.Anchor += strings.Count(tc.src[:sel.Anchor], "\n") * (len(nl) - 1)
					sel.Head += strings.Count(tc.src[:sel.Head], "\n") * (len(nl) - 1)
					r := tc.run([]byte(src), sel, nl)
					if r.Err != nil {
						t.Fatal(r.Err)
					}
					got := command.Apply([]byte(src), r.Patches)
					if string(got) != strings.ReplaceAll(tc.want, "\n", nl) {
						t.Fatalf("got %q want %q", got, strings.ReplaceAll(tc.want, "\n", nl))
					}
					if err := r.Sel.Validate(string(got)); err != nil {
						t.Fatal(err)
					}
				})
			}
		})
	}
}
func TestCommandSkeletonRejectsUnclosedFenceSwallowingTail(t *testing.T) {
	src := []byte("alpha\n\n# Tail\n\nlast\n")
	r := command.InsertText(src, caret(2), "\n\n```\n", "\n")
	if r.Err == nil || len(r.Patches) != 0 {
		t.Fatalf("unsafe edit accepted: %+v", r)
	}
	r = command.InsertMarkdown(src, caret(2), "```go\nx", "\n")
	if r.Err != nil {
		t.Fatal(r.Err)
	}
	if !bytes.HasSuffix(command.Apply(src, r.Patches), []byte("# Tail\n\nlast\n")) {
		t.Fatal("tail changed")
	}
}
func TestCommandLocalReparseEqualsFull(t *testing.T) {
	src := []byte("first\n\n中文 plain\n\n# Tail\n\nkeep\n")
	snapshot := markdownedit.ParseSnapshot(src)
	r := command.InsertTextIn(snapshot, caret(10), "好", "\n")
	if r.Err != nil {
		t.Fatal(r.Err)
	}
	if !r.Snapshot.Local {
		t.Fatal("ordinary input did not reparse locally")
	}
	got := command.Apply(src, r.Patches)
	full := markdownedit.ParseSnapshot(got)
	if len(full.Blocks) != len(r.Snapshot.Blocks) {
		t.Fatal("block count")
	}
	for i, b := range full.Blocks {
		c := r.Snapshot.Blocks[i]
		if b.Start != c.Start || b.End != c.End || b.Kind != c.Kind || b.Visible != c.Visible {
			t.Fatalf("block %d: %+v / %+v", i, b, c)
		}
	}
	if !bytes.Equal(snapshot.Source, src) {
		t.Fatal("snapshot mutated")
	}
}
func TestCommandsNativeHistoryRandomRoundTrip(t *testing.T) {
	for _, nl := range []string{"\n", "\r\n"} {
		for seed := int64(0); seed < 12; seed++ {
			src := []byte(strings.ReplaceAll("中文 start\n\n# Tail\n\nkeep\n", "\n", nl))
			original := bytes.Clone(src)
			path := filepath.Join(t.TempDir(), "random.md")
			if err := os.WriteFile(path, src, 0600); err != nil {
				t.Fatal(err)
			}
			sess := session.New()
			d, err := sess.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			d.Editor.ClearHistory()
			rng := rand.New(rand.NewSource(seed))
			count := 0
			for step := 0; step < 20; step++ {
				at := rng.Intn(len(src) + 1)
				for at < len(src) && (!utf8.RuneStart(src[at]) || src[at] == '\n' && at > 0 && src[at-1] == '\r') {
					at++
				}
				sel := caret(at)
				if sel.Validate(string(src)) != nil {
					continue
				}
				var r command.Result
				switch rng.Intn(5) {
				case 0:
					r = command.InsertText(src, sel, "中", nl)
				case 1:
					r = command.Split(src, sel, nl)
				case 2:
					r = command.MergeBackward(src, sel, nl)
				case 3:
					r = command.InsertMarkdown(src, sel, "one\n\ntwo", nl)
				case 4:
					r = command.SetBlockKind(src, sel, markdownedit.Heading, 2, nl)
				}
				if r.Err != nil || len(r.Patches) == 0 {
					continue
				}
				next := command.Apply(src, r.Patches)
				patches := make([]session.Patch, len(r.Patches))
				for i, p := range r.Patches {
					patches[i] = session.Patch{Start: p.Start, End: p.End, Text: p.Text}
				}
				// A literal document fixture uses LF by default. Newline is inferred by
				// Document.Newline from the source, so CRLF fixtures retain it throughout.
				before := text.Range{Start: utf8.RuneCount(src[:sel.Anchor]), End: utf8.RuneCount(src[:sel.Head])}
				after := text.Range{Start: utf8.RuneCount(next[:r.Sel.Anchor]), End: utf8.RuneCount(next[:r.Sel.Head])}
				if err := d.ApplyPatches(patches, before, after); err != nil {
					t.Fatal(err)
				}
				if d.Text() != string(next) {
					t.Fatal("bytes differ from command")
				}
				src = next
				count++
			}
			final := bytes.Clone(src)
			for i := 0; i < count; i++ {
				if !d.Editor.Undo() {
					t.Fatal("missing undo")
				}
			}
			if d.Text() != string(original) {
				t.Fatal("undo bytes")
			}
			for i := 0; i < count; i++ {
				if !d.Editor.Redo() {
					t.Fatal("missing redo")
				}
			}
			if d.Text() != string(final) {
				t.Fatal("redo bytes")
			}
		}
	}
}

func TestCommandCardsGapsAndLiteralBodies(t *testing.T) {
	src := []byte("---\n\nTail\n")
	card := editing.TextSelection(0, 0)
	card.Card = 0
	r := command.InsertText(src, card, "New", "\n")
	if r.Err != nil {
		t.Fatal(r.Err)
	}
	if got := string(command.Apply(src, r.Patches)); got != "New\n\nTail\n" {
		t.Fatalf("card replacement %q", got)
	}
	src = []byte("```go\nabc\n```\n\nTail\n")
	r = command.InsertMarkdown(src, caret(7), "x\ny", "\n")
	if r.Err != nil {
		t.Fatal(r.Err)
	}
	if got := string(command.Apply(src, r.Patches)); got != "```go\nax\nybc\n```\n\nTail\n" {
		t.Fatalf("code paste %q", got)
	}
	src = []byte("| A | B |\n| - | - |\n| x | y |\n\nTail\n")
	at := bytes.Index(src, []byte("x")) + 1
	r = command.InsertMarkdown(src, caret(at), "a\nb|c", "\n")
	if r.Err != nil {
		t.Fatal(r.Err)
	}
	if !bytes.Contains(command.Apply(src, r.Patches), []byte("xa<br>b\\|c")) {
		t.Fatal("table newline/pipe encoding")
	}
	gap, err := editing.GapCursor("---\n\nTail\n", 0, 4, editing.GapBeforeBlock)
	if err != nil {
		t.Fatal(err)
	}
	r = command.InsertText([]byte("---\n\nTail\n"), gap, "abc", "\n")
	if r.Err != nil {
		t.Fatal(r.Err)
	}
	if r.Sel.Head != 3 || string(command.Apply([]byte("---\n\nTail\n"), r.Patches)) != "abc\n\n---\n\nTail\n" {
		t.Fatalf("gap %+v", r)
	}
}
func TestCommandsRejectInvalidInputWithoutMutation(t *testing.T) {
	src := []byte("中文\r\nTail")
	for _, r := range []command.Result{
		command.InsertText(src, caret(1), "x", "\r\n"),
		command.Split(src, caret(7), "\r\n"),
		command.InsertMarkdown(src, caret(0), string([]byte{0xff}), "\r\n"),
		command.InsertText(src, caret(0), "x", ""),
	} {
		if r.Err == nil || len(r.Patches) != 0 {
			t.Fatalf("invalid input accepted %+v", r)
		}
	}
}

func TestTypingBufferMatchesImmutableReparse(t *testing.T) {
	const source = "# Title\r\n\r\nbody here\r\n\r\n> quote here\r\n\r\n" +
		"- [ ] todo\r\n  - nested\r\n\r\n| A | B |\r\n|---|---|\r\n| **styled** | b |\r\n\r\n" +
		"~~~go\r\ntext\r\n~~~\r\n\r\n链接 [example](https://example.com) **bold** 和 `code`。\r\n"
	initial := markdownedit.ParseSnapshot([]byte(source))
	actual, expected := initial, markdownedit.ParseSnapshot([]byte(source))
	var buffer markdownedit.TypingBuffer
	for _, marker := range []string{"body", "quote", "body"} {
		start := bytes.Index(actual.Source, []byte(marker)) + 1
		for _, change := range []struct {
			remove int
			insert string
		}{{0, "新"}, {0, "abc"}, {3, "文"}, {0, "ab"}, {2, ""}, {6, ""}} {
			sel := editing.TextSelection(start, start+change.remove)
			ref := command.InsertTextIn(expected, sel, change.insert, "\r\n")
			got := command.InsertTextBuffered(actual, sel, change.insert, "\r\n", &buffer)
			if ref.Err != nil || got.Err != nil || !reflect.DeepEqual(ref, got) {
				t.Fatalf("%s with %+v differs from independent edit, errors %v/%v", marker, change, ref.Err, got.Err)
			}
			if !reflect.DeepEqual(actual, expected) {
				t.Fatalf("%s with %+v changed the currently visible projection", marker, change)
			}
			actual, expected = got.Snapshot, ref.Snapshot
		}
	}
	if !reflect.DeepEqual(initial, markdownedit.ParseSnapshot([]byte(source))) {
		t.Fatal("caller-owned snapshot was reused")
	}
	// A different document with the same size and edit coordinates must start fresh.
	other := markdownedit.ParseSnapshot([]byte(strings.Replace(source, "styled", "other!", 1)))
	result := command.InsertTextBuffered(other, caret(12), "T", "\r\n", &buffer)
	if result.Err != nil || !bytes.Contains(result.Snapshot.Source, []byte("other!")) {
		t.Fatal("different document was not isolated")
	}
}

func BenchmarkCommandLocal1MiB(b *testing.B) {
	src := []byte(strings.Repeat("A plain paragraph with 中文 text.\n\n", 32768))
	snapshot := markdownedit.ParseSnapshot(src)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		r := command.InsertTextIn(snapshot, caret(12), "x", "\n")
		if r.Err != nil || !r.Snapshot.Local {
			b.Fatal(r.Err)
		}
	}
}
func BenchmarkCommandPaste10000Lines(b *testing.B) {
	src := []byte("before\n\nTail\n")
	paste := strings.Repeat("A paragraph\n\n", 5000)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		r := command.InsertMarkdown(src, caret(3), paste, "\n")
		if r.Err != nil {
			b.Fatal(r.Err)
		}
	}
}

func TestF1StyledCellReplacementPreservesRawNeighbors(t *testing.T) {
	for _, change := range []struct{ raw, visible, wantRaw string }{
		{"**bold**", "boXld", "**boXld**"},
		{"**bold**", "bo\nld", "**bo<br>ld**"},
		{"**bo&amp;ld**", "bo&Xld", "**bo&amp;Xld**"},
		{"[link](https://example.com)", "liXnk", "[liXnk](https://example.com)"},
		{"`code`", "co*de", "`co*de`"},
		{"`/enterprise/vin/auth`、`/enterprise/vin/pay`", "/enterprise/vin/auth,/enterprise/vin/pay", "`/enterprise/vin/auth`,`/enterprise/vin/pay`"},
		{"`left`、right", "left,right", "`left`,right"},
		{"left、`right`", "left,right", "left,`right`"},
		{"`left`、right", "leftright", "`left`right"},
		{"left、`right`", "leftright", "left`right`"},
		{"`left`right", "left,right", "`left,`right"},
		{"left`right`", "left,right", "left,`right`"},
		{"plain`ab`", "plain*b", "plain`*b`"},
		{"`ab`tail", "ab*ail", "`ab`\\*ail"},
	} {
		t.Run(change.raw+change.visible, func(t *testing.T) {
			source := []byte("| A | B |\r\n| --- | --- |\r\n| " + change.raw + " | keep &amp; raw |\r\n\r\nTail **untouched**\r\n")
			table := markdownedit.Parse(source)[0]
			r := command.ReplaceTableCell(source, table, 1, 0, change.visible, "\r\n")
			if r.Err != nil {
				t.Fatal(r.Err)
			}
			next := command.Apply(source, r.Patches)
			want := "| A | B |\r\n| --- | --- |\r\n| " + change.wantRaw + " | keep &amp; raw |\r\n\r\nTail **untouched**\r\n"
			if string(next) != want {
				t.Fatalf("source=%q want=%q", next, want)
			}
			if markdownedit.Parse(next)[0].Cells[2].Visible != change.visible {
				t.Fatalf("cell=%q", next)
			}
		})
	}
}

func TestF1EmptyQuoteBodyCanExtendExistingQuote(t *testing.T) {
	for _, nl := range []string{"\n", "\r\n"} {
		source := []byte(strings.ReplaceAll("> first\n> second\n> \n\nTail **untouched**\n", "\n", nl))
		at := bytes.Index(source, []byte("> "+nl)) + 2
		sel := editing.TextSelection(at, at)
		r := command.InsertText(source, sel, "third", nl)
		if r.Err != nil {
			t.Fatalf("empty quote scope: %v; skeleton=%+v", r.Err, markdownedit.ParseSnapshot(source).Skeleton)
		}
		next := command.Apply(source, r.Patches)
		if !bytes.HasSuffix(next, []byte(nl+nl+"Tail **untouched**"+nl)) || !bytes.Contains(next, []byte("> third")) {
			t.Fatalf("quote insertion=%q", next)
		}
	}
}
