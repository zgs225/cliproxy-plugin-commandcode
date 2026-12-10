package plugin

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const (
	DefaultAPIBase         = "https://api.commandcode.ai"
	DefaultOpenCodeAPIBase = "https://opencode.ai/zen/go/v1"
)

// HTTPDoer abstracts HTTP requests for testing and fallback.
type HTTPDoer interface {
	Do(req *http.Request) (*http.Response, error)
}

// HostCallerFunc is the signature for calling the host API via C ABI.
type HostCallerFunc func(method string, payload []byte) ([]byte, error)

var (
	defaultHTTPClient HTTPDoer       = &http.Client{Timeout: 15 * time.Second}
	hostCaller        HostCallerFunc // Set by main if host API is available
)

// SetHostCaller registers the host API callback runner.
func SetHostCaller(fn HostCallerFunc) {
	hostCaller = fn
}

// SetDefaultHTTPClient overrides the default standard HTTP client (useful for unit tests).
func SetDefaultHTTPClient(client HTTPDoer) {
	if client != nil {
		defaultHTTPClient = client
	}
}

// fetchUpstream performs a GET on an internal Command Code endpoint, reusing
// the host.http.do bridge when available, else falling back to net/http.
func fetchUpstream(ctx context.Context, apiBase, endpoint, sessionToken, hostCallbackID string) ([]byte, int, error) {
	cleanToken := ExtractSessionToken(sessionToken)
	if cleanToken == "" {
		return nil, http.StatusBadRequest, errors.New("missing session_token: please provide a valid Command Code session token")
	}

	if apiBase == "" {
		apiBase = DefaultAPIBase
	}
	url := fmt.Sprintf("%s/%s", strings.TrimRight(apiBase, "/"), strings.TrimLeft(endpoint, "/"))
	cookieValue := FormatSessionCookie(cleanToken)

	headers := map[string][]string{
		"Cookie":     {cookieValue},
		"Accept":     {"application/json"},
		"User-Agent": {fmt.Sprintf("cliproxy-plugin-commandcode/%s", PluginVersion)},
	}
	return doUpstreamRequest(ctx, http.MethodGet, url, headers, hostCallbackID)
}

// doUpstreamRequest is the shared transport layer: it tries the host.http.do
// bridge first (when a host caller is registered) and falls back to net/http.
// Request semantics (method, URL, headers) are fully controlled by the caller.
func doUpstreamRequest(ctx context.Context, method, url string, headers map[string][]string, hostCallbackID string) ([]byte, int, error) {
	// 1. Try host.http.do if hostCaller is configured
	if hostCaller != nil {
		reqPayload := HostHTTPRequest{
			Method:         method,
			URL:            url,
			Headers:        headers,
			HostCallbackID: hostCallbackID,
		}
		rawReq, errMarshal := json.Marshal(reqPayload)
		if errMarshal == nil {
			respBytes, errCall := hostCaller("host.http.do", rawReq)
			if errCall == nil && len(respBytes) > 0 {
				var env Envelope
				if errEnv := json.Unmarshal(respBytes, &env); errEnv == nil {
					if !env.OK {
						errMsg := "host HTTP request failed"
						if env.Error != nil {
							errMsg = fmt.Sprintf("%s: %s", env.Error.Code, env.Error.Message)
						}
						return nil, http.StatusBadGateway, fmt.Errorf("host.http.do error: %s", errMsg)
					}
					var hostResp HostHTTPResponse
					if errResp := json.Unmarshal(env.Result, &hostResp); errResp == nil {
						// hostResp.Body is automatically base64-decoded by json.Unmarshal for []byte
						status := hostResp.StatusCode
						if status == 0 {
							status = http.StatusOK
						}
						return hostResp.Body, status, nil
					}
				}
			}
		}
		// If hostCaller fails, seamlessly fallback to net/http
	}

	// 2. Fallback to Go net/http client
	httpReq, errNew := http.NewRequestWithContext(ctx, method, url, nil)
	if errNew != nil {
		return nil, http.StatusInternalServerError, fmt.Errorf("create HTTP request: %w", errNew)
	}
	for key, values := range headers {
		for _, value := range values {
			httpReq.Header.Add(key, value)
		}
	}

	res, errDo := defaultHTTPClient.Do(httpReq)
	if errDo != nil {
		return nil, http.StatusBadGateway, fmt.Errorf("upstream request failed: %w", errDo)
	}
	defer func() {
		_ = res.Body.Close()
	}()

	body, errRead := io.ReadAll(res.Body)
	if errRead != nil {
		return nil, http.StatusBadGateway, fmt.Errorf("read upstream response body: %w", errRead)
	}

	return body, res.StatusCode, nil
}

// FetchCreditsRaw fetches raw upstream credit data via host.http.do or net/http fallback.
func FetchCreditsRaw(ctx context.Context, apiBase, sessionToken string, hostCallbackID string) ([]byte, int, error) {
	return fetchUpstream(ctx, apiBase, "internal/billing/credits", sessionToken, hostCallbackID)
}

// FetchUsageSummaryRaw fetches the billing-period (monthly) usage totals.
func FetchUsageSummaryRaw(ctx context.Context, apiBase, sessionToken string, hostCallbackID string) ([]byte, int, error) {
	return fetchUpstream(ctx, apiBase, "internal/usage/summary", sessionToken, hostCallbackID)
}

// fetchUpstreamAlpha performs a GET on a Command Code /alpha endpoint using a
// Provider API key (Bearer auth) instead of a session cookie, reusing the
// host.http.do bridge when available, else falling back to net/http.
func fetchUpstreamAlpha(ctx context.Context, apiBase, endpoint, apiKey, hostCallbackID string) ([]byte, int, error) {
	apiKey = strings.TrimSpace(apiKey)
	if apiKey == "" {
		return nil, http.StatusBadRequest, errors.New("missing commandcode_api_key: please provide a valid Command Code Provider API key")
	}

	if apiBase == "" {
		apiBase = DefaultAPIBase
	}
	url := fmt.Sprintf("%s/%s", strings.TrimRight(apiBase, "/"), strings.TrimLeft(endpoint, "/"))

	headers := map[string][]string{
		"Authorization": {"Bearer " + apiKey},
		"Accept":        {"application/json"},
		"User-Agent":    {fmt.Sprintf("cliproxy-plugin-commandcode/%s", PluginVersion)},
	}
	return doUpstreamRequest(ctx, http.MethodGet, url, headers, hostCallbackID)
}

// FetchCommandCodeCreditsAlphaRaw fetches raw credit data from
// {apiBase}/alpha/billing/credits with Bearer auth (Provider API key),
// via host.http.do or net/http fallback.
func FetchCommandCodeCreditsAlphaRaw(ctx context.Context, apiBase, apiKey, hostCallbackID string) ([]byte, int, error) {
	return fetchUpstreamAlpha(ctx, apiBase, "alpha/billing/credits", apiKey, hostCallbackID)
}

// FetchCommandCodeUsageSummaryAlphaRaw fetches the billing-period (monthly)
// usage totals from {apiBase}/alpha/usage/summary with Bearer auth.
func FetchCommandCodeUsageSummaryAlphaRaw(ctx context.Context, apiBase, apiKey, hostCallbackID string) ([]byte, int, error) {
	return fetchUpstreamAlpha(ctx, apiBase, "alpha/usage/summary", apiKey, hostCallbackID)
}

// FetchOpenCodeUsageRaw fetches raw OpenCode Go usage data from
// {apiBase}/usage with Bearer auth, via host.http.do or net/http fallback.
func FetchOpenCodeUsageRaw(ctx context.Context, apiBase, apiKey, hostCallbackID string) ([]byte, int, error) {
	apiKey = strings.TrimSpace(apiKey)
	if apiKey == "" {
		return nil, http.StatusBadRequest, errors.New("missing opencode_api_key: configure opencode_api_key in plugin config or pass it in the request")
	}

	if apiBase == "" {
		apiBase = DefaultOpenCodeAPIBase
	}
	url := strings.TrimRight(apiBase, "/") + "/usage"

	headers := map[string][]string{
		"Authorization": {"Bearer " + apiKey},
		"Accept":        {"application/json"},
		"User-Agent":    {fmt.Sprintf("cliproxy-plugin-commandcode/%s", PluginVersion)},
	}
	return doUpstreamRequest(ctx, http.MethodGet, url, headers, hostCallbackID)
}

// ParseOpenCodeUsage parses OpenCode Go usage JSON into the formatted response.
// Unknown status values are tolerated; a resetsAt that fails to parse is not
// fatal (ResetAt stays empty and ResetInSeconds stays 0).
func ParseOpenCodeUsage(raw []byte, now time.Time) (*OpenCodeFormattedUsageResponse, error) {
	if len(raw) == 0 {
		return nil, errors.New("empty response body from upstream")
	}

	var upstream OpenCodeUsageResponse
	if err := json.Unmarshal(raw, &upstream); err != nil {
		return nil, fmt.Errorf("unmarshal opencode usage response: %w", err)
	}

	if now.IsZero() {
		now = time.Now().UTC()
	}

	return &OpenCodeFormattedUsageResponse{
		OK:       true,
		Provider: "opencode_go",
		Windows: OpenCodeFormattedWindows{
			Rolling: formatOpenCodeWindow(upstream.Usage.Rolling, now),
			Weekly:  formatOpenCodeWindow(upstream.Usage.Weekly, now),
			Monthly: formatOpenCodeWindow(upstream.Usage.Monthly, now),
		},
		UpdatedAt: now.Format(time.RFC3339),
	}, nil
}

// formatOpenCodeWindow formats a single OpenCode Go usage window.
func formatOpenCodeWindow(w OpenCodeUsageWindow, now time.Time) OpenCodeFormattedWindow {
	percent := clampOpenCodePercent(w.Percent)
	out := OpenCodeFormattedWindow{
		Status:   w.Status,
		Percent:  percent,
		Exceeded: percent >= 100 || w.Status == "exceeded",
	}

	if w.ResetsAt != "" {
		if t, err := time.Parse(time.RFC3339, w.ResetsAt); err == nil {
			out.ResetAt = t.UTC().Format(time.RFC3339)
			if diff := t.UTC().Sub(now); diff > 0 {
				out.ResetInSeconds = int64(diff.Seconds())
			}
		}
		// Parse failure is not fatal: ResetAt stays empty, ResetInSeconds stays 0.
	}
	return out
}

// clampOpenCodePercent clamps a percentage to [0, 100] with 2-decimal rounding.
func clampOpenCodePercent(p float64) float64 {
	if p < 0 {
		p = 0
	}
	if p > 100 {
		p = 100
	}
	return math.Round(p*100) / 100
}

// MaskAPIKey masks an OpenCode Go API key for display: first 4 + "…" + last 4
// characters (e.g. "sk-L…KqYB"). Keys shorter than 8 characters are fully
// masked as "***"; an empty key masks to "".
func MaskAPIKey(key string) string {
	if key == "" {
		return ""
	}
	if len(key) < 8 {
		return "***"
	}
	return key[:4] + "…" + key[len(key)-4:]
}

// QueryOpenCodeKeys queries OpenCode Go usage for each key sequentially and
// returns one typed result per key, in input order. A single key's failure is
// recorded only in that key's result and never aborts the loop.
func QueryOpenCodeKeys(ctx context.Context, apiBase string, keys []string, hostCallbackID string) []OpenCodeKeyResult {
	results := make([]OpenCodeKeyResult, 0, len(keys))
	for _, key := range keys {
		res, _ := queryOpenCodeKey(ctx, apiBase, key, hostCallbackID)
		results = append(results, res)
	}
	return results
}

// ParseAndFormatUsage parses upstream credits JSON into structured usage metrics.
// summary (optional) carries the billing-period usage totals used to derive the monthly window.
func ParseAndFormatUsage(raw []byte, summary *UpstreamUsageSummaryResponse, now time.Time) (*FormattedUsageResponse, error) {
	if len(raw) == 0 {
		return nil, errors.New("empty response body from upstream")
	}

	// First try to parse as UpstreamCreditsResponse
	var upstream UpstreamCreditsResponse
	if err := json.Unmarshal(raw, &upstream); err != nil {
		// Fallback: check if wrapped in { "data": { ... } }
		var wrapped struct {
			Data UpstreamCreditsResponse `json:"data"`
		}
		if errWrap := json.Unmarshal(raw, &wrapped); errWrap == nil && (len(wrapped.Data.Credits) > 0 || wrapped.Data.WindowLimits.FiveHour.Cap > 0) {
			upstream = wrapped.Data
		} else {
			return nil, fmt.Errorf("unmarshal upstream response: %w", err)
		}
	}

	if now.IsZero() {
		now = time.Now().UTC()
	}

	// Format credits
	creditsData := formatCredits(upstream.Credits)

	// Format window limits
	windowLimitsData := formatWindowLimits(upstream.WindowLimits, now)
	windowLimitsData.Monthly = formatMonthlyWindow(upstream.Credits, summary, now)

	// Inferred subscription plan
	planInfo := PlanFromWindowLimits(upstream.WindowLimits.FiveHour.Cap, upstream.WindowLimits.Weekly.Cap, upstream.WindowLimits.Limited)

	nowRFC := now.Format(time.RFC3339)
	data := FormattedUsageData{
		Plan:         planInfo,
		Credits:      creditsData,
		WindowLimits: windowLimitsData,
		UpdatedAt:    nowRFC,
	}

	return &FormattedUsageResponse{
		OK:           true,
		Plan:         planInfo,
		Data:         data,
		Credits:      creditsData,
		WindowLimits: windowLimitsData,
		UpdatedAt:    nowRFC,
	}, nil
}

// PlanFromWindowLimits infers the Command Code subscription plan based on window limit caps.
//
// Rules:
//   - windowLimits.limited == false -> Provider plan (pay-as-you-go)
//   - 5h cap=14 && weekly cap=35 -> GOAT plan
//   - 5h cap=16 && weekly cap=40 -> Pro plan
//   - 5h cap=90 && weekly cap=180 -> Max 20× plan
//   - 5h cap=45 && weekly cap=90 -> Max 10× plan
//   - 5h cap=3 && weekly cap=6 -> Go plan
//   - Otherwise -> Unknown
func PlanFromWindowLimits(fiveHourCap, weeklyCap float64, limited *bool) PlanInfo {
	if limited != nil && !*limited {
		return PlanInfo{
			Name: "Provider",
			Code: "provider",
		}
	}

	match := func(capVal, target float64) bool {
		return math.Abs(capVal-target) < 0.01
	}

	if match(fiveHourCap, 14) && match(weeklyCap, 35) {
		return PlanInfo{
			Name: "GOAT",
			Code: "goat",
		}
	}

	if match(fiveHourCap, 16) && match(weeklyCap, 40) {
		return PlanInfo{
			Name: "Pro",
			Code: "pro",
		}
	}

	if match(fiveHourCap, 90) && match(weeklyCap, 180) {
		return PlanInfo{
			Name: "Max 20×",
			Code: "max_20x",
		}
	}

	if match(fiveHourCap, 45) && match(weeklyCap, 90) {
		return PlanInfo{
			Name: "Max 10×",
			Code: "max_10x",
		}
	}

	if match(fiveHourCap, 3) && match(weeklyCap, 6) {
		return PlanInfo{
			Name: "Go",
			Code: "go",
		}
	}

	return PlanInfo{
		Name: "Unknown",
		Code: "unknown",
	}
}

func formatCredits(credits map[string]any) UsageCreditsData {
	data := UsageCreditsData{
		Details: credits,
	}
	if credits == nil {
		return data
	}

	data.MonthlyCredits = getFloatFromMap(credits, "monthlyCredits", "monthly_credits")
	data.OpensourceMonthlyCredits = getFloatFromMap(credits, "opensourceMonthlyCredits", "opensource_monthly_credits")
	data.TotalCredits = data.MonthlyCredits + data.OpensourceMonthlyCredits

	return data
}

func formatWindowLimits(upstream UpstreamWindowLimits, now time.Time) UsageWindowLimitsData {
	return UsageWindowLimitsData{
		FiveHour: formatSingleWindow(upstream.FiveHour, now),
		Weekly:   formatSingleWindow(upstream.Weekly, now),
	}
}

// formatMonthlyWindow derives the monthly (billing period) window from the
// billing/credits response (remaining monthlyCredits) and the
// /internal/usage/summary response (totalMonthlyCredits consumed this period).
// cap = consumed + remaining, used = consumed, remaining = monthlyCredits.
// Returns a zero window when the summary (consumed totals) is unavailable,
// because a monthly window cannot be derived from remaining credits alone.
func formatMonthlyWindow(credits map[string]any, summary *UpstreamUsageSummaryResponse, now time.Time) UsageWindowLimitData {
	out := UsageWindowLimitData{}
	if summary == nil || summary.TotalMonthlyCredits <= 0 {
		return out
	}

	remaining := getFloatFromMap(credits, "monthlyCredits", "monthly_credits")
	used := summary.TotalMonthlyCredits

	capTotal := used + remaining
	if capTotal > 0 {
		percentage := (used / capTotal) * 100.0
		if percentage > 100.0 {
			percentage = 100.0
		}
		out.Percentage = math.Round(percentage*100) / 100
	}

	out.Used = used
	out.Cap = capTotal
	out.Remaining = remaining
	if out.Remaining < 0 {
		out.Remaining = 0
	}
	out.ResetAt = "" // 账单周期重置时间上游未提供
	out.ResetInSeconds = 0
	return out
}

func formatSingleWindow(w UpstreamWindowLimit, now time.Time) UsageWindowLimitData {
	var remaining float64
	var percentage float64

	if w.Cap > 0 {
		remaining = w.Cap - w.Used
		if remaining < 0 {
			remaining = 0
		}
		percentage = (w.Used / w.Cap) * 100.0
		if percentage > 100.0 {
			percentage = 100.0
		}
		percentage = math.Round(percentage*100) / 100
	}

	var resetAtStr string
	var resetInSeconds int64
	if !w.ResetAt.IsZero() {
		resetAtStr = w.ResetAt.UTC().Format(time.RFC3339)
		diff := w.ResetAt.UTC().Sub(now)
		if diff > 0 {
			resetInSeconds = int64(diff.Seconds())
		} else {
			resetInSeconds = 0
		}
	}

	return UsageWindowLimitData{
		Used:           w.Used,
		Cap:            w.Cap,
		Remaining:      remaining,
		Percentage:     percentage,
		Exceeded:       w.Exceeded,
		ResetAt:        resetAtStr,
		ResetInSeconds: resetInSeconds,
	}
}

func getFloatFromMap(m map[string]any, keys ...string) float64 {
	for _, key := range keys {
		if val, exists := m[key]; exists && val != nil {
			switch v := val.(type) {
			case float64:
				return v
			case float32:
				return float64(v)
			case int:
				return float64(v)
			case int64:
				return float64(v)
			case json.Number:
				if f, err := v.Float64(); err == nil {
					return f
				}
			}
		}
	}
	return 0
}

// DecodeBase64OrRaw tries to decode base64, returning raw if not base64.
func DecodeBase64OrRaw(in []byte) []byte {
	decoded, err := base64.StdEncoding.DecodeString(string(in))
	if err == nil && len(decoded) > 0 {
		return decoded
	}
	return in
}

// ---------------------------------------------------------------------------
// v0.6.0: per-credential account queries (one Account per credential).
// ---------------------------------------------------------------------------

// FormatMoney renders a money float as a fixed 2-decimal string ("12.50").
// Money crossing the JSON boundary is a string so the page can format it
// without binary-float surprises.
func FormatMoney(v float64) string {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return "0.00"
	}
	return strconv.FormatFloat(math.Round(v*100)/100, 'f', 2, 64)
}

// LabelForKey returns the account card title: the configured label when set,
// else the masked key id.
func LabelForKey(label, keyID string) string {
	if l := strings.TrimSpace(label); l != "" {
		return l
	}
	return keyID
}

// QueryCommandCodeAccounts queries Command Code usage once per credential and
// returns one Account per credential, in input order.
//
// Per credential:
//   - cred.APIKey != ""  -> /alpha endpoints with `Authorization: Bearer <key>`
//     (long-lived Provider API key, v0.5.0 path);
//   - cred.APIKey == ""  -> legacy session-cookie /internal endpoints using
//     sessionToken (only possible for the single synthesized credential).
//
// Each account carries key_id (MaskAPIKey), label (cred.Label or key_id), plan,
// credits (money strings), the three windows (rolling_5h/weekly/monthly, money
// strings + percent), as_of and state. State mapping:
//   - Query+parse OK, any window exceeded -> StateExceeded
//   - else any window >= 80% -> StateWarning, else StateOnline
//   - 401/403 -> StateError with "…: check commandcode_api_key" (never echo the
//     upstream body), other non-200 -> StateError, transport/parse -> StateOffline.
//
// A single credential's failure must be isolated to its own Account. No field
// may aggregate across accounts.
func QueryCommandCodeAccounts(ctx context.Context, apiBase string, creds []Credential, sessionToken, hostCallbackID string, now time.Time) []Account {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	accounts := make([]Account, 0, len(creds))
	for _, cred := range creds {
		accounts = append(accounts, queryCommandCodeAccount(ctx, apiBase, cred, sessionToken, hostCallbackID, now))
	}
	return accounts
}

// queryCommandCodeAccount performs one credential's Command Code query. Every
// failure mode is recorded on the returned Account; nothing is ever returned as
// an error so the caller's loop can never be aborted by one credential.
func queryCommandCodeAccount(ctx context.Context, apiBase string, cred Credential, sessionToken, hostCallbackID string, now time.Time) Account {
	apiKey := strings.TrimSpace(cred.APIKey)
	useAlpha := apiKey != ""
	displayKey := apiKey
	if !useAlpha {
		displayKey = ExtractSessionToken(sessionToken)
	}
	keyID := MaskAPIKey(displayKey)
	acc := Account{
		KeyID: keyID,
		Label: LabelForKey(cred.Label, keyID),
		AsOf:  now.Format(time.RFC3339),
	}

	// Cookie path needs a session token; report the local configuration gap as
	// an error account instead of pretending the upstream was unreachable.
	if !useAlpha && displayKey == "" {
		acc.State = StateError
		acc.StatusCode = http.StatusBadRequest
		acc.Error = "missing session_token: please provide a valid Command Code session token"
		return acc
	}

	var raw []byte
	var statusCode int
	var errFetch error
	if useAlpha {
		raw, statusCode, errFetch = FetchCommandCodeCreditsAlphaRaw(ctx, apiBase, apiKey, hostCallbackID)
	} else {
		raw, statusCode, errFetch = FetchCreditsRaw(ctx, apiBase, sessionToken, hostCallbackID)
	}
	if errFetch != nil {
		acc.State = StateOffline
		acc.StatusCode = statusCode
		if acc.StatusCode == 0 || acc.StatusCode == http.StatusOK {
			acc.StatusCode = http.StatusBadGateway
		}
		acc.Error = "commandcode upstream request failed: " + errFetch.Error()
		return acc
	}

	if statusCode != http.StatusOK {
		acc.State = StateError
		acc.StatusCode = statusCode
		if statusCode == http.StatusUnauthorized || statusCode == http.StatusForbidden {
			// Never echo the upstream body: it may contain the key or account data.
			acc.Error = fmt.Sprintf("commandcode upstream returned %d: check commandcode_api_key", statusCode)
		} else {
			acc.Error = fmt.Sprintf("commandcode upstream returned %d", statusCode)
		}
		return acc
	}

	// Billing-period totals are best-effort: without them the monthly window
	// cannot be derived (formatMonthlyWindow semantics) and is omitted.
	summary := fetchCommandCodeSummary(ctx, apiBase, apiKey, sessionToken, hostCallbackID)

	usage, errParse := ParseAndFormatUsage(raw, summary, now)
	if errParse != nil {
		acc.State = StateOffline
		acc.StatusCode = http.StatusBadGateway
		acc.Error = "failed to parse upstream usage: " + errParse.Error()
		return acc
	}

	plan := usage.Plan
	windows := &Windows{
		Rolling5h: commandCodeWindow(usage.WindowLimits.FiveHour),
		Weekly:    commandCodeWindow(usage.WindowLimits.Weekly),
	}
	if monthly := usage.WindowLimits.Monthly; monthly.Cap > 0 || monthly.Used > 0 {
		windows.Monthly = commandCodeWindow(monthly)
	}

	acc.OK = true
	acc.StatusCode = http.StatusOK
	acc.Plan = &plan
	acc.Credits = &CreditsData{
		Monthly:    FormatMoney(usage.Credits.MonthlyCredits),
		Opensource: FormatMoney(usage.Credits.OpensourceMonthlyCredits),
		Available:  FormatMoney(usage.Credits.TotalCredits),
	}
	acc.Windows = windows
	acc.State = accountStateFromWindows(windows.Rolling5h, windows.Weekly, windows.Monthly)
	return acc
}

// fetchCommandCodeSummary fetches the billing-period usage totals once, trying
// the /alpha endpoint for a Provider API key and the /internal endpoint for the
// legacy session cookie. Any failure yields nil (monthly window omitted).
func fetchCommandCodeSummary(ctx context.Context, apiBase, apiKey, sessionToken, hostCallbackID string) *UpstreamUsageSummaryResponse {
	var raw []byte
	var statusCode int
	var errFetch error
	if strings.TrimSpace(apiKey) != "" {
		raw, statusCode, errFetch = FetchCommandCodeUsageSummaryAlphaRaw(ctx, apiBase, apiKey, hostCallbackID)
	} else {
		raw, statusCode, errFetch = FetchUsageSummaryRaw(ctx, apiBase, sessionToken, hostCallbackID)
	}
	if errFetch != nil || statusCode != http.StatusOK {
		return nil
	}
	var parsed UpstreamUsageSummaryResponse
	if err := json.Unmarshal(raw, &parsed); err != nil || parsed.TotalMonthlyCredits <= 0 {
		return nil
	}
	return &parsed
}

// commandCodeWindow converts a formatted Command Code window into the unified
// Window shape: money as decimal strings, percent numeric.
func commandCodeWindow(w UsageWindowLimitData) *Window {
	return &Window{
		Used:           FormatMoney(w.Used),
		Cap:            FormatMoney(w.Cap),
		Remaining:      FormatMoney(w.Remaining),
		Percent:        w.Percentage,
		Exceeded:       w.Exceeded,
		ResetAt:        w.ResetAt,
		ResetInSeconds: w.ResetInSeconds,
	}
}

// openCodeWindow converts a formatted OpenCode Go window into the unified
// Window shape. OpenCode reports percentages only, so no money field is set and
// they stay omitted from the JSON.
func openCodeWindow(w OpenCodeFormattedWindow) *Window {
	return &Window{
		Percent:        w.Percent,
		Exceeded:       w.Exceeded,
		Status:         w.Status,
		ResetAt:        w.ResetAt,
		ResetInSeconds: w.ResetInSeconds,
	}
}

// accountStateFromWindows derives the account state from its windows:
// any exceeded / 100% window -> exceeded; else any window >= 80% -> warning;
// else online. It deliberately returns a single per-account state and never
// aggregates across accounts.
func accountStateFromWindows(windows ...*Window) string {
	state := StateOnline
	for _, w := range windows {
		if w == nil {
			continue
		}
		if w.Exceeded || w.Percent >= 100 || w.Status == StateExceeded {
			return StateExceeded
		}
		if w.Percent >= 80 {
			state = StateWarning
		}
	}
	return state
}

// QueryOpenCodeAccounts queries OpenCode Go usage once per credential and
// returns one Account per credential, in input order.
//
// Per credential: GET {apiBase}/usage with `Authorization: Bearer <key>`,
// windows rolling_5h/weekly/monthly (percent + status + reset_at/in_seconds,
// no money fields). key_id = MaskAPIKey(key), label = cred.Label or key_id.
// State mapping: exceeded/percent>=100 -> StateExceeded, >=80 -> StateWarning,
// else StateOnline; 401 -> StateError ("…: check opencode_api_key" when 401,
// "upstream NNN" otherwise); transport/parse failure -> StateOffline.
// Failures are isolated per credential; no cross-account aggregation.
func QueryOpenCodeAccounts(ctx context.Context, apiBase string, creds []Credential, hostCallbackID string, now time.Time) []Account {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	accounts := make([]Account, 0, len(creds))
	for _, cred := range creds {
		accounts = append(accounts, queryOpenCodeAccount(ctx, apiBase, cred, hostCallbackID, now))
	}
	return accounts
}

// queryOpenCodeAccount performs one credential's OpenCode Go query.
func queryOpenCodeAccount(ctx context.Context, apiBase string, cred Credential, hostCallbackID string, now time.Time) Account {
	key := strings.TrimSpace(cred.APIKey)
	keyID := MaskAPIKey(key)
	acc := Account{
		KeyID: keyID,
		Label: LabelForKey(cred.Label, keyID),
		AsOf:  now.Format(time.RFC3339),
	}

	if key == "" {
		acc.State = StateError
		acc.StatusCode = http.StatusBadRequest
		acc.Error = "opencode_api_key is required. Configure opencode_api_keys in plugin config or pass it in the request"
		return acc
	}

	raw, statusCode, errFetch := FetchOpenCodeUsageRaw(ctx, apiBase, key, hostCallbackID)
	if errFetch != nil {
		acc.State = StateOffline
		acc.StatusCode = statusCode
		if acc.StatusCode == 0 || acc.StatusCode == http.StatusOK {
			acc.StatusCode = http.StatusBadGateway
		}
		acc.Error = "opencode upstream request failed: " + errFetch.Error()
		return acc
	}

	if statusCode != http.StatusOK {
		acc.State = StateError
		acc.StatusCode = statusCode
		if statusCode == http.StatusUnauthorized || statusCode == http.StatusForbidden {
			// Never echo the upstream body: it may contain the key.
			acc.Error = fmt.Sprintf("opencode upstream returned %d: check opencode_api_key", statusCode)
		} else {
			acc.Error = fmt.Sprintf("opencode upstream returned %d", statusCode)
		}
		return acc
	}

	usage, errParse := ParseOpenCodeUsage(raw, now)
	if errParse != nil {
		acc.State = StateOffline
		acc.StatusCode = http.StatusBadGateway
		acc.Error = "failed to parse opencode upstream usage: " + errParse.Error()
		return acc
	}

	windows := &Windows{
		Rolling5h: openCodeWindow(usage.Windows.Rolling),
		Weekly:    openCodeWindow(usage.Windows.Weekly),
		Monthly:   openCodeWindow(usage.Windows.Monthly),
	}

	acc.OK = true
	acc.StatusCode = http.StatusOK
	acc.Windows = windows
	acc.State = accountStateFromWindows(windows.Rolling5h, windows.Weekly, windows.Monthly)
	return acc
}
