//go:build litheplugin && cgo

package main

import (
	"strings"
	"testing"

	"markstack/internal/editorhost/protocol"
)

func TestCustomEditorSaveFeedback(t *testing.T) {
	p := opened(t)
	p.chinese, p.custom, p.boundID = true, true, "a"
	p.input("新稿", false, 6, 6)
	p.next()
	if !strings.Contains(p.status(), "同步") || !strings.Contains(p.status(), "保存") {
		t.Fatal(p.status())
	}
	p.complete(ans(2, "新稿"))
	if !strings.Contains(p.status(), "未保存") {
		t.Fatal(p.status())
	}
	p.save()
	if !strings.Contains(p.status(), "正在保存") {
		t.Fatal(p.status())
	}
	p.next()
	r := ans(2, "新稿")
	r.Saved, r.Dirty = true, false
	p.complete(r)
	if p.status() != "已保存" {
		t.Fatal(p.status())
	}
	p.input("又写", false, 6, 6)
	p.next()
	p.complete(ans(3, "又写"))
	p.changed(protocol.DocumentEvent{ID: "a", Version: 3})
	p.next()
	if p.status() != "已保存" {
		t.Fatal(p.status())
	}
}
