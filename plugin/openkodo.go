package plugin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// DefaultOpenKodoAPIBase is the default OpenKodo upstream base URL.
const DefaultOpenKodoAPIBase = "https://api.openkodo.ai"

// FetchOpenKodoUsageRaw fetches raw OpenKodo usage data from
// {apiBase}/api/plugin/usage with Bearer auth, via host.http.do or the
// net/http fallback. An empty apiBase falls back to DefaultOpenKodoAPIBase;
// an empty key fails locally without any network request.
func FetchOpenKodoUsageRaw(ctx context.Context, apiBase, apiKey, hostCallbackID string) ([]byte, int, error) {
	apiKey = strings.TrimSpace(apiKey)
	if apiKey == "" {
		return nil, http.StatusBadRequest, errors.New("missing openkodo_api_key: configure openkodo_api_key in plugin config or pass it in the request")
	}

	apiBase = strings.TrimRight(strings.TrimSpace(apiBase), "/")
	if apiBase == "" {
		apiBase = DefaultOpenKodoAPIBase
	}
	url := apiBase + "/api/plugin/usage"

	headers := map[string][]string{
		"Authorization": {"Bearer " + apiKey},
		"Accept":        {"application/json"},
		"User-Agent":    {fmt.Sprintf("cliproxy-plugin-commandcode/%s", PluginVersion)},
	}
	return doUpstreamRequest(ctx, http.MethodGet, url, headers, hostCallbackID)
}

// ParseOpenKodoUsage parses OpenKodo usage JSON into plan, unified windows and
// OpenKodo-specific details. Missing fields are tolerated; only malformed JSON
// or a non-object payload is a parse error. Unknown fields (including email,
// credits_* and usage) are ignored and never exposed.
func ParseOpenKodoUsage(raw []byte, now time.Time) (*OpenKodoFormattedUsage, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, errors.New("empty response body from upstream")
	}
	if trimmed[0] != '{' {
		return nil, errors.New("unmarshal openkodo usage response: expected JSON object")
	}

	var upstream OpenKodoUsageResponse
	if err := json.Unmarshal(trimmed, &upstream); err != nil {
		return nil, fmt.Errorf("unmarshal openkodo usage response: %w", err)
	}

	if now.IsZero() {
		now = time.Now().UTC()
	}
	now = now.UTC()

	windows := &Windows{
		Rolling5h: formatOpenKodoWindow(upstream.Window5hUsedPct, upstream.Resets5hAt, now),
		Weekly:    formatOpenKodoWindow(upstream.Window7dUsedPct, upstream.Resets7dAt, now),
		Monthly:   formatOpenKodoWindow(upstream.PlanUsedPct, upstream.PeriodEnd, now),
	}

	details := OpenKodoDetails{
		Requests5h:      upstream.Requests5h,
		Requests7d:      upstream.Requests7d,
		RequestsLimit5h: upstream.RequestsLimit5h,
	}
	if upstream.ModelWindow != nil && !isEmptyOpenKodoModelWindow(*upstream.ModelWindow) {
		mw := *upstream.ModelWindow
		details.ModelWindow = &mw
	}
	if len(upstream.ModelWindows) > 0 {
		details.ModelWindows = append([]OpenKodoModelWindow(nil), upstream.ModelWindows...)
	}

	return &OpenKodoFormattedUsage{
		OK:       true,
		Provider: ProviderLabelOpenKodo,
		Plan: PlanInfo{
			Name: upstream.Plan,
			Code: upstream.PlanCode,
		},
		Windows:   windows,
		OpenKodo:  details,
		UpdatedAt: now.Format(time.RFC3339),
	}, nil
}

// formatOpenKodoWindow converts one raw OpenKodo percentage + reset time into
// the unified Window shape. Percentages clamp to [0, 100] like OpenCode;
// Exceeded is derived from the raw percentage being >= 100.
func formatOpenKodoWindow(rawPct float64, resetAt FlexibleTime, now time.Time) *Window {
	percent := clampOpenCodePercent(rawPct)
	out := &Window{
		Percent:  percent,
		Exceeded: rawPct >= 100,
	}
	if !resetAt.IsZero() {
		t := resetAt.UTC()
		out.ResetAt = t.Format(time.RFC3339)
		if diff := t.Sub(now); diff > 0 {
			out.ResetInSeconds = int64(diff.Seconds())
		}
	}
	return out
}

// isEmptyOpenKodoModelWindow reports whether an upstream model_window object
// carries no data at all (e.g. the upstream empty object {}).
func isEmptyOpenKodoModelWindow(w OpenKodoModelWindow) bool {
	return strings.TrimSpace(w.Model) == "" && w.Used == 0 && w.Limit == 0
}

// QueryOpenKodoAccounts queries OpenKodo usage once per credential and returns
// one Account per credential, in input order. Failures are isolated to the
// failing key. OpenKodo data is account-level, so multiple keys belonging to
// the same account each render their own independent card and are never merged
// or aggregated.
func QueryOpenKodoAccounts(ctx context.Context, apiBase string, creds []Credential, hostCallbackID string, now time.Time) []Account {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	now = now.UTC()
	accounts := make([]Account, 0, len(creds))
	for _, cred := range creds {
		accounts = append(accounts, queryOpenKodoAccount(ctx, apiBase, cred, hostCallbackID, now))
	}
	return accounts
}

// queryOpenKodoAccount performs one credential's OpenKodo usage query. Every
// failure is recorded on the returned Account so one bad key cannot abort the
// rest of the credential list.
func queryOpenKodoAccount(ctx context.Context, apiBase string, cred Credential, hostCallbackID string, now time.Time) Account {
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
		acc.Error = "openkodo_api_key is required. Configure openkodo_api_keys in plugin config or pass it in the request"
		return acc
	}

	raw, statusCode, errFetch := FetchOpenKodoUsageRaw(ctx, apiBase, key, hostCallbackID)
	if errFetch != nil {
		acc.State = StateOffline
		acc.StatusCode = statusCode
		if acc.StatusCode == 0 || acc.StatusCode == http.StatusOK {
			acc.StatusCode = http.StatusBadGateway
		}
		acc.Error = "openkodo upstream request failed: " + errFetch.Error()
		return acc
	}

	if statusCode != http.StatusOK {
		acc.State = StateError
		acc.StatusCode = statusCode
		if statusCode == http.StatusUnauthorized || statusCode == http.StatusForbidden {
			// Never echo the upstream body: it may contain the key or account data.
			acc.Error = fmt.Sprintf("openkodo upstream returned %d: check openkodo_api_key", statusCode)
		} else {
			acc.Error = fmt.Sprintf("openkodo upstream returned %d", statusCode)
		}
		return acc
	}

	usage, errParse := ParseOpenKodoUsage(raw, now)
	if errParse != nil {
		acc.State = StateOffline
		acc.StatusCode = http.StatusBadGateway
		// Never echo errParse: json/FlexibleTime errors can embed raw upstream
		// field values (e.g. a malicious timestamp string).
		acc.Error = "failed to parse openkodo upstream usage"
		return acc
	}

	plan := usage.Plan
	details := usage.OpenKodo
	acc.OK = true
	acc.StatusCode = http.StatusOK
	acc.Plan = &plan
	acc.Windows = usage.Windows
	acc.OpenKodo = &details
	acc.State = openKodoAccountState(acc.Windows, acc.OpenKodo)
	return acc
}

// openKodoAccountState derives the per-account state. Exceeded is triggered by
// any main window being exceeded / >= 100%, or by the account-level request
// guardrail (requests_5h >= requests_limit_5h when limit > 0), or by any model
// window guardrail (used >= limit when limit > 0). Warning is driven only by
// main windows reaching >= 80% (guardrails in the 80-99% range stay online).
func openKodoAccountState(windows *Windows, details *OpenKodoDetails) string {
	state := StateOnline
	if windows != nil {
		state = accountStateFromWindows(windows.Rolling5h, windows.Weekly, windows.Monthly)
		if state == StateExceeded {
			return StateExceeded
		}
	}
	if details != nil {
		if details.RequestsLimit5h > 0 && details.Requests5h >= details.RequestsLimit5h {
			return StateExceeded
		}
		if details.ModelWindow != nil && openKodoModelWindowExceeded(*details.ModelWindow) {
			return StateExceeded
		}
		for _, mw := range details.ModelWindows {
			if openKodoModelWindowExceeded(mw) {
				return StateExceeded
			}
		}
	}
	return state
}

func openKodoModelWindowExceeded(w OpenKodoModelWindow) bool {
	return w.Limit > 0 && w.Used >= w.Limit
}
