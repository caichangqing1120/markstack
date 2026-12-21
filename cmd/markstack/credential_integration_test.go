package main

import (
	"bytes"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"markstack/internal/aiclient"
	"markstack/internal/imagehost"
	"markstack/internal/portablemode"
	"markstack/internal/secrets"
	"markstack/internal/syncbackup"
)

func TestPortableCredentialBackupRestoresIntoDestinationVault(t *testing.T) {
	source := newModel()
	destination := newModel()
	for _, state := range []*model{source, destination} {
		t.Cleanup(state.shutdownBackground)
		privateDir := filepath.Join(canonicalTestDir(t), "private")
		vault := secrets.NewMemory()
		state.ai.store = &aiclient.Store{Path: filepath.Join(privateDir, "ai.json"), Secrets: vault}
		state.imageHost.store = &imagehost.ConfigStore{Path: filepath.Join(privateDir, "imagehost.json"), Secrets: vault}
	}
	profile := aiclient.AIProviderProfile{ID: "fixture-primary", Provider: "openai", Model: "fixture-model", APIKey: "fixture-ai-secret", CustomHeaders: map[string]string{"X-Token": "fixture-header-secret"}}
	aiCfg := aiclient.DefaultConfig().WithProfile(profile)
	aiCfg.ActiveProviderID = profile.ID
	aiCfg.Providers = []aiclient.AIProviderProfile{profile}
	if err := source.ai.store.Save(aiCfg); err != nil {
		t.Fatal(err)
	}
	var err error
	source.ai.config, err = source.ai.store.Load()
	if err != nil {
		t.Fatal(err)
	}
	hostCfg := imagehost.DefaultConfig()
	hostCfg.Mode = imagehost.ModeHTTP
	hostCfg.HTTP.Endpoint = "https://images.example.com/upload"
	hostCfg.HTTP.Headers = map[string]string{"Authorization": "fixture-image-secret"}
	if err := source.imageHost.store.Save(hostCfg); err != nil {
		t.Fatal(err)
	}
	source.imageHost.cfg, err = source.imageHost.store.Load()
	if err != nil {
		t.Fatal(err)
	}
	files, err := source.syncCoord().collectBackupFiles(syncbackup.Config{SyncAIConfig: true})
	if err != nil {
		t.Fatal(err)
	}
	for name, raw := range files {
		if bytes.Contains(raw, []byte("credentialRefs")) {
			t.Fatalf("%s copied machine-bound references into a portable backup", name)
		}
	}
	if err := destination.syncCoord().applyRestoredFiles(files); err != nil {
		t.Fatal(err)
	}
	if destination.ai.config.APIKey != profile.APIKey || destination.ai.config.CustomHeaders["X-Token"] != profile.CustomHeaders["X-Token"] {
		t.Fatal("AI credentials did not reach the destination runtime")
	}
	if destination.imageHost.cfg.HTTP.Headers["Authorization"] != hostCfg.HTTP.Headers["Authorization"] {
		t.Fatal("image credentials did not reach the destination runtime")
	}
	if len(destination.ai.config.CredentialRefs) == 0 || maps.Equal(source.ai.config.CredentialRefs, destination.ai.config.CredentialRefs) || maps.Equal(source.imageHost.cfg.CredentialRefs, destination.imageHost.cfg.CredentialRefs) {
		t.Fatal("restore did not create destination-local credential revisions")
	}
	for _, path := range []string{destination.ai.store.Path, destination.imageHost.store.Path} {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, value := range []string{profile.APIKey, profile.CustomHeaders["X-Token"], hostCfg.HTTP.Headers["Authorization"]} {
			if bytes.Contains(raw, []byte(value)) {
				t.Fatal("restore left a plaintext credential in ordinary configuration")
			}
		}
	}
	loaded, err := destination.ai.store.Load()
	if err != nil || loaded.APIKey != profile.APIKey {
		t.Fatalf("destination vault readback failed: %v", err)
	}
}

func TestPortableModeRoutesCredentialConfigurationAndPreservesOverrides(t *testing.T) {
	dir := canonicalTestDir(t)
	t.Setenv("MARKSTACK_PORTABLE_DIR", dir)
	for _, key := range []string{"MARKSTACK_SYNC_CONFIG_PATH", "MARKSTACK_MCP_RUNTIME_PATH", "MARKSTACK_REMOTE_IMAGE_CACHE"} {
		t.Setenv(key, "")
	}
	for _, name := range []string{"MARKSTACK_SETTINGS_PATH", "MARKSTACK_SESSION_PATH", "MARKSTACK_RECOVERY_PATH", "MARKSTACK_RECENT_PATH", "MARKSTACK_SNAPSHOTS_DIR", "MARKSTACK_AI_CONFIG_PATH", "MARKSTACK_IMAGEHOST_PATH"} {
		t.Setenv(name, "")
	}
	if _, active, err := portablemode.ApplyEnvironmentIfPresent(""); !active || err != nil {
		t.Fatal("explicit portable directory was not activated")
	}
	for name, file := range map[string]string{"MARKSTACK_AI_CONFIG_PATH": "ai.json", "MARKSTACK_IMAGEHOST_PATH": "imagehost.json"} {
		if got := os.Getenv(name); got != filepath.Join(dir, file) {
			t.Fatalf("%s did not stay in the portable directory", name)
		}
	}
	override := filepath.Join(canonicalTestDir(t), "explicit", "ai.json")
	t.Setenv("MARKSTACK_AI_CONFIG_PATH", override)
	portablemode.ApplyEnvironmentIfPresent("")
	if os.Getenv("MARKSTACK_AI_CONFIG_PATH") != override {
		t.Fatal("portable mode overwrote an explicit credential config path")
	}
}

func TestSaveAIConfigAdoptsVaultRefsAndPreservesSession(t *testing.T) {
	for _, mode := range []string{secrets.ModeVault, secrets.ModeSession} {
		t.Run(mode, func(t *testing.T) {
			state := newModel()
			t.Cleanup(state.shutdownBackground)
			state.ai.store = &aiclient.Store{Path: filepath.Join(canonicalTestDir(t), "private", "ai.json"), Secrets: secrets.NewMemory()}
			cfg := aiclient.DefaultConfig()
			cfg.Provider, cfg.APIKey, cfg.CredentialMode = "openai", "fixture-runtime-secret", mode
			if !state.aiCtrl().saveAIConfig(cfg) {
				t.Fatal("save failed")
			}
			if state.ai.config.APIKey != cfg.APIKey {
				t.Fatal("save dropped the runtime credential")
			}
			if mode == secrets.ModeVault && len(state.ai.config.CredentialRefs) == 0 {
				t.Fatal("runtime did not adopt the committed vault references")
			}
			if mode == secrets.ModeSession && len(state.ai.config.CredentialRefs) != 0 {
				t.Fatal("session credentials gained persistent references")
			}
			raw, err := os.ReadFile(state.ai.store.Path)
			if err != nil || bytes.Contains(raw, []byte(cfg.APIKey)) {
				t.Fatalf("ordinary config exposed a credential: %v", err)
			}
		})
	}
}

type cleanupFailingVault struct{ *secrets.Memory }

func (cleanupFailingVault) Delete(string) error { return errors.New("fixture removal denied") }

type unavailableApplicationVault struct{}

func (unavailableApplicationVault) Get(string) (string, bool, error) {
	return "", false, secrets.ErrUnavailable
}
func (unavailableApplicationVault) Set(string, string) error { return secrets.ErrUnavailable }
func (unavailableApplicationVault) Delete(string) error      { return secrets.ErrUnavailable }

func TestCredentialModeIsSelectableWhenVaultUnavailable(t *testing.T) {
	state, driver := testDriver(t)
	t.Cleanup(state.shutdownBackground)
	state.ai.store = &aiclient.Store{Path: filepath.Join(canonicalTestDir(t), "private", "ai.json"), Secrets: unavailableApplicationVault{}}
	state.ai.config = aiclient.DefaultConfig()
	state.ai.config.Provider, state.ai.config.APIKey = "openai", "fixture-session-runtime-secret"
	state.ai.loadErr = secrets.ErrUnavailable
	state.openSettingsSection(settingsAI)
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if !hasText(driver, state.local("凭据保存", "Credential storage")) {
		t.Fatal("credential storage choices are not reachable in AI settings")
	}
	clickID(t, driver, controlTree.ID(page, "ai-credential-session"))
	if state.ai.config.CredentialMode != secrets.ModeSession || state.ai.config.APIKey == "" {
		t.Fatal("explicit session choice did not retain the usable in-memory key")
	}
	if raw, err := os.ReadFile(state.ai.store.Path); err != nil || bytes.Contains(raw, []byte(state.ai.config.APIKey)) {
		t.Fatalf("session choice did not save a key-free config: %v", err)
	}
	clickID(t, driver, controlTree.ID(page, "ai-credential-private"))
	if state.ai.config.CredentialMode != secrets.ModePrivate {
		t.Fatal("explicit private-file choice did not save")
	}
	clickID(t, driver, controlTree.ID(page, "ai-credential-vault"))
	if state.ai.config.CredentialMode != secrets.ModePrivate {
		t.Fatal("unavailable vault silently changed the saved mode")
	}
}

func TestSaveImageHostAdoptsVaultReferences(t *testing.T) {
	state := newModel()
	t.Cleanup(state.shutdownBackground)
	state.imageHost.store = &imagehost.ConfigStore{Path: filepath.Join(canonicalTestDir(t), "private", "imagehost.json"), Secrets: secrets.NewMemory()}
	cfg := imagehost.DefaultConfig()
	cfg.Mode = imagehost.ModeHTTP
	cfg.HTTP.Endpoint = "https://images.example.com/upload"
	cfg.HTTP.Headers = map[string]string{"Authorization": "fixture-host-runtime-secret"}
	state.imageHost.cfg = cfg
	state.initImageHostForm()
	state.saveImageHost()
	if state.imageHost.cfg.HTTP.Headers["Authorization"] != cfg.HTTP.Headers["Authorization"] || len(state.imageHost.cfg.CredentialRefs) == 0 {
		t.Fatal("image host runtime did not adopt saved credentials and vault references")
	}
}

func TestCredentialCleanupWarningSurvivesModelSuccessFeedback(t *testing.T) {
	state := newModel()
	t.Cleanup(state.shutdownBackground)
	vault := cleanupFailingVault{secrets.NewMemory()}
	state.ai.store = &aiclient.Store{Path: filepath.Join(canonicalTestDir(t), "private", "ai.json"), Secrets: vault}
	cfg := aiclient.DefaultConfig()
	cfg.Provider, cfg.APIKey = "openai", "fixture-old-key"
	if err := state.ai.store.Save(cfg); err != nil {
		t.Fatal(err)
	}
	state.ai.config, _ = state.ai.store.Load()
	state.aiCtrl().initAIMCPForm()
	cfg = state.ai.config
	cfg.APIKey = "fixture-new-key"
	if !state.aiCtrl().saveAIConfig(cfg) {
		t.Fatal("a committed save with cleanup warning was reported as unsaved")
	}
	state.aiCtrl().applyActiveModel("fixture-new-model")
	if state.ai.config.APIKey != cfg.APIKey || state.ai.config.Model != "fixture-new-model" {
		t.Fatal("committed config was not adopted")
	}
	if feedback := state.ai.form.feedback; !strings.Contains(feedback, "旧凭据") && !strings.Contains(feedback, "obsolete credential") {
		t.Fatal("success feedback hid the credential cleanup warning")
	}
}

type retryUICredentials struct {
	*secrets.Memory
	deletionErr error
}

func (vault *retryUICredentials) Delete(key string) error {
	if vault.deletionErr != nil {
		return vault.deletionErr
	}
	return vault.Memory.Delete(key)
}
func TestCleanupWarningClearsAfterSuccessfulRetry(t *testing.T) {
	state := newModel()
	t.Cleanup(state.shutdownBackground)
	vault := &retryUICredentials{Memory: secrets.NewMemory()}
	state.ai.store = &aiclient.Store{Path: filepath.Join(canonicalTestDir(t), "private", "ai.json"), Secrets: vault}
	cfg := aiclient.DefaultConfig()
	cfg.Provider = "openai"
	cfg.APIKey = "ui-credential-fixture"
	if err := state.ai.store.Save(cfg); err != nil {
		t.Fatal(err)
	}
	state.ai.config, _ = state.ai.store.Load()
	state.aiCtrl().initAIMCPForm()
	cfg = state.ai.config
	cfg.CredentialMode = secrets.ModeSession
	vault.deletionErr = secrets.ErrUnavailable
	if !state.aiCtrl().saveAIConfig(cfg) || !errors.Is(state.ai.loadErr, secrets.ErrCleanup) {
		t.Fatal("missing initial cleanup warning")
	}
	vault.deletionErr = nil
	if !state.aiCtrl().saveAIConfig(state.ai.config) {
		t.Fatal("retry save failed")
	}
	if state.ai.loadErr != nil || strings.Contains(state.ai.form.feedback, "旧凭据") || strings.Contains(state.ai.form.feedback, "obsolete credential") {
		t.Fatal("successful AI cleanup warning remains")
	}
	hostVault := &retryUICredentials{Memory: secrets.NewMemory()}
	state.imageHost.store = &imagehost.ConfigStore{Path: filepath.Join(canonicalTestDir(t), "private", "imagehost.json"), Secrets: hostVault}
	host := imagehost.DefaultConfig()
	host.HTTP.Headers = map[string]string{"Authorization": "host-ui-fixture"}
	if err := state.imageHost.store.Save(host); err != nil {
		t.Fatal(err)
	}
	state.imageHost.cfg, _ = state.imageHost.store.Load()
	state.initImageHostForm()
	state.imageHost.form.credentialMode = secrets.ModeSession
	hostVault.deletionErr = secrets.ErrDenied
	state.saveImageHost()
	if !errors.Is(state.imageHost.loadErr, secrets.ErrCleanup) {
		t.Fatal("missing initial host cleanup warning")
	}
	hostVault.deletionErr = nil
	state.saveImageHost()
	if state.imageHost.loadErr != nil || strings.Contains(state.imageHost.form.feedback, "旧凭据") || strings.Contains(state.imageHost.form.feedback, "obsolete credential") {
		t.Fatal("successful imagehost cleanup warning remains")
	}
}
