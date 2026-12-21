package workspace

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"testing"
)

func TestReplaceStopsRetainingPatchesOnceOutputCannotFit(t *testing.T) {
	// A small template copied across many matches can outgrow the document
	// limit even though the query, replacement and input are each valid.
	for _, regex := range []bool{false, true} {
		source := strings.Repeat("x", 33)
		repl := strings.Repeat("a", 1<<20)
		re := regexp.MustCompile("(x)")
		patches, _, _, err := planTextReplacePatches(context.Background(), source, re, nil, "x", repl, regex, true, regexScanProfile{}, 100)
		if !errors.Is(err, ErrDocumentTooLarge) || len(patches) != 0 {
			t.Fatalf("regex=%v kept %d patches, err=%v, want size limit before materializing", regex, len(patches), err)
		}
	}
}

func TestReplaceCRLFUsesOriginalOffsetsAroundUnicode(t *testing.T) {
	source := "甲\r\n乙\n丙\r\n丁"
	re := regexp.MustCompile("(乙)\\n(丙)")
	patches, count, truncated, err := planTextReplacePatches(context.Background(), source, re, nil, "", "${2}$$${1}", true, true, regexScanProfile{}, 1)
	if err != nil || count != 1 || truncated || len(patches) != 1 {
		t.Fatalf("patches=%+v count=%d truncated=%v err=%v", patches, count, truncated, err)
	}
	if got := patches[0]; got.Start != 5 || got.End != 12 || got.Text != "丙$乙" {
		t.Fatalf("wrong byte range or substitution: %+v", got)
	}
}

func TestReplaceExpandsEscapesAndNamedGroupsLikeGoRegexp(t *testing.T) {
	re := regexp.MustCompile("(?P<name>中)(a)?")
	source := "中a"
	loc := re.FindStringSubmatchIndex(source)
	for _, template := range []string{"$name", "a$$b$0", "$1$$$2", "$$$name", "${name}$2$$", "${missing}", "$name/$$/$$$", "${name$/", "$bad$1", "$1中$0", "\r\n$0\r$$"} {
		got, err := expandReplaceTemplate(context.Background(), re, template, source, loc, "\n")
		want := normalizeReplaceNewlines(string(re.ExpandString(nil, template, source, loc)), "\n")
		if err != nil || got != want {
			t.Fatalf("template %q yielded %q, want %q, err=%v", template, got, want, err)
		}
	}
}
