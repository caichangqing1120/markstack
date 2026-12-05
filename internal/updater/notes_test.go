package updater

import (
	"strings"
	"testing"
)

func TestExtractReleaseHighlightsSelectsLanguageAndCleansMarkdown(t *testing.T) {
	bilingual := "## 墨栈 MarkStack v0.7.0\n\n### 核心更新\n- **增量更新说明**：弹窗内直接展示本次更新内容；\n- **交互式图谱**：支持 `Local Graph` 与全库鸟瞰图谱。\n\n---\n\n## MarkStack v0.7.0 (English)\n\n### Highlights\n- **Release Notes in Updater**: View concise changelogs before installing.\n- **Interactive Knowledge Graph**: Explore local and global vault connections.\n"

	zh := ExtractReleaseHighlights(bilingual, false, 6)
	if len(zh) != 2 || !strings.Contains(zh[0], "增量更新说明") || strings.Contains(zh[0], "**") {
		t.Fatalf("unexpected zh highlights: %#v", zh)
	}
	en := ExtractReleaseHighlights(bilingual, true, 6)
	if len(en) != 2 || !strings.Contains(en[0], "Release Notes in Updater") {
		t.Fatalf("unexpected en highlights: %#v", en)
	}
}
