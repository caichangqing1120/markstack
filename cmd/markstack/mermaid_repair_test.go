package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"markstack/internal/editproposal"
)

const brokenDiagram = "flowchart TD\r\n%% 注释\r\n\r\n  开始 -->"
const diagramFixture = "前文保密\r\n\r\n```mermaid\r\n" + brokenDiagram + "\r\n```\r\n\r\n后文保密\r\n"

func TestMermaidDiagnosticJumpAndCorrect(t *testing.T) {
	state, d, _, _ := renderedSourceCollisionFixture(t, strings.ReplaceAll(diagramFixture, "\r\n", "\n"), true, 740)
	if !hasText(d, "第 4 行") {
		t.Fatal("missing local line in inactive code card")
	}
	clickID(t, d, renderedRows.At(1))
	if !hasText(d, "第 4 行") || !hasText(d, "箭头") || m3HasHit(d, mermaidRepairButtons.At(1)) {
		t.Fatalf("expected the local error only with AI off")
	}
	clickID(t, d, mermaidJumpButtons.At(1))
	ed := state.codeBlock.input
	sel := ed.Selection()
	if got := string([]rune(ed.String())[sel.Start:sel.End]); got != "  开始 -->" || d.Snapshot().Focused != codeInputID {
		t.Fatalf("wrong line %q or focus %v", got, d.Snapshot().Focused)
	}
	if err := d.Compose("pinyin"); err != nil {
		t.Fatal(err)
	}
	if got := state.session.Current().Text(); got != diagramFixture || m3HasHit(d, mermaidRepairButtons.At(1)) {
		t.Fatalf("composition changed diagram: %q", got)
	}
	if err := d.Type("  开始 --> 结束"); err != nil {
		t.Fatal(err)
	}
	if state.preview.blocks[1].vector.Width <= 0 || m3HasHit(d, mermaidJumpButtons.At(1)) || hasText(d, "第 4 行") {
		t.Fatal("corrected diagram kept its diagnostic")
	}
	m1Shortcut(t, d, primaryModifier(), 'z')
	if got := state.session.Current().Text(); got != diagramFixture {
		t.Fatalf("undo: %q", got)
	}
}

func TestMermaidUnsupportedTypeHasNoRepairAction(t *testing.T) {
	const source = "```mermaid\nsankey-beta\nA,B,1\n```\n"
	state, d, _, _ := renderedSourceCollisionFixture(t, source, false, 1100)
	configureAIAssistantTest(state, "http://127.0.0.1:1")
	clickID(t, d, renderedRows.At(0))
	if !hasText(d, "暂不支持的图表类型") || m3HasHit(d, mermaidRepairButtons.At(0)) {
		t.Fatal("unsupported graph was treated as a repairable error")
	}
}

func TestMermaidRepairIsScopedAndReviewed(t *testing.T) {
	for _, step := range []string{"accept", "reject", "stale", "invalid"} {
		t.Run(step, func(t *testing.T) {
			requests := make(chan string, 4)
			const valid = "flowchart TD\n  开始 --> 结束"
			response := "```mermaid\n" + valid + "\n```"
			if step == "invalid" {
				response += "\n# 逸出围栏"
			}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				raw, _ := io.ReadAll(r.Body)
				requests <- string(raw)
				writeAIFixture(w, "openai", response, true)
			}))
			defer srv.Close()
			state, d, _, _ := renderedSourceCollisionFixture(t, strings.ReplaceAll(diagramFixture, "\r\n", "\n"), true, 1050)
			defer state.shutdownBackground()
			configureAIAssistantTest(state, srv.URL)
			clickID(t, d, renderedRows.At(1))
			clickID(t, d, mermaidJumpButtons.At(1))
			if len(requests) > 0 {
				t.Fatal("jump sent a request")
			}
			clickID(t, d, mermaidRepairButtons.At(1))
			pumpAIUntil(t, d, func() bool { p, _ := state.aiCtrl().currentProposal(); return p.Status == editproposal.StatusPending })
			proposal, review := state.aiCtrl().currentProposal()
			if len(requests) == 0 || proposal.OriginalText != brokenDiagram || state.session.Current().Text() != diagramFixture || len(review.diff) == 0 {
				t.Fatalf("bad proposal scope: %q", proposal.OriginalText)
			}
			for len(requests) > 0 {
				req := <-requests
				if strings.Contains(req, "保密") || !strings.Contains(req, "开始") || !strings.Contains(req, "line 4") {
					t.Fatalf("unexpected request context: %s", req)
				}
			}
			switch step {
			case "accept":
				clickID(t, d, review.buttonID(proposalReplace))
				if got, want := state.session.Current().Text(), strings.Replace(diagramFixture, brokenDiagram, strings.ReplaceAll(valid, "\n", "\r\n"), 1); got != want || !state.session.Current().HasBOM() {
					t.Fatalf("applied %q, want %q and BOM", got, want)
				}
				if _, err := d.ShortcutChord(primaryModifier(), 'z'); err != nil {
					t.Fatal(err)
				}
			case "reject":
				clickID(t, d, review.buttonID(proposalReject))
				if state.aiCtrl().proposalStatus(proposal.ID) != editproposal.StatusRejected {
					t.Fatal("not rejected")
				}
			case "stale":
				state.session.Current().Replace("other draft")
				if state.aiCtrl().applyEditProposal(editproposal.ModeReplace) || state.session.Current().Text() != "other draft" {
					t.Fatal("stale repair applied")
				}
				return
			case "invalid":
				if review.validationWarning == "" || state.aiCtrl().applyEditProposal(editproposal.ModeReplace) {
					t.Fatal("malformed reply escaped the fence")
				}
			}
			if got := state.session.Current().Text(); got != diagramFixture {
				t.Fatalf("document not restored: %q", got)
			}
		})
	}
}
