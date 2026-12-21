package plugin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"
)

func openKodoFixtureJSON(now time.Time) string {
	ts := func(d time.Duration) string { return now.Add(d).Format(time.RFC3339) }
	return fmt.Sprintf(`{
		"plan": "Pro",
		"plan_code": "pro",
		"plan_used_pct": 30,
		"window_5h_used_pct": 10,
		"window_7d_used_pct": 20,
		"resets_5h_at": %q,
		"resets_7d_at": %q,
		"period_end": %q,
		"requests_5h": 10,
		"requests_7d": 50,
		"requests_limit_5h": 1000,
		"model_window": {"model": "kodo-pro", "used": 5, "limit": 100},
		"model_windows": [
			{"model": "kodo-pro", "used": 5, "limit": 100},
			{"model": "kodo-mini", "used": 2, "limit": 200}
		]
	}`, ts(2*time.Hour), ts(48*time.Hour), ts(240*time.Hour))
}

func TestFetchOpenKodoUsageRaw_FallbackHTTP(t *testing.T) {
	mccRestoreGlobals(t)

	var requests int
	var sawMethod, sawPath, sawAuth, sawAccept, sawUA, sawCookie string
	var headerLeak bool
	const key = "ok-secret-key-1234"

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		sawMethod = r.Method
		sawPath = r.URL.Path
		sawAuth = r.Header.Get("Authorization")
		sawAccept = r.Header.Get("Accept")
		sawUA = r.Header.Get("User-Agent")
		sawCookie = r.Header.Get("Cookie")
		for name, values := range r.Header {
			if name == "Authorization" {
				continue
			}
			for _, value := range values {
				if strings.Contains(value, key) {
					headerLeak = true
				}
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(openKodoFixtureJSON(time.Now().UTC())))
	}))
	defer ts.Close()

	SetHostCaller(nil)
	SetDefaultHTTPClient(ts.Client())

	body, status, err := FetchOpenKodoUsageRaw(context.Background(), ts.URL+"/", key, "")
	if err != nil {
		t.Fatalf("FetchOpenKodoUsageRaw error: %v", err)
	}
	if status != http.StatusOK {
		t.Errorf("status = %d, want 200", status)
	}
	if len(body) == 0 {
		t.Fatal("expected non-empty body")
	}
	if requests != 1 {
		t.Errorf("requests = %d, want 1", requests)
	}
	if sawMethod != http.MethodGet {
		t.Errorf("method = %q, want GET", sawMethod)
	}
	if sawPath != "/api/plugin/usage" {
		t.Errorf("path = %q, want /api/plugin/usage (trailing slash trimmed)", sawPath)
	}
	if sawAuth != "Bearer "+key {
		t.Errorf("Authorization = %q, want Bearer key", sawAuth)
	}
	if sawAccept != "application/json" {
		t.Errorf("Accept = %q, want application/json", sawAccept)
	}
	if !strings.Contains(sawUA, "cliproxy-plugin-commandcode/"+PluginVersion) {
		t.Errorf("User-Agent = %q, want cliproxy-plugin-commandcode/%s", sawUA, PluginVersion)
	}
	if sawCookie != "" {
		t.Errorf("Cookie = %q, want empty", sawCookie)
	}
	if headerLeak {
		t.Error("raw API key leaked into a non-Authorization request header")
	}
}

func TestFetchOpenKodoUsageRaw_EmptyKeyNoNetwork(t *testing.T) {
	mccRestoreGlobals(t)

	hostCalls := 0
	SetHostCaller(func(method string, payload []byte) ([]byte, error) {
		hostCalls++
		return nil, errors.New("should not be called")
	})

	for _, key := range []string{"", "   "} {
		_, status, err := FetchOpenKodoUsageRaw(context.Background(), "https://api.openkodo.ai", key, "")
		if err == nil {
			t.Fatalf("key %q: expected local error", key)
		}
		if status != http.StatusBadRequest {
			t.Errorf("key %q: status = %d, want 400", key, status)
		}
		if strings.Contains(err.Error(), key) && strings.TrimSpace(key) != "" {
			t.Errorf("key %q: error leaked the key: %q", key, err.Error())
		}
	}
	if hostCalls != 0 {
		t.Errorf("hostCalls = %d, want 0 (empty key must not trigger a network request)", hostCalls)
	}
}

func TestFetchOpenKodoUsageRaw_HostCallerAndDefaultBase(t *testing.T) {
	mccRestoreGlobals(t)

	const key = "ok-host-key-5678"
	now := time.Date(2026, 9, 16, 12, 0, 0, 0, time.UTC)
	mockPayload := []byte(openKodoFixtureJSON(now))

	var sawMethod, sawURL, sawCallbackID, sawAuth string
	var hostCalls int
	SetHostCaller(func(method string, payload []byte) ([]byte, error) {
		hostCalls++
		if method != "host.http.do" {
			t.Errorf("method = %s, want host.http.do", method)
		}
		var req HostHTTPRequest
		if err := json.Unmarshal(payload, &req); err != nil {
			t.Fatalf("unmarshal HostHTTPRequest error: %v", err)
		}
		sawMethod, sawURL, sawCallbackID = req.Method, req.URL, req.HostCallbackID
		sawAuth = strings.Join(req.Headers["Authorization"], ",")
		hostResp := HostHTTPResponse{StatusCode: http.StatusOK, Body: mockPayload}
		respJSON, _ := json.Marshal(hostResp)
		return json.Marshal(Envelope{OK: true, Result: respJSON})
	})

	// Empty apiBase falls back to DefaultOpenKodoAPIBase without touching net/http.
	body, status, err := FetchOpenKodoUsageRaw(context.Background(), "", key, "cb-123")
	if err != nil {
		t.Fatalf("FetchOpenKodoUsageRaw with hostCaller error: %v", err)
	}
	if status != http.StatusOK {
		t.Errorf("status = %d, want 200", status)
	}
	if string(body) != string(mockPayload) {
		t.Errorf("body mismatch: got %s", body)
	}
	if hostCalls != 1 {
		t.Errorf("hostCalls = %d, want 1", hostCalls)
	}
	if sawMethod != http.MethodGet {
		t.Errorf("host request method = %q, want GET", sawMethod)
	}
	if sawURL != "https://api.openkodo.ai/api/plugin/usage" {
		t.Errorf("host request url = %q, want default base + /api/plugin/usage", sawURL)
	}
	if sawAuth != "Bearer "+key {
		t.Errorf("host request Authorization = %q, want Bearer key", sawAuth)
	}
	if sawCallbackID != "cb-123" {
		t.Errorf("host callback id = %q, want cb-123", sawCallbackID)
	}

	// The same host bridge backs QueryOpenKodoAccounts (callback id propagated).
	accounts := QueryOpenKodoAccounts(context.Background(), "", []Credential{{APIKey: key}}, "cb-query", now)
	if len(accounts) != 1 {
		t.Fatalf("len(accounts) = %d, want 1", len(accounts))
	}
	if !accounts[0].OK || accounts[0].State != StateOnline {
		t.Errorf("account = %+v, want successful online account", accounts[0])
	}
	if sawCallbackID != "cb-query" {
		t.Errorf("query callback id = %q, want cb-query", sawCallbackID)
	}
	if hostCalls != 2 {
		t.Errorf("hostCalls = %d, want 2", hostCalls)
	}
}

func TestParseOpenKodoUsage_Fixture(t *testing.T) {
	now := time.Date(2026, 9, 16, 12, 0, 0, 0, time.UTC)
	raw := []byte(`{
		"plan": "Pro",
		"plan_code": "pro",
		"plan_used_pct": 12.5,
		"window_5h_used_pct": 4.25,
		"window_7d_used_pct": 46.75,
		"resets_5h_at": "2026-09-16T14:00:00.500Z",
		"resets_7d_at": "2026-09-18T12:00:00Z",
		"period_end": "2026-09-26T12:00:00Z",
		"requests_5h": 7,
		"requests_7d": 42,
		"requests_limit_5h": 100,
		"model_window": {"model": "kodo-pro", "used": 9, "limit": 50},
		"model_windows": [
			{"model": "kodo-pro", "used": 9, "limit": 50},
			{"model": "kodo-mini", "used": 1, "limit": 100}
		],
		"email": "secret@example.com",
		"credits_total": 999,
		"credits_used": 123,
		"usage": {"requests": 1}
	}`)

	usage, err := ParseOpenKodoUsage(raw, now)
	if err != nil {
		t.Fatalf("ParseOpenKodoUsage error: %v", err)
	}
	if !usage.OK || usage.Provider != ProviderLabelOpenKodo {
		t.Errorf("header ok=%v provider=%q", usage.OK, usage.Provider)
	}
	if usage.UpdatedAt != now.Format(time.RFC3339) {
		t.Errorf("UpdatedAt = %q, want %q", usage.UpdatedAt, now.Format(time.RFC3339))
	}
	if usage.Plan.Name != "Pro" || usage.Plan.Code != "pro" {
		t.Errorf("Plan = %+v, want Pro/pro", usage.Plan)
	}
	if usage.Windows == nil || usage.Windows.Rolling5h == nil || usage.Windows.Weekly == nil || usage.Windows.Monthly == nil {
		t.Fatalf("Windows = %+v, want all three", usage.Windows)
	}

	rolling := usage.Windows.Rolling5h
	if rolling.Percent != 4.25 || rolling.Exceeded {
		t.Errorf("rolling_5h = %+v, want percent 4.25 not exceeded", rolling)
	}
	if rolling.ResetAt != "2026-09-16T14:00:00Z" {
		t.Errorf("rolling_5h reset_at = %q, want UTC RFC3339 without fraction", rolling.ResetAt)
	}
	if rolling.ResetInSeconds != 7200 {
		t.Errorf("rolling_5h reset_in_seconds = %d, want 7200", rolling.ResetInSeconds)
	}

	weekly := usage.Windows.Weekly
	if weekly.Percent != 46.75 || weekly.Exceeded {
		t.Errorf("weekly = %+v, want percent 46.75 not exceeded", weekly)
	}
	if weekly.ResetAt != "2026-09-18T12:00:00Z" || weekly.ResetInSeconds != 172800 {
		t.Errorf("weekly reset = %q/%d, want 172800s", weekly.ResetAt, weekly.ResetInSeconds)
	}

	monthly := usage.Windows.Monthly
	if monthly.Percent != 12.5 || monthly.Exceeded {
		t.Errorf("monthly = %+v, want percent 12.5 not exceeded", monthly)
	}
	if monthly.ResetAt != "2026-09-26T12:00:00Z" || monthly.ResetInSeconds != 864000 {
		t.Errorf("monthly reset = %q/%d, want 864000s", monthly.ResetAt, monthly.ResetInSeconds)
	}

	d := usage.OpenKodo
	if d.Requests5h != 7 || d.Requests7d != 42 || d.RequestsLimit5h != 100 {
		t.Errorf("details requests = %+v", d)
	}
	if d.ModelWindow == nil || *d.ModelWindow != (OpenKodoModelWindow{Model: "kodo-pro", Used: 9, Limit: 50}) {
		t.Errorf("details model_window = %+v", d.ModelWindow)
	}
	wantWindows := []OpenKodoModelWindow{
		{Model: "kodo-pro", Used: 9, Limit: 50},
		{Model: "kodo-mini", Used: 1, Limit: 100},
	}
	if len(d.ModelWindows) != len(wantWindows) {
		t.Fatalf("details model_windows = %+v, want %+v", d.ModelWindows, wantWindows)
	}
	for i := range wantWindows {
		if d.ModelWindows[i] != wantWindows[i] {
			t.Errorf("model_windows[%d] = %+v, want %+v", i, d.ModelWindows[i], wantWindows[i])
		}
	}

	serialized, err := json.Marshal(usage)
	if err != nil {
		t.Fatalf("marshal usage: %v", err)
	}
	for _, forbidden := range []string{"secret@example.com", "email", "credits_total", "credits_used", `"usage"`} {
		if strings.Contains(string(serialized), forbidden) {
			t.Errorf("serialized usage exposes ignored upstream field %q: %s", forbidden, serialized)
		}
	}
}

func TestParseOpenKodoUsage_Tolerances(t *testing.T) {
	now := time.Date(2026, 9, 16, 12, 0, 0, 0, time.UTC)

	t.Run("unix timestamp reset", func(t *testing.T) {
		reset := now.Add(90 * time.Minute)
		raw := []byte(fmt.Sprintf(`{"window_5h_used_pct":5,"resets_5h_at":%d}`, reset.Unix()))
		usage, err := ParseOpenKodoUsage(raw, now)
		if err != nil {
			t.Fatalf("ParseOpenKodoUsage error: %v", err)
		}
		w := usage.Windows.Rolling5h
		if w.ResetAt != reset.Format(time.RFC3339) || w.ResetInSeconds != 5400 {
			t.Errorf("rolling reset = %q/%d, want RFC3339/5400", w.ResetAt, w.ResetInSeconds)
		}
	})

	t.Run("missing fields tolerated", func(t *testing.T) {
		usage, err := ParseOpenKodoUsage([]byte(`{}`), now)
		if err != nil {
			t.Fatalf("ParseOpenKodoUsage error: %v", err)
		}
		if usage.Plan.Name != "" || usage.Plan.Code != "" {
			t.Errorf("Plan = %+v, want zero", usage.Plan)
		}
		for name, w := range map[string]*Window{
			"rolling_5h": usage.Windows.Rolling5h,
			"weekly":     usage.Windows.Weekly,
			"monthly":    usage.Windows.Monthly,
		} {
			if w == nil {
				t.Fatalf("%s window is nil", name)
			}
			if w.Percent != 0 || w.Exceeded || w.ResetAt != "" || w.ResetInSeconds != 0 {
				t.Errorf("%s = %+v, want zero window", name, w)
			}
		}
		if usage.OpenKodo.ModelWindow != nil || usage.OpenKodo.ModelWindows != nil {
			t.Errorf("openkodo details = %+v, want no model windows", usage.OpenKodo)
		}
	})

	t.Run("reset in the past clamps to zero seconds", func(t *testing.T) {
		raw := []byte(fmt.Sprintf(`{"plan_used_pct":5,"period_end":%q}`, now.Add(-time.Hour).Format(time.RFC3339)))
		usage, err := ParseOpenKodoUsage(raw, now)
		if err != nil {
			t.Fatalf("ParseOpenKodoUsage error: %v", err)
		}
		m := usage.Windows.Monthly
		if m.ResetAt != now.Add(-time.Hour).Format(time.RFC3339) {
			t.Errorf("reset_at = %q, want past timestamp kept", m.ResetAt)
		}
		if m.ResetInSeconds != 0 {
			t.Errorf("reset_in_seconds = %d, want 0", m.ResetInSeconds)
		}
	})

	t.Run("empty model_window object and empty model_windows array are omitted", func(t *testing.T) {
		raw := []byte(`{"window_5h_used_pct":5,"model_window":{},"model_windows":[]}`)
		usage, err := ParseOpenKodoUsage(raw, now)
		if err != nil {
			t.Fatalf("ParseOpenKodoUsage error: %v", err)
		}
		if usage.OpenKodo.ModelWindow != nil {
			t.Errorf("ModelWindow = %+v, want nil for empty object", usage.OpenKodo.ModelWindow)
		}
		if usage.OpenKodo.ModelWindows != nil {
			t.Errorf("ModelWindows = %+v, want nil for empty array", usage.OpenKodo.ModelWindows)
		}
		serialized, err := json.Marshal(usage.OpenKodo)
		if err != nil {
			t.Fatalf("marshal details: %v", err)
		}
		if strings.Contains(string(serialized), `"model_window"`) || strings.Contains(string(serialized), `"model_windows"`) {
			t.Errorf("empty model windows serialized: %s", serialized)
		}
	})

	t.Run("parse errors only for malformed or non-object JSON", func(t *testing.T) {
		for name, raw := range map[string][]byte{
			"empty":        nil,
			"invalid json": []byte(`not-json`),
			"array":        []byte(`[]`),
			"string":       []byte(`"ok"`),
			"null":         []byte(`null`),
			"number":       []byte(`123`),
		} {
			if _, err := ParseOpenKodoUsage(raw, now); err == nil {
				t.Errorf("%s: expected parse error", name)
			}
		}
	})
}

func TestQueryOpenKodoAccounts_ThresholdsAndGuardrails(t *testing.T) {
	mccRestoreGlobals(t)
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

	var body string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	}))
	defer ts.Close()
	SetHostCaller(nil)
	SetDefaultHTTPClient(ts.Client())

	query := func(t *testing.T, raw string) Account {
		t.Helper()
		body = raw
		accounts := QueryOpenKodoAccounts(context.Background(), ts.URL,
			[]Credential{{APIKey: "openkodo-threshold-key"}}, "", now)
		if len(accounts) != 1 {
			t.Fatalf("len(accounts) = %d, want 1", len(accounts))
		}
		return accounts[0]
	}

	t.Run("decimal percent thresholds", func(t *testing.T) {
		tests := []struct {
			name         string
			pct          string
			wantPercent  float64
			wantExceeded bool
			wantState    string
		}{
			{name: "79.9 online", pct: "79.9", wantPercent: 79.9, wantExceeded: false, wantState: StateOnline},
			{name: "80 warning", pct: "80", wantPercent: 80, wantExceeded: false, wantState: StateWarning},
			{name: "99.9 warning", pct: "99.9", wantPercent: 99.9, wantExceeded: false, wantState: StateWarning},
			{name: "100 exceeded", pct: "100", wantPercent: 100, wantExceeded: true, wantState: StateExceeded},
			{name: "above 100 clamped and exceeded", pct: "150.5", wantPercent: 100, wantExceeded: true, wantState: StateExceeded},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				acc := query(t, fmt.Sprintf(`{"window_5h_used_pct":%s}`, tt.pct))
				if !acc.OK || acc.Windows == nil || acc.Windows.Rolling5h == nil {
					t.Fatalf("account = %+v, want successful windows", acc)
				}
				w := acc.Windows.Rolling5h
				if w.Percent != tt.wantPercent {
					t.Errorf("percent = %v, want %v", w.Percent, tt.wantPercent)
				}
				if w.Exceeded != tt.wantExceeded {
					t.Errorf("exceeded = %v, want %v (raw pct %s)", w.Exceeded, tt.wantExceeded, tt.pct)
				}
				if acc.State != tt.wantState {
					t.Errorf("state = %q, want %q", acc.State, tt.wantState)
				}
			})
		}
	})

	t.Run("weekly and monthly thresholds", func(t *testing.T) {
		if acc := query(t, `{"window_7d_used_pct":80}`); acc.State != StateWarning {
			t.Errorf("weekly 80 state = %q, want warning", acc.State)
		}
		if acc := query(t, `{"plan_used_pct":100}`); acc.State != StateExceeded {
			t.Errorf("monthly 100 state = %q, want exceeded", acc.State)
		}
	})

	t.Run("request guardrail triggers exceeded at limit", func(t *testing.T) {
		cases := []struct {
			name string
			raw  string
			want string
		}{
			{name: "below limit online", raw: `{"requests_5h":99,"requests_limit_5h":100}`, want: StateOnline},
			{name: "at limit exceeded", raw: `{"requests_5h":100,"requests_limit_5h":100}`, want: StateExceeded},
			{name: "over limit exceeded", raw: `{"requests_5h":101,"requests_limit_5h":100}`, want: StateExceeded},
			{name: "80-99 percent guardrail stays online", raw: `{"requests_5h":90,"requests_limit_5h":100}`, want: StateOnline},
			{name: "zero limit is not a guardrail", raw: `{"requests_5h":999,"requests_limit_5h":0}`, want: StateOnline},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				if acc := query(t, tc.raw); acc.State != tc.want {
					t.Errorf("state = %q, want %q (data=%+v)", acc.State, tc.want, acc.OpenKodo)
				}
			})
		}
	})

	t.Run("model window guardrails", func(t *testing.T) {
		cases := []struct {
			name string
			raw  string
			want string
		}{
			{name: "model_window below limit online", raw: `{"model_window":{"model":"m","used":9,"limit":10}}`, want: StateOnline},
			{name: "model_window at limit exceeded", raw: `{"model_window":{"model":"m","used":10,"limit":10}}`, want: StateExceeded},
			{name: "model_window over limit exceeded", raw: `{"model_window":{"model":"m","used":11,"limit":10}}`, want: StateExceeded},
			{name: "model_window zero limit ignored", raw: `{"model_window":{"model":"m","used":99,"limit":0}}`, want: StateOnline},
			{name: "model_windows below limits online", raw: `{"model_windows":[{"model":"a","used":1,"limit":2},{"model":"b","used":4,"limit":5}]}`, want: StateOnline},
			{name: "model_windows one at limit exceeded", raw: `{"model_windows":[{"model":"a","used":1,"limit":2},{"model":"b","used":5,"limit":5}]}`, want: StateExceeded},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				if acc := query(t, tc.raw); acc.State != tc.want {
					t.Errorf("state = %q, want %q (details=%+v)", acc.State, tc.want, acc.OpenKodo)
				}
			})
		}
	})
}

func TestQueryOpenKodoAccounts_ErrorMappingAndRedaction(t *testing.T) {
	mccRestoreGlobals(t)
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		key := strings.TrimPrefix(auth, "Bearer ")
		switch key {
		case "ok-bad-401":
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"invalid key ` + key + ` LEAKY_BODY secret-marker"}`))
		case "ok-bad-403":
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`forbidden ` + key + ` LEAKY_BODY secret-marker`))
		case "ok-429":
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`rate limited ` + key + ` LEAKY_BODY secret-marker`))
		case "ok-500":
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`boom ` + key + ` LEAKY_BODY secret-marker`))
		case "ok-404":
			w.Header().Set("Content-Type", "text/html")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`<html>LEAKY_BODY ` + key + ` secret-marker</html>`))
		case "ok-invalid-json":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`not json LEAKY_BODY ` + key + ` secret-marker`))
		case "ok-array-json":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`[{"LEAKY_BODY":"` + key + ` secret-marker"}]`))
		case "ok-bad-timestamp":
			// Valid JSON object, but FlexibleTime rejects the timestamp string.
			// The raw value must never reach Account.Error or the response body.
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"resets_5h_at":"TOP_SECRET_BODY_VALUE"}`))
		default:
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(openKodoFixtureJSON(now)))
		}
	}))
	defer ts.Close()
	SetHostCaller(nil)
	SetDefaultHTTPClient(ts.Client())

	tests := []struct {
		name       string
		key        string
		wantOK     bool
		wantState  string
		wantStatus int
		wantError  string
	}{
		{
			name: "401 hints at config field", key: "ok-bad-401",
			wantState: StateError, wantStatus: http.StatusUnauthorized,
			wantError: "openkodo upstream returned 401: check openkodo_api_key",
		},
		{
			name: "403 hints at config field", key: "ok-bad-403",
			wantState: StateError, wantStatus: http.StatusForbidden,
			wantError: "openkodo upstream returned 403: check openkodo_api_key",
		},
		{
			name: "429 is a plain upstream error", key: "ok-429",
			wantState: StateError, wantStatus: http.StatusTooManyRequests,
			wantError: "openkodo upstream returned 429",
		},
		{
			name: "500 is a plain upstream error", key: "ok-500",
			wantState: StateError, wantStatus: http.StatusInternalServerError,
			wantError: "openkodo upstream returned 500",
		},
		{
			name: "404 HTML body is not echoed", key: "ok-404",
			wantState: StateError, wantStatus: http.StatusNotFound,
			wantError: "openkodo upstream returned 404",
		},
		{
			name: "invalid JSON is an offline parse error", key: "ok-invalid-json",
			wantState: StateOffline, wantStatus: http.StatusBadGateway,
			wantError: "failed to parse openkodo upstream usage",
		},
		{
			name: "non-object JSON is an offline parse error", key: "ok-array-json",
			wantState: StateOffline, wantStatus: http.StatusBadGateway,
			wantError: "failed to parse openkodo upstream usage",
		},
		{
			// Regression: a malformed timestamp used to leak the raw upstream
			// value through FlexibleTime's error message.
			name: "malformed timestamp never leaks the raw value", key: "ok-bad-timestamp",
			wantState: StateOffline, wantStatus: http.StatusBadGateway,
			wantError: "failed to parse openkodo upstream usage",
		},
		{
			name: "success", key: "ok-good",
			wantOK: true, wantState: StateOnline, wantStatus: http.StatusOK,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			accounts := QueryOpenKodoAccounts(context.Background(), ts.URL,
				[]Credential{{APIKey: tt.key}}, "", now)
			if len(accounts) != 1 {
				t.Fatalf("len(accounts) = %d, want 1", len(accounts))
			}
			acc := accounts[0]
			if acc.OK != tt.wantOK {
				t.Errorf("OK = %v, want %v", acc.OK, tt.wantOK)
			}
			if acc.State != tt.wantState {
				t.Errorf("State = %q, want %q", acc.State, tt.wantState)
			}
			if acc.StatusCode != tt.wantStatus {
				t.Errorf("StatusCode = %d, want %d", acc.StatusCode, tt.wantStatus)
			}
			if acc.Error != tt.wantError {
				t.Errorf("Error = %q, want %q", acc.Error, tt.wantError)
			}
			if !tt.wantOK {
				if acc.Plan != nil || acc.Windows != nil || acc.OpenKodo != nil {
					t.Errorf("failed account carries data fields: %+v", acc)
				}
				if tt.name == "429 is a plain upstream error" && acc.State == StateExceeded {
					t.Error("429 must not be marked exceeded")
				}
			}
			raw, err := json.Marshal(accounts)
			if err != nil {
				t.Fatalf("marshal accounts: %v", err)
			}
			for _, leak := range []string{tt.key, "LEAKY_BODY", "secret-marker", "TOP_SECRET_BODY_VALUE"} {
				if strings.Contains(acc.Error, leak) {
					t.Errorf("Account.Error leaks %q: %q", leak, acc.Error)
				}
				if strings.Contains(string(raw), leak) {
					t.Errorf("serialized accounts leak %q: %s", leak, raw)
				}
			}
		})
	}
}

type openKodoErrorDoer struct{}

func (openKodoErrorDoer) Do(*http.Request) (*http.Response, error) {
	return nil, errors.New("simulated transport failure")
}

func TestQueryOpenKodoAccounts_TransportAndTimeout(t *testing.T) {
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

	t.Run("transport failure is offline 502", func(t *testing.T) {
		mccRestoreGlobals(t)
		SetDefaultHTTPClient(openKodoErrorDoer{})
		accounts := QueryOpenKodoAccounts(context.Background(), "https://openkodo.invalid",
			[]Credential{{APIKey: "ok-transport-key"}}, "", now)
		if len(accounts) != 1 {
			t.Fatalf("len(accounts) = %d, want 1", len(accounts))
		}
		acc := accounts[0]
		if acc.OK || acc.State != StateOffline || acc.StatusCode != http.StatusBadGateway {
			t.Errorf("account = %+v, want OK=false state=offline status=502", acc)
		}
		if !strings.HasPrefix(acc.Error, "openkodo upstream request failed:") {
			t.Errorf("Error = %q, want upstream request failed prefix", acc.Error)
		}
		if strings.Contains(acc.Error, "ok-transport-key") {
			t.Error("transport error leaked the raw key")
		}
	})

	t.Run("timeout is offline 502", func(t *testing.T) {
		mccRestoreGlobals(t)
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			<-r.Context().Done()
		}))
		defer ts.Close()
		SetHostCaller(nil)
		SetDefaultHTTPClient(ts.Client())

		ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
		defer cancel()
		accounts := QueryOpenKodoAccounts(ctx, ts.URL,
			[]Credential{{APIKey: "ok-timeout-key"}}, "", now)
		if len(accounts) != 1 {
			t.Fatalf("len(accounts) = %d, want 1", len(accounts))
		}
		acc := accounts[0]
		if acc.OK || acc.State != StateOffline || acc.StatusCode != http.StatusBadGateway {
			t.Errorf("account = %+v, want OK=false state=offline status=502", acc)
		}
		if !strings.HasPrefix(acc.Error, "openkodo upstream request failed:") {
			t.Errorf("Error = %q, want upstream request failed prefix", acc.Error)
		}
	})
}

func TestQueryOpenKodoAccounts_EmptyKey(t *testing.T) {
	mccRestoreGlobals(t)

	hostCalls := 0
	SetHostCaller(func(method string, payload []byte) ([]byte, error) {
		hostCalls++
		return nil, errors.New("should not be called")
	})

	for _, cred := range []Credential{{}, {APIKey: "   "}} {
		accounts := QueryOpenKodoAccounts(context.Background(), "https://api.openkodo.ai",
			[]Credential{cred}, "", time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC))
		if len(accounts) != 1 {
			t.Fatalf("len(accounts) = %d, want 1", len(accounts))
		}
		acc := accounts[0]
		if acc.OK || acc.State != StateError || acc.StatusCode != http.StatusBadRequest {
			t.Errorf("account = %+v, want OK=false state=error status=400", acc)
		}
		want := "openkodo_api_key is required. Configure openkodo_api_keys in plugin config or pass it in the request"
		if acc.Error != want {
			t.Errorf("Error = %q, want %q", acc.Error, want)
		}
		if acc.Windows != nil || acc.Plan != nil || acc.OpenKodo != nil {
			t.Errorf("empty-key account carries data: %+v", acc)
		}
	}
	if hostCalls != 0 {
		t.Errorf("hostCalls = %d, want 0", hostCalls)
	}
}

func TestQueryOpenKodoAccounts_MultiKeyIsolationAndOrder(t *testing.T) {
	mccRestoreGlobals(t)
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	fixture := openKodoFixtureJSON(now)

	var seenAuth []string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		seenAuth = append(seenAuth, auth)
		switch auth {
		case "Bearer openkodo-good-AAAA":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(fixture))
		case "Bearer openkodo-good-DDDD":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(fixture))
		case "Bearer openkodo-bad-BBBB":
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"invalid key openkodo-bad-BBBB LEAKY_BODY secret-marker"}`))
		default:
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`boom LEAKY_BODY secret-marker`))
		}
	}))
	defer ts.Close()
	SetHostCaller(nil)
	SetDefaultHTTPClient(ts.Client())

	creds := []Credential{
		{APIKey: "openkodo-good-AAAA", Label: "主号"},
		{APIKey: "openkodo-bad-BBBB"},
		{APIKey: "openkodo-boom-CCCC"},
		{APIKey: "openkodo-good-DDDD"},
	}
	accounts := QueryOpenKodoAccounts(context.Background(), ts.URL, creds, "", now)
	if len(accounts) != 4 {
		t.Fatalf("len(accounts) = %d, want 4", len(accounts))
	}

	wantOrder := strings.Join([]string{
		"Bearer openkodo-good-AAAA",
		"Bearer openkodo-bad-BBBB",
		"Bearer openkodo-boom-CCCC",
		"Bearer openkodo-good-DDDD",
	}, ",")
	if got := strings.Join(seenAuth, ","); got != wantOrder {
		t.Errorf("credential query order = %q, want %q", got, wantOrder)
	}

	for _, i := range []int{0, 3} {
		acc := accounts[i]
		if !acc.OK || acc.State != StateOnline {
			t.Errorf("accounts[%d] = %+v, want successful online", i, acc)
		}
		if acc.KeyID != MaskAPIKey(creds[i].APIKey) {
			t.Errorf("accounts[%d].KeyID = %q, want %q", i, acc.KeyID, MaskAPIKey(creds[i].APIKey))
		}
		if i == 0 && acc.Label != "主号" {
			t.Errorf("accounts[0].Label = %q, want configured label", acc.Label)
		}
		if i == 3 && acc.Label != MaskAPIKey(creds[3].APIKey) {
			t.Errorf("accounts[3].Label = %q, want masked-key fallback", acc.Label)
		}
		if acc.Plan == nil || acc.OpenKodo == nil || acc.Windows == nil {
			t.Errorf("accounts[%d] missing data: %+v", i, acc)
		}
	}

	if bad := accounts[1]; bad.OK || bad.State != StateError || bad.StatusCode != http.StatusUnauthorized {
		t.Errorf("accounts[1] = %+v, want isolated 401 error", bad)
	} else if bad.Error != "openkodo upstream returned 401: check openkodo_api_key" {
		t.Errorf("accounts[1].Error = %q", bad.Error)
	}
	if boom := accounts[2]; boom.OK || boom.State != StateError || boom.StatusCode != http.StatusInternalServerError {
		t.Errorf("accounts[2] = %+v, want isolated 500 error", boom)
	} else if boom.Error != "openkodo upstream returned 500" {
		t.Errorf("accounts[2].Error = %q", boom.Error)
	}

	// Two good keys returned identical account-level payloads yet stay two
	// independent cards; nothing is merged, and no aggregate key may appear.
	raw, err := json.Marshal(accounts)
	if err != nil {
		t.Fatalf("marshal accounts: %v", err)
	}
	for _, leak := range []string{
		"openkodo-good-AAAA", "openkodo-bad-BBBB", "openkodo-boom-CCCC", "openkodo-good-DDDD",
		"LEAKY_BODY", "secret-marker",
	} {
		if strings.Contains(string(raw), leak) {
			t.Errorf("serialized accounts leak %q: %s", leak, raw)
		}
	}
	if re := regexp.MustCompile(`"(total|subtotal|overall|worst|sum)"`); re.Match(raw) {
		t.Errorf("serialized accounts contain an aggregate key: %s", raw)
	}
}
