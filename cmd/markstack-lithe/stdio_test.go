package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"markstack/internal/editorhost/protocol"
)

type object = map[string]any

// Exercise the real SDK and its LSP framing, switching active tabs after open.
func TestLiveBufferWorkflow(t *testing.T) {
	in, w := io.Pipe()
	r, out := io.Pipe()
	done := make(chan int, 1)
	go func() { done <- backend().Serve(in, out); in.Close(); out.Close() }()
	t.Cleanup(func() { w.Close(); r.Close() })
	frames := make(chan object)
	go func() {
		defer close(frames)
		reader := bufio.NewReader(r)
		for {
			var n int
			for {
				line, err := reader.ReadString('\n')
				if err != nil {
					return
				}
				if line == "\r\n" {
					break
				}
				if strings.HasPrefix(line, "Content-Length:") {
					fmt.Sscanf(line, "Content-Length: %d", &n)
				}
			}
			raw := make([]byte, n)
			var frame object
			if _, err := io.ReadFull(reader, raw); err != nil || json.Unmarshal(raw, &frame) != nil {
				return
			}
			if frame["id"] != nil {
				frames <- frame
			}
		}
	}()
	send := func(frame object) {
		t.Helper()
		frame["jsonrpc"] = "2.0"
		raw, err := json.Marshal(frame)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = fmt.Fprintf(w, "Content-Length: %d\r\n\r\n%s", len(raw), raw); err != nil {
			t.Fatal(err)
		}
	}
	read := func() object {
		t.Helper()
		select {
		case f := <-frames:
			if f == nil {
				t.Fatal("stdio closed")
			}
			return f
		case <-time.After(5 * time.Second):
			t.Fatal("backend timeout")
			return nil
		}
	}
	versions := object{"versions": []int{0}}
	send(object{"id": 1, "method": "initialize", "params": object{"rootUri": "file:///tmp/state/", "capabilities": object{"experimental": object{"litheFunctions": versions, "litheLogging": versions}}}})
	f := read()
	if f["error"] != nil {
		t.Fatal(f)
	}
	send(object{"method": "initialized", "params": object{}})
	ctx := object{"contextID": "ws-01", "generation": 1}
	source := "# 📖\n\n😀中文 **原样**\n"
	doc := object{"documentID": "d1", "version": 4, "encoding": "utf-8", "path": "docs/README.md", "isDirty": true, "isReadOnly": false, "lineEnding": "lf"}
	methods := []string{"editor/getActive", "editor/openView", "documents/getSnapshot", "documents/list", "editor/applyEdits", "documents/save", "workspace/getFolders", "editor/reveal", "browser/openExternal", "workspace/readFile"}
	for i := range methods {
		methods[i] = "lithe/host/" + methods[i]
	}
	calls, edits, saves := 0, 0, 0
	var title string
	opened, files := 0, 0
	invoke := func(q protocol.Request, context any) protocol.Reply {
		t.Helper()
		calls++
		send(object{"method": "lithe/function/invoke", "id": 100 + calls, "params": object{"functionID": protocol.Function, "operationID": fmt.Sprintf("o%d", calls), "params": q, "context": context}})
		for {
			f := read()
			if f["error"] != nil {
				t.Fatalf("%v", f)
			}
			if f["method"] == nil {
				var reply protocol.Reply
				data, _ := json.Marshal(f["result"])
				if err := json.Unmarshal(data, &reply); err != nil {
					t.Fatal(err)
				}
				return reply
			}
			p, _ := f["params"].(object)
			method := strings.TrimPrefix(f["method"].(string), "lithe/host/")
			if method != "getCapabilities" && p["context"].(object)["contextID"] != "ws-01" {
				t.Fatalf("wrong context %v", p)
			}
			var result any
			switch method {
			case "getCapabilities":
				result = object{"services": object{"editor": object{"methods": methods}}}
			case "editor/getActive":
				if title != "" {
					t.Fatal("retargeted after switching tabs")
				}
				result = doc
			case "editor/openView":
				title = p["title"].(string)
				if p["viewID"] != protocol.ViewID || !strings.Contains(title, "README.md") {
					t.Fatal(p)
				}
				result = object{"opened": true}
			case "browser/openExternal":
				if p["url"] != "https://example.org/" {
					t.Fatal(p)
				}
				opened++
				result = object{"opened": true}
			case "workspace/readFile":
				if p["resource"].(object)["path"] != "docs/图.png" {
					t.Fatal(p)
				}
				files++
				result = object{"base64": "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+jRZkAAAAASUVORK5CYII=", "byteCount": 68}
			case "documents/list":
				result = object{"documents": []object{doc}}
			case "documents/getSnapshot":
				if p["documentID"] != "d1" {
					t.Fatal(p)
				}
				result = object{"document": doc, "text": source}
			case "editor/applyEdits":
				edits++
				if p["expectedVersion"] != float64(4) || p["documentID"] != "d1" {
					t.Fatal(p)
				}
				batch, _ := json.Marshal(p["edits"])
				if string(batch) != "[{\"range\":{\"end\":{\"column\":4,\"line\":3},\"start\":{\"column\":3,\"line\":3}},\"text\":\"新\"}]" {
					t.Fatalf("wrong host patch %s", batch)
				}
				doc["version"] = 5
				source = "# 📖\n\n😀新文 **原样**\n"
				result = object{"documentID": "d1", "version": 5, "applied": true}
			case "documents/save":
				saves++
				if p["expectedVersion"] != float64(5) || p["documentID"] != "d1" {
					t.Fatal(p)
				}
				doc["isDirty"] = false
				result = object{"document": doc}
			case "workspace/getFolders":
				result = object{"folders": []object{{"rootID": "r1"}}}
			case "editor/reveal":
				res := p["resource"].(object)
				if res["path"] != "docs/README.md" || res["rootID"] != "r1" {
					t.Fatal(p)
				}
				result = doc
			default:
				t.Fatalf("unexpected service %v", f)
			}
			send(object{"id": f["id"], "result": result})
		}
	}
	if x := invoke(protocol.Request{Op: "open"}, ctx); x.Code != "" || title == "" {
		t.Fatal(x)
	}
	q := protocol.Request{Op: "read", Title: title}
	b := invoke(q, ctx)
	if !b.Dirty || b.Version != 4 || len(b.Blocks) != 2 || b.Blocks[1].Text != "😀中文 原样" {
		t.Fatalf("bad snapshot %+v", b)
	}
	q.Target = b.Target
	q.Op = "link"
	for _, link := range []string{"file:///tmp/a", "javascript:alert(1)", "https://a@b.example/"} {
		q.URL = link
		if x := invoke(q, ctx); x.Code != "invalid" || opened != 0 {
			t.Fatal(x)
		}
	}
	q.URL = "https://example.org/"
	if x := invoke(q, ctx); x.Code != "" || opened != 1 {
		t.Fatal(x)
	}
	q.URL = ""
	original := source
	source = "前 ![图](图.png) 后\n\n![外部](https://example.org/no.png)\n"
	if x := invoke(protocol.Request{Op: "read", Title: title, Canvas: true}, ctx); x.Code != "" || string(x.Markdown) != source || len(x.Pictures) != 1 || files != 1 || edits != 0 || saves != 0 {
		t.Fatalf("canvas=%+v files=%d", x, files)
	}
	source = original
	q.Op = "apply"
	q.Change = &protocol.Change{Index: 1, Text: "😀新文 原样"}
	edited := invoke(q, ctx)
	if !edited.Applied || edited.Version != 5 || !edited.Dirty || edits != 1 || saves != 0 {
		t.Fatal(edited)
	}
	if stale := invoke(q, ctx); stale.Code != "stale" || edits != 1 {
		t.Fatal(stale)
	}
	q.Op = "save"
	q.Target = edited.Target
	q.Change = nil
	saved := invoke(q, ctx)
	if !saved.Saved || saved.Dirty || saves != 1 {
		t.Fatal(saved)
	}
	q.Op = "source"
	if x := invoke(q, ctx); x.Code != "" {
		t.Fatal(x)
	}
	doc["isReadOnly"] = true
	q.Op = "save"
	if x := invoke(q, ctx); x.Code != "readonly" || saves != 1 {
		t.Fatal(x)
	}
	doc["isReadOnly"] = false
	source = "unrelated change"
	if x := invoke(q, ctx); x.Code != "stale" || saves != 1 {
		t.Fatal(x)
	}
	q.Op = "read"
	source = strings.Repeat("x", 131073)
	if x := invoke(q, ctx); x.Code != "limit" {
		t.Fatal(x)
	}
	source = "original\rtext\nother"
	if x := invoke(q, ctx); x.Code != "lineEnding" || edits != 1 || saves != 1 {
		t.Fatal("bare CR should stay in source", x)
	}
	source = "second file"
	doc["path"] = "second.md"
	if x := invoke(q, ctx); x.Code != "closed" {
		t.Fatal(x)
	}
	send(object{"id": 999, "method": "shutdown"})
	read()
	send(object{"method": "exit"})
	select {
	case rc := <-done:
		if rc != 0 {
			t.Fatal(rc)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("shutdown timeout")
	}
}
