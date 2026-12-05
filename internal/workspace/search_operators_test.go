package workspace

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestStructuredSearchOperatorsAndBM25Retrieval(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "rfc"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "rfc", "sync-design.md"), []byte("---\ntitle: 增量加密同步设计\ntags: [architecture, sync]\n---\n\n# 同步引擎\n\n采用 AES-256-GCM 分块去重与三向合并。\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "journal.md"), []byte("# 随笔\n\n今天喝了手冲咖啡 #life\n"), 0644); err != nil {
		t.Fatal(err)
	}

	var hits []SearchHit
	_, err := Search(context.Background(), root, SearchOptions{Query: "tag:architecture"}, func(h SearchHit) bool {
		hits = append(hits, h)
		return true
	})
	if err != nil || len(hits) != 1 || filepath.ToSlash(hits[0].Relative) != "rfc/sync-design.md" {
		t.Fatalf("tag:architecture hits=%+v err=%v", hits, err)
	}

	hits = nil
	_, err = Search(context.Background(), root, SearchOptions{Query: "path:rfc 分块去重"}, func(h SearchHit) bool {
		hits = append(hits, h)
		return true
	})
	if err != nil || len(hits) != 1 || hits[0].FileName {
		t.Fatalf("path:rfc 分块去重 hits=%+v err=%v", hits, err)
	}

	snippets, err := RetrieveRelevantNotes(context.Background(), root, "AES-256-GCM 增量同步怎么处理冲突", "", 3)
	if err != nil || len(snippets) == 0 || snippets[0].Relative != "rfc/sync-design.md" {
		t.Fatalf("RetrieveRelevantNotes = %+v err=%v", snippets, err)
	}
}
