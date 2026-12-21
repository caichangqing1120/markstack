package main

import (
	"testing"
	"time"

	"github.com/vivaui/viva/gfx"

	"markstack/internal/viewportmotion"
)

func TestFeedbackSeverityDoesNotHideActionableErrors(t *testing.T) {
	state, driver := testDriver(t)
	t.Cleanup(state.shutdownBackground)
	showFeedback(state, feedbackError, "磁盘空间不足，请选择其他位置", "No disk space; choose another location")
	if state.toast.tone != feedbackError || state.message == "" {
		t.Fatal("error did not retain its explicit tone and persistent recovery message")
	}
	if err := driver.Advance(time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if err := driver.Advance(toastDuration + time.Second); err != nil {
		t.Fatal(err)
	}
	if state.toast.label != "" || state.message != "磁盘空间不足，请选择其他位置" {
		t.Fatal("toast expiry hid the actionable error")
	}
	showFeedback(state, feedbackSuccess, "已复制 error.log 的路径", "Copied the path to error.log")
	if state.toast.tone != feedbackSuccess || state.message != "磁盘空间不足，请选择其他位置" {
		t.Fatal("success feedback guessed severity from text or discarded the existing error")
	}
	state.showToast("已复制", "Copied")
	if state.toast.tone != feedbackInfo {
		t.Fatal("legacy toast no longer defaults to informational feedback")
	}
}

func TestWorkbenchReduceMotionSettlesWithoutFrames(t *testing.T) {
	var canvas gfx.Canvas
	var motion viewportmotion.MotionEngine
	motion.Seed("sidebar", 200, 260)
	motion.Seed("toc", 0.3, 1)
	canvas.SetReduceMotion(true)
	if got := motion.Step(time.Now(), canvas.ReduceMotion(), canvas.RequestFrame, "sidebar", 260, time.Second); got != 260 {
		t.Fatalf("sidebar=%v", got)
	}
	if got := motion.PulseAlpha(time.Now(), canvas.ReduceMotion(), canvas.RequestFrame, "toc", true, 0.3, time.Second); got != 1 {
		t.Fatalf("TOC alpha=%v", got)
	}
	if _, pending := canvas.NextFrame(); pending {
		t.Fatal("reduced motion kept requesting frames")
	}
	canvas.SetReduceMotion(false)
	if got := motion.PulseAlpha(time.Now(), canvas.ReduceMotion(), canvas.RequestFrame, "toc", true, 0.3, time.Second); got != 1 {
		t.Fatal("disabling reduced motion replayed an already-visible popover entrance")
	}
	if _, pending := canvas.NextFrame(); pending {
		t.Fatal("settled controls kept requesting frames")
	}
}
