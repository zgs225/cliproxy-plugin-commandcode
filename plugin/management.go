package plugin

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// Management API paths (v0.6.0). Every path is registered for GET and POST.
const (
	pathCommandCodeUsage = "/plugins/commandcode/usage"
	pathOpenCodeUsage    = "/plugins/commandcode/opencode/usage"
	pathOpenKodoUsage    = "/plugins/commandcode/openkodo/usage"
	pathDeepSeekUsage    = "/plugins/commandcode/deepseek/usage"
	pathAllProviders     = "/plugins/commandcode/all"
)

// quotaResourceDescription is the menu description of the browser page.
const quotaResourceDescription = "Command Code + OpenCode Go + OpenKodo + DeepSeek 官方 用量与限额卡片"

// RegisterManagement handles management.register method.
//
// v0.6.0 is a breaking change versus v0.5.0: every provider endpoint returns
// one independent Account per configured credential (ProviderAccounts) and
// /all returns AllProvidersResponse. There is no aggregate payload left.
func RegisterManagement() (ManagementRegistrationResponse, error) {
	route := func(method, path, description string) ManagementRoute {
		return ManagementRoute{Method: method, Path: path, Description: description}
	}

	return ManagementRegistrationResponse{
		Routes: []ManagementRoute{
			route(http.MethodGet, pathCommandCodeUsage,
				"Query Command Code usage as one independent account card per configured credential"),
			route(http.MethodPost, pathCommandCodeUsage,
				"Query Command Code usage with per-request commandcode_api_keys / commandcode_api_key / session_token overrides"),
			route(http.MethodGet, pathOpenCodeUsage,
				"Query OpenCode Go usage windows as one independent account card per configured key"),
			route(http.MethodPost, pathOpenCodeUsage,
				"Query OpenCode Go usage with per-request opencode_api_keys / opencode_api_key overrides"),
			route(http.MethodGet, pathOpenKodoUsage,
				"Query OpenKodo usage windows and request guardrails as one independent account card per configured key"),
			route(http.MethodPost, pathOpenKodoUsage,
				"Query OpenKodo usage with per-request openkodo_api_keys / openkodo_api_key overrides"),
			route(http.MethodGet, pathDeepSeekUsage,
				"Query DeepSeek official balance and derived spend as one independent account card per configured key"),
			route(http.MethodPost, pathDeepSeekUsage,
				"Query DeepSeek official balance with per-request deepseek_api_keys / deepseek_api_key overrides"),
			route(http.MethodGet, pathAllProviders,
				"Query Command Code, OpenCode Go, OpenKodo and DeepSeek official as independent per-credential account cards (failures isolated per provider)"),
			route(http.MethodPost, pathAllProviders,
				"Query all four providers with per-request credential overrides in the request body"),
		},
		Resources: []ResourceRoute{
			{
				Path:        "/quota",
				Menu:        "用量配额",
				Description: quotaResourceDescription,
			},
		},
	}, nil
}

// HandleManagement processes management.handle requests for API routes and
// resource pages.
func HandleManagement(ctx context.Context, req ManagementRequest, cfg *PluginConfig) (ManagementResponse, error) {
	method := strings.ToUpper(strings.TrimSpace(req.Method))
	path := strings.TrimSpace(req.Path)

	// 1. Quota resource page.
	if method == http.MethodGet && (strings.HasSuffix(path, "/quota") || strings.HasSuffix(path, "/quota/")) {
		return ManagementResponse{
			StatusCode: http.StatusOK,
			Headers: map[string][]string{
				"Content-Type": {"text/html; charset=utf-8"},
			},
			Body: GetQuotaPageHTML(),
		}, nil
	}

	// 2. API routes. The order below is load-bearing: the per-provider
	// sub-paths must be matched before the generic Command Code /usage branch,
	// otherwise "/plugins/commandcode/opencode/usage" (and the DeepSeek one)
	// would be swallowed by the Command Code handler.
	provider := ""
	switch {
	case strings.HasSuffix(path, pathDeepSeekUsage):
		provider = ProviderDeepSeek
	case strings.HasSuffix(path, pathOpenCodeUsage):
		provider = ProviderOpenCode
	case strings.HasSuffix(path, pathOpenKodoUsage):
		provider = ProviderOpenKodo
	case strings.HasSuffix(path, pathAllProviders):
		if method != http.MethodGet && method != http.MethodPost {
			return methodNotAllowedResponse(), nil
		}
		return handleAllProviders(ctx, req, cfg)
	case strings.HasSuffix(path, pathCommandCodeUsage):
		provider = ProviderCommandCode
	default:
		return jsonManagementResponse(http.StatusNotFound, map[string]any{
			"ok":    false,
			"error": "not found",
		})
	}

	if method != http.MethodGet && method != http.MethodPost {
		return methodNotAllowedResponse(), nil
	}
	return handleProviderUsage(ctx, provider, req, cfg)
}

// ---------------------------------------------------------------------------
// Per-request credential overrides.
// ---------------------------------------------------------------------------

// usageOverride carries the credentials supplied in a POST body. Overrides are
// strictly per request: nothing here is ever written back into the plugin
// config, and GET requests never read credentials from the query string (so a
// key can never leak into an access log or browser history).
type usageOverride struct {
	commandCodeKeys []Credential
	openCodeKeys    []Credential
	openKodoKeys    []Credential
	deepSeekKeys    []Credential
	sessionToken    string
}

// parseUsageOverride extracts the POST body overrides. A malformed field is
// ignored (best effort, same tolerance as v0.5.0) instead of rejecting the
// request, so one bad field cannot take out the whole refresh.
func parseUsageOverride(req ManagementRequest) usageOverride {
	var ov usageOverride
	if !strings.EqualFold(strings.TrimSpace(req.Method), http.MethodPost) || len(req.Body) == 0 {
		return ov
	}

	var body struct {
		CommandCodeAPIKeys json.RawMessage `json:"commandcode_api_keys"`
		CommandCodeAPIKey  string          `json:"commandcode_api_key"`
		OpenCodeAPIKeys    json.RawMessage `json:"opencode_api_keys"`
		OpenCodeAPIKey     string          `json:"opencode_api_key"`
		OpenKodoAPIKeys    json.RawMessage `json:"openkodo_api_keys"`
		OpenKodoAPIKey     string          `json:"openkodo_api_key"`
		DeepSeekAPIKeys    json.RawMessage `json:"deepseek_api_keys"`
		DeepSeekAPIKey     string          `json:"deepseek_api_key"`
		SessionToken       string          `json:"session_token"`
		Token              string          `json:"token"`
	}
	// encoding/json fills every field it can before reporting a type error, so
	// deliberately ignore the error here.
	_ = json.Unmarshal(req.Body, &body)

	ov.commandCodeKeys = credentialOverrides(body.CommandCodeAPIKeys, body.CommandCodeAPIKey)
	ov.openCodeKeys = credentialOverrides(body.OpenCodeAPIKeys, body.OpenCodeAPIKey)
	ov.openKodoKeys = credentialOverrides(body.OpenKodoAPIKeys, body.OpenKodoAPIKey)
	ov.deepSeekKeys = credentialOverrides(body.DeepSeekAPIKeys, body.DeepSeekAPIKey)
	ov.sessionToken = strings.TrimSpace(body.SessionToken)
	if ov.sessionToken == "" {
		ov.sessionToken = strings.TrimSpace(body.Token)
	}
	return ov
}

// credentialOverrides prefers the list form over the legacy scalar form.
func credentialOverrides(raw json.RawMessage, scalar string) []Credential {
	creds := decodeJSONCredentials(raw)
	if len(creds) == 0 {
		if key := strings.TrimSpace(scalar); key != "" {
			creds = []Credential{{APIKey: key}}
		}
	}
	return creds
}

// decodeJSONCredentials accepts the same shapes as CredentialList's YAML form —
// a bare string, an array of strings, or an array of {api_key|key, label}
// objects — so the page can post whatever the operator pasted.
func decodeJSONCredentials(raw json.RawMessage) []Credential {
	if len(raw) == 0 {
		return nil
	}

	var items []json.RawMessage
	if err := json.Unmarshal(raw, &items); err != nil {
		var single string
		if json.Unmarshal(raw, &single) != nil {
			return nil
		}
		items = []json.RawMessage{raw}
	}

	out := make([]Credential, 0, len(items))
	for _, item := range items {
		var key string
		if err := json.Unmarshal(item, &key); err == nil {
			if key = strings.TrimSpace(key); key != "" {
				out = append(out, Credential{APIKey: key})
			}
			continue
		}

		var obj struct {
			APIKey string `json:"api_key"`
			Key    string `json:"key"`
			Label  string `json:"label"`
		}
		if err := json.Unmarshal(item, &obj); err != nil {
			continue
		}
		obj.APIKey = strings.TrimSpace(obj.APIKey)
		if obj.APIKey == "" {
			obj.APIKey = strings.TrimSpace(obj.Key)
		}
		if obj.APIKey == "" {
			continue
		}
		out = append(out, Credential{APIKey: obj.APIKey, Label: strings.TrimSpace(obj.Label)})
	}
	return out
}

// normalizeCredentials trims keys, drops empties and de-dups (first wins)
// while preserving order. Labels are only trimmed.
func normalizeCredentials(in []Credential) []Credential {
	out := make([]Credential, 0, len(in))
	seen := make(map[string]bool, len(in))
	for _, cred := range in {
		key := strings.TrimSpace(cred.APIKey)
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, Credential{APIKey: key, Label: strings.TrimSpace(cred.Label)})
	}
	return out
}

// ---------------------------------------------------------------------------
// Providers.
// ---------------------------------------------------------------------------

// providerLabel maps the map/tab key to the ProviderAccounts.Provider label.
func providerLabel(provider string) string {
	switch provider {
	case ProviderOpenCode:
		return ProviderLabelOpenCode
	case ProviderOpenKodo:
		return ProviderLabelOpenKodo
	case ProviderDeepSeek:
		return ProviderLabelDeepSeek
	default:
		return ProviderLabelCommandCode
	}
}

// providerAPIBase resolves the upstream base URL for a provider, tolerating a
// nil config (routes can be hit before plugin.register).
func providerAPIBase(provider string, cfg *PluginConfig) string {
	if cfg == nil {
		switch provider {
		case ProviderOpenCode:
			return DefaultOpenCodeAPIBase
		case ProviderOpenKodo:
			return DefaultOpenKodoAPIBase
		case ProviderDeepSeek:
			return DefaultDeepSeekAPIBase
		default:
			return DefaultAPIBase
		}
	}
	switch provider {
	case ProviderOpenCode:
		return cfg.GetOpenCodeAPIBase()
	case ProviderOpenKodo:
		return cfg.GetOpenKodoAPIBase()
	case ProviderDeepSeek:
		return cfg.GetDeepSeekAPIBase()
	default:
		return cfg.GetAPIBase()
	}
}

// providerNoCredsMessage is the local-missing-credential error. The prefixes
// are matched by isLocalCredentialError and drive the 400-vs-502 split.
func providerNoCredsMessage(provider string) string {
	switch provider {
	case ProviderOpenCode:
		return "no opencode api keys configured. Configure opencode_api_keys (YAML list) or opencode_api_key in the plugin config, or pass opencode_api_keys in the POST body"
	case ProviderOpenKodo:
		return "no openkodo api keys configured. Configure openkodo_api_keys (YAML list) or openkodo_api_key in the plugin config, or pass openkodo_api_keys in the POST body"
	case ProviderDeepSeek:
		return "no deepseek api keys configured. Configure deepseek_api_keys (YAML list) or deepseek_api_key in the plugin config, or pass deepseek_api_keys in the POST body"
	default:
		return "no commandcode api keys configured. Configure commandcode_api_keys (YAML list), commandcode_api_key or session_token in the plugin config, or pass commandcode_api_keys / session_token in the POST body"
	}
}

// resolveProviderCredentials resolves one provider's credentials: POST body
// override first, plugin config second (list > scalar via the config getters).
func resolveProviderCredentials(provider string, ov usageOverride, cfg *PluginConfig) ([]Credential, string) {
	sessionToken := ov.sessionToken
	if sessionToken == "" && cfg != nil {
		sessionToken = cfg.GetSessionToken()
	}

	var creds []Credential
	switch provider {
	case ProviderOpenCode:
		creds = ov.openCodeKeys
		if len(creds) == 0 && cfg != nil {
			creds = cfg.GetOpenCodeCreds()
		}
	case ProviderOpenKodo:
		creds = ov.openKodoKeys
		if len(creds) == 0 && cfg != nil {
			creds = cfg.GetOpenKodoCreds()
		}
	case ProviderDeepSeek:
		creds = ov.deepSeekKeys
		if len(creds) == 0 && cfg != nil {
			creds = cfg.GetDeepSeekCreds()
		}
	default:
		creds = ov.commandCodeKeys
		if len(creds) == 0 && cfg != nil {
			creds = cfg.GetCommandCodeCreds()
		}
	}
	return normalizeCredentials(creds), sessionToken
}

// queryProvider resolves credentials and runs one provider's per-credential
// query. It never returns an error: every failure is described on the returned
// ProviderAccounts (Error) so a single provider cannot abort /all.
func queryProvider(ctx context.Context, provider string, ov usageOverride, cfg *PluginConfig, hostCallbackID string, now time.Time) *ProviderAccounts {
	creds, sessionToken := resolveProviderCredentials(provider, ov, cfg)
	accounts := &ProviderAccounts{
		Provider:  providerLabel(provider),
		Accounts:  []Account{},
		UpdatedAt: now.Format(time.RFC3339),
	}

	if len(creds) == 0 {
		// Command Code keeps the legacy cookie path: a session token alone is a
		// legitimate credential and renders as one synthesized card.
		if provider == ProviderCommandCode && strings.TrimSpace(sessionToken) != "" {
			creds = []Credential{{APIKey: "", Label: "session token"}}
		} else {
			accounts.Error = providerNoCredsMessage(provider)
			return accounts
		}
	}

	apiBase := providerAPIBase(provider, cfg)
	switch provider {
	case ProviderOpenCode:
		accounts.Accounts = QueryOpenCodeAccounts(ctx, apiBase, creds, hostCallbackID, now)
	case ProviderOpenKodo:
		accounts.Accounts = QueryOpenKodoAccounts(ctx, apiBase, creds, hostCallbackID, now)
	case ProviderDeepSeek:
		accounts.Accounts = QueryDeepSeekAccounts(ctx, apiBase, creds, DeepSeekStoreFor(cfg), hostCallbackID, now)
	default:
		accounts.Accounts = QueryCommandCodeAccounts(ctx, apiBase, creds, sessionToken, hostCallbackID, now)
	}

	accounts.OK = anyAccountOK(accounts.Accounts)
	if !accounts.OK {
		accounts.Error = allAccountsFailedMessage(provider, accounts.Accounts)
	}
	return accounts
}

// anyAccountOK reports whether at least one credential succeeded.
func anyAccountOK(accounts []Account) bool {
	for _, acc := range accounts {
		if acc.OK {
			return true
		}
	}
	return false
}

// allAccountsFailedMessage summarises a provider whose credentials all failed.
// The first account error is inlined because account errors are already
// sanitised (masked key ids only, never the upstream body).
func allAccountsFailedMessage(provider string, accounts []Account) string {
	first := ""
	for _, acc := range accounts {
		if acc.Error != "" {
			first = acc.Error
			break
		}
	}
	if first == "" {
		return fmt.Sprintf("all %d %s account queries failed", len(accounts), provider)
	}
	return fmt.Sprintf("all %d %s account queries failed: %s", len(accounts), provider, first)
}

// handleProviderUsage serves GET/POST /plugins/commandcode/usage,
// /plugins/commandcode/opencode/usage, /plugins/commandcode/openkodo/usage and
// /plugins/commandcode/deepseek/usage.
//
// Status: >=1 account OK -> 200; credentials configured but every account
// failed -> 502; no credentials at all -> 400 with the local-missing prefix.
func handleProviderUsage(ctx context.Context, provider string, req ManagementRequest, cfg *PluginConfig) (ManagementResponse, error) {
	now := time.Now().UTC()
	accounts := queryProvider(ctx, provider, parseUsageOverride(req), cfg, req.HostCallbackID, now)

	status := http.StatusOK
	if !accounts.OK {
		if isLocalCredentialError(accounts.Error) {
			status = http.StatusBadRequest
		} else {
			status = http.StatusBadGateway
		}
	}
	return jsonManagementResponse(status, accounts)
}

// handleAllProviders serves GET/POST /plugins/commandcode/all.
//
// The four providers are queried sequentially on purpose: the host.http.do
// bridge and the shared DeepSeek store are not documented as safe for
// concurrent use from a single request, so no goroutines are used here.
//
// Status: any provider OK -> 200; every provider missing local credentials ->
// 400; otherwise 502.
func handleAllProviders(ctx context.Context, req ManagementRequest, cfg *PluginConfig) (ManagementResponse, error) {
	now := time.Now().UTC()
	ov := parseUsageOverride(req)

	resp := AllProvidersResponse{
		Providers: make(map[string]*ProviderAccounts, 4),
		Errors:    make(map[string]string, 4),
		UpdatedAt: now.Format(time.RFC3339),
	}

	localMissing := 0
	for _, provider := range []string{ProviderCommandCode, ProviderOpenCode, ProviderOpenKodo, ProviderDeepSeek} {
		accounts := queryProvider(ctx, provider, ov, cfg, req.HostCallbackID, now)
		resp.Providers[provider] = accounts
		if accounts.OK {
			resp.OK = true
			continue
		}
		resp.Errors[provider] = accounts.Error
		if isLocalCredentialError(accounts.Error) {
			localMissing++
		}
	}
	if len(resp.Errors) == 0 {
		resp.Errors = nil
	}

	status := http.StatusOK
	if !resp.OK {
		if localMissing == len(resp.Providers) {
			status = http.StatusBadRequest
		} else {
			status = http.StatusBadGateway
		}
	}
	return jsonManagementResponse(status, resp)
}

// isLocalCredentialError reports whether a provider error is a local
// configuration problem (missing credential), as opposed to an upstream
// failure. Only the fixed local-missing prefixes match, so an upstream 4xx/5xx
// never gets misclassified into the /all 400 bucket.
func isLocalCredentialError(msg string) bool {
	for _, prefix := range []string{
		"session_token is required",
		"no commandcode",
		"no opencode",
		"no openkodo",
		"no deepseek",
	} {
		if strings.HasPrefix(msg, prefix) {
			return true
		}
	}
	return false
}

// ---------------------------------------------------------------------------
// Response helpers.
// ---------------------------------------------------------------------------

func jsonManagementResponse(status int, payload any) (ManagementResponse, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return ManagementResponse{
			StatusCode: http.StatusInternalServerError,
			Headers: map[string][]string{
				"Content-Type": {"application/json"},
			},
			Body: []byte(`{"ok":false,"error":"failed to encode management response"}`),
		}, nil
	}
	return ManagementResponse{
		StatusCode: status,
		Headers: map[string][]string{
			"Content-Type": {"application/json"},
		},
		Body: body,
	}, nil
}

func methodNotAllowedResponse() ManagementResponse {
	resp, _ := jsonManagementResponse(http.StatusMethodNotAllowed, map[string]any{
		"ok":    false,
		"error": "method not allowed",
	})
	return resp
}

// queryOpenCodeKey runs the OpenCode Go usage query for a single API key and
// returns a typed per-key result. It is the per-key primitive behind
// QueryOpenCodeKeys (usage.go, v0.4.0 API kept intact); the v0.6.0 handlers use
// QueryOpenCodeAccounts and never touch this function directly.
func queryOpenCodeKey(ctx context.Context, apiBase, key, hostCallbackID string) (OpenCodeKeyResult, error) {
	now := time.Now().UTC()
	res := OpenCodeKeyResult{
		KeyID:     MaskAPIKey(key),
		UpdatedAt: now.Format(time.RFC3339),
	}

	if strings.TrimSpace(key) == "" {
		res.StatusCode = http.StatusBadRequest
		res.Error = "opencode_api_key is required. Configure opencode_api_keys in plugin config or pass it in the request"
		return res, nil
	}

	raw, statusCode, errFetch := FetchOpenCodeUsageRaw(ctx, apiBase, key, hostCallbackID)
	if errFetch != nil {
		if statusCode == 0 || statusCode == http.StatusOK {
			statusCode = http.StatusBadGateway
		}
		res.StatusCode = statusCode
		res.Error = fmt.Sprintf("opencode upstream request failed: %s", errFetch.Error())
		return res, nil
	}

	if statusCode != http.StatusOK {
		res.StatusCode = statusCode
		res.Error = fmt.Sprintf("opencode upstream returned %d: check opencode_api_key", statusCode)
		return res, nil
	}

	usage, errParse := ParseOpenCodeUsage(raw, now)
	if errParse != nil {
		res.StatusCode = http.StatusBadGateway
		res.Error = "failed to parse opencode upstream usage: " + errParse.Error()
		return res, nil
	}

	res.OK = true
	res.StatusCode = http.StatusOK
	res.Windows = &usage.Windows
	res.UpdatedAt = usage.UpdatedAt
	return res, nil
}
