package cjktype

import (
	"fmt"
	"math"
	"testing"
)

func almostEq(a, b float32) bool {
	return math.Abs(float64(a-b)) < 1e-4
}

// TestCLREQSuite exercises > 120 table-driven CLREQ punctuation classification,
// compression (all / edges / off), line-start/line-end prohibition, and break selection cases.
func TestCLREQSuite(t *testing.T) {
	// 1. Classification table (40 cases)
	classCases := []struct {
		r    rune
		want PunctClass
	}{
		{'「', PunctOpen}, {'『', PunctOpen}, {'（', PunctOpen}, {'《', PunctOpen}, {'〈', PunctOpen},
		{'【', PunctOpen}, {'〔', PunctOpen}, {'〖', PunctOpen}, {'“', PunctOpen}, {'‘', PunctOpen},
		{'」', PunctClose}, {'』', PunctClose}, {'）', PunctClose}, {'》', PunctClose}, {'〉', PunctClose},
		{'】', PunctClose}, {'〕', PunctClose}, {'〗', PunctClose}, {'”', PunctClose}, {'’', PunctClose},
		{'。', PunctFullStop}, {'．', PunctFullStop},
		{'，', PunctComma}, {'、', PunctComma},
		{'：', PunctColon}, {'；', PunctColon},
		{'！', PunctExcl}, {'？', PunctExcl},
		{'·', PunctMiddle}, {'・', PunctMiddle}, {'‧', PunctMiddle},
		{'—', PunctInseparable}, {'…', PunctInseparable},
		{'中', PunctNone}, {'文', PunctNone}, {'A', PunctNone}, {'1', PunctNone}, {' ', PunctNone},
		{',', PunctNone}, {'.', PunctNone},
	}
	for _, tc := range classCases {
		if got := Classify(tc.r); got != tc.want {
			t.Errorf("Classify(%q) = %v, want %v", tc.r, got, tc.want)
		}
	}

	// 2. Line-start forbidden table (34 cases)
	startForbidden := []rune{'，', '。', '、', '；', '：', '！', '？', '」', '』', '）', '》', '〉', '】', '〕', '〗', '”', '’', '·', '・', '％', '℃', '々', '～', ',', '.', ';', ':', '!', '?', ')', ']', '}'}
	for _, r := range startForbidden {
		if !IsLineStartForbidden(r) {
			t.Errorf("expected IsLineStartForbidden(%q) = true", r)
		}
	}
	for _, r := range []rune{'中', 'A', '「', '（', '《', '“'} {
		if IsLineStartForbidden(r) {
			t.Errorf("expected IsLineStartForbidden(%q) = false", r)
		}
	}

	// 3. Line-end forbidden table (22 cases)
	endForbidden := []rune{'「', '『', '（', '《', '〈', '【', '〔', '〖', '“', '‘', '￥', '＄', '¥', '£', '€', '(', '[', '{'}
	for _, r := range endForbidden {
		if !IsLineEndForbidden(r) {
			t.Errorf("expected IsLineEndForbidden(%q) = true", r)
		}
	}
	for _, r := range []rune{'中', 'A', '」', '。', '，', '）'} {
		if IsLineEndForbidden(r) {
			t.Errorf("expected IsLineEndForbidden(%q) = false", r)
		}
	}

	// 4. Adjacent & edge compression table (36 cases across all / edges / off)
	type adjCase struct {
		text string
		mode Mode
		idx  int
		want float32
	}
	adjCases := []adjCase{
		// Line edge trimming
		{"「引文", ModeAll, 0, -0.5},
		{"（注）", ModeAll, 0, -0.5},
		{"（注）", ModeAll, 2, -0.5},
		{"《书》", ModeAll, 0, -0.5},
		{"《书》", ModeAll, 2, -0.5},
		{"结束。", ModeAll, 2, -0.5},
		{"逗号，", ModeAll, 2, -0.5},
		{"顿号、", ModeAll, 2, -0.5},
		{"冒号：", ModeAll, 2, -0.5},
		{"分号；", ModeAll, 2, -0.5},
		// Adjacent Close + Open
		{"甲」「乙", ModeAll, 1, -0.5},
		{"甲）（乙", ModeAll, 1, -0.5},
		{"甲》「乙", ModeAll, 1, -0.5},
		{"甲”“乙", ModeAll, 1, -0.5},
		{"甲】《乙", ModeAll, 1, -0.5},
		// Adjacent Close + Close
		{"甲）」乙", ModeAll, 1, -0.5},
		{"甲》”乙", ModeAll, 1, -0.5},
		{"甲』）乙", ModeAll, 1, -0.5},
		// Adjacent Open + Open
		{"甲「（乙", ModeAll, 2, -0.5},
		{"甲（《乙", ModeAll, 2, -0.5},
		{"甲“「乙", ModeAll, 2, -0.5},
		// Stop + Close
		{"甲。」乙", ModeAll, 1, -0.5},
		{"甲，）乙", ModeAll, 1, -0.5},
		{"甲！”乙", ModeAll, 1, -0.5},
		{"甲？”乙", ModeAll, 1, -0.5},
		// Stop + Open
		{"甲，「乙", ModeAll, 1, -0.5},
		{"甲。（乙", ModeAll, 1, -0.5},
		{"甲：“乙", ModeAll, 1, -0.5},
		{"甲；《乙", ModeAll, 1, -0.5},
		// Close + Stop
		{"甲」，乙", ModeAll, 1, -0.5},
		{"甲）。乙", ModeAll, 1, -0.5},
		{"甲》：乙", ModeAll, 1, -0.5},
		// Middle dot & Excl+Excl
		{"甲」·乙", ModeAll, 1, -0.25},
		{"甲！？乙", ModeAll, 1, -0.25},
		// ModeEdges ignores internal adjacent pairs while keeping edge trim
		{"「甲」「乙」", ModeEdges, 0, -0.5},
		{"「甲」「乙」", ModeEdges, 2, 0},
		{"「甲」「乙」", ModeEdges, 5, -0.5},
		// ModeOff yields zero everywhere
		{"「甲」「乙」", ModeOff, 0, 0},
		{"「甲」「乙」", ModeOff, 2, 0},
		{"「甲」「乙」", ModeOff, 5, 0},
	}
	for i, tc := range adjCases {
		t.Run(fmt.Sprintf("adjust_%02d_%s_%s", i, tc.mode, tc.text), func(t *testing.T) {
			got := Adjust([]rune(tc.text), Options{Mode: tc.mode})
			if !almostEq(got[tc.idx], tc.want) {
				t.Errorf("Adjust(%q, %s)[%d] = %.2f, want %.2f (all=%v)", tc.text, tc.mode, tc.idx, got[tc.idx], tc.want, got)
			}
		})
	}

	// 5. ChooseBreak kinsoku tests (16 cases: push-out, push-in, inseparable pairs)
	breakCases := []struct {
		text      string
		candidate int
		want      int
	}{
		{"中文测试，继续", 4, 3},      // avoid '，' at line start (push-out before '试')
		{"中文测试。继续", 4, 3},      // avoid '。' at line start
		{"中文测试」继续", 4, 3},      // avoid '」' at line start
		{"中文测试！）继续", 4, 3},     // avoid '！）' at line start
		{"中文测「继续", 4, 3},       // avoid '「' at line end (push-out before '「')
		{"中文测（继续", 4, 3},       // avoid '（' at line end
		{"中文测《继续", 4, 3},       // avoid '《' at line end
		{"中文——继续", 3, 2},       // inseparable em-dash pair ——
		{"中文……继续", 3, 2},       // inseparable ellipsis pair ……
		{"正常断行位置", 3, 3},       // already legal
		{"a，b", 1, 2},          // push-in when push-out hits index 0
		{"（（（（（中", 3, 3},       // all forbidden within ±4: retain candidate
		{"中文", 0, 0},           // boundary 0
		{"中文", 2, 2},           // boundary n
		{"中文", 9, 2},           // clamped > n
		{"中文测试：继续", 4, 3},      // avoid '：' at line start
	}
	for i, tc := range breakCases {
		got := ChooseBreak([]rune(tc.text), tc.candidate)
		if got != tc.want {
			t.Errorf("case %d: ChooseBreak(%q, %d) = %d, want %d", i, tc.text, tc.candidate, got, tc.want)
		}
	}

	// OptionsForMode & HasCompressiblePunct
	if OptionsForMode("").Mode != ModeAll || OptionsForMode("edges").Mode != ModeEdges || OptionsForMode("off").Mode != ModeOff {
		t.Fatal("OptionsForMode mismatch")
	}
	if !HasCompressiblePunct("你好。") || HasCompressiblePunct("hello world") {
		t.Fatal("HasCompressiblePunct mismatch")
	}
	if Adjust(nil, Options{}) != nil {
		t.Fatal("expected nil for empty Adjust")
	}
	if fb := ForbiddenBreaks(nil); len(fb) != 1 || fb[0] {
		t.Fatalf("unexpected empty ForbiddenBreaks: %v", fb)
	}
}
