package main

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/vivaui/viva/app"

	"markstack/internal/session"
)

func saveFeedbackFixture(t *testing.T, language string) (*model, *app.Driver, string, string) {
	t.Helper()
	state, driver := testDriver(t)
	state.preferences.Language = language
	state.session.Current().Replace("first revision")
	if err := driver.QueueSaveFile(filepath.Join(t.TempDir(), "note.md"), nil); err != nil {
		t.Fatal(err)
	}
	upgradeShortcut(t, driver, primaryModifier(), 's')
	caption := state.local("已保存", "Saved")
	if state.session.Current().Dirty() || state.toast.label != caption || !upgradeExactLabel(driver, caption) || state.message == "" {
		t.Fatalf("missing save confirmation: %q / %q", state.toast.label, state.message)
	}
	return state, driver, caption, state.message
}

func TestSaveFeedbackDoesNotFollowAnotherDocument(t *testing.T) {
	for _, name := range []string{"template", "empty-tab"} {
		t.Run(name, func(t *testing.T) {
			state, driver, caption, status := saveFeedbackFixture(t, "zh-CN")
			saved := state.session.Current()
			if name == "template" {
				state.newFromTemplate(session.TemplateProposal)
			} else {
				clickID(t, driver, newFileID)
			}
			if err := driver.Resize(1200, 780); err != nil {
				t.Fatal(err)
			}
			if state.session.Current() == saved {
				t.Fatal("did not switch documents")
			}
			if state.toast.label != "" || upgradeExactLabel(driver, caption) || hasText(driver, status) {
				t.Fatal("new document retained the previous document's save confirmation")
			}
		})
	}
}

func TestEditingInvalidatesSaveFeedbackAcrossLocales(t *testing.T) {
	for _, lang := range []string{"zh-CN", "zh-TW", "en", "ja", "ko"} {
		for _, when := range []string{"now", "after-expiry"} {
			t.Run(lang+"/"+when, func(t *testing.T) {
				state, driver, caption, status := saveFeedbackFixture(t, lang)
				if when == "after-expiry" {
					if err := driver.Advance(toastDuration + time.Millisecond); err != nil {
						t.Fatal(err)
					}
					if state.message != status {
						t.Fatal("unchanged document lost the persistent status")
					}
				}
				state.session.Current().Replace("new unsaved revision")
				if err := driver.Resize(1280, 760); err != nil {
					t.Fatal(err)
				}
				if !state.session.Current().Dirty() {
					t.Fatal("test document should be dirty")
				}
				if state.toast.label == caption || upgradeExactLabel(driver, caption) || hasText(driver, status) {
					t.Fatalf("dirty content kept confirmation %q or status %q", caption, status)
				}
			})
		}
	}
}

func TestDocumentChangesPreserveOtherFeedback(t *testing.T) {
	state, driver, _, _ := saveFeedbackFixture(t, "en")
	showFeedback(state, feedbackError, "权限不足", "Permission denied")
	state.session.Current().Replace("changed")
	if err := driver.Resize(1200, 770); err != nil {
		t.Fatal(err)
	}
	if state.toast.label != "Permission denied" || state.message != "Permission denied" || state.toast.tone != feedbackError {
		t.Fatal("an unrelated error was dismissed")
	}
}

func TestSavedStatusInvalidatedAfterLocaleChange(t *testing.T) {
	state, driver, _, status := saveFeedbackFixture(t, "ja")
	if err := driver.Advance(toastDuration + time.Millisecond); err != nil {
		t.Fatal(err)
	}
	state.preferences.Language = "en"
	state.session.Current().Replace("another edit")
	if err := driver.Resize(1280, 770); err != nil {
		t.Fatal(err)
	}
	if hasText(driver, status) {
		t.Fatalf("dirty document still displays previous locale's saved status: %q", status)
	}
}

func TestSaveFeedbackDoesNotClearUnrelatedWarningWithSimilarText(t *testing.T) {
	state, driver, _, _ := saveFeedbackFixture(t, "en")
	const warning = "Saved copy could not be verified"
	showFeedback(state, feedbackWarning, warning, warning)
	state.session.Current().Replace("another edit")
	if err := driver.Resize(1280, 770); err != nil {
		t.Fatal(err)
	}
	if state.message != warning || state.toast.label != warning {
		t.Fatal("save notification cleanup removed a warning")
	}
}
