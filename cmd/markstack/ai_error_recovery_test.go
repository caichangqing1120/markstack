package main

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"markstack/internal/aiclient"
)

func TestAIErrorRecoveryUsesTypedKindsAndRedactsSecrets(t *testing.T) {
	for _, kind := range []aiclient.ErrorKind{aiclient.ErrorAuthentication, aiclient.ErrorPermission, aiclient.ErrorEndpointOrModel, aiclient.ErrorQuota, aiclient.ErrorRateLimit, aiclient.ErrorUnavailable, aiclient.ErrorInvalidRequest, aiclient.ErrorProvider} {
		err := fmt.Errorf("request with private-test-key: %w", &aiclient.HTTPError{StatusCode: 401, Kind: kind})
		recovery := aiRecoveryForError(err, "private-test-key")
		local := func(zh, en string) string { return en }
		title, action, hint := aiRecoveryLabels(recovery, local)
		if recovery.kind != kind || title == "" || action == "" || hint == "" || strings.Contains(recovery.detail, "private-test-key") {
			t.Fatalf("kind=%v recovery=%+v title=%q action=%q hint=%q", kind, recovery, title, action, hint)
		}
	}
	if recovery := aiRecoveryForError(fmt.Errorf("authentication is a word in a local file name")); recovery.kind != "" {
		t.Fatal("ordinary errors were classified by guessing from their text")
	}
}

func TestAIErrorRecoveryActionSurvivesToastAndOnlyOpensSettings(t *testing.T) {
	state, driver := testDriver(t)
	t.Cleanup(state.shutdownBackground)
	state.ai.config = aiclient.DefaultConfig()
	state.ai.config.APIKey = "private-test-key"
	state.aiCtrl().aiFeedback(fmt.Errorf("private-test-key: %w", &aiclient.HTTPError{StatusCode: 401, Kind: aiclient.ErrorAuthentication}))
	if err := driver.Advance(time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if err := driver.Advance(toastDuration + time.Second); err != nil {
		t.Fatal(err)
	}
	if state.ai.recovery.kind != aiclient.ErrorAuthentication || strings.Contains(state.message, "private-test-key") || state.toast.label != "" {
		t.Fatal("typed recovery disappeared with the toast or disclosed a credential")
	}
	before := state.ai.config
	clickID(t, driver, aiErrorRecoveryID)
	if !state.settingsOpen || state.settings.section != settingsAI || state.ai.form == nil || state.ai.config.APIKey != before.APIKey || state.ai.config.Provider != before.Provider {
		t.Fatal("recovery action did not open existing AI settings without changing the provider")
	}
}
