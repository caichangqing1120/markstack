package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vivaui/viva/gfx"

	"markstack/internal/publication"
)

func TestPublicationRepairAIOnlyPlansVerifiedChanges(t *testing.T) {
	s, d := testDriver(t)
	defer s.shutdownBackground()
	const private = "PRIVATE_CONTENT_NOT_FOR_MODEL"
	src := "# " + private + "\n\n第一处，，第二处。。\n\n~~~go\n" + strings.Repeat("x", 125) + private + "\n~~~\n"
	s.session.Current().Replace(src)
	s.mode = editMode
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		body, _ := io.ReadAll(r.Body)
		raw := string(body)
		if strings.Contains(raw, private) || strings.Contains(raw, "第一处") || strings.Contains(raw, "未命名") || !strings.Contains(raw, "wide-code") {
			t.Error("AI prompt exposed source or omitted layout metadata")
		}
		if !strings.Contains(raw, "longestLine") || !strings.Contains(raw, fmt.Sprint(125+len(private))) {
			t.Error("the model cannot choose a wrap limit without a line length")
		}
		answer := `[{"id":1,"action":"dedupe"},{"id":2,"action":"skip"},{"id":3,"action":"wrap72"}]`
		content, _ := json.Marshal(answer)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%s}}]}\n\ndata: [DONE]\n\n", content)
	}))
	defer server.Close()
	configureAIAssistantTest(s, server.URL)
	p := &s.panels.publication
	openPublication(s)
	pumpAIUntil(t, d, func() bool { return p.scan.ready == nil })
	if calls.Load() != 0 {
		t.Fatal("preview started AI without user action")
	}
	p.beginRepair(s, true)
	pumpAIUntil(t, d, func() bool { return p.repair != nil && p.repair.ready() })
	review := p.repair
	if review.fallback || calls.Load() != 1 || len(review.changes) != 3 || review.changes[1].Selected || review.changes[2].Mode != "wrap72" {
		t.Fatalf("wrong model plan: %+v fallback=%v", review.changes, review.fallback)
	}
	if !strings.Contains(review.trial.Source, "第一处，第二处。。") || s.session.Current().Text() != src {
		t.Fatal("proposal was applied before confirmation")
	}
	review.changes[1].Selected = true
	review.reflow(s, p.request)
	pumpAIUntil(t, d, review.ready)
	if calls.Load() != 1 || len(review.trial.Patches) != 2 {
		t.Fatal("selection should only reflow locally")
	}
	p.stopRepair()
	if s.session.Current().Text() != src {
		t.Fatal("cancel changed text")
	}
}

func TestPublicationRepairFallbackRetryAndCancellation(t *testing.T) {
	s, d := testDriver(t)
	defer s.shutdownBackground()
	s.mode = editMode
	doc := s.session.Current()
	const src = "正文，，一句。"
	doc.Replace(src)
	var calls atomic.Int32
	started, canceled := make(chan struct{}), make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "text/event-stream")
		if calls.Add(1) == 1 {
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"invalid plan\"}}]}\n\ndata: [DONE]\n\n")
			return
		}
		close(started)
		select {
		case <-r.Context().Done():
			close(canceled)
		case <-time.After(5 * time.Second):
		}
	}))
	defer server.Close()
	configureAIAssistantTest(s, server.URL)
	openPublication(s)
	p := &s.panels.publication
	pumpAIUntil(t, d, func() bool { return p.scan.ready == nil })
	clickID(t, d, publicationRepairStart)
	pumpAIUntil(t, d, func() bool { return p.repair != nil && p.repair.ready() })
	if !p.repair.fallback || p.repair.trial.Source != "正文，一句。" || !m3HasHit(d, publicationRepairRetry) {
		t.Fatal("expected a labeled local fallback and retry action")
	}
	clickID(t, d, publicationRepairRetry)
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("retry did not issue a request")
	}
	if err := d.Pump(); err != nil || hasText(d, "应用所选 · 1") || hasText(d, "应用有效项 · 1") {
		t.Fatal("the pending plan must not claim verified changes")
	}
	if err := d.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	select {
	case <-canceled:
	case <-time.After(3 * time.Second):
		t.Fatal("cancel did not stop the request")
	}
	if p.repair != nil || !p.open || doc.Text() != src || calls.Load() != 2 {
		t.Fatal("cancellation did not preserve the draft and original preview")
	}
}

func TestPublicationRepairRejectsModelWrites(t *testing.T) {
	original := []publication.RepairChange{{Mode: "dedupe", Selected: true}}
	for _, input := range []string{`[{"id":1,"action":"rewrite","text":"new"}]`, `[{"id":1,"action":"next"}]`, `[{"id":1,"action":"skip"},{"id":1,"action":"dedupe"}]`, `[]`, `[{"id":0,"action":"dedupe"}]`, `[{"id":1,"action":"skip"}] garbage`} {
		if _, err := publication.DecodeRepairPlan(input, original); err == nil {
			t.Errorf("invalid response accepted: %s", input)
		}
	}
	if !original[0].Selected {
		t.Fatal("partial response changed original decisions")
	}
}
