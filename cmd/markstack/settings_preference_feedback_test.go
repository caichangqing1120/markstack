package main

import (
	"errors"
	"testing"
	"time"

	"markstack/internal/session"
)

func TestPreferenceErrorsUsePersistentErrorFeedback(t *testing.T) {
	for _, lang := range []string{"zh-CN", "zh-TW", "en", "ja", "ko"} {
		t.Run(lang, func(t *testing.T) {
			s, driver := testDriver(t)
			s.preferences.Language = lang
			s.openSettingsSection(settingsGeneral)
			if err := driver.Resize(1320, 860); err != nil {
				t.Fatal(err)
			}
			for _, problem := range []error{session.ErrCorruptPreferences, session.ErrUnsafePreferencesPath, errors.New("disk full")} {
				s.finishSettingsChange(problem)
				want := s.settingsError
				if err := driver.Paint(); err != nil {
					t.Fatal(err)
				}
				if want == "" || s.settings.feedbackNotice.label != want || s.settings.feedbackNotice.tone != feedbackError {
					t.Errorf("preference error %v has wrong banner: %+v", problem, s.settings.feedbackNotice)
				}
				if err := driver.Advance(toastDuration + time.Second); err != nil {
					t.Fatal(err)
				}
				if s.settingsError != want || s.settings.feedbackNotice.label != want || s.settings.feedbackNotice.expires != 0 {
					t.Errorf("error disappeared before recovery: %v", problem)
				}
			}
			s.finishSettingsChange(nil)
			if err := driver.Paint(); err != nil {
				t.Fatal(err)
			}
			if s.settingsError != "" || s.settings.feedbackNotice.label != "" {
				t.Fatal("successful retry retained an obsolete preference error")
			}
		})
	}
}
