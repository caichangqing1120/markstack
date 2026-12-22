package main

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/vivaui/viva/gfx"

	"markstack/internal/updater"
)

type historyCall struct {
	ctx      context.Context
	response chan []updater.ReleaseSummary
}

type historyUpdateService struct {
	driverUpdateService
	requests chan historyCall
}

func (service *historyUpdateService) History(ctx context.Context, limit int) ([]updater.ReleaseSummary, error) {
	call := historyCall{ctx: ctx, response: make(chan []updater.ReleaseSummary, 1)}
	service.requests <- call
	items := <-call.response // Deliberately ignores cancellation to verify stale-result rejection.
	if items == nil {
		return nil, errors.New("history temporarily unavailable")
	}
	return items, nil
}

func TestUpdateCenterHistoryCannotBypassSignedInstall(t *testing.T) {
	state, driver := testDriver(t)
	t.Cleanup(state.shutdownBackground)
	service := &historyUpdateService{requests: make(chan historyCall, 2)}
	state.updates.service = service
	state.settingsOpen, state.settings.section = true, settingsAbout
	startUpdateHistory(state)
	request := <-service.requests
	request.response <- []updater.ReleaseSummary{{Version: "99.0.0", Date: "2026-12-10", Notes: "Unsigned display metadata"}}
	pumpAIUntil(t, driver, func() bool { return state.updates.history.loaded })
	if len(state.updates.history.items) != 1 || state.updates.offer != nil || state.updates.prepared != nil || state.updates.phase != updateIdle {
		t.Fatal("release history became an installable offer or disturbed update state")
	}
	state.requestUpdateInstall()
	if state.updates.installing || state.updates.quitPending || service.installed != 0 {
		t.Fatal("unsigned release history bypassed the signed install flow")
	}
}

func TestUpdateCenterSourceChangeCancelsStaleHistoryAndAllowsRetry(t *testing.T) {
	state, driver := testDriver(t)
	t.Cleanup(state.shutdownBackground)
	service := &historyUpdateService{requests: make(chan historyCall, 3)}
	state.updates.service = service
	startUpdateHistory(state)
	old := <-service.requests
	state.preferences.UpdateSource = updater.SourceCNB
	state.updates.syncSource(&state.preferences, !state.effectiveLocale().Chinese())
	if old.ctx.Err() == nil {
		t.Fatal("source change did not cancel the old history request")
	}
	startUpdateHistory(state)
	fresh := <-service.requests
	fresh.response <- nil
	pumpAIUntil(t, driver, func() bool { return state.updates.history.err != nil })
	startUpdateHistory(state)
	retry := <-service.requests
	retry.response <- []updater.ReleaseSummary{{Version: "2.0.0"}}
	pumpAIUntil(t, driver, func() bool { return state.updates.history.loaded })
	old.response <- []updater.ReleaseSummary{{Version: "stale"}}
	for range 10 {
		if err := driver.Advance(time.Millisecond); err != nil {
			t.Fatal(err)
		}
	}
	if state.updates.history.err != nil || state.updates.history.items[0].Version != "2.0.0" {
		t.Fatal("late history response overwrote the selected source or retry result")
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
}
