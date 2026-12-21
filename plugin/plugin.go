package plugin

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"gopkg.in/yaml.v3"
)

const (
	PluginID       = "commandcode"
	PluginName     = "commandcode"
	PluginVersion  = "0.7.0"
	PluginAuthor   = "zgs225"
	PluginRepo     = "https://github.com/zgs225/cliproxy-plugin-commandcode"
	PluginLogo     = "https://raw.githubusercontent.com/zgs225/cliproxy-plugin-commandcode/main/assets/logo.svg"
	SchemaVersion1 = 1
)

// Defaults for the DeepSeek balance sampler / history store (v0.6.0).
const (
	DefaultStateDir                 = "/CLIProxyAPI/plugins/.state"
	DefaultDeepSeekSampleInterval   = 5 * time.Minute
	DefaultDeepSeekPointGranularity = 15 * time.Minute
	DefaultDeepSeekHistoryDays      = 45
	minSampleInterval               = time.Minute
)

// PluginConfig holds the runtime configuration parsed from YAML.
//
// v0.6.0 renders one independent card per credential, so every provider keeps
// a Credential slice (CommandCodeCreds/OpenCodeCreds/DeepSeekCreds). The legacy
// scalar fields stay as a fallback: list > scalar > session_token.
type PluginConfig struct {
	mu sync.RWMutex

	SessionToken      string
	CommandCodeAPIKey string
	CommandCodeCreds  []Credential
	APIBase           string

	OpenCodeAPIKey  string
	OpenCodeCreds   []Credential
	OpenCodeAPIBase string

	OpenKodoAPIKey  string
	OpenKodoCreds   []Credential
	OpenKodoAPIBase string

	DeepSeekAPIKey   string
	DeepSeekCreds    []Credential
	DeepSeekAPIBase  string
	StateDir         string
	SampleInterval   time.Duration
	PointGranularity time.Duration
	HistoryDays      int
}

// configYAML is the YAML shape of plugins.configs.commandcode. Every field is a
// pointer so a reconfigure that omits a field keeps the previous value.
type configYAML struct {
	SessionToken      *string         `yaml:"session_token"`
	CommandCodeAPIKey *string         `yaml:"commandcode_api_key"`
	CommandCodeKeys   *CredentialList `yaml:"commandcode_api_keys"`
	APIBase           *string         `yaml:"api_base"`

	OpenCodeAPIKey  *string         `yaml:"opencode_api_key"`
	OpenCodeKeys    *CredentialList `yaml:"opencode_api_keys"`
	OpenCodeAPIBase *string         `yaml:"opencode_api_base"`

	OpenKodoAPIKey  *string         `yaml:"openkodo_api_key"`
	OpenKodoKeys    *CredentialList `yaml:"openkodo_api_keys"`
	OpenKodoAPIBase *string         `yaml:"openkodo_api_base"`

	DeepSeekAPIKey   *string         `yaml:"deepseek_api_key"`
	DeepSeekKeys     *CredentialList `yaml:"deepseek_api_keys"`
	DeepSeekAPIBase  *string         `yaml:"deepseek_api_base"`
	StateDir         *string         `yaml:"state_dir"`
	SampleInterval   *string         `yaml:"deepseek_sample_interval"`
	PointGranularity *string         `yaml:"deepseek_point_granularity"`
	HistoryDays      *int            `yaml:"deepseek_history_days"`
}

// UpdateFromYAML updates the configuration from raw YAML bytes. Fields absent
// from the YAML keep their current value, so a partial reconfigure cannot wipe
// credentials. Empty strings clear a scalar credential (documented behaviour:
// whitespace-only = clear); credential lists are replaced only when present and
// non-empty after normalisation.
func (c *PluginConfig) UpdateFromYAML(raw []byte) error {
	if len(raw) == 0 {
		return nil
	}
	var tmp configYAML
	if err := yaml.Unmarshal(raw, &tmp); err != nil {
		return fmt.Errorf("unmarshal config_yaml: %w", err)
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	if tmp.SessionToken != nil {
		c.SessionToken = ExtractSessionToken(*tmp.SessionToken)
	}
	if tmp.CommandCodeAPIKey != nil {
		// Provider API key is a plain Bearer token; do not run it through
		// ExtractSessionToken (that is Command Code cookie specific).
		c.CommandCodeAPIKey = strings.TrimSpace(*tmp.CommandCodeAPIKey)
	}
	if creds := normalizeCredentialList(tmp.CommandCodeKeys); len(creds) > 0 {
		c.CommandCodeCreds = creds
	} else if tmp.CommandCodeKeys != nil && c.CommandCodeAPIKey != "" {
		// Explicit empty list + scalar still configured: keep the scalar path.
		c.CommandCodeCreds = nil
	}
	if tmp.APIBase != nil {
		c.APIBase = strings.TrimRight(strings.TrimSpace(*tmp.APIBase), "/")
	}

	if tmp.OpenCodeAPIKey != nil {
		c.OpenCodeAPIKey = strings.TrimSpace(*tmp.OpenCodeAPIKey)
	}
	if creds := normalizeCredentialList(tmp.OpenCodeKeys); len(creds) > 0 {
		c.OpenCodeCreds = creds
	}
	if tmp.OpenCodeAPIBase != nil {
		c.OpenCodeAPIBase = strings.TrimRight(strings.TrimSpace(*tmp.OpenCodeAPIBase), "/")
	}

	if tmp.OpenKodoAPIKey != nil {
		c.OpenKodoAPIKey = strings.TrimSpace(*tmp.OpenKodoAPIKey)
	}
	if creds := normalizeCredentialList(tmp.OpenKodoKeys); len(creds) > 0 {
		c.OpenKodoCreds = creds
	}
	if tmp.OpenKodoAPIBase != nil {
		c.OpenKodoAPIBase = strings.TrimRight(strings.TrimSpace(*tmp.OpenKodoAPIBase), "/")
	}

	if tmp.DeepSeekAPIKey != nil {
		c.DeepSeekAPIKey = strings.TrimSpace(*tmp.DeepSeekAPIKey)
	}
	if creds := normalizeCredentialList(tmp.DeepSeekKeys); len(creds) > 0 {
		c.DeepSeekCreds = creds
	}
	if tmp.DeepSeekAPIBase != nil {
		c.DeepSeekAPIBase = strings.TrimRight(strings.TrimSpace(*tmp.DeepSeekAPIBase), "/")
	}
	if tmp.StateDir != nil {
		if dir := strings.TrimSpace(*tmp.StateDir); dir != "" {
			c.StateDir = dir
		}
	}
	if tmp.SampleInterval != nil {
		c.SampleInterval = parseInterval(*tmp.SampleInterval, c.SampleInterval, true)
	}
	if tmp.PointGranularity != nil {
		c.PointGranularity = parseInterval(*tmp.PointGranularity, c.PointGranularity, false)
	}
	if tmp.HistoryDays != nil {
		c.HistoryDays = clampInt(*tmp.HistoryDays, 1, 365)
	}

	if c.APIBase == "" {
		c.APIBase = DefaultAPIBase
	}
	return nil
}

// parseInterval parses a duration string; "0" disables the sampler when
// allowDisable is true (granularity is never disabled, only clamped).
func parseInterval(raw string, current time.Duration, allowDisable bool) time.Duration {
	s := strings.TrimSpace(raw)
	if s == "" {
		return current
	}
	if s == "0" {
		if allowDisable {
			return 0
		}
		return minSampleInterval
	}
	d, err := time.ParseDuration(s)
	if err != nil || d <= 0 {
		return current
	}
	if d < minSampleInterval {
		return minSampleInterval
	}
	return d
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// normalizeOpenCodeKeys trims each key, drops empties and de-dups while
// preserving the original order (v0.4.0 helper kept for the legacy handlers).
func normalizeOpenCodeKeys(keys []string) []string {
	out := make([]string, 0, len(keys))
	seen := make(map[string]bool, len(keys))
	for _, k := range keys {
		k = strings.TrimSpace(k)
		if k == "" || seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, k)
	}
	return out
}

// normalizeCredentialList trims, drops empties and de-dups (first wins).
func normalizeCredentialList(l *CredentialList) []Credential {
	if l == nil {
		return nil
	}
	return l.Normalized()
}

// GetSessionToken safely returns the session token.
func (c *PluginConfig) GetSessionToken() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.SessionToken
}

// SetSessionToken safely sets the session token.
func (c *PluginConfig) SetSessionToken(token string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.SessionToken = ExtractSessionToken(token)
}

// GetAPIBase safely returns the API base URL.
func (c *PluginConfig) GetAPIBase() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.APIBase == "" {
		return DefaultAPIBase
	}
	return c.APIBase
}

// GetCommandCodeAPIKey safely returns the configured Command Code Provider API
// key scalar (legacy single-credential path).
func (c *PluginConfig) GetCommandCodeAPIKey() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.CommandCodeAPIKey
}

// GetCommandCodeCreds returns the Command Code credential list. Precedence:
// commandcode_api_keys > commandcode_api_key > session_token (the caller turns
// a session token into a cookie credential). The returned slice is a copy.
func (c *PluginConfig) GetCommandCodeCreds() []Credential {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if len(c.CommandCodeCreds) > 0 {
		return append([]Credential(nil), c.CommandCodeCreds...)
	}
	if c.CommandCodeAPIKey != "" {
		return []Credential{{APIKey: c.CommandCodeAPIKey}}
	}
	return nil
}

// GetOpenCodeAPIKey safely returns the single configured OpenCode Go API key
// (scalar opencode_api_key field; kept for backward compatibility).
func (c *PluginConfig) GetOpenCodeAPIKey() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.OpenCodeAPIKey
}

// GetOpenCodeCreds returns the OpenCode Go credential list: list wins, else the
// scalar degrades to a single-key list. The returned slice is a copy.
func (c *PluginConfig) GetOpenCodeCreds() []Credential {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if len(c.OpenCodeCreds) > 0 {
		return append([]Credential(nil), c.OpenCodeCreds...)
	}
	if c.OpenCodeAPIKey != "" {
		return []Credential{{APIKey: c.OpenCodeAPIKey}}
	}
	return nil
}

// GetOpenCodeAPIKeys returns the OpenCode Go API keys as plain strings,
// preserving the v0.4.0 getter contract.
func (c *PluginConfig) GetOpenCodeAPIKeys() []string {
	creds := c.GetOpenCodeCreds()
	if len(creds) == 0 {
		return nil
	}
	out := make([]string, 0, len(creds))
	for _, cred := range creds {
		out = append(out, cred.APIKey)
	}
	return out
}

// GetOpenCodeAPIBase safely returns the OpenCode Go API base URL, falling back
// to DefaultOpenCodeAPIBase when unset.
func (c *PluginConfig) GetOpenCodeAPIBase() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.OpenCodeAPIBase == "" {
		return DefaultOpenCodeAPIBase
	}
	return c.OpenCodeAPIBase
}

// GetOpenKodoAPIKey safely returns the single configured OpenKodo API key
// (scalar openkodo_api_key field; legacy fallback path).
func (c *PluginConfig) GetOpenKodoAPIKey() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.OpenKodoAPIKey
}

// GetOpenKodoCreds returns the OpenKodo credential list: list wins, else the
// scalar degrades to a single-key list. The returned slice is a copy.
func (c *PluginConfig) GetOpenKodoCreds() []Credential {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if len(c.OpenKodoCreds) > 0 {
		return append([]Credential(nil), c.OpenKodoCreds...)
	}
	if c.OpenKodoAPIKey != "" {
		return []Credential{{APIKey: c.OpenKodoAPIKey}}
	}
	return nil
}

// GetOpenKodoAPIBase safely returns the OpenKodo API base URL, falling back
// to DefaultOpenKodoAPIBase when unset.
func (c *PluginConfig) GetOpenKodoAPIBase() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.OpenKodoAPIBase == "" {
		return DefaultOpenKodoAPIBase
	}
	return c.OpenKodoAPIBase
}

// GetDeepSeekAPIKey returns the scalar DeepSeek key (legacy single-account).
func (c *PluginConfig) GetDeepSeekAPIKey() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.DeepSeekAPIKey
}

// GetDeepSeekCreds returns the DeepSeek credential list: list wins, else the
// scalar degrades to a single-key list. The returned slice is a copy.
func (c *PluginConfig) GetDeepSeekCreds() []Credential {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if len(c.DeepSeekCreds) > 0 {
		return append([]Credential(nil), c.DeepSeekCreds...)
	}
	if c.DeepSeekAPIKey != "" {
		return []Credential{{APIKey: c.DeepSeekAPIKey}}
	}
	return nil
}

// GetDeepSeekAPIBase returns the DeepSeek API base URL.
func (c *PluginConfig) GetDeepSeekAPIBase() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.DeepSeekAPIBase == "" {
		return DefaultDeepSeekAPIBase
	}
	return c.DeepSeekAPIBase
}

// GetStateDir returns the directory holding the balance history file.
func (c *PluginConfig) GetStateDir() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.StateDir == "" {
		return DefaultStateDir
	}
	return c.StateDir
}

// GetSampleInterval returns the background sampling interval (0 = disabled).
func (c *PluginConfig) GetSampleInterval() time.Duration {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.SampleInterval
}

// GetPointGranularity returns the minimum spacing between persisted points.
func (c *PluginConfig) GetPointGranularity() time.Duration {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.PointGranularity <= 0 {
		return DefaultDeepSeekPointGranularity
	}
	return c.PointGranularity
}

// GetHistoryDays returns the history retention in days.
func (c *PluginConfig) GetHistoryDays() int {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.HistoryDays <= 0 {
		return DefaultDeepSeekHistoryDays
	}
	return c.HistoryDays
}

// Plugin encapsulates the Command Code plugin instance.
type Plugin struct {
	config *PluginConfig
}

var (
	defaultPlugin = NewPlugin()
)

// DefaultPlugin returns the singleton plugin instance.
func DefaultPlugin() *Plugin {
	return defaultPlugin
}

// NewPlugin creates a new Plugin instance.
func NewPlugin() *Plugin {
	return &Plugin{
		config: &PluginConfig{
			APIBase:          DefaultAPIBase,
			OpenKodoAPIBase:  DefaultOpenKodoAPIBase,
			DeepSeekAPIBase:  DefaultDeepSeekAPIBase,
			StateDir:         DefaultStateDir,
			SampleInterval:   DefaultDeepSeekSampleInterval,
			PointGranularity: DefaultDeepSeekPointGranularity,
			HistoryDays:      DefaultDeepSeekHistoryDays,
		},
	}
}

// Config returns the plugin configuration (used by tests and the sampler).
func (p *Plugin) Config() *PluginConfig {
	return p.config
}

// Shutdown stops background work (the DeepSeek balance sampler).
func (p *Plugin) Shutdown() {
	StopDeepSeekSampler()
}

// HandleMethod dispatches an ABI call to the corresponding handler.
func (p *Plugin) HandleMethod(method string, requestBytes []byte) ([]byte, error) {
	switch method {
	case "plugin.register":
		return p.handleRegister(requestBytes)
	case "plugin.reconfigure":
		return p.handleReconfigure(requestBytes)
	case "plugin.quiesce", "plugin.shutdown":
		p.Shutdown()
		return OkEnvelope(map[string]any{"shutdown": true})

	case "management.register":
		return p.handleManagementRegister()
	case "management.handle":
		return p.handleManagementHandle(requestBytes)

	default:
		return ErrorEnvelope("unknown_method", "unknown method: "+method), nil
	}
}

func (p *Plugin) handleRegister(raw []byte) ([]byte, error) {
	if len(raw) > 0 {
		var req LifecycleRequest
		if err := json.Unmarshal(raw, &req); err == nil && len(req.ConfigYAML) > 0 {
			_ = p.config.UpdateFromYAML(req.ConfigYAML)
		}
	}
	// Start (or re-sync) the balance sampler with the current credentials.
	StartDeepSeekSampler(p.config)
	return OkEnvelope(Registration{
		SchemaVersion: SchemaVersion1,
		Metadata: Metadata{
			Name:             PluginName,
			Version:          PluginVersion,
			Author:           PluginAuthor,
			GitHubRepository: PluginRepo,
			Logo:             PluginLogo,
			ConfigFields: []ConfigField{
				{
					Name:        "session_token",
					Type:        "string",
					Description: "Command Code session token (__Secure-commandcode_prod_.session_token cookie value). Legacy fallback: only used when no commandcode_api_key(s) are configured",
				},
				{
					Name:        "commandcode_api_key",
					Type:        "string",
					Description: "Command Code Provider API key (user_…), single-account fallback. Usage goes through the /alpha endpoints with Bearer auth",
				},
				{
					Name:        "commandcode_api_keys",
					Type:        "string",
					Description: "Command Code Provider API keys as a YAML list; each entry becomes its own card. Entries may be strings or {api_key, label}",
				},
				{
					Name:        "api_base",
					Type:        "string",
					Description: "Command Code API base URL (default: https://api.commandcode.ai)",
				},
				{
					Name:        "opencode_api_key",
					Type:        "string",
					Description: "OpenCode Go API key (single Bearer token; degraded path when opencode_api_keys is unset)",
				},
				{
					Name:        "opencode_api_keys",
					Type:        "string",
					Description: "OpenCode Go API keys as a YAML list; each entry becomes its own card. Entries may be strings or {api_key, label}",
				},
				{
					Name:        "opencode_api_base",
					Type:        "string",
					Description: "OpenCode Go API base URL (default: https://opencode.ai/zen/go/v1)",
				},
				{
					Name:        "openkodo_api_key",
					Type:        "string",
					Description: "OpenKodo API key (single Bearer token; degraded path when openkodo_api_keys is unset)",
				},
				{
					Name:        "openkodo_api_keys",
					Type:        "string",
					Description: "OpenKodo API keys as a YAML list; each entry becomes its own card. Entries may be strings or {api_key, label}",
				},
				{
					Name:        "openkodo_api_base",
					Type:        "string",
					Description: "OpenKodo API base URL (default: https://api.openkodo.ai)",
				},
				{
					Name:        "deepseek_api_key",
					Type:        "string",
					Description: "DeepSeek official API key (sk-…), single-account fallback for the balance card",
				},
				{
					Name:        "deepseek_api_keys",
					Type:        "string",
					Description: "DeepSeek official API keys as a YAML list; each entry becomes its own balance card. Entries may be strings or {api_key, label}",
				},
				{
					Name:        "deepseek_api_base",
					Type:        "string",
					Description: "DeepSeek API base URL (default: https://api.deepseek.com)",
				},
				{
					Name:        "state_dir",
					Type:        "string",
					Description: "Directory for the DeepSeek balance history file (default: /CLIProxyAPI/plugins/.state); sampled balances back the consumption estimate",
				},
			},
		},
		Capabilities: RegistrationCapability{
			ManagementAPI: true,
		},
	})
}

func (p *Plugin) handleReconfigure(raw []byte) ([]byte, error) {
	if len(raw) > 0 {
		var req LifecycleRequest
		if err := json.Unmarshal(raw, &req); err == nil && len(req.ConfigYAML) > 0 {
			_ = p.config.UpdateFromYAML(req.ConfigYAML)
		}
	}
	return p.handleRegister(raw)
}

func (p *Plugin) handleManagementRegister() ([]byte, error) {
	resp, err := RegisterManagement()
	if err != nil {
		return ErrorEnvelope("management_register_error", err.Error()), nil
	}
	return OkEnvelope(resp)
}

func (p *Plugin) handleManagementHandle(raw []byte) ([]byte, error) {
	var req ManagementRequest
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &req); err != nil {
			return ErrorEnvelope("invalid_request", "failed to parse ManagementRequest: "+err.Error()), nil
		}
	}

	resp, err := HandleManagement(context.Background(), req, p.config)
	if err != nil {
		return ErrorEnvelope("management_handle_error", err.Error()), nil
	}
	return OkEnvelope(resp)
}

// OkEnvelope builds a successful Envelope response.
func OkEnvelope(v any) ([]byte, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	return json.Marshal(Envelope{OK: true, Result: raw})
}

// ErrorEnvelope builds an error Envelope response.
func ErrorEnvelope(code, message string) []byte {
	raw, _ := json.Marshal(Envelope{
		OK: false,
		Error: &EnvelopeError{
			Code:    code,
			Message: message,
		},
	})
	return raw
}
