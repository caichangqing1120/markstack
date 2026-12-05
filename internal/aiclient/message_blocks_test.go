package aiclient

import "testing"

func TestParseMessageBlocks(t *testing.T) {
	src := "Intro paragraph.\n\n```go\nfunc hi() {}\n```\n\nTrailing note.\n\n~~~python\nprint(1)"
	blocks := ParseMessageBlocks(src)
	if len(blocks) != 4 {
		t.Fatalf("got %d blocks: %+v", len(blocks), blocks)
	}
	if blocks[0].Kind != BlockText || blocks[0].Text != "Intro paragraph." {
		t.Fatalf("block 0 = %+v", blocks[0])
	}
	if blocks[1].Kind != BlockCode || blocks[1].Language != "go" || blocks[1].Text != "func hi() {}" {
		t.Fatalf("block 1 = %+v", blocks[1])
	}
	if blocks[2].Kind != BlockText || blocks[2].Text != "Trailing note." {
		t.Fatalf("block 2 = %+v", blocks[2])
	}
	if blocks[3].Kind != BlockCode || blocks[3].Language != "python" || blocks[3].Text != "print(1)" {
		t.Fatalf("block 3 (unclosed streaming) = %+v", blocks[3])
	}
}
