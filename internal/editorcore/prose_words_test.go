package editorcore

import "testing"

func TestH48CountProseWordsStripsMarkdownOverhead(t *testing.T) {
	doc := "\xef\xbb\xbf---\r\n" +
		"title: Front Matter Title Should Not Count\r\n" +
		"tags: [draft, markdown]\r\n" +
		"---\r\n\r\n" +
		"<!-- hidden HTML comment\r\n" +
		"spanning multiple lines should not count -->\r\n\r\n" +
		"# 第一章 标题 {.center}\r\n\r\n" +
		"这是**加粗**和*斜体*，还有[文档链接](https://example.com/very/long/url?a=1&b=2 \"Link Title\")与![图片描述](assets/diagram.png)。\r\n\r\n" +
		"- [x] 完成 `code` 与 ==高亮== <u>下划线</u> <s>删除</s>\r\n" +
		"> 引用 [[目标笔记|别名]] 与 <https://autolink.example.org> 和 https://bare.example.net/path [^fn1]\r\n\r\n" +
		"---\r\n\r\n" +
		"| 列一 | 列二 |\r\n" +
		"| --- | :---: |\r\n" +
		"| 甲 | beta |\r\n\r\n" +
		"```go\r\n" +
		"hello world\r\n" +
		"```\r\n\r\n" +
		"[ref]: https://ref.example.com \"Ref Title\"\r\n" +
		"[^fn1]: 脚注\r\n"

	got := CountProseWords(doc)
	// Breakdown:
	//   "第一章 标题" -> 5 CJK
	//   "这是加粗和斜体，还有文档链接与图片描述。" -> 18 CJK
	//   "完成 code 与 高亮 下划线 删除" -> 10 CJK + 1 Latin ("code")
	//   "引用 别名 与  和  " -> 6 CJK
	//   "列一 列二" -> 4 CJK
	//   "甲 beta" -> 1 CJK + 1 Latin ("beta")
	//   fenced body "hello world" (language identifier "go" stripped!) -> 2 Latin
	//   footnote body "脚注" -> 2 CJK
	// Total: 46 CJK + 4 Latin = 50 words
	wantCJK := 5 + 18 + 10 + 6 + 4 + 1 + 2
	wantLatin := 1 + 1 + 2
	wantWords := wantCJK + wantLatin
	if got.CJKChars != wantCJK || got.LatinWords != wantLatin || got.Words != wantWords {
		t.Fatalf("CountProseWords = %+v, want Words=%d CJK=%d Latin=%d", got, wantWords, wantCJK, wantLatin)
	}
	if got.Characters <= 0 {
		t.Fatalf("expected positive Characters, got %d", got.Characters)
	}

	// Ensure raw word count is strictly larger than net prose count (syntax overhead excluded).
	raw := CountStats(doc)
	if raw.TotalWords <= got.Words {
		t.Fatalf("expected raw TotalWords (%d) > net prose Words (%d)", raw.TotalWords, got.Words)
	}
}

func TestCountProseWordsEmptyAndFenceIdentifierOnly(t *testing.T) {
	if got := CountProseWords(""); got != (ProseStats{}) {
		t.Fatalf("empty doc = %+v, want zero", got)
	}
	onlyMeta := "---\ntitle: Only Frontmatter\n---\n\n<!-- only comment -->\n\n```typescript\n```\n"
	if got := CountProseWords(onlyMeta); got.Words != 0 || got.Characters != 0 {
		t.Fatalf("metadata-only doc = %+v, want zero prose words", got)
	}
}
