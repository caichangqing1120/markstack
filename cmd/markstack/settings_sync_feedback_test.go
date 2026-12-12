package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/gfx"
	"markstack/internal/syncbackup"
)

func TestSettingsSyncUnconfiguredState(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "private")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv(syncbackup.EnvConfigPath, filepath.Join(dir, "sync.json"))
	state, driver := testDriver(t)
	state.sync.loadSyncBackup()
	state.openSettingsSection(settingsSync)
	if err := driver.Resize(1200, 900); err != nil {
		t.Fatal(err)
	}
	if state.sync.loadErr != nil || state.sync.form.feedback != "" || !hasText(driver, "尚未配置同步") {
		t.Fatalf("unconfigured state: loadErr=%v feedback=%q", state.sync.loadErr, state.sync.form.feedback)
	}
}

func TestSettingsPendingFeedbackDoesNotExpireAsSuccess(t *testing.T) {
	state, driver := testDriver(t)
	state.openSettingsSection(settingsGeneral)
	state.settings.feedback = "正在测试连接…"
	if err := driver.Resize(1200, 900); err != nil {
		t.Fatal(err)
	}
	if err := driver.Advance(3 * time.Second); err != nil {
		t.Fatal(err)
	}
	if !hasText(driver, "正在测试连接…") {
		t.Fatal("pending operation was expired as a successful result")
	}
}

func TestSettingsSyncGeneratePassphrase(t *testing.T) {
	state, driver := testDriver(t)
	store := syncbackup.StoreForPath(filepath.Join(t.TempDir(), "private", "sync.json"))
	if err := state.sync.enableSyncBackup(store); err != nil {
		t.Fatal(err)
	}
	state.openSettingsSection(settingsSync)
	if err := driver.Resize(1200, 900); err != nil {
		t.Fatal(err)
	}
	clickLabel := func(label string) {
		t.Helper()
		for _, hit := range driver.Snapshot().Hits {
			if hit.Label == label {
				if err := driver.Click(hit.Bounds.X+hit.Bounds.Width/2, hit.Bounds.Y+hit.Bounds.Height/2); err != nil {
					t.Fatal(err)
				}
				return
			}
		}
		t.Fatalf("control %q is not visible", label)
	}
	previous := ""
	for _, width := range []int{1200, 740} {
		if err := driver.Resize(width, 900); err != nil {
			t.Fatal(err)
		}
		driver.SetClipboard("keep clipboard")
		clickLabel(state.local("生成口令", "Generate"))
		if !hasText(driver, "生成的加密口令") || !hasText(driver, "无法解密备份") || !hasText(driver, "旧备份仍需原口令") {
			t.Fatal("generation did not open a dialog explaining how to retain the passphrase")
		}
		generated := ""
		for _, text := range driver.Snapshot().Texts {
			if len(text.Value) >= 26 && strings.Trim(text.Value, "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567") == "" {
				generated = text.Value
			}
		}
		if generated == "" || generated == previous {
			t.Fatal("dialog does not show a new strong passphrase")
		}
		if state.sync.form.value(syncPassphraseID) != previous || state.sync.secrets.Passphrase != "" || driver.Clipboard() != "keep clipboard" {
			t.Fatal("opening the dialog applied, saved or copied the passphrase without confirmation")
		}
		clickLabel(state.local("复制口令", "Copy"))
		if driver.Clipboard() != generated || !driver.ClipboardSensitive() {
			t.Fatal("dialog did not explicitly copy the passphrase as sensitive clipboard data")
		}
		clickLabel(state.local("使用此口令", "Use passphrase"))
		if state.sync.form.value(syncPassphraseID) != generated || hasText(driver, "生成的加密口令") {
			t.Fatal("confirmation did not fill the secure field and close the dialog")
		}
		for _, text := range driver.Snapshot().Texts {
			if strings.Contains(text.Value, generated) {
				t.Fatal("passphrase remained visible after closing the dialog")
			}
		}
		previous = generated
	}
	clickLabel(state.local("生成口令", "Generate"))
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if !state.settingsOpen || hasText(driver, "生成的加密口令") || state.sync.form.value(syncPassphraseID) != previous {
		t.Fatal("Escape did not cancel just the generated passphrase dialog")
	}
	if _, err := os.Stat(store.Path); !os.IsNotExist(err) {
		t.Fatalf("generation unexpectedly wrote config: %v", err)
	}
	clickID(t, driver, syncSaveID)
	_, sec, err := store.Load()
	if err != nil || sec.Passphrase != previous {
		t.Fatal("save did not persist the generated passphrase")
	}
}

func TestSettingsCLICredentialsAreManagedByCLI(t *testing.T) {
	t.Setenv("VIVA_HEADLESS", "1")
	t.Setenv("MARKSTACK_AI_CONFIG_PATH", "")
	t.Setenv("MARKSTACK_MCP_RUNTIME_PATH", "")
	state, driver := testDriver(t)
	state.ai.config.Provider = "codex-cli"
	state.openSettingsSection(settingsAI)
	if err := driver.Resize(1200, 900); err != nil {
		t.Fatal(err)
	}
	if hasText(driver, "尚未保存密钥") || !hasText(driver, "CLI 登录由 CLI 自行管理") {
		t.Fatal("CLI login was described as a missing application API key")
	}
	state.aiCtrl().openAIProviderForm(aiLegacyProfile)
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	if !hasText(driver, "无需在此填写 API Key") || hasText(driver, "凭证仅保存在本机私密配置文件") {
		t.Fatal("CLI provider form incorrectly claims ownership of CLI credentials")
	}
}

func TestSettingsSyncLoadErrorUsesErrorBanner(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "private")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "sync.json")
	if err := os.WriteFile(path, []byte("broken JSON"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(syncbackup.EnvConfigPath, path)
	state, driver := testDriver(t)
	state.sync.loadSyncBackup()
	state.openSettingsSection(settingsSync)
	if err := driver.Resize(1200, 900); err != nil {
		t.Fatal(err)
	}
	if err := driver.Advance(3 * time.Second); err != nil {
		t.Fatal(err)
	}
	_, palette := state.look()
	for _, text := range driver.Snapshot().Texts {
		if text.Value == state.sync.form.feedback && text.Value != "" {
			if text.Style.Color != palette.danger {
				t.Fatalf("load error rendered as success: color=%v want=%v text=%q", text.Style.Color, palette.danger, text.Value)
			}
			return
		}
	}
	t.Fatal("actionable sync load error disappeared")
}

func TestSettingsSuccessBannersExpire(t *testing.T) {
	for _, action := range []string{"sync-save", "install-command"} {
		t.Run(action, func(t *testing.T) {
			state, driver := testDriver(t)
			section := settingsGeneral
			if action == "sync-save" {
				section = settingsSync
				store := syncbackup.StoreForPath(filepath.Join(t.TempDir(), "private", "sync.json"))
				if err := state.sync.enableSyncBackup(store); err != nil {
					t.Fatal(err)
				}
			} else {
				t.Setenv("MARKSTACK_CLI_BIN_DIR", t.TempDir())
			}
			state.openSettingsSection(section)
			if err := driver.Resize(1200, 900); err != nil {
				t.Fatal(err)
			}
			feedback := &state.settings.feedback
			if action == "sync-save" {
				if !state.syncCoord().saveConfig() {
					t.Fatal("could not save sync configuration")
				}
				feedback = &state.sync.form.feedback
			} else {
				state.installCLICommand()
			}
			if err := driver.Paint(); err != nil {
				t.Fatal(err)
			}
			if *feedback == "" || !hasText(driver, *feedback) {
				t.Fatal("success confirmation never appeared")
			}
			if err := driver.Advance(toastDuration + time.Second); err != nil {
				t.Fatal(err)
			}
			if *feedback != "" {
				t.Fatalf("success banner remained indefinitely: %q", *feedback)
			}
			if action == "sync-save" {
				state.syncCoord().saveConfig()
			} else {
				state.installCLICommand()
			}
			if err := driver.Paint(); err != nil {
				t.Fatal(err)
			}
			if *feedback == "" {
				t.Fatal("a repeated successful action did not show a fresh confirmation")
			}
			if err := driver.Advance(toastDuration + time.Second); err != nil {
				t.Fatal(err)
			}
			if err := driver.Key(gfx.KeyEscape, 0); err != nil {
				t.Fatal(err)
			}
			state.openSettingsSection(section)
			if err := driver.Paint(); err != nil {
				t.Fatal(err)
			}
			if action == "sync-save" && state.sync.form.feedback != "" {
				t.Fatal("expired success banner returned after reopening settings")
			}
		})
	}
}
