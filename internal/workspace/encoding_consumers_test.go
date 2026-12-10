package workspace

import (
	"bytes"
	"context"
	"crypto/sha256"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeEncodedNote(t *testing.T, root, name, value string, kind TextEncoding) []byte {
	t.Helper()
	raw, err := EncodeText(value, kind, kind == EncodingUTF16LE || kind == EncodingUTF16BE)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, name), raw, 0600); err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestLegacyEncodingWorkspaceConsumersUseDecodedOffsetsAndRawFingerprints(t *testing.T) {
	for _, kind := range []TextEncoding{EncodingUTF16LE, EncodingUTF16BE, EncodingGB18030} {
		t.Run(kind.String(), func(t *testing.T) {
			root := t.TempDir()
			t.Cleanup(func() { EvictVaultIndex(root) })
			target := filepath.Join(root, "target.md")
			writeEncodedNote(t, root, "target.md", "# 目标标题\r\n", kind)
			value := "---\r\ntags: [写作]\r\n---\r\n# 中文章节\r\n\r\n中文检索 consensus replication [目标](target.md)\r\n"
			raw := writeEncodedNote(t, root, "chapter.md", value, kind)
			var hits []SearchHit
			_, err := Search(context.Background(), root, SearchOptions{Query: "tag:写作 中文检索", MarkdownOnly: true}, func(hit SearchHit) bool { hits = append(hits, hit); return true })
			if err != nil || len(hits) != 1 || hits[0].ByteOffset != strings.Index(value, "中文检索") || hits[0].Fingerprint != sha256.Sum256(raw) {
				t.Fatalf("search=%+v err=%v", hits, err)
			}
			links, incomplete, err := Backlinks(context.Background(), root, target)
			if err != nil || incomplete || len(links) != 1 || links[0].Fingerprint != sha256.Sum256(raw) || links[0].Line != 6 {
				t.Fatalf("backlinks=%+v incomplete=%v err=%v", links, incomplete, err)
			}
			tags, incomplete, err := ScanTags(context.Background(), root)
			if err != nil || incomplete || len(tags) != 1 || tags[0].Name != "写作" {
				t.Fatalf("tags=%+v incomplete=%v err=%v", tags, incomplete, err)
			}
			chapters, err := DiscoverBinderChapters(root)
			if err != nil || len(chapters) != 2 || chapters[0].Title != "中文章节" {
				t.Fatalf("binder=%+v err=%v", chapters, err)
			}
			compiled, err := CompileManuscript(root, chapters, "书名", "")
			if err != nil || !bytes.Contains(compiled, []byte("中文检索")) {
				t.Fatalf("compiled=%q err=%v", compiled, err)
			}
			snippets, err := RetrieveRelevantNotes(context.Background(), root, "consensus replication", "", 2)
			if err != nil || len(snippets) != 1 || snippets[0].Title != "中文章节" || !strings.Contains(snippets[0].Snippet, "中文检索") {
				t.Fatalf("retrieval=%+v err=%v", snippets, err)
			}
			candidates := MatchWikilinkCandidates([]string{"chapter.md"}, "chapter#中文", func(name string) ([]byte, error) { return os.ReadFile(filepath.Join(root, name)) }, 4)
			if len(candidates) != 1 || candidates[0].Heading != "中文章节" {
				t.Fatalf("heading candidates=%+v", candidates)
			}
			expanded := ExpandTransclusions(root, "source.md", []byte("![[chapter#中文章节]]\n"), 2)
			if !bytes.Contains(expanded, []byte("中文检索")) || bytes.Contains(expanded, []byte("tags:")) {
				t.Fatalf("transclusion=%q", expanded)
			}
		})
	}
}

func TestLegacyEncodingTagAndUnlinkedEditsPreserveActualRawRanges(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "target.md")
	writeEncodedNote(t, root, "target.md", "# 目标标题\n", EncodingUTF16BE)
	// Both legacy euro spellings sit between separate tags, so merging the
	// replacements into a single text range would silently rewrite their bytes.
	raw := append([]byte("#old "), 0x80)
	raw = append(raw, []byte(" #old\r\n")...)
	raw = append(raw, 0xa2, 0xe3)
	raw = append(raw, []byte(" target\n")...)
	path := filepath.Join(root, "source.md")
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	plans, err := PlanTagRename(root, "old", "published")
	if err != nil || len(plans) != 1 || len(plans[0].Patches) != 2 || plans[0].Fingerprint != sha256.Sum256(raw) {
		t.Fatalf("tag plans=%+v err=%v", plans, err)
	}
	snapshot, err := Load(path)
	if err != nil || plans[0].Original != snapshot.Text {
		t.Fatalf("snapshot=%+v err=%v", snapshot, err)
	}
	next, err := snapshot.EncodePatches(plans[0].Patches)
	want := bytes.ReplaceAll(raw, []byte("#old"), []byte("#published"))
	if err != nil || !bytes.Equal(next, want) {
		t.Fatalf("tag bytes=%x want=%x err=%v", next, want, err)
	}
	mentions, incomplete, err := UnlinkedMentions(context.Background(), root, target)
	if err != nil || incomplete || len(mentions) != 1 || mentions[0].Start != strings.Index(snapshot.Text, "target") || mentions[0].Fingerprint != sha256.Sum256(raw) {
		t.Fatalf("mentions=%+v incomplete=%v err=%v", mentions, incomplete, err)
	}
	updated, err := ConvertMentionToLink(root, target, mentions[0])
	want = bytes.Replace(raw, []byte("target"), []byte("[target](target.md)"), 1)
	if err != nil || !bytes.Equal(updated.Bytes, want) {
		t.Fatalf("mention bytes=%x want=%x err=%v", updated.Bytes, want, err)
	}
}

func TestLegacyEncodingRecoveryRejectsNewPieceInsideUTF8Rune(t *testing.T) {
	state := SourceState{Raw: []byte{0x80}, Spans: []SourceSpan{{Start: 0, End: 1, New: true}, {Start: 0, End: 2, New: true}}}
	if _, err := RestoreSourceMap(state, "中", EncodingGB18030); err == nil {
		t.Fatal("recovered byte pieces split a UTF-8 rune")
	}
}

func TestLegacyEncodingRecoveryStateKeepsOnlyCurrentRawOrigins(t *testing.T) {
	original, err := DecodeText([]byte{0x80, '|', 0xa2, 0xe3})
	if err != nil {
		t.Fatal(err)
	}
	historyRaw := []byte{0xa2, 0xe3, '!', 0x80}
	historical, err := DecodeText(historyRaw)
	if err != nil {
		t.Fatal(err)
	}
	source := NewSourceMap(original)
	fragment, err := NewSourceMap(historical).Slice(0, len(historical.Text))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := source.Splice(0, source.Len(), fragment); err != nil {
		t.Fatal(err)
	}
	state := source.State()
	if !bytes.Equal(state.Raw, historyRaw) || len(state.Origins) != 0 {
		t.Fatalf("recovery retained the unused previous full file: %+v", state)
	}
	restored, err := RestoreSourceMap(state, historical.Text, historical.Encoding)
	if err != nil {
		t.Fatal(err)
	}
	got, err := restored.Encode(historical.Text)
	if err != nil || !bytes.Equal(got, historyRaw) {
		t.Fatalf("restored=%x err=%v", got, err)
	}
	if _, err := source.Splice(0, source.Len(), NewSourceFragments(3)); err != nil {
		t.Fatal(err)
	}
	state = source.State()
	if len(state.Raw) != 0 || len(state.Origins) != 0 {
		t.Fatal("a fully new body retained an unreferenced original body")
	}
	restored, err = RestoreSourceMap(state, "新", original.Encoding)
	if err != nil {
		t.Fatal(err)
	}
	got, err = restored.Encode("新")
	want, wantErr := EncodeText("新", original.Encoding, false)
	if err != nil || wantErr != nil || !bytes.Equal(got, want) {
		t.Fatalf("new-body=%x err=%v", got, err)
	}
}
