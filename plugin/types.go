package plugin

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// Envelope matches the CLIProxyAPI ABI JSON Envelope.
type Envelope struct {
	OK     bool            `json:"ok"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *EnvelopeError  `json:"error,omitempty"`
}

// EnvelopeError represents an error inside the ABI Envelope.
type EnvelopeError struct {
	Code       string `json:"code"`
	Message    string `json:"message"`
	Retryable  bool   `json:"retryable,omitempty"`
	HTTPStatus int    `json:"http_status,omitempty"`
}

// LifecycleRequest represents the payload for plugin.register or plugin.reconfigure.
type LifecycleRequest struct {
	ConfigYAML []byte `json:"config_yaml"`
}

// Registration describes the plugin registration response.
type Registration struct {
	SchemaVersion uint32                 `json:"schema_version"`
	Metadata      Metadata               `json:"metadata"`
	Capabilities  RegistrationCapability `json:"capabilities"`
}

// Metadata describes the plugin metadata.
type Metadata struct {
	Name             string        `json:"Name"`
	Version          string        `json:"Version"`
	Author           string        `json:"Author,omitempty"`
	GitHubRepository string        `json:"GitHubRepository,omitempty"`
	Logo             string        `json:"Logo,omitempty"`
	ConfigFields     []ConfigField `json:"ConfigFields,omitempty"`
}

// ConfigField describes one configuration field for the plugin.
type ConfigField struct {
	Name        string   `json:"Name"`
	Type        string   `json:"Type"`
	EnumValues  []string `json:"EnumValues,omitempty"`
	Description string   `json:"Description"`
}

// RegistrationCapability declares the capabilities implemented by this plugin.
type RegistrationCapability struct {
	AuthProvider  bool `json:"auth_provider,omitempty"`
	ManagementAPI bool `json:"management_api,omitempty"`
}

// ManagementRegistrationResponse is returned by management.register.
type ManagementRegistrationResponse struct {
	Routes    []ManagementRoute `json:"routes,omitempty"`
	Resources []ResourceRoute   `json:"resources,omitempty"`
}

// ManagementRoute describes one Management API route.
type ManagementRoute struct {
	Method      string `json:"Method"`
	Path        string `json:"Path"`
	Menu        string `json:"Menu,omitempty"`
	Description string `json:"Description,omitempty"`
}

// ResourceRoute describes one browser-navigable resource route.
type ResourceRoute struct {
	Path        string `json:"Path"`
	Menu        string `json:"Menu"`
	Description string `json:"Description"`
}

// ManagementRequest is received by management.handle.
type ManagementRequest struct {
	Method         string              `json:"Method"`
	Path           string              `json:"Path"`
	Headers        map[string][]string `json:"Headers"`
	Query          map[string][]string `json:"Query"`
	Body           []byte              `json:"Body"`
	HostCallbackID string              `json:"host_callback_id,omitempty"`
}

// ManagementResponse is returned by management.handle.
type ManagementResponse struct {
	StatusCode int                 `json:"StatusCode"`
	Headers    map[string][]string `json:"Headers"`
	Body       []byte              `json:"Body"`
}

// HostHTTPRequest describes a request dispatched through host.http.do.
type HostHTTPRequest struct {
	Method         string              `json:"method"`
	URL            string              `json:"url"`
	Headers        map[string][]string `json:"headers,omitempty"`
	Body           []byte              `json:"body,omitempty"`
	HostCallbackID string              `json:"host_callback_id,omitempty"`
}

// HostHTTPResponse describes a response received from host.http.do.
type HostHTTPResponse struct {
	StatusCode int                 `json:"StatusCode"`
	Headers    map[string][]string `json:"Headers"`
	Body       []byte              `json:"Body"`
}

// FlexibleTime handles parsing timestamps from upstream that may be unix seconds, unix milliseconds, or RFC3339 strings.
type FlexibleTime struct {
	time.Time
}

// UnmarshalJSON parses various timestamp formats.
func (ft *FlexibleTime) UnmarshalJSON(b []byte) error {
	s := strings.Trim(string(b), "\" \t\r\n")
	if s == "" || s == "null" || s == "0" {
		ft.Time = time.Time{}
		return nil
	}

	// Try parsing as integer / float number (Unix timestamp)
	if n, err := strconv.ParseInt(s, 10, 64); err == nil {
		if n > 1e11 {
			// Milliseconds
			ft.Time = time.UnixMilli(n).UTC()
		} else {
			// Seconds
			ft.Time = time.Unix(n, 0).UTC()
		}
		return nil
	}

	if f, err := strconv.ParseFloat(s, 64); err == nil {
		sec := int64(f)
		if sec > 1e11 {
			ft.Time = time.UnixMilli(sec).UTC()
		} else {
			ft.Time = time.Unix(sec, 0).UTC()
		}
		return nil
	}

	// Try standard RFC3339 / ISO8601 layouts
	formats := []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02T15:04:05.999999999",
		"2006-01-02T15:04:05",
		"2006-01-02 15:04:05",
	}
	for _, layout := range formats {
		if t, err := time.Parse(layout, s); err == nil {
			ft.Time = t.UTC()
			return nil
		}
	}

	return fmt.Errorf("cannot parse %q as FlexibleTime", string(b))
}

// UpstreamCreditsResponse reflects the payload returned by Command Code's /internal/billing/credits.
type UpstreamCreditsResponse struct {
	Credits      map[string]any       `json:"credits"`
	WindowLimits UpstreamWindowLimits `json:"windowLimits"`
}

// UpstreamWindowLimits carries fiveHour and weekly window metrics.
type UpstreamWindowLimits struct {
	Limited  *bool               `json:"limited,omitempty"`
	FiveHour UpstreamWindowLimit `json:"fiveHour"`
	Weekly   UpstreamWindowLimit `json:"weekly"`
}

// UpstreamWindowLimit represents one quota window from upstream.
type UpstreamWindowLimit struct {
	Used     float64      `json:"used"`
	Cap      float64      `json:"cap"`
	Exceeded bool         `json:"exceeded"`
	ResetAt  FlexibleTime `json:"resetAt"`
}

// UsageCreditsData is the formatted credits section.
type UsageCreditsData struct {
	MonthlyCredits           float64        `json:"monthly_credits"`
	OpensourceMonthlyCredits float64        `json:"opensource_monthly_credits"`
	TotalCredits             float64        `json:"total_credits"`
	Details                  map[string]any `json:"details,omitempty"`
}

// UsageWindowLimitData is the formatted window limit section.
type UsageWindowLimitData struct {
	Used           float64 `json:"used"`
	Cap            float64 `json:"cap"`
	Remaining      float64 `json:"remaining"`
	Percentage     float64 `json:"percentage"`
	Exceeded       bool    `json:"exceeded"`
	ResetAt        string  `json:"reset_at"`
	ResetInSeconds int64   `json:"reset_in_seconds"`
}

// UpstreamUsageSummaryResponse reflects Command Code's /internal/usage/summary payload,
// which aggregates usage over the current billing period (monthly).
type UpstreamUsageSummaryResponse struct {
	TotalCount            int64   `json:"totalCount"`
	TotalCost             float64 `json:"totalCost"`
	TotalCredits          float64 `json:"totalCredits"`
	TotalMonthlyCredits   float64 `json:"totalMonthlyCredits"`
	TotalPurchasedCredits float64 `json:"totalPurchasedCredits"`
	PeriodBasis           string  `json:"periodBasis"`
}

// UsageWindowLimitsData contains both windows.
type UsageWindowLimitsData struct {
	Monthly  UsageWindowLimitData `json:"monthly"`
	FiveHour UsageWindowLimitData `json:"five_hour"`
	Weekly   UsageWindowLimitData `json:"weekly"`
}

// PlanInfo represents inferred Command Code subscription plan details.
type PlanInfo struct {
	Name string `json:"name"`
	Code string `json:"code"`
}

// FormattedUsageData is the complete formatted usage payload.
type FormattedUsageData struct {
	Plan         PlanInfo              `json:"plan"`
	Credits      UsageCreditsData      `json:"credits"`
	WindowLimits UsageWindowLimitsData `json:"window_limits"`
	UpdatedAt    string                `json:"updated_at"`
}

// FormattedUsageResponse is returned by GET /plugins/commandcode/usage and POST /plugins/commandcode/usage.
type FormattedUsageResponse struct {
	OK           bool                  `json:"ok"`
	Plan         PlanInfo              `json:"plan"`
	Data         FormattedUsageData    `json:"data"`
	Credits      UsageCreditsData      `json:"credits"`
	WindowLimits UsageWindowLimitsData `json:"window_limits"`
	UpdatedAt    string                `json:"updated_at"`
	Error        string                `json:"error,omitempty"`
}

// OpenCodeUsageResponse reflects GET {opencode_api_base}/usage from OpenCode Go.
type OpenCodeUsageResponse struct {
	Usage OpenCodeUsageWindows `json:"usage"`
}

// OpenCodeUsageWindows carries the three usage windows returned by OpenCode Go.
type OpenCodeUsageWindows struct {
	Rolling OpenCodeUsageWindow `json:"rolling"`
	Weekly  OpenCodeUsageWindow `json:"weekly"`
	Monthly OpenCodeUsageWindow `json:"monthly"`
}

// OpenCodeUsageWindow represents one quota window from OpenCode Go.
// Percent is int in the observed upstream payload but parsed as float64 for tolerance.
type OpenCodeUsageWindow struct {
	Status   string  `json:"status"`
	Percent  float64 `json:"percent"`
	ResetsAt string  `json:"resetsAt"` // RFC3339 UTC
}

// OpenCodeFormattedWindows is the formatted OpenCode Go window section.
type OpenCodeFormattedWindows struct {
	Rolling OpenCodeFormattedWindow `json:"rolling"`
	Weekly  OpenCodeFormattedWindow `json:"weekly"`
	Monthly OpenCodeFormattedWindow `json:"monthly"`
}

// OpenCodeFormattedWindow is one formatted OpenCode Go window.
type OpenCodeFormattedWindow struct {
	Status         string  `json:"status"`
	Percent        float64 `json:"percent"`
	Exceeded       bool    `json:"exceeded"`
	ResetAt        string  `json:"reset_at"`
	ResetInSeconds int64   `json:"reset_in_seconds"`
}

// OpenKodoUsageResponse reflects GET {openkodo_api_base}/api/plugin/usage.
// Unknown fields (email, credits_*, usage, ...) are intentionally ignored:
// they are never parsed into or exposed by the plugin.
type OpenKodoUsageResponse struct {
	Plan            string                `json:"plan"`
	PlanCode        string                `json:"plan_code"`
	PlanUsedPct     float64               `json:"plan_used_pct"`
	Window5hUsedPct float64               `json:"window_5h_used_pct"`
	Window7dUsedPct float64               `json:"window_7d_used_pct"`
	Resets5hAt      FlexibleTime          `json:"resets_5h_at"`
	Resets7dAt      FlexibleTime          `json:"resets_7d_at"`
	PeriodEnd       FlexibleTime          `json:"period_end"`
	Requests5h      int64                 `json:"requests_5h"`
	Requests7d      int64                 `json:"requests_7d"`
	RequestsLimit5h int64                 `json:"requests_limit_5h"`
	ModelWindow     *OpenKodoModelWindow  `json:"model_window,omitempty"`
	ModelWindows    []OpenKodoModelWindow `json:"model_windows,omitempty"`
}

// OpenKodoModelWindow is one per-model request guardrail window.
type OpenKodoModelWindow struct {
	Model string `json:"model"`
	Used  int64  `json:"used"`
	Limit int64  `json:"limit"`
}

// OpenKodoDetails is the OpenKodo-specific per-account detail block.
type OpenKodoDetails struct {
	Requests5h      int64                 `json:"requests_5h"`
	Requests7d      int64                 `json:"requests_7d"`
	RequestsLimit5h int64                 `json:"requests_limit_5h"`
	ModelWindow     *OpenKodoModelWindow  `json:"model_window,omitempty"`
	ModelWindows    []OpenKodoModelWindow `json:"model_windows,omitempty"`
}

// OpenKodoFormattedUsage is the parsed OpenKodo usage payload: plan, unified
// windows (rolling_5h / weekly / monthly) and OpenKodo-specific details.
type OpenKodoFormattedUsage struct {
	OK        bool            `json:"ok"`
	Provider  string          `json:"provider"`
	Plan      PlanInfo        `json:"plan"`
	Windows   *Windows        `json:"windows"`
	OpenKodo  OpenKodoDetails `json:"openkodo"`
	UpdatedAt string          `json:"updated_at"`
}

// OpenCodeFormattedUsageResponse is the formatted OpenCode Go usage payload.
type OpenCodeFormattedUsageResponse struct {
	OK        bool                     `json:"ok"`
	Provider  string                   `json:"provider"` // "opencode_go"
	Windows   OpenCodeFormattedWindows `json:"windows"`
	UpdatedAt string                   `json:"updated_at"`
	Error     string                   `json:"error,omitempty"`
}

// OpenCodeKeyResult is the per-key outcome of a multi-key OpenCode Go query
// (v0.4.0). Windows is a pointer so failed keys omit the field entirely
// instead of marshaling a zero-value struct with "status":"" noise.
type OpenCodeKeyResult struct {
	KeyID      string                    `json:"key_id"`
	OK         bool                      `json:"ok"`
	Windows    *OpenCodeFormattedWindows `json:"windows,omitempty"`
	StatusCode int                       `json:"status_code"`
	Error      string                    `json:"error,omitempty"`
	UpdatedAt  string                    `json:"updated_at,omitempty"`
}

// ---------------------------------------------------------------------------
// v0.6.0 contract: per-credential accounts, no cross-credential aggregation.
//
// Every provider query returns one Account per configured credential and the
// page renders one independent card per Account. There is deliberately no
// subtotal/total/overall/worst field anywhere: the contract must not be able
// to express an aggregate across accounts.
// ---------------------------------------------------------------------------

// Provider keys used in AllProvidersResponse.Providers and in the page tabs.
const (
	ProviderCommandCode = "commandcode"
	ProviderOpenCode    = "opencode"
	ProviderOpenKodo    = "openkodo"
	ProviderDeepSeek    = "deepseek"

	// Upstream provider labels carried on ProviderAccounts.Provider.
	ProviderLabelCommandCode = "commandcode"
	ProviderLabelOpenCode    = "opencode_go"
	ProviderLabelOpenKodo    = "openkodo"
	ProviderLabelDeepSeek    = "deepseek_official"
)

// Account state values. Rendering is three-state: online (healthy) /
// exhausted|disabled (upstream says unusable) / offline|error (query failed).
const (
	StateOnline    = "online"
	StateWarning   = "warning"
	StateExceeded  = "exceeded"
	StateDisabled  = "disabled"
	StateExhausted = "exhausted"
	StateOffline   = "offline"
	StateError     = "error"
)

// Credential is one usage-query credential. Each credential renders as its own
// independent card; Label is the human title (falls back to the masked key).
type Credential struct {
	APIKey string
	Label  string
}

// CredentialList accepts all three YAML shapes so existing configs keep
// working unchanged:
//
//	deepseek_api_keys: "sk-x"
//	deepseek_api_keys: ["sk-x", "sk-y"]
//	deepseek_api_keys: [{api_key: "sk-x", label: "主号"}]
//
// The mapping form also accepts "key" as an alias for "api_key". Empty
// entries and mapping entries without a key are dropped while parsing.
type CredentialList []Credential

// UnmarshalYAML implements yaml.Unmarshaler for the three accepted shapes.
func (l *CredentialList) UnmarshalYAML(value *yaml.Node) error {
	if value == nil || value.Tag == "!!null" {
		*l = nil
		return nil
	}
	switch value.Kind {
	case yaml.ScalarNode:
		l.setFromScalars([]*yaml.Node{value})
		return nil
	case yaml.SequenceNode:
		l.setFromScalars(value.Content)
		return nil
	default:
		return fmt.Errorf("credential list: unsupported YAML node kind %d", value.Kind)
	}
}

func (l *CredentialList) setFromScalars(nodes []*yaml.Node) {
	out := make(CredentialList, 0, len(nodes))
	for _, node := range nodes {
		switch node.Kind {
		case yaml.ScalarNode:
			if node.Tag == "!!null" {
				continue
			}
			if key := strings.TrimSpace(node.Value); key != "" {
				out = append(out, Credential{APIKey: key})
			}
		case yaml.MappingNode:
			var raw struct {
				APIKey string `yaml:"api_key"`
				Key    string `yaml:"key"`
				Label  string `yaml:"label"`
			}
			if err := node.Decode(&raw); err != nil {
				continue
			}
			key := strings.TrimSpace(raw.APIKey)
			if key == "" {
				key = strings.TrimSpace(raw.Key)
			}
			if key == "" {
				continue
			}
			out = append(out, Credential{APIKey: key, Label: strings.TrimSpace(raw.Label)})
		}
	}
	*l = out
}

// Normalized returns a trimmed, de-duplicated (first wins) copy of the list
// with empty entries dropped. Order is preserved.
func (l CredentialList) Normalized() []Credential {
	out := make([]Credential, 0, len(l))
	seen := make(map[string]bool, len(l))
	for _, c := range l {
		key := strings.TrimSpace(c.APIKey)
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, Credential{APIKey: key, Label: strings.TrimSpace(c.Label)})
	}
	return out
}

// Window is one quota window. Money fields are decimal strings (upstream sends
// strings for DeepSeek and floats for Command Code/OpenCode; both are
// normalised here). Percent stays numeric because it is a ratio, not money.
// Absent fields are omitted so OpenCode's percent-only windows do not render
// empty money columns.
type Window struct {
	Used           string  `json:"used,omitempty"`
	Cap            string  `json:"cap,omitempty"`
	Remaining      string  `json:"remaining,omitempty"`
	Percent        float64 `json:"percent"`
	Exceeded       bool    `json:"exceeded"`
	Status         string  `json:"status,omitempty"`
	ResetAt        string  `json:"reset_at,omitempty"`
	ResetInSeconds int64   `json:"reset_in_seconds,omitempty"`
}

// Windows groups the three windows in display order.
type Windows struct {
	Rolling5h *Window `json:"rolling_5h,omitempty"`
	Weekly    *Window `json:"weekly,omitempty"`
	Monthly   *Window `json:"monthly,omitempty"`
}

// CreditsData is the Command Code per-account credit breakdown (money strings).
type CreditsData struct {
	Monthly    string `json:"monthly"`
	Opensource string `json:"opensource"`
	Available  string `json:"available"`
}

// BalanceEntry is one currency row of a DeepSeek account balance.
type BalanceEntry struct {
	Currency string `json:"currency"`
	Symbol   string `json:"symbol"`
	Total    string `json:"total"`
	Granted  string `json:"granted"`
	ToppedUp string `json:"topped_up"`
}

// BalanceData is the DeepSeek account balance (account-wide, multi-currency).
type BalanceData struct {
	Available       bool           `json:"available"`
	Entries         []BalanceEntry `json:"entries"`
	PrimaryCurrency string         `json:"primary_currency,omitempty"`
}

// SpendData is the DeepSeek derived consumption (balance-delta basis) for the
// primary currency.
//
// v0.6.2 adds Windows: the same three sums, each carrying its own coverage
// facts, so a client can mark an incomplete window as an estimate instead of
// presenting a partial sum as a settled figure. The flat fields stay for
// backward compatibility and must keep carrying the same (covered-part) sums.
type SpendData struct {
	Currency     string        `json:"currency"`
	Symbol       string        `json:"symbol"`
	Today        string        `json:"today"`
	Last7d       string        `json:"last_7d"`
	Last30d      string        `json:"last_30d"`
	PerDay       string        `json:"per_day,omitempty"`
	RunsOutAt    string        `json:"runs_out_at,omitempty"`
	RunsOutDays  int           `json:"runs_out_days,omitempty"`
	Points       int           `json:"points"`
	CoveredSince string        `json:"covered_since,omitempty"`
	Complete     bool          `json:"complete"`
	TopupSeen    bool          `json:"topup_seen"`
	Basis        string        `json:"basis"`
	Windows      *SpendWindows `json:"windows,omitempty"`
}

// SpendWindow is one derived window plus the facts needed to label it honestly.
//   - Amount is always the sum over the sampled part of the window (it never
//     claims to be a settled bill).
//   - Covered is true only when a sample exists at or before StartAt, i.e. the
//     whole window was observed. When false, Amount is the sum from Since to
//     now and the client must mark it as an estimate (~) and say how long it
//     actually covers (SpanHours).
//   - SpanHours is the number of hours inside the window that were observed:
//     the full window length when Covered, otherwise now-Since.
//   - StartAt and Since are RFC3339 UTC (empty Since when Covered).
type SpendWindow struct {
	Amount    string  `json:"amount"`
	Covered   bool    `json:"covered"`
	Since     string  `json:"since,omitempty"`
	SpanHours float64 `json:"span_hours"`
	StartAt   string  `json:"start_at"`
}

// SpendWindows groups the three windows so each one carries its own coverage.
// The JSON keys mirror the flat SpendData fields (today / last_7d / last_30d).
type SpendWindows struct {
	Today SpendWindow `json:"today"`
	Week  SpendWindow `json:"last_7d"`
	Month SpendWindow `json:"last_30d"`
}

// Account is one credential's independent card. No field aggregates across
// accounts; adding one is a contract violation (guarded by tests).
type Account struct {
	KeyID       string           `json:"key_id"`
	Label       string           `json:"label"`
	OK          bool             `json:"ok"`
	State       string           `json:"state"`
	StatusCode  int              `json:"status_code,omitempty"`
	Error       string           `json:"error,omitempty"`
	AsOf        string           `json:"as_of"`
	LastSuccess string           `json:"last_success,omitempty"`
	Plan        *PlanInfo        `json:"plan,omitempty"`
	Credits     *CreditsData     `json:"credits,omitempty"`
	Windows     *Windows         `json:"windows,omitempty"`
	Balance     *BalanceData     `json:"balance,omitempty"`
	Spend       *SpendData       `json:"spend,omitempty"`
	OpenKodo    *OpenKodoDetails `json:"openkodo,omitempty"`
}

// ProviderAccounts is one provider's account list. OK/failures are per account;
// the provider level only reports "no credentials configured" / "all failed".
type ProviderAccounts struct {
	OK        bool      `json:"ok"`
	Provider  string    `json:"provider"`
	Accounts  []Account `json:"accounts"`
	UpdatedAt string    `json:"updated_at"`
	Error     string    `json:"error,omitempty"`
}

// AllProvidersResponse is returned by /plugins/commandcode/all (v0.7.0).
// Providers is keyed by ProviderCommandCode/ProviderOpenCode/ProviderOpenKodo/ProviderDeepSeek.
type AllProvidersResponse struct {
	OK        bool                         `json:"ok"`
	Providers map[string]*ProviderAccounts `json:"providers"`
	Errors    map[string]string            `json:"errors,omitempty"`
	UpdatedAt string                       `json:"updated_at"`
}

// UpstreamBalanceInfo mirrors one element of DeepSeek's balance_infos[]. Money
// is a string upstream; numbers are tolerated for robustness.
type UpstreamBalanceInfo struct {
	Currency string          `json:"currency"`
	Total    json.RawMessage `json:"total_balance"`
	Granted  json.RawMessage `json:"granted_balance"`
	ToppedUp json.RawMessage `json:"topped_up_balance"`
}

// UpstreamDeepSeekBalance mirrors GET https://api.deepseek.com/user/balance.
type UpstreamDeepSeekBalance struct {
	IsAvailable  bool                  `json:"is_available"`
	BalanceInfos []UpstreamBalanceInfo `json:"balance_infos"`
}
