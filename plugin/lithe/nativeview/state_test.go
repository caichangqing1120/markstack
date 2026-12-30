package main

import (
	"markstack/internal/editorhost/protocol"
	"testing"
)

func opened(t *testing.T) *panel {
	t.Helper()
	p := newPanel()
	p.title = "MarkStack · README.md"
	p.load(ans(1, "初稿"))
	p.selectBlock(0)
	return p
}
func ans(v int, text string) protocol.Reply {
	return protocol.Reply{
		Target: protocol.Target{ID: "a", Token: "token", Version: v}, Title: "MarkStack · README.md", Total: 1, Dirty: v > 1,
		Blocks: []protocol.Block{{Text: text, Preview: text, Editable: true, Kind: "paragraph"}},
	}
}

func TestNeverWriteCompositionOrReapplyPendingText(t *testing.T) {
	p := opened(t)
	p.input("nihao", true, 0, 0)
	p.save()
	if _, ok := p.next(); ok {
		t.Fatal("sent uncommitted IME text")
	}
	p.input("你好", false, 6, 6)
	first, ok := p.next()
	if !ok || first.Op != "apply" || first.Change.Text != "你好" || first.Version != 1 {
		t.Fatal(first)
	}
	p.input("你好二", false, 9, 9)
	p.save()
	if _, ok := p.next(); ok {
		t.Fatal("parallel writes")
	}
	r := ans(2, "你好")
	r.Applied = true
	p.complete(r)
	second, ok := p.next()
	if !ok || second.Change == nil || second.Change.Text != "你好二" || second.Version != 2 || second.Op != "save" {
		t.Fatal(second)
	}
	r = ans(3, "你好二")
	r.Applied = true
	r.Saved = true
	r.Dirty = false
	p.complete(r)
	if _, ok := p.next(); ok || p.local() || p.code != "saved" {
		t.Fatal("duplicate request after acknowledgement")
	}
}

func TestRejectedEditKeepsDraftAndDisallowsBlindRetry(t *testing.T) {
	p := opened(t)
	p.input("草稿", false, 6, 6)
	p.next()
	p.complete(protocol.Reply{Code: "stale"})
	p.save()
	p.selectBlock(-1)
	if _, ok := p.next(); ok || !p.local() || p.draft != "草稿" || p.code != "stale" {
		t.Fatal("lost or replayed rejected edit")
	}
}

func TestApplyAcknowledgedEvenIfDiskChanged(t *testing.T) {
	p := opened(t)
	p.input("新稿", false, 6, 6)
	p.save()
	q, ok := p.next()
	if !ok || q.Op != "save" {
		t.Fatal(q)
	}
	r := ans(2, "新稿")
	r.Applied = true
	r.Code = "disk"
	p.complete(r)
	if p.local() || !p.doc.Dirty || p.code != "disk" {
		t.Fatalf("%+v", p)
	}
	if _, ok := p.next(); ok {
		t.Fatal("retried disk save")
	}
}

func TestNavigationDoesNotSwitchAwayWithLocalDraft(t *testing.T) {
	p := opened(t)
	p.input("未发出", false, 9, 9)
	p.navigate("source", 0)
	q, ok := p.next()
	if !ok || q.Op != "apply" {
		t.Fatal(q)
	}
}

func TestReadRacingWithTypingNeverDropsTheDraft(t *testing.T) {
	p := opened(t)
	p.navigate("read", 0)
	if _, ok := p.next(); !ok {
		t.Fatal("no read request")
	}
	p.input("更新的文字", false, 12, 12)
	p.complete(ans(1, "初稿"))
	if p.draft != "更新的文字" || p.selected != 0 {
		t.Fatal("refresh lost local typing")
	}
}
func TestCorrectionCanLeaveUnsafeStateButNotOverwriteNewVersion(t *testing.T) {
	p := opened(t)
	p.input("x\ny", false, 3, 3)
	p.next()
	p.complete(protocol.Reply{Code: "unsafe"})
	if _, sent := p.next(); sent {
		t.Fatal("retry without user change")
	}
	p.input("xy", false, 2, 2)
	if q, sent := p.next(); !sent || q.Change.Text != "xy" {
		t.Fatal("didn't send corrected text")
	}
	p.complete(protocol.Reply{Code: "stale"})
	p.input("xyz", false, 3, 3)
	if _, sent := p.next(); sent {
		t.Fatal("retried against stale version")
	}
}

func TestAppendOnlyOnExplicitConfirmationAndOneAcknowledgement(t *testing.T) {
	p := opened(t)
	p.beginAppend()
	p.input("正文", false, 6, 6)
	if _, sent := p.next(); sent {
		t.Fatal("adding each keystroke as a paragraph")
	}
	p.save()
	q, ok := p.next()
	if !ok || q.Op != "save" || q.Change.Action != "append" || q.Change.Text != "正文" {
		t.Fatal(q)
	}
	r := ans(2, "初稿")
	r.Applied = true
	r.Saved = true
	r.Dirty = false
	p.complete(r)
	if p.local() || p.adding || p.code != "saved" {
		t.Fatal("append not acknowledged")
	}
}
func TestRecoveredDraftDoesNotCrossDocumentsOrAutoSubmit(t *testing.T) {
	p := opened(t)
	var saved draftCache
	p.doc.Scope = "workspace/epoch/a"
	p.input("草稿", false, 6, 6)
	p.next()
	saved.remember(p)
	another := opened(t)
	another.doc.Scope = "other-project/a"
	saved.recover(another)
	if another.local() {
		t.Fatal("disclosed a draft to a different workspace")
	}
	again := opened(t)
	again.doc.Scope = p.doc.Scope
	saved.recover(again)
	if !again.local() || again.draft != "草稿" || !again.blocked {
		t.Fatal("lost unacknowledged text")
	}
	if _, sent := again.next(); sent {
		t.Fatal("replayed abandoned operation")
	}
	p.input("不持久化", true, 0, 0)
	saved.remember(p)
	saved.recover(again)
	if again.draft != "草稿" {
		t.Fatal("preedit changed draft")
	}
}

func TestSaveAcknowledgementOnlyCoversSubmittedText(t *testing.T) {
	p := opened(t)
	p.save()
	first, ok := p.next()
	if !ok || first.Op != "save" {
		t.Fatal("save not sent")
	}
	p.input("继续", false, 6, 6)
	r := ans(1, "初稿")
	r.Saved = true
	p.complete(r)
	if p.code == "saved" || !p.local() {
		t.Fatalf("later text shown as saved: %q", p.code)
	}
	if q, ok := p.next(); !ok || q.Op != "apply" || q.Change.Text != "继续" {
		t.Fatal(q)
	}
}

func TestSaveWhileAppendingUsesAcknowledgedVersionOnce(t *testing.T) {
	p := opened(t)
	p.beginAppend()
	p.input("附录", false, 6, 6)
	p.command = &protocol.Request{Op: "apply", Change: &protocol.Change{Action: "append", Text: p.draft}}
	p.next()
	p.save()
	r := ans(2, "初稿")
	r.Applied = true
	p.complete(r)
	q, ok := p.next()
	if !ok || q.Op != "save" || q.Version != 2 || q.Change != nil {
		t.Fatalf("dropped save or duplicate insertion: %+v", q)
	}
}

func TestSaveAgainAfterTypingDuringSave(t *testing.T) {
	p := opened(t)
	p.input("一", false, 3, 3)
	p.save()
	p.next()
	p.input("二", false, 3, 3)
	p.save()
	r := ans(2, "一")
	r.Applied, r.Saved, r.Dirty = true, true, false
	p.complete(r)
	q, ok := p.next()
	if !ok || q.Op != "save" || q.Version != 2 || q.Change == nil || q.Change.Text != "二" {
		t.Fatalf("lost second explicit save: %+v", q)
	}
}

func TestCompositionSurvivesOutstandingAppend(t *testing.T) {
	p := opened(t)
	p.beginAppend()
	p.input("一", false, 3, 3)
	p.save()
	p.next()
	p.input("一er", true, 3, 5)
	r := ans(2, "初稿")
	r.Applied, r.Saved, r.Dirty = true, true, false
	p.complete(r)
	if !p.composing || !p.adding {
		t.Fatal("destroyed input during composition")
	}
	p.input("一二", false, 6, 6)
	if _, ok := p.next(); ok || p.draft != "一二" || !p.blocked {
		t.Fatal("resubmitted or lost edited append")
	}
}

func TestPendingEditRevertedBeforeCloseKeepsUsersLastIntent(t *testing.T) {
	p := opened(t)
	p.doc.Scope = "test-revert"
	p.input("A", false, 1, 1)
	p.next()
	p.input("初稿", false, 6, 6)
	var saved draftCache
	saved.remember(p)
	again := opened(t)
	r := ans(2, "A")
	r.Scope = p.doc.Scope
	r.Token = "new"
	again.load(r)
	saved.recover(again)
	if !again.blocked || again.draft != "初稿" {
		t.Fatal("dropped reversal while earlier write in flight")
	}
}

func TestConflictCanRevealSourceWithoutDroppingOrRetrying(t *testing.T) {
	p := opened(t)
	p.input("未确认", false, 9, 9)
	p.next()
	p.complete(protocol.Reply{Code: "stale"})
	p.navigate("source", 0)
	q, ok := p.next()
	if !ok || q.Op != "source" || q.Change != nil || q.ID != "a" {
		t.Fatal("the source is inaccessible when the user needs to resolve a conflict")
	}
	p.complete(protocol.Reply{})
	if p.code != "stale" || !p.blocked || p.draft != "未确认" {
		t.Fatalf("revealing source cleared the warning or draft: %+v", p)
	}
	if _, sent := p.next(); sent {
		t.Fatal("retried stale text after returning from the source tab")
	}
}

func TestTypingAfterSnapshotSizeRefusalCanRecover(t *testing.T) {
	p := opened(t)
	p.input("多出一个字", false, 15, 15)
	p.next()
	p.complete(protocol.Reply{Code: "limit"})
	if _, sent := p.next(); sent {
		t.Fatal("retried rejected text")
	}
	p.input("短", false, 3, 3)
	q, ok := p.next()
	if !ok || q.Change == nil || q.Change.Text != "短" || q.Op != "apply" {
		t.Fatal("a shorter draft is still blocked", q)
	}
}

func TestCancelPendingFormatIfInputChangedInClickFrame(t *testing.T) {
	p := opened(t)
	p.input("初稿", false, 0, 6)
	p.action(0, "**")
	// The toolbar is drawn before the native editor is read.
	p.input("新稿", false, 6, 6)
	q, ok := p.next()
	if !ok || q.Change == nil || q.Change.Text != "新稿" || q.Change.Action != "" {
		t.Fatalf("formatted words that have already been replaced: %+v", q.Change)
	}
}

func TestSourceClickDuringSaveUsesConfirmedState(t *testing.T) {
	for _, result := range []string{"saved", "failed", "typing", "composing"} {
		t.Run(result, func(t *testing.T) {
			p := opened(t)
			p.save()
			q, ok := p.next()
			if !ok || q.Op != "save" {
				t.Fatal(q)
			}
			p.navigate("source", 0)
			if _, sent := p.next(); sent {
				t.Fatal("second request still in flight")
			}
			r := ans(1, "初稿")
			r.Saved = true
			switch result {
			case "failed":
				r = protocol.Reply{Code: "disk"}
			case "typing":
				p.input("新稿", false, 6, 6)
			case "composing":
				p.input("x", true, 0, 1)
				p.input("初稿", false, 0, 0)
			}
			p.complete(r)
			next, sent := p.next()
			if result == "saved" && (!sent || next.Op != "source" || next.ID != "a" || next.Change != nil) {
				t.Fatalf("lost Source click: %+v", next)
			}
			if result != "saved" && sent && next.Op == "source" {
				t.Fatal("switched despite intervening event")
			}
			if result == "typing" && (!sent || next.Op != "apply" || next.Change.Text != "新稿") {
				t.Fatal("lost new draft")
			}
		})
	}
}

func TestWritingFollowsAcknowledgedProjection(t *testing.T) {
	for _, tc := range []struct {
		input, text string
		index       int
	}{
		{"# 初稿", "初稿", 0}, {"**初稿**", "初稿", 0}, {"初稿\n\n新", "新", 1}, {"", "后文", 0}, {"初稿\n\n新", "新", protocol.PageSize},
	} {
		p := opened(t)
		p.input(tc.input, false, len(tc.input), len(tc.input))
		p.next()
		r := ans(2, tc.text)
		r.Applied = true
		r.Focus = &protocol.Focus{Index: tc.index, Caret: len(tc.text)}
		r.Page = tc.index / protocol.PageSize
		if tc.index == 1 {
			r.Blocks = append(ans(2, "初稿").Blocks, r.Blocks...)
		}
		p.complete(r)
		if p.blocked || p.local() || p.selected != tc.index%protocol.PageSize || p.doc.Page != r.Page || p.draft != tc.text {
			t.Fatalf("%q -> %+v", tc.input, p)
		}
		if _, ok := p.next(); ok {
			t.Fatal("replayed acknowledged change")
		}
	}
}

func TestWritingKeepsNewInputAfterSplit(t *testing.T) {
	p := opened(t)
	p.input("初稿\n\n新", false, 11, 11)
	p.next()
	p.input("初稿\n\n新稿", false, 14, 14)
	p.save()
	r := ans(2, "初稿")
	r.Blocks = append(r.Blocks, ans(2, "新").Blocks...)
	r.Focus = &protocol.Focus{Index: 1, Caret: 3}
	r.Applied = true
	p.complete(r)
	q, ok := p.next()
	if !ok || q.Op != "save" || q.Change == nil || q.Change.Index != 1 || q.Change.Text != "新稿" {
		t.Fatalf("%+v %+v", q, p)
	}
}

func TestWritingTrailingBreakSurvivesSave(t *testing.T) {
	p := opened(t)
	p.input("初稿\n", false, 7, 7)
	p.next()
	r := ans(2, "初稿")
	r.Focus = &protocol.Focus{Index: 0, Caret: 7, Trailing: 1}
	r.Applied = true
	p.complete(r)
	p.save()
	if q, ok := p.next(); !ok || q.Op != "save" || q.Change != nil {
		t.Fatalf("save %+v", q)
	}
	r = ans(2, "初稿")
	r.Saved = true
	p.complete(r)
	p.input("初稿\n继续", false, 13, 13)
	q, ok := p.next()
	if !ok || q.Change == nil || q.Change.Trailing != 1 {
		t.Fatalf("lost trailing newline %+v", q.Change)
	}
}

func TestWritingIncompleteMarkerKeepsFieldUntilCommit(t *testing.T) {
	for _, text := range []string{"#", "## ", "*", "**hello*", "- ", "1. "} {
		p := opened(t)
		p.input(text, false, len(text), len(text))
		if _, sent := p.next(); sent {
			t.Fatalf("prematurely converted %q", text)
		}
		p.selectBlock(-1)
		if q, ok := p.next(); !ok || q.Change.Text != text {
			t.Fatalf("did not finish %q", text)
		}
	}
}

func TestWritingDoneWaitsOrExplains(t *testing.T) {
	for _, failed := range []bool{true, false} {
		p := opened(t)
		p.input("修改", false, 6, 6)
		p.next()
		p.selectBlock(-1)
		if failed {
			p.complete(protocol.Reply{Code: "unsafe"})
			if !p.finishRefused || p.selected != 0 || p.draft != "修改" || p.code != "unsafe" {
				t.Fatal("missing refusal or draft")
			}
			p.selectBlock(-1)
			if !p.finishRefused {
				t.Fatal("ignored Done")
			}
		} else {
			p.complete(ans(2, "修改"))
			if p.selected != -1 || p.local() {
				t.Fatal("Done didn't finish after acknowledgement")
			}
		}
	}
}

func TestWritingCommitCandidate(t *testing.T) {
	for _, tc := range []struct{ value, want string }{
		{"前你好\n后", "前你好后"}, {"前\n后", "前原后"}, {"前你好后", "前你好后"}, {"前原后", "前原后"},
	} {
		p := opened(t)
		p.draft = "前原后"
		p.markedPrefix, p.markedSuffix = "前", "后"
		if got := p.commitCandidate(tc.value); got != tc.want {
			t.Fatalf("got %q want %q", got, tc.want)
		}
	}
}
