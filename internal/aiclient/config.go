package aiclient

import (
	"errors"
	"maps"
	"math"
	"regexp"
	"strings"
	"unicode"
)

type Config struct {
	Provider         string              `json:"provider"`
	BaseURL          string              `json:"baseURL"`
	Model            string              `json:"model"`
	FastModel        string              `json:"fastModel,omitempty"`
	APIKey           string              `json:"apiKey"`
	Temperature      float64             `json:"temperature"`
	TimeoutSeconds   int                 `json:"timeoutSeconds"`
	SystemPrompt     string              `json:"systemPrompt"`
	ServerEnabled    bool                `json:"serverEnabled"`
	ServerPort       int                 `json:"serverPort"`
	ServerAllowWrite bool                `json:"serverAllowWrite"`
	MCPServers       []MCPServerConfig   `json:"mcpServers"`
	ProviderName     string              `json:"providerName,omitempty"`
	APIProtocol      string              `json:"apiProtocol,omitempty"`
	AuthStyle        string              `json:"authStyle,omitempty"`
	CustomHeaders    map[string]string   `json:"customHeaders,omitempty"`
	CLIPath          string              `json:"cliPath,omitempty"`
	CLIEnv           map[string]string   `json:"cliEnv,omitempty"`
	Providers        []AIProviderProfile `json:"providers,omitempty"`
	ActiveProviderID string              `json:"activeProviderId,omitempty"`
	MCPClientTarget  string              `json:"mcpClientTarget,omitempty"`
	CredentialMode   string              `json:"credentialMode,omitempty"`
	CredentialRefs   map[string]string   `json:"credentialRefs,omitempty"`
	// CredentialCleanupRefs maps obsolete local refs to slots until deletion succeeds.
	CredentialCleanupRefs map[string]string `json:"credentialCleanupRefs,omitempty"`
}

type AIProviderProfile struct {
	ID            string            `json:"id"`
	Name          string            `json:"name,omitempty"`
	Provider      string            `json:"provider"`
	APIProtocol   string            `json:"apiProtocol,omitempty"`
	BaseURL       string            `json:"baseURL,omitempty"`
	Model         string            `json:"model,omitempty"`
	FastModel     string            `json:"fastModel,omitempty"`
	APIKey        string            `json:"apiKey,omitempty"`
	AuthStyle     string            `json:"authStyle,omitempty"`
	CustomHeaders map[string]string `json:"customHeaders,omitempty"`
	CLIPath       string            `json:"cliPath,omitempty"`
	CLIEnv        map[string]string `json:"cliEnv,omitempty"`
}

type MCPServerConfig struct {
	ID             string            `json:"id"`
	Name           string            `json:"name"`
	Transport      string            `json:"transport"`
	Enabled        bool              `json:"enabled"`
	Command        string            `json:"command,omitempty"`
	Args           []string          `json:"args,omitempty"`
	URL            string            `json:"url,omitempty"`
	BearerToken    string            `json:"bearerToken,omitempty"`
	TimeoutSeconds int               `json:"timeoutSeconds"`
	Env            map[string]string `json:"env,omitempty"`
	Headers        map[string]string `json:"headers,omitempty"`
}

func DefaultConfig() Config {
	return Config{Provider: "disabled", Temperature: 0.3, TimeoutSeconds: 45, ServerPort: 27182}
}

func (cfg Config) Normalize() Config {
	cfg.ActiveProviderID = strings.TrimSpace(cfg.ActiveProviderID)
	cfg.MCPClientTarget = strings.ToLower(strings.TrimSpace(cfg.MCPClientTarget))
	rawProvider := strings.ToLower(strings.TrimSpace(cfg.Provider))
	if rawProvider == "disabled" {
		cfg.ActiveProviderID = ""
	}
	profile := cfg.Profile("").normalize()
	if len(cfg.Providers) != 0 {
		profiles := make([]AIProviderProfile, len(cfg.Providers))
		for index, saved := range cfg.Providers {
			profiles[index] = saved.normalize()
			if cfg.ActiveProviderID != "" && cfg.ActiveProviderID == profiles[index].ID {
				profile = profiles[index]
			}
		}
		cfg.Providers = profiles
	}
	if profile.Provider == "disabled" {
		cfg.ActiveProviderID = ""
	}
	cfg = cfg.WithProfile(profile)
	if cfg.TimeoutSeconds == 0 {
		cfg.TimeoutSeconds = 45
	}
	if cfg.ServerPort == 0 {
		cfg.ServerPort = 27182
	}
	servers := make([]MCPServerConfig, len(cfg.MCPServers))
	for index, server := range cfg.MCPServers {
		server.ID = strings.TrimSpace(server.ID)
		server.Name = strings.TrimSpace(server.Name)
		server.Transport = strings.ToLower(strings.TrimSpace(server.Transport))
		server.Command = strings.TrimSpace(server.Command)
		server.URL = strings.TrimSpace(server.URL)
		server.BearerToken = strings.TrimSpace(server.BearerToken)
		server.Env, server.Headers = maps.Clone(server.Env), maps.Clone(server.Headers)
		if server.TimeoutSeconds == 0 {
			server.TimeoutSeconds = 15
		}
		servers[index] = server
	}
	if len(servers) != 0 {
		cfg.MCPServers = servers
	} else {
		cfg.MCPServers = nil
	}
	return cfg
}

func (cfg Config) Validate() error {
	if cfg.CredentialMode != "" && cfg.CredentialMode != "vault" && cfg.CredentialMode != "private" && cfg.CredentialMode != "session" {
		return errors.New("invalid credential storage mode")
	}
	if err := cfg.Profile("").validate(); err != nil {
		return err
	}
	if len(cfg.Providers) > 24 {
		return errors.New("too many AI provider profiles")
	}
	profiles := make(map[string]bool, len(cfg.Providers))
	for _, profile := range cfg.Providers {
		if strings.TrimSpace(profile.ID) == "" || profiles[profile.ID] {
			return errors.New("AI provider profiles need unique nonempty IDs")
		}
		profiles[profile.ID] = true
		if err := profile.validate(); err != nil {
			return err
		}
	}
	if cfg.ActiveProviderID != "" && !profiles[cfg.ActiveProviderID] {
		return errors.New("active AI provider profile does not exist")
	}
	switch cfg.MCPClientTarget {
	case "", "claude-desktop", "cursor", "claude-code", "codex", "opencode", "vscode", "windsurf", "antigravity":
	default:
		return errors.New("invalid MCP client target")
	}
	if cfg.ServerPort < 1024 || cfg.ServerPort > 65535 {
		return errors.New("MCP server port must be between 1024 and 65535")
	}
	if math.IsNaN(cfg.Temperature) || cfg.Temperature < 0 || cfg.Temperature > 2 || cfg.TimeoutSeconds < 1 {
		return errors.New("invalid AI temperature or timeout")
	}
	ids := make(map[string]bool, len(cfg.MCPServers))
	for _, server := range cfg.MCPServers {
		if server.ID == "" || server.Name == "" || ids[server.ID] || server.TimeoutSeconds < 1 {
			return errors.New("external MCP sources need a unique ID, name, and positive timeout")
		}
		ids[server.ID] = true
		if err := server.ValidateOverrides(); err != nil {
			return err
		}
		switch server.Transport {
		case "stdio":
			if server.Command == "" {
				return errors.New("stdio MCP source needs a command")
			}
		case "http":
			if _, _, err := ValidateEndpointURL(server.URL, true); err != nil {
				return err
			}
		default:
			return errors.New("invalid external MCP transport")
		}
	}
	return nil
}

func (cfg Config) Profile(id string) AIProviderProfile {
	return AIProviderProfile{ID: id, Name: cfg.ProviderName, Provider: cfg.Provider, APIProtocol: cfg.APIProtocol,
		BaseURL: cfg.BaseURL, Model: cfg.Model, FastModel: cfg.FastModel, APIKey: cfg.APIKey, AuthStyle: cfg.AuthStyle,
		CustomHeaders: cfg.CustomHeaders, CLIPath: cfg.CLIPath, CLIEnv: cfg.CLIEnv}
}

func (cfg Config) WithProfile(profile AIProviderProfile) Config {
	cfg.Provider, cfg.ProviderName = profile.Provider, profile.Name
	cfg.BaseURL, cfg.Model, cfg.APIKey = profile.BaseURL, profile.Model, profile.APIKey
	cfg.FastModel = profile.FastModel
	cfg.APIProtocol, cfg.AuthStyle = profile.APIProtocol, profile.AuthStyle
	cfg.CustomHeaders, cfg.CLIEnv = maps.Clone(profile.CustomHeaders), maps.Clone(profile.CLIEnv)
	cfg.CLIPath = profile.CLIPath
	return cfg
}

func (profile AIProviderProfile) normalize() AIProviderProfile {
	profile.ID, profile.Name = strings.TrimSpace(profile.ID), strings.TrimSpace(profile.Name)
	profile.Provider = strings.ToLower(strings.TrimSpace(profile.Provider))
	if profile.Provider == "" {
		profile.Provider = "disabled"
	}
	profile.BaseURL, profile.Model, profile.APIKey = strings.TrimSpace(profile.BaseURL), strings.TrimSpace(profile.Model), strings.TrimSpace(profile.APIKey)
	profile.FastModel = strings.TrimSpace(profile.FastModel)
	profile.APIProtocol = strings.ToLower(strings.TrimSpace(profile.APIProtocol))
	profile.AuthStyle = strings.ToLower(strings.TrimSpace(profile.AuthStyle))
	profile.CustomHeaders, profile.CLIEnv = maps.Clone(profile.CustomHeaders), maps.Clone(profile.CLIEnv)
	return profile
}

func IsCLIProvider(provider string) bool { return cliExecutableName(provider) != "" }

func cliExecutableName(provider string) string {
	switch provider {
	case "claude-code-cli":
		return "claude"
	case "codex-cli", "opencode-cli", "pi-cli", "qoder-cli":
		return strings.TrimSuffix(provider, "-cli")
	default:
		return ""
	}
}

func (cfg Config) EffectiveAPIProtocol() string {
	if cfg.APIProtocol != "" {
		return cfg.APIProtocol
	}
	switch cfg.Provider {
	case "anthropic":
		return "anthropic-messages"
	case "openai", "custom":
		return "openai-chat"
	case "ollama":
		return "ollama-chat"
	default:
		return ""
	}
}

func (cfg Config) EffectiveAuthStyle() string {
	if cfg.AuthStyle != "" {
		return cfg.AuthStyle
	}
	if cfg.EffectiveAPIProtocol() == "anthropic-messages" {
		return "x-api-key"
	}
	if cfg.EffectiveAPIProtocol() == "gemini-generate" {
		return "x-goog-api-key"
	}
	return "bearer"
}

func (cfg Config) EffectiveModel(fast bool) string {
	if fast && cfg.FastModel != "" {
		return cfg.FastModel
	}
	return cfg.Model
}

func (profile AIProviderProfile) validate() error {
	switch profile.Provider {
	case "disabled", "openai", "anthropic", "ollama", "custom":
	default:
		if !IsCLIProvider(profile.Provider) {
			return errors.New("invalid AI provider")
		}
	}
	switch profile.APIProtocol {
	case "", "openai-chat", "openai-responses", "anthropic-messages", "ollama-chat", "gemini-generate":
	default:
		return errors.New("invalid AI API protocol")
	}
	if len(profile.Name) > 128 || (profile.AuthStyle != "" && profile.AuthStyle != "bearer" && profile.AuthStyle != "x-api-key" && profile.AuthStyle != "x-goog-api-key") {
		return errors.New("invalid AI provider name or authentication style")
	}
	if profile.BaseURL != "" {
		if _, _, err := ValidateEndpointURL(profile.BaseURL, true); err != nil {
			return err
		}
	}
	if err := validateHeaders(profile.CustomHeaders); err != nil {
		return err
	}
	if !validCLIPath(profile.CLIPath) {
		return errors.New("invalid AI CLI path")
	}
	if !validOverrides(profile.CLIEnv, 16, 2048, proxyOrCA) {
		return errors.New("invalid AI CLI proxy or CA environment variables")
	}
	return nil
}

var envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
var headerName = regexp.MustCompile("^[!#$%&'*+.^_`|~0-9A-Za-z-]+$")

func validCLIPath(path string) bool {
	key, _, assigned := strings.Cut(strings.TrimSpace(path), "=")
	return len(path) <= 4096 && !strings.ContainsFunc(path, unicode.IsControl) && !(assigned && envName.MatchString(key))
}

func proxyOrCA(key string) bool {
	switch strings.ToUpper(key) {
	case "HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "NO_PROXY", "SSL_CERT_FILE", "SSL_CERT_DIR", "NODE_EXTRA_CA_CERTS", "REQUESTS_CA_BUNDLE", "CURL_CA_BUNDLE":
		return true
	}
	return false
}

func validOverrides(values map[string]string, maxEntries, maxValue int, validName func(string) bool) bool {
	if len(values) > maxEntries {
		return false
	}
	seen := make(map[string]bool, len(values))
	for name, value := range values {
		folded := strings.ToUpper(name)
		if seen[folded] || len(name) > 64 || !validName(name) || len(value) > maxValue || strings.ContainsAny(value, "\r\n\x00") {
			return false
		}
		seen[folded] = true
	}
	return true
}

func validateHeaders(values map[string]string) error {
	if !validOverrides(values, 32, 4096, func(name string) bool {
		switch strings.ToUpper(name) {
		case "HOST", "CONTENT-LENGTH", "TRANSFER-ENCODING", "CONNECTION", "AUTHORIZATION", "X-API-KEY", "X-GOOG-API-KEY", "PROXY-AUTHORIZATION", "ANTHROPIC-VERSION":
			return false
		}
		return headerName.MatchString(name)
	}) {
		return errors.New("invalid or reserved custom HTTP headers")
	}
	return nil
}

func (server MCPServerConfig) ValidateOverrides() error {
	if !validOverrides(server.Env, 32, 4096, func(name string) bool {
		upper := strings.ToUpper(name)
		switch upper {
		case "PATH", "NODE_OPTIONS", "NODE_PATH", "PYTHONPATH", "RUBYOPT", "PERL5OPT", "BASH_ENV", "ENV", "SHELLOPTS":
			return false
		}
		return envName.MatchString(name) && !strings.HasPrefix(upper, "LD_") && !strings.HasPrefix(upper, "DYLD_") && !strings.HasPrefix(upper, "MARKSTACK_")
	}) {
		return errors.New("invalid or reserved external MCP environment variables")
	}
	return validateHeaders(server.Headers)
}

func (server MCPServerConfig) Secrets() []string {
	return appendSecrets([]string{server.BearerToken}, server.Env, server.Headers)
}

func (cfg Config) Secrets() []string {
	secrets := appendSecrets([]string{cfg.APIKey}, cfg.CustomHeaders, cfg.CLIEnv)
	for _, profile := range cfg.Providers {
		secrets = appendSecrets(append(secrets, profile.APIKey), profile.CustomHeaders, profile.CLIEnv)
	}
	for _, server := range cfg.MCPServers {
		secrets = append(secrets, server.Secrets()...)
	}
	return secrets
}

func appendSecrets(secrets []string, values ...map[string]string) []string {
	for _, group := range values {
		for _, value := range group {
			secrets = append(secrets, value)
		}
	}
	return secrets
}
