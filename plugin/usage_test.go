package plugin

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestFlexibleTime(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		wantYear int
	}{
		{
			name:     "unix seconds",
			input:    `{"resetAt": 1741123456}`,
			wantYear: 2025,
		},
		{
			name:     "unix milliseconds",
			input:    `{"resetAt": 1741123456000}`,
			wantYear: 2025,
		},
		{
			name:     "RFC3339 string",
			input:    `{"resetAt": "2025-06-15T12:00:00Z"}`,
			wantYear: 2025,
		},
		{
			name:     "null",
			input:    `{"resetAt": null}`,
			wantYear: 1, // Zero time year
		},
		{
			name:     "empty string",
			input:    `{"resetAt": ""}`,
			wantYear: 1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var res struct {
				ResetAt FlexibleTime `json:"resetAt"`
			}
			if err := json.Unmarshal([]byte(tt.input), &res); err != nil {
				t.Fatalf("Unmarshal error: %v", err)
			}
			if res.ResetAt.Year() != tt.wantYear {
				t.Errorf("Year = %d, want %d", res.ResetAt.Year(), tt.wantYear)
			}
		})
	}
}

func TestParseAndFormatUsage(t *testing.T) {
	raw := []byte(`{
		"credits": {
			"monthlyCredits": 1000.0,
			"opensourceMonthlyCredits": 500.0,
			"extraBonus": 50.0
		},
		"windowLimits": {
			"fiveHour": {
				"used": 25.0,
				"cap": 100.0,
				"exceeded": false,
				"resetAt": 1741123456
			},
			"weekly": {
				"used": 200.0,
				"cap": 1000.0,
				"exceeded": false,
				"resetAt": "2025-03-10T12:00:00Z"
			}
		}
	}`)

	now := time.Date(2025, 3, 4, 12, 0, 0, 0, time.UTC)

	t.Run("without summary monthly defaults empty", func(t *testing.T) {
		usage, err := ParseAndFormatUsage(raw, nil, now)
		if err != nil {
			t.Fatalf("ParseAndFormatUsage error: %v", err)
		}
		if !usage.OK {
			t.Fatal("expected OK=true")
		}
		if usage.WindowLimits.Monthly.Used != 0 || usage.WindowLimits.Monthly.Cap != 0 {
			t.Errorf("expected empty monthly without summary, got %+v", usage.WindowLimits.Monthly)
		}
	})

	t.Run("monthly window derived from summary + remaining credits", func(t *testing.T) {
		summary := &UpstreamUsageSummaryResponse{TotalMonthlyCredits: 30.0}
		// monthlyCredits in raw = 1000 remaining, so cap = 1030
		usage, err := ParseAndFormatUsage(raw, summary, now)
		if err != nil {
			t.Fatalf("ParseAndFormatUsage error: %v", err)
		}
		m := usage.WindowLimits.Monthly
		if m.Used != 30.0 {
			t.Errorf("monthly used = %v, want 30", m.Used)
		}
		if m.Cap != 1030.0 {
			t.Errorf("monthly cap = %v, want 1030", m.Cap)
		}
		if m.Remaining != 1000.0 {
			t.Errorf("monthly remaining = %v, want 1000", m.Remaining)
		}
		wantPct := math.Round((30.0/1030.0)*10000) / 100
		if m.Percentage != wantPct {
			t.Errorf("monthly percentage = %v, want %v", m.Percentage, wantPct)
		}
	})

	usage, err := ParseAndFormatUsage(raw, nil, now)
	if err != nil {
		t.Fatalf("ParseAndFormatUsage error: %v", err)
	}

	if !usage.OK {
		t.Fatal("expected OK=true")
	}

	// Verify credits
	if usage.Credits.MonthlyCredits != 1000.0 {
		t.Errorf("MonthlyCredits = %v, want 1000", usage.Credits.MonthlyCredits)
	}
	if usage.Credits.OpensourceMonthlyCredits != 500.0 {
		t.Errorf("OpensourceMonthlyCredits = %v, want 500", usage.Credits.OpensourceMonthlyCredits)
	}
	if usage.Credits.TotalCredits != 1500.0 {
		t.Errorf("TotalCredits = %v, want 1500", usage.Credits.TotalCredits)
	}

	// Verify 5-hour window
	fiveHour := usage.WindowLimits.FiveHour
	if fiveHour.Used != 25.0 {
		t.Errorf("FiveHour Used = %v, want 25", fiveHour.Used)
	}
	if fiveHour.Cap != 100.0 {
		t.Errorf("FiveHour Cap = %v, want 100", fiveHour.Cap)
	}
	if fiveHour.Remaining != 75.0 {
		t.Errorf("FiveHour Remaining = %v, want 75", fiveHour.Remaining)
	}
	if fiveHour.Percentage != 25.0 {
		t.Errorf("FiveHour Percentage = %v, want 25", fiveHour.Percentage)
	}
	if fiveHour.Exceeded {
		t.Errorf("FiveHour Exceeded = true, want false")
	}

	// Verify weekly window
	weekly := usage.WindowLimits.Weekly
	if weekly.Used != 200.0 {
		t.Errorf("Weekly Used = %v, want 200", weekly.Used)
	}
	if weekly.Cap != 1000.0 {
		t.Errorf("Weekly Cap = %v, want 1000", weekly.Cap)
	}
	if weekly.Remaining != 800.0 {
		t.Errorf("Weekly Remaining = %v, want 800", weekly.Remaining)
	}
	if weekly.Percentage != 20.0 {
		t.Errorf("Weekly Percentage = %v, want 20", weekly.Percentage)
	}
	if weekly.ResetAt != "2025-03-10T12:00:00Z" {
		t.Errorf("Weekly ResetAt = %v, want 2025-03-10T12:00:00Z", weekly.ResetAt)
	}

	// Verify inferred plan (cap 25 / 100 is unknown)
	if usage.Plan.Name != "Unknown" || usage.Plan.Code != "unknown" {
		t.Errorf("Plan = %+v, want Unknown", usage.Plan)
	}

	// Verify plan inference for GOAT
	rawGOAT := []byte(`{
		"credits": {"monthlyCredits": 100},
		"windowLimits": {
			"fiveHour": {"used": 2, "cap": 14},
			"weekly": {"used": 10, "cap": 35}
		}
	}`)
	usageGOAT, errGOAT := ParseAndFormatUsage(rawGOAT, nil, now)
	if errGOAT != nil {
		t.Fatalf("ParseAndFormatUsage GOAT error: %v", errGOAT)
	}
	if usageGOAT.Plan.Name != "GOAT" || usageGOAT.Plan.Code != "goat" {
		t.Errorf("GOAT Plan = %+v, want name=GOAT code=goat", usageGOAT.Plan)
	}
}

func TestFetchCreditsRaw_FallbackHTTP(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/internal/billing/credits" {
			t.Errorf("unexpected path: %s", r.URL.Path)
			http.NotFound(w, r)
			return
		}

		cookie := r.Header.Get("Cookie")
		expectedCookie := "__Secure-commandcode_prod_.session_token=test-session-123"
		if cookie != expectedCookie {
			t.Errorf("Cookie = %q, want %q", cookie, expectedCookie)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"credits":{"monthlyCredits":100},"windowLimits":{"fiveHour":{"used":1,"cap":10}}}`))
	}))
	defer ts.Close()

	// Ensure hostCaller is nil for fallback test
	SetHostCaller(nil)
	SetDefaultHTTPClient(ts.Client())

	body, status, err := FetchCreditsRaw(context.Background(), ts.URL, "test-session-123", "")
	if err != nil {
		t.Fatalf("FetchCreditsRaw error: %v", err)
	}
	if status != http.StatusOK {
		t.Errorf("status = %d, want 200", status)
	}
	if len(body) == 0 {
		t.Fatal("expected non-empty body")
	}

	usage, errParse := ParseAndFormatUsage(body, nil, time.Time{})
	if errParse != nil {
		t.Fatalf("ParseAndFormatUsage error: %v", errParse)
	}
	if usage.Credits.MonthlyCredits != 100 {
		t.Errorf("MonthlyCredits = %v, want 100", usage.Credits.MonthlyCredits)
	}
}

func TestFetchCreditsRaw_MissingToken(t *testing.T) {
	_, status, err := FetchCreditsRaw(context.Background(), "", "", "")
	if err == nil {
		t.Fatal("expected error for missing token")
	}
	if status != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", status)
	}
}

func TestFetchCreditsRaw_HostCaller(t *testing.T) {
	mockResponsePayload := []byte(`{"credits":{"monthlyCredits":500},"windowLimits":{"fiveHour":{"used":5,"cap":50}}}`)

	SetHostCaller(func(method string, payload []byte) ([]byte, error) {
		if method != "host.http.do" {
			t.Errorf("method = %s, want host.http.do", method)
		}
		hostResp := HostHTTPResponse{
			StatusCode: http.StatusOK,
			Body:       mockResponsePayload,
		}
		respJSON, _ := json.Marshal(hostResp)
		return json.Marshal(Envelope{OK: true, Result: respJSON})
	})
	defer SetHostCaller(nil)

	body, status, err := FetchCreditsRaw(context.Background(), "https://api.commandcode.ai", "mock-token", "cb-123")
	if err != nil {
		t.Fatalf("FetchCreditsRaw with hostCaller error: %v", err)
	}
	if status != http.StatusOK {
		t.Errorf("status = %d, want 200", status)
	}
	if string(body) != string(mockResponsePayload) {
		t.Errorf("body = %s, want %s", string(body), string(mockResponsePayload))
	}
}

func TestPlanFromWindowLimits(t *testing.T) {
	trueVal := true
	falseVal := false

	tests := []struct {
		name        string
		fiveHourCap float64
		weeklyCap   float64
		limited     *bool
		wantName    string
		wantCode    string
	}{
		{
			name:        "GOAT plan",
			fiveHourCap: 14,
			weeklyCap:   35,
			limited:     &trueVal,
			wantName:    "GOAT",
			wantCode:    "goat",
		},
		{
			name:        "Pro plan",
			fiveHourCap: 16,
			weeklyCap:   40,
			limited:     nil,
			wantName:    "Pro",
			wantCode:    "pro",
		},
		{
			name:        "Max 20x plan",
			fiveHourCap: 90,
			weeklyCap:   180,
			limited:     &trueVal,
			wantName:    "Max 20×",
			wantCode:    "max_20x",
		},
		{
			name:        "Max 10x plan",
			fiveHourCap: 45,
			weeklyCap:   90,
			limited:     nil,
			wantName:    "Max 10×",
			wantCode:    "max_10x",
		},
		{
			name:        "Go plan",
			fiveHourCap: 3,
			weeklyCap:   6,
			limited:     nil,
			wantName:    "Go",
			wantCode:    "go",
		},
		{
			name:        "Provider pay-as-you-go plan",
			fiveHourCap: 0,
			weeklyCap:   0,
			limited:     &falseVal,
			wantName:    "Provider",
			wantCode:    "provider",
		},
		{
			name:        "Provider plan with caps set but limited=false",
			fiveHourCap: 14,
			weeklyCap:   35,
			limited:     &falseVal,
			wantName:    "Provider",
			wantCode:    "provider",
		},
		{
			name:        "Float tolerance test",
			fiveHourCap: 13.999,
			weeklyCap:   35.001,
			limited:     nil,
			wantName:    "GOAT",
			wantCode:    "goat",
		},
		{
			name:        "Unknown caps",
			fiveHourCap: 10,
			weeklyCap:   20,
			limited:     nil,
			wantName:    "Unknown",
			wantCode:    "unknown",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := PlanFromWindowLimits(tt.fiveHourCap, tt.weeklyCap, tt.limited)
			if got.Name != tt.wantName || got.Code != tt.wantCode {
				t.Errorf("PlanFromWindowLimits(%v, %v, %v) = %+v, want name=%q code=%q",
					tt.fiveHourCap, tt.weeklyCap, tt.limited, got, tt.wantName, tt.wantCode)
			}
		})
	}
}

func TestParseOpenCodeUsage(t *testing.T) {
	now := time.Date(2026, 9, 16, 12, 0, 0, 0, time.UTC)

	t.Run("normal payload from real upstream shape", func(t *testing.T) {
		raw := []byte(`{"usage":{
			"rolling": {"status":"ok","percent":4, "resetsAt":"2026-09-17T06:58:53.171Z"},
			"weekly":  {"status":"ok","percent":46,"resetsAt":"2026-09-21T00:00:00.000Z"},
			"monthly": {"status":"ok","percent":23,"resetsAt":"2026-10-14T09:13:49.000Z"}
		}}`)

		usage, err := ParseOpenCodeUsage(raw, now)
		if err != nil {
			t.Fatalf("ParseOpenCodeUsage error: %v", err)
		}
		if !usage.OK || usage.Provider != "opencode_go" {
			t.Fatalf("unexpected header: ok=%v provider=%q", usage.OK, usage.Provider)
		}
		if usage.UpdatedAt != "2026-09-16T12:00:00Z" {
			t.Errorf("UpdatedAt = %q", usage.UpdatedAt)
		}

		rolling := usage.Windows.Rolling
		if rolling.Percent != 4 || rolling.Status != "ok" || rolling.Exceeded {
			t.Errorf("rolling = %+v", rolling)
		}
		if rolling.ResetAt != "2026-09-17T06:58:53Z" {
			t.Errorf("rolling reset_at = %q", rolling.ResetAt)
		}
		if rolling.ResetInSeconds != 68333 {
			t.Errorf("rolling reset_in_seconds = %d, want 68333", rolling.ResetInSeconds)
		}

		weekly := usage.Windows.Weekly
		if weekly.Percent != 46 {
			t.Errorf("weekly percent = %v, want 46", weekly.Percent)
		}
		if weekly.ResetAt != "2026-09-21T00:00:00Z" {
			t.Errorf("weekly reset_at = %q, want 2026-09-21T00:00:00Z (.000Z tolerated)", weekly.ResetAt)
		}

		monthly := usage.Windows.Monthly
		if monthly.Percent != 23 {
			t.Errorf("monthly percent = %v, want 23", monthly.Percent)
		}
	})

	t.Run("float percent", func(t *testing.T) {
		raw := []byte(`{"usage":{"rolling":{"status":"ok","percent":12.345,"resetsAt":"2026-09-17T06:58:53Z"}}}`)
		usage, err := ParseOpenCodeUsage(raw, now)
		if err != nil {
			t.Fatalf("ParseOpenCodeUsage error: %v", err)
		}
		if got := usage.Windows.Rolling.Percent; got != 12.35 { // Round(x*100)/100
			t.Errorf("percent = %v, want 12.35", got)
		}
	})

	t.Run("unknown status tolerated", func(t *testing.T) {
		raw := []byte(`{"usage":{"rolling":{"status":"weird-status","percent":50,"resetsAt":"2026-09-17T06:58:53Z"}}}`)
		usage, err := ParseOpenCodeUsage(raw, now)
		if err != nil {
			t.Fatalf("ParseOpenCodeUsage error: %v", err)
		}
		if got := usage.Windows.Rolling; got.Status != "weird-status" || got.Exceeded {
			t.Errorf("rolling = %+v, want status kept and not exceeded", got)
		}
	})

	t.Run("exceeded status", func(t *testing.T) {
		raw := []byte(`{"usage":{"rolling":{"status":"exceeded","percent":99,"resetsAt":"2026-09-17T06:58:53Z"}}}`)
		usage, err := ParseOpenCodeUsage(raw, now)
		if err != nil {
			t.Fatalf("ParseOpenCodeUsage error: %v", err)
		}
		if !usage.Windows.Rolling.Exceeded {
			t.Error("expected Exceeded=true for status=exceeded")
		}
	})

	t.Run("percent 100 exceeded", func(t *testing.T) {
		raw := []byte(`{"usage":{"rolling":{"status":"ok","percent":100,"resetsAt":""}}}`)
		usage, err := ParseOpenCodeUsage(raw, now)
		if err != nil {
			t.Fatalf("ParseOpenCodeUsage error: %v", err)
		}
		if !usage.Windows.Rolling.Exceeded {
			t.Error("expected Exceeded=true for percent=100")
		}
		if usage.Windows.Rolling.ResetAt != "" || usage.Windows.Rolling.ResetInSeconds != 0 {
			t.Errorf("expected empty reset fields, got %+v", usage.Windows.Rolling)
		}
	})

	t.Run("percent above 100 clamped", func(t *testing.T) {
		raw := []byte(`{"usage":{"rolling":{"status":"ok","percent":150.5,"resetsAt":""}}}`)
		usage, err := ParseOpenCodeUsage(raw, now)
		if err != nil {
			t.Fatalf("ParseOpenCodeUsage error: %v", err)
		}
		if got := usage.Windows.Rolling.Percent; got != 100 {
			t.Errorf("percent = %v, want 100 (clamped)", got)
		}
		if !usage.Windows.Rolling.Exceeded {
			t.Error("expected Exceeded=true when clamped to 100")
		}
	})

	t.Run("malformed resetsAt not fatal", func(t *testing.T) {
		raw := []byte(`{"usage":{"rolling":{"status":"ok","percent":5,"resetsAt":"not-a-timestamp"}}}`)
		usage, err := ParseOpenCodeUsage(raw, now)
		if err != nil {
			t.Fatalf("ParseOpenCodeUsage must not fail on bad resetsAt: %v", err)
		}
		if got := usage.Windows.Rolling; got.ResetAt != "" || got.ResetInSeconds != 0 {
			t.Errorf("expected zero reset fields on parse failure, got %+v", got)
		}
	})

	t.Run("missing windows tolerated as zero values", func(t *testing.T) {
		raw := []byte(`{"usage":{}}`)
		usage, err := ParseOpenCodeUsage(raw, now)
		if err != nil {
			t.Fatalf("ParseOpenCodeUsage error: %v", err)
		}
		if usage.Windows.Rolling.Percent != 0 {
			t.Errorf("rolling percent = %v, want 0", usage.Windows.Rolling.Percent)
		}
	})

	t.Run("empty body", func(t *testing.T) {
		if _, err := ParseOpenCodeUsage(nil, now); err == nil {
			t.Fatal("expected error for empty body")
		}
	})

	t.Run("invalid JSON", func(t *testing.T) {
		if _, err := ParseOpenCodeUsage([]byte(`not-json`), now); err == nil {
			t.Fatal("expected error for invalid JSON")
		}
	})
}

func TestFetchOpenCodeUsageRaw_FallbackHTTP(t *testing.T) {
	var sawAuth, sawUA, sawAccept string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/usage" {
			t.Errorf("unexpected path: %s", r.URL.Path)
			http.NotFound(w, r)
			return
		}
		sawAuth = r.Header.Get("Authorization")
		sawUA = r.Header.Get("User-Agent")
		sawAccept = r.Header.Get("Accept")

		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"usage":{"rolling":{"status":"ok","percent":4,"resetsAt":"2026-09-17T06:58:53.171Z"}}}`))
	}))
	defer ts.Close()

	SetHostCaller(nil)
	SetDefaultHTTPClient(ts.Client())
	defer func() {
		SetDefaultHTTPClient(&http.Client{Timeout: 15 * time.Second})
	}()

	body, status, err := FetchOpenCodeUsageRaw(context.Background(), ts.URL, "sk-test-key", "")
	if err != nil {
		t.Fatalf("FetchOpenCodeUsageRaw error: %v", err)
	}
	if status != http.StatusOK {
		t.Errorf("status = %d, want 200", status)
	}
	if len(body) == 0 {
		t.Fatal("expected non-empty body")
	}
	if sawAuth != "Bearer sk-test-key" {
		t.Errorf("Authorization = %q, want Bearer sk-test-key", sawAuth)
	}
	if sawAccept != "application/json" {
		t.Errorf("Accept = %q, want application/json", sawAccept)
	}
	if !strings.Contains(sawUA, "cliproxy-plugin-commandcode/") {
		t.Errorf("User-Agent = %q, want cliproxy-plugin-commandcode/<version>", sawUA)
	}

	usage, errParse := ParseOpenCodeUsage(body, time.Time{})
	if errParse != nil {
		t.Fatalf("ParseOpenCodeUsage error: %v", errParse)
	}
	if usage.Windows.Rolling.Percent != 4 {
		t.Errorf("rolling percent = %v, want 4", usage.Windows.Rolling.Percent)
	}
}

func TestFetchOpenCodeUsageRaw_BaseTrailingSlash(t *testing.T) {
	requests := 0
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if r.URL.Path != "/usage" {
			t.Errorf("path = %q, want /usage (trailing slash trimmed)", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"usage":{"rolling":{"status":"ok","percent":1,"resetsAt":""}}}`))
	}))
	defer ts.Close()

	SetHostCaller(nil)
	SetDefaultHTTPClient(ts.Client())
	defer func() {
		SetDefaultHTTPClient(&http.Client{Timeout: 15 * time.Second})
	}()

	if _, _, err := FetchOpenCodeUsageRaw(context.Background(), ts.URL+"/", "sk-key", ""); err != nil {
		t.Fatalf("error: %v", err)
	}
	if requests != 1 {
		t.Fatalf("requests = %d, want 1", requests)
	}
}

func TestFetchOpenCodeUsageRaw_MissingKey(t *testing.T) {
	_, status, err := FetchOpenCodeUsageRaw(context.Background(), "", "", "")
	if err == nil {
		t.Fatal("expected error for missing key")
	}
	if status != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", status)
	}
}

func TestFetchOpenCodeUsageRaw_EmptyKeyAfterTrim(t *testing.T) {
	_, status, err := FetchOpenCodeUsageRaw(context.Background(), "", "   ", "")
	if err == nil {
		t.Fatal("expected error for whitespace-only key")
	}
	if status != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", status)
	}
}

func TestFetchOpenCodeUsageRaw_UpstreamNon200(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"invalid api key"}`))
	}))
	defer ts.Close()

	SetHostCaller(nil)
	SetDefaultHTTPClient(ts.Client())
	defer func() {
		SetDefaultHTTPClient(&http.Client{Timeout: 15 * time.Second})
	}()

	body, status, err := FetchOpenCodeUsageRaw(context.Background(), ts.URL, "sk-bad", "")
	if err != nil {
		t.Fatalf("expected nil transport error for non-200 upstream, got %v", err)
	}
	if status != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401", status)
	}
	if string(body) != `{"error":"invalid api key"}` {
		t.Errorf("body = %q", string(body))
	}
}

func TestMaskAPIKey(t *testing.T) {
	tests := []struct {
		name string
		key  string
		want string
	}{
		{"empty", "", ""},
		{"normal key", "sk-LongExampleKqYB", "sk-L…KqYB"},
		{"exactly 8 chars", "12345678", "1234…5678"},
		{"7 chars fully masked", "1234567", "***"},
		{"1 char", "x", "***"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := MaskAPIKey(tt.key); got != tt.want {
				t.Errorf("MaskAPIKey(%q) = %q, want %q", tt.key, got, tt.want)
			}
		})
	}
}

// Double-key isolation: one key succeeds, the other gets a 401 — the failure
// must be contained in its own result, must not abort the loop, and the raw
// key must never appear in any result field.
func TestQueryOpenCodeKeys_IsolationAndOrder(t *testing.T) {
	var authOrder []string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authOrder = append(authOrder, r.Header.Get("Authorization"))
		switch r.Header.Get("Authorization") {
		case "Bearer sk-good-AAAA":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(mockOpencodeUsageJSON))
		default:
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"invalid api key"}`))
		}
	}))
	defer ts.Close()

	SetHostCaller(nil)
	SetDefaultHTTPClient(ts.Client())
	defer func() {
		SetDefaultHTTPClient(&http.Client{Timeout: 15 * time.Second})
	}()

	keys := []string{"sk-good-AAAA", "sk-bad-BBBB"}
	results := QueryOpenCodeKeys(context.Background(), ts.URL, keys, "")

	if len(results) != 2 {
		t.Fatalf("len(results) = %d, want 2", len(results))
	}

	// Order preserved: requests issued in input order.
	if len(authOrder) != 2 || authOrder[0] != "Bearer sk-good-AAAA" || authOrder[1] != "Bearer sk-bad-BBBB" {
		t.Errorf("request order = %v, want sequential input order", authOrder)
	}

	ok := results[0]
	if !ok.OK || ok.StatusCode != http.StatusOK {
		t.Errorf("results[0] = %+v, want OK=true status=200", ok)
	}
	if ok.Windows == nil {
		t.Fatal("results[0].Windows = nil, want non-nil on success")
	}
	if ok.Windows.Rolling.Percent != 4 || ok.Windows.Weekly.Percent != 46 || ok.Windows.Monthly.Percent != 23 {
		t.Errorf("results[0] percents = %v/%v/%v, want 4/46/23",
			ok.Windows.Rolling.Percent, ok.Windows.Weekly.Percent, ok.Windows.Monthly.Percent)
	}
	if ok.KeyID != MaskAPIKey("sk-good-AAAA") {
		t.Errorf("results[0].KeyID = %q, want masked id %q", ok.KeyID, MaskAPIKey("sk-good-AAAA"))
	}

	bad := results[1]
	if bad.OK {
		t.Errorf("results[1].OK = true, want false (401 must not abort the loop)")
	}
	if bad.Windows != nil {
		t.Errorf("results[1].Windows = %+v, want nil on failure", bad.Windows)
	}
	if bad.StatusCode != http.StatusUnauthorized {
		t.Errorf("results[1].StatusCode = %d, want 401", bad.StatusCode)
	}
	if !strings.Contains(bad.Error, "opencode upstream returned 401") {
		t.Errorf("results[1].Error = %q, want it to mention the upstream 401", bad.Error)
	}

	// Raw keys must never leak into any serialized result field.
	raw, _ := json.Marshal(results)
	if strings.Contains(string(raw), "sk-good-AAAA") || strings.Contains(string(raw), "sk-bad-BBBB") {
		t.Errorf("serialized results leak a raw key: %s", string(raw))
	}
}

func TestQueryOpenCodeKeys_EmptyKeyInList(t *testing.T) {
	SetHostCaller(nil)
	results := QueryOpenCodeKeys(context.Background(), "", []string{""}, "")
	if len(results) != 1 {
		t.Fatalf("len(results) = %d, want 1", len(results))
	}
	if results[0].OK || results[0].StatusCode != http.StatusBadRequest {
		t.Errorf("results[0] = %+v, want local 400 result", results[0])
	}
}

func TestFetchOpenCodeUsageRaw_HostCaller(t *testing.T) {
	mockResponsePayload := []byte(`{"usage":{"rolling":{"status":"ok","percent":7,"resetsAt":"2026-09-17T06:58:53Z"}}}`)

	var sawMethod, sawURL string
	var sawHeaders map[string][]string
	SetHostCaller(func(method string, payload []byte) ([]byte, error) {
		if method != "host.http.do" {
			t.Errorf("method = %s, want host.http.do", method)
		}
		var req HostHTTPRequest
		if err := json.Unmarshal(payload, &req); err != nil {
			t.Fatalf("unmarshal HostHTTPRequest error: %v", err)
		}
		sawMethod, sawURL, sawHeaders = req.Method, req.URL, req.Headers
		hostResp := HostHTTPResponse{
			StatusCode: http.StatusOK,
			Body:       mockResponsePayload,
		}
		respJSON, _ := json.Marshal(hostResp)
		return json.Marshal(Envelope{OK: true, Result: respJSON})
	})
	defer SetHostCaller(nil)

	body, status, err := FetchOpenCodeUsageRaw(context.Background(), "https://opencode.example/v1", "sk-host-key", "cb-123")
	if err != nil {
		t.Fatalf("FetchOpenCodeUsageRaw with hostCaller error: %v", err)
	}
	if status != http.StatusOK {
		t.Errorf("status = %d, want 200", status)
	}
	if string(body) != string(mockResponsePayload) {
		t.Errorf("body = %s, want %s", string(body), string(mockResponsePayload))
	}
	if sawMethod != http.MethodGet {
		t.Errorf("host request method = %s, want GET", sawMethod)
	}
	if sawURL != "https://opencode.example/v1/usage" {
		t.Errorf("host request url = %s, want https://opencode.example/v1/usage", sawURL)
	}
	auth := sawHeaders["Authorization"]
	if len(auth) == 0 || auth[0] != "Bearer sk-host-key" {
		t.Errorf("host request Authorization = %v, want Bearer sk-host-key", auth)
	}
}

// v0.5.0: the /alpha endpoints authenticate with a Bearer Provider API key
// instead of the session cookie. The URL must be /alpha/billing/credits and
// no Cookie header may be sent.
func TestFetchCommandCodeCreditsAlphaRaw_FallbackHTTP(t *testing.T) {
	var sawAuth, sawCookie, sawAccept, sawUA string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/alpha/billing/credits" {
			t.Errorf("unexpected path: %s", r.URL.Path)
			http.NotFound(w, r)
			return
		}
		sawAuth = r.Header.Get("Authorization")
		sawCookie = r.Header.Get("Cookie")
		sawAccept = r.Header.Get("Accept")
		sawUA = r.Header.Get("User-Agent")

		// Alpha credits omit opensourceMonthlyCredits (field difference vs
		// the internal endpoint); formatCredits must tolerate that.
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"credits":{"monthlyCredits":700},"windowLimits":{"fiveHour":{"used":1,"cap":10}}}`))
	}))
	defer ts.Close()

	SetHostCaller(nil)
	SetDefaultHTTPClient(ts.Client())
	defer func() {
		SetDefaultHTTPClient(&http.Client{Timeout: 15 * time.Second})
	}()

	body, status, err := FetchCommandCodeCreditsAlphaRaw(context.Background(), ts.URL, "user_test-key", "")
	if err != nil {
		t.Fatalf("FetchCommandCodeCreditsAlphaRaw error: %v", err)
	}
	if status != http.StatusOK {
		t.Errorf("status = %d, want 200", status)
	}
	if sawAuth != "Bearer user_test-key" {
		t.Errorf("Authorization = %q, want Bearer user_test-key", sawAuth)
	}
	if sawCookie != "" {
		t.Errorf("Cookie = %q, want no Cookie header on the /alpha path", sawCookie)
	}
	if sawAccept != "application/json" {
		t.Errorf("Accept = %q, want application/json", sawAccept)
	}
	if !strings.Contains(sawUA, "cliproxy-plugin-commandcode/") {
		t.Errorf("User-Agent = %q, want cliproxy-plugin-commandcode/<version>", sawUA)
	}

	usage, errParse := ParseAndFormatUsage(body, nil, time.Time{})
	if errParse != nil {
		t.Fatalf("ParseAndFormatUsage error: %v", errParse)
	}
	if usage.Credits.MonthlyCredits != 700 {
		t.Errorf("MonthlyCredits = %v, want 700", usage.Credits.MonthlyCredits)
	}
	if usage.Credits.OpensourceMonthlyCredits != 0 {
		t.Errorf("OpensourceMonthlyCredits = %v, want 0 (field absent in alpha payload)", usage.Credits.OpensourceMonthlyCredits)
	}
	// total = monthly + 0 when opensourceMonthlyCredits is missing.
	if usage.Credits.TotalCredits != 700 {
		t.Errorf("TotalCredits = %v, want 700 (= monthly when opensource field absent)", usage.Credits.TotalCredits)
	}
}

func TestFetchCommandCodeUsageSummaryAlphaRaw_FallbackHTTP(t *testing.T) {
	var sawAuth, sawCookie string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/alpha/usage/summary" {
			t.Errorf("unexpected path: %s", r.URL.Path)
			http.NotFound(w, r)
			return
		}
		sawAuth = r.Header.Get("Authorization")
		sawCookie = r.Header.Get("Cookie")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"totalMonthlyCredits": 123}`))
	}))
	defer ts.Close()

	SetHostCaller(nil)
	SetDefaultHTTPClient(ts.Client())
	defer func() {
		SetDefaultHTTPClient(&http.Client{Timeout: 15 * time.Second})
	}()

	body, status, err := FetchCommandCodeUsageSummaryAlphaRaw(context.Background(), ts.URL+"/", "user_test-key", "")
	if err != nil {
		t.Fatalf("FetchCommandCodeUsageSummaryAlphaRaw error: %v", err)
	}
	if status != http.StatusOK {
		t.Errorf("status = %d, want 200", status)
	}
	if sawAuth != "Bearer user_test-key" {
		t.Errorf("Authorization = %q, want Bearer user_test-key", sawAuth)
	}
	if sawCookie != "" {
		t.Errorf("Cookie = %q, want no Cookie header on the /alpha path", sawCookie)
	}

	var summary UpstreamUsageSummaryResponse
	if err := json.Unmarshal(body, &summary); err != nil {
		t.Fatalf("unmarshal summary error: %v", err)
	}
	if summary.TotalMonthlyCredits != 123 {
		t.Errorf("TotalMonthlyCredits = %v, want 123", summary.TotalMonthlyCredits)
	}
}

func TestFetchCommandCodeCreditsAlphaRaw_MissingKey(t *testing.T) {
	SetHostCaller(nil)
	for _, key := range []string{"", "   "} {
		_, status, err := FetchCommandCodeCreditsAlphaRaw(context.Background(), "", key, "")
		if err == nil {
			t.Fatalf("key %q: expected error for missing key", key)
		}
		if status != http.StatusBadRequest {
			t.Errorf("key %q: status = %d, want 400", key, status)
		}
		if !strings.Contains(err.Error(), "missing commandcode_api_key") {
			t.Errorf("key %q: error = %q, want it to mention missing commandcode_api_key", key, err.Error())
		}
	}
}

// ---------------------------------------------------------------------------
// v0.6.0: per-credential account queries (one independent Account per
// credential, no cross-account aggregation).
// ---------------------------------------------------------------------------

// mockCCAccountsCreditsJSON is a Command Code /alpha or /internal credits
// payload with Pro-plan caps (5h 16 / weekly 40) so the inferred plan and the
// window percentages stay deterministic. Reset timestamps are relative to now
// so reset_in_seconds is stable.
func mockCCAccountsCreditsJSON(now time.Time, fiveHourUsed float64, fiveHourExceeded bool) string {
	return fmt.Sprintf(`{
		"credits": {"monthlyCredits": 1000, "opensourceMonthlyCredits": 0},
		"windowLimits": {
			"fiveHour": {"used": %v, "cap": 16, "exceeded": %v, "resetAt": %d},
			"weekly":   {"used": 30, "cap": 40, "exceeded": false, "resetAt": %q}
		}
	}`, fiveHourUsed, fiveHourExceeded, now.Add(2*time.Hour).Unix(), now.Add(72*time.Hour).Format(time.RFC3339))
}

// mockOpencodeAccountsUsageJSON is a OpenCode Go /usage payload whose reset
// timestamps sit in the future relative to now.
func mockOpencodeAccountsUsageJSON(now time.Time) string {
	ts := func(d time.Duration) string { return now.Add(d).Format(time.RFC3339) }
	return fmt.Sprintf(`{"usage":{
		"rolling": {"status":"ok","percent":4, "resetsAt":"%s"},
		"weekly":  {"status":"ok","percent":46,"resetsAt":"%s"},
		"monthly": {"status":"ok","percent":23,"resetsAt":"%s"}
	}}`, ts(2*time.Hour), ts(72*time.Hour), ts(30*24*time.Hour))
}

// Two good credentials and one 401: exactly three accounts in input order, the
// failure isolated to its own account, and no raw key or upstream body leaked.
func TestQueryCommandCodeAccounts_MultiCredentialIsolationAndOrder(t *testing.T) {
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	creditsBody := mockCCAccountsCreditsJSON(now, 8, false)

	var seenAuth []string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/alpha/billing/credits":
			auth := r.Header.Get("Authorization")
			seenAuth = append(seenAuth, auth)
			if auth == "Bearer user-bad-401" {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"error":"invalid api key LEAKY_BODY"}`))
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(creditsBody))
		case "/alpha/usage/summary":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"totalMonthlyCredits":30}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()

	SetHostCaller(nil)
	SetDefaultHTTPClient(ts.Client())
	defer SetDefaultHTTPClient(&http.Client{Timeout: 15 * time.Second})

	creds := []Credential{
		{APIKey: "user-good-AAAA", Label: "主号"},
		{APIKey: "user-bad-401"},
		{APIKey: "user-good-CCCC"},
	}
	accounts := QueryCommandCodeAccounts(context.Background(), ts.URL, creds, "", "cb-1", now)

	if len(accounts) != 3 {
		t.Fatalf("len(accounts) = %d, want 3", len(accounts))
	}
	wantOrder := "Bearer user-good-AAAA,Bearer user-bad-401,Bearer user-good-CCCC"
	if got := strings.Join(seenAuth, ","); got != wantOrder {
		t.Errorf("credential query order = %q, want %q", got, wantOrder)
	}

	good := accounts[0]
	if !good.OK || good.State != StateOnline {
		t.Errorf("accounts[0] = %+v, want OK=true state=online", good)
	}
	if good.KeyID != MaskAPIKey("user-good-AAAA") {
		t.Errorf("accounts[0].KeyID = %q, want masked key id", good.KeyID)
	}
	if good.Label != "主号" {
		t.Errorf("accounts[0].Label = %q, want configured label to win", good.Label)
	}
	if good.AsOf != now.Format(time.RFC3339) {
		t.Errorf("accounts[0].AsOf = %q, want %q", good.AsOf, now.Format(time.RFC3339))
	}
	if good.Plan == nil || good.Plan.Name != "Pro" || good.Plan.Code != "pro" {
		t.Errorf("accounts[0].Plan = %+v, want Pro/pro", good.Plan)
	}
	if good.Credits == nil {
		t.Fatal("accounts[0].Credits = nil, want non-nil")
	}
	wantCredits := CreditsData{Monthly: "1000.00", Opensource: "0.00", Available: "1000.00"}
	if *good.Credits != wantCredits {
		t.Errorf("accounts[0].Credits = %+v, want %+v", *good.Credits, wantCredits)
	}
	if good.Windows == nil || good.Windows.Rolling5h == nil || good.Windows.Weekly == nil || good.Windows.Monthly == nil {
		t.Fatalf("accounts[0].Windows = %+v, want all three windows", good.Windows)
	}
	r5 := good.Windows.Rolling5h
	if r5.Used != "8.00" || r5.Cap != "16.00" || r5.Remaining != "8.00" {
		t.Errorf("rolling_5h money = %s/%s/%s, want 8.00/16.00/8.00", r5.Used, r5.Cap, r5.Remaining)
	}
	if r5.Percent != 50 {
		t.Errorf("rolling_5h percent = %v, want 50", r5.Percent)
	}
	if r5.ResetInSeconds != 7200 {
		t.Errorf("rolling_5h reset_in_seconds = %d, want 7200", r5.ResetInSeconds)
	}
	if good.Windows.Weekly.Percent != 75 {
		t.Errorf("weekly percent = %v, want 75", good.Windows.Weekly.Percent)
	}

	bad := accounts[1]
	if bad.OK {
		t.Error("accounts[1].OK = true, want false (a 401 must not affect the other accounts)")
	}
	if bad.State != StateError {
		t.Errorf("accounts[1].State = %q, want %q", bad.State, StateError)
	}
	if bad.StatusCode != http.StatusUnauthorized {
		t.Errorf("accounts[1].StatusCode = %d, want 401", bad.StatusCode)
	}
	if bad.Error != "commandcode upstream returned 401: check commandcode_api_key" {
		t.Errorf("accounts[1].Error = %q, want the check-commandcode_api_key hint", bad.Error)
	}
	if bad.Windows != nil || bad.Credits != nil || bad.Plan != nil {
		t.Errorf("accounts[1] carries data on failure: %+v", bad)
	}
	if bad.Label != MaskAPIKey("user-bad-401") {
		t.Errorf("accounts[1].Label = %q, want masked-key fallback", bad.Label)
	}

	if !accounts[2].OK || accounts[2].State != StateOnline {
		t.Errorf("accounts[2] = %+v, want OK=true state=online", accounts[2])
	}
	if accounts[2].Label != MaskAPIKey("user-good-CCCC") {
		t.Errorf("accounts[2].Label = %q, want masked-key fallback", accounts[2].Label)
	}

	raw, err := json.Marshal(accounts)
	if err != nil {
		t.Fatalf("marshal accounts: %v", err)
	}
	for _, leak := range []string{"user-good-AAAA", "user-bad-401", "user-good-CCCC", "LEAKY_BODY"} {
		if strings.Contains(string(raw), leak) {
			t.Errorf("serialized accounts leak %q: %s", leak, raw)
		}
	}
}

// All credentials failing must still yield one account per credential, each
// carrying its own error and state.
func TestQueryCommandCodeAccounts_AllFail(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"error":"boom"}`))
	}))
	defer ts.Close()

	SetHostCaller(nil)
	SetDefaultHTTPClient(ts.Client())
	defer SetDefaultHTTPClient(&http.Client{Timeout: 15 * time.Second})

	creds := []Credential{{APIKey: "user-bad-1111"}, {APIKey: "user-bad-2222"}}
	accounts := QueryCommandCodeAccounts(context.Background(), ts.URL, creds, "", "", time.Time{})
	if len(accounts) != 2 {
		t.Fatalf("len(accounts) = %d, want 2", len(accounts))
	}
	for i, acc := range accounts {
		if acc.OK {
			t.Errorf("accounts[%d].OK = true, want false", i)
		}
		if acc.State != StateError {
			t.Errorf("accounts[%d].State = %q, want %q", i, acc.State, StateError)
		}
		if acc.StatusCode != http.StatusInternalServerError {
			t.Errorf("accounts[%d].StatusCode = %d, want 500", i, acc.StatusCode)
		}
		if acc.Error != "commandcode upstream returned 500" {
			t.Errorf("accounts[%d].Error = %q, want upstream 500 text", i, acc.Error)
		}
	}
}

// A credential without an API key falls back to the legacy session-cookie
// /internal endpoints; the masked session token becomes the key id.
func TestQueryCommandCodeAccounts_CookieCredential(t *testing.T) {
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	creditsBody := mockCCAccountsCreditsJSON(now, 8, false)

	var sawCookie, sawAuth string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/internal/billing/credits":
			sawCookie = r.Header.Get("Cookie")
			sawAuth = r.Header.Get("Authorization")
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(creditsBody))
		case "/internal/usage/summary":
			// Non-fatal: monthly window cannot be derived and must be omitted.
			w.WriteHeader(http.StatusInternalServerError)
		default:
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()

	SetHostCaller(nil)
	SetDefaultHTTPClient(ts.Client())
	defer SetDefaultHTTPClient(&http.Client{Timeout: 15 * time.Second})

	accounts := QueryCommandCodeAccounts(context.Background(), ts.URL, []Credential{{}}, "sess-token-1234", "", now)
	if len(accounts) != 1 {
		t.Fatalf("len(accounts) = %d, want 1", len(accounts))
	}
	acc := accounts[0]
	if !acc.OK || acc.State != StateOnline {
		t.Errorf("account = %+v, want OK=true state=online", acc)
	}
	if acc.KeyID != MaskAPIKey("sess-token-1234") {
		t.Errorf("KeyID = %q, want the masked session token", acc.KeyID)
	}
	if acc.Label != MaskAPIKey("sess-token-1234") {
		t.Errorf("Label = %q, want masked-key fallback", acc.Label)
	}
	if sawAuth != "" {
		t.Errorf("Authorization = %q, want no Bearer header on the cookie path", sawAuth)
	}
	if !strings.Contains(sawCookie, "sess-token-1234") {
		t.Errorf("Cookie = %q, want the session cookie", sawCookie)
	}
	if acc.Windows == nil {
		t.Fatal("Windows = nil, want non-nil")
	}
	if acc.Windows.Monthly != nil {
		t.Errorf("Monthly = %+v, want nil when the summary is unavailable", acc.Windows.Monthly)
	}

	t.Run("missing session token", func(t *testing.T) {
		missing := QueryCommandCodeAccounts(context.Background(), ts.URL, []Credential{{}}, "", "", now)
		if len(missing) != 1 {
			t.Fatalf("len(accounts) = %d, want 1", len(missing))
		}
		if missing[0].OK || missing[0].State != StateError || missing[0].StatusCode != http.StatusBadRequest {
			t.Errorf("account = %+v, want a local 400 error account", missing[0])
		}
	})
}

// The monthly window is derived from the credits response plus the optional
// billing-period summary; without a summary it must be omitted, never zeroed.
func TestQueryCommandCodeAccounts_MonthlyWindow(t *testing.T) {
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	creditsBody := mockCCAccountsCreditsJSON(now, 8, false)

	tests := []struct {
		name          string
		summaryStatus int
		summaryBody   string
		wantMonthly   bool
	}{
		{
			name:          "summary available",
			summaryStatus: http.StatusOK,
			summaryBody:   `{"totalMonthlyCredits":30}`,
			wantMonthly:   true,
		},
		{
			name:          "summary upstream error",
			summaryStatus: http.StatusInternalServerError,
		},
		{
			name:          "summary reports no consumed credits",
			summaryStatus: http.StatusOK,
			summaryBody:   `{"totalMonthlyCredits":0}`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/alpha/billing/credits":
					w.Header().Set("Content-Type", "application/json")
					_, _ = w.Write([]byte(creditsBody))
				case "/alpha/usage/summary":
					w.WriteHeader(tt.summaryStatus)
					_, _ = w.Write([]byte(tt.summaryBody))
				default:
					http.NotFound(w, r)
				}
			}))
			defer ts.Close()

			SetHostCaller(nil)
			SetDefaultHTTPClient(ts.Client())
			defer SetDefaultHTTPClient(&http.Client{Timeout: 15 * time.Second})

			accounts := QueryCommandCodeAccounts(context.Background(), ts.URL, []Credential{{APIKey: "user-good-AAAA"}}, "", "", now)
			if len(accounts) != 1 {
				t.Fatalf("len(accounts) = %d, want 1", len(accounts))
			}
			acc := accounts[0]
			if !acc.OK || acc.Windows == nil {
				t.Fatalf("account = %+v, want a successful account with windows", acc)
			}
			if !tt.wantMonthly {
				if acc.Windows.Monthly != nil {
					t.Errorf("Monthly = %+v, want nil", acc.Windows.Monthly)
				}
				if acc.State != StateOnline {
					t.Errorf("State = %q, want %q", acc.State, StateOnline)
				}
				return
			}
			m := acc.Windows.Monthly
			if m == nil {
				t.Fatal("Monthly = nil, want a derived window")
			}
			if m.Used != "30.00" || m.Cap != "1030.00" || m.Remaining != "1000.00" {
				t.Errorf("monthly money = %s/%s/%s, want 30.00/1030.00/1000.00", m.Used, m.Cap, m.Remaining)
			}
			if m.Percent != 2.91 {
				t.Errorf("monthly percent = %v, want 2.91", m.Percent)
			}
			if m.ResetAt != "" || m.ResetInSeconds != 0 {
				t.Errorf("monthly reset = %q/%d, want empty (upstream has no billing reset)", m.ResetAt, m.ResetInSeconds)
			}
		})
	}
}

// State thresholds: <80 online, >=80 warning, exceeded/100% exceeded.
func TestQueryCommandCodeAccounts_StateThresholds(t *testing.T) {
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

	tests := []struct {
		name     string
		used     float64
		exceeded bool
		want     string
	}{
		{name: "79 percent is online", used: 12.64, want: StateOnline},
		{name: "80 percent warns", used: 12.8, want: StateWarning},
		{name: "100 percent with exceeded flag", used: 16, exceeded: true, want: StateExceeded},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			body := mockCCAccountsCreditsJSON(now, tt.used, tt.exceeded)
			ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/alpha/billing/credits" {
					w.Header().Set("Content-Type", "application/json")
					_, _ = w.Write([]byte(body))
					return
				}
				w.WriteHeader(http.StatusInternalServerError)
			}))
			defer ts.Close()

			SetHostCaller(nil)
			SetDefaultHTTPClient(ts.Client())
			defer SetDefaultHTTPClient(&http.Client{Timeout: 15 * time.Second})

			accounts := QueryCommandCodeAccounts(context.Background(), ts.URL, []Credential{{APIKey: "user-good-AAAA"}}, "", "", now)
			if len(accounts) != 1 {
				t.Fatalf("len(accounts) = %d, want 1", len(accounts))
			}
			if !accounts[0].OK {
				t.Fatalf("account = %+v, want OK=true", accounts[0])
			}
			if accounts[0].State != tt.want {
				t.Errorf("State = %q (rolling_5h percent %v), want %q", accounts[0].State, accounts[0].Windows.Rolling5h.Percent, tt.want)
			}
		})
	}
}

// No account struct may express a cross-account aggregate.
func TestAccountQueries_NoAggregateKeys(t *testing.T) {
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	creditsBody := mockCCAccountsCreditsJSON(now, 8, false)
	openCodeBody := mockOpencodeAccountsUsageJSON(now)

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/alpha/billing/credits":
			_, _ = w.Write([]byte(creditsBody))
		case "/alpha/usage/summary":
			_, _ = w.Write([]byte(`{"totalMonthlyCredits":30}`))
		case "/usage":
			_, _ = w.Write([]byte(openCodeBody))
		default:
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()

	SetHostCaller(nil)
	SetDefaultHTTPClient(ts.Client())
	defer SetDefaultHTTPClient(&http.Client{Timeout: 15 * time.Second})

	accounts := QueryCommandCodeAccounts(context.Background(), ts.URL, []Credential{{APIKey: "user-good-AAAA"}}, "", "", now)
	accounts = append(accounts, QueryOpenCodeAccounts(context.Background(), ts.URL, []Credential{{APIKey: "oc_sk_good-2222"}}, "", now)...)
	if len(accounts) != 2 {
		t.Fatalf("len(accounts) = %d, want 2", len(accounts))
	}

	raw, err := json.Marshal(accounts)
	if err != nil {
		t.Fatalf("marshal accounts: %v", err)
	}
	if re := regexp.MustCompile(`"(total|subtotal|overall|worst|sum)`); re.Match(raw) {
		t.Errorf("serialized accounts contain an aggregate key: %s", raw)
	}
}

// OpenCode: per-credential isolation, percent-only windows (no money fields),
// masked key ids and per-account state.
func TestQueryOpenCodeAccounts_IsolationAndPercentOnlyWindows(t *testing.T) {
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	usageBody := mockOpencodeAccountsUsageJSON(now)

	var seenAuth []string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/usage" {
			t.Errorf("unexpected path %s, want /usage", r.URL.Path)
			http.NotFound(w, r)
			return
		}
		auth := r.Header.Get("Authorization")
		seenAuth = append(seenAuth, auth)
		if auth == "Bearer oc_sk_bad-9999" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"invalid api key LEAKY_BODY"}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(usageBody))
	}))
	defer ts.Close()

	SetHostCaller(nil)
	SetDefaultHTTPClient(ts.Client())
	defer SetDefaultHTTPClient(&http.Client{Timeout: 15 * time.Second})

	creds := []Credential{
		{APIKey: "oc_sk_good-1111", Label: "key-A"},
		{APIKey: "oc_sk_bad-9999"},
	}
	accounts := QueryOpenCodeAccounts(context.Background(), ts.URL, creds, "", now)
	if len(accounts) != 2 {
		t.Fatalf("len(accounts) = %d, want 2", len(accounts))
	}
	if got, want := strings.Join(seenAuth, ","), "Bearer oc_sk_good-1111,Bearer oc_sk_bad-9999"; got != want {
		t.Errorf("credential query order = %q, want %q", got, want)
	}

	good := accounts[0]
	if !good.OK || good.State != StateOnline {
		t.Errorf("accounts[0] = %+v, want OK=true state=online", good)
	}
	if good.KeyID != MaskAPIKey("oc_sk_good-1111") {
		t.Errorf("accounts[0].KeyID = %q, want masked key id", good.KeyID)
	}
	if good.Label != "key-A" {
		t.Errorf("accounts[0].Label = %q, want configured label", good.Label)
	}
	if good.AsOf != now.Format(time.RFC3339) {
		t.Errorf("accounts[0].AsOf = %q, want %q", good.AsOf, now.Format(time.RFC3339))
	}
	if good.Windows == nil || good.Windows.Rolling5h == nil || good.Windows.Weekly == nil || good.Windows.Monthly == nil {
		t.Fatalf("accounts[0].Windows = %+v, want all three windows", good.Windows)
	}
	if good.Windows.Rolling5h.Percent != 4 || good.Windows.Weekly.Percent != 46 || good.Windows.Monthly.Percent != 23 {
		t.Errorf("percents = %v/%v/%v, want 4/46/23",
			good.Windows.Rolling5h.Percent, good.Windows.Weekly.Percent, good.Windows.Monthly.Percent)
	}
	if good.Windows.Rolling5h.Status != "ok" {
		t.Errorf("rolling_5h status = %q, want ok", good.Windows.Rolling5h.Status)
	}
	if good.Windows.Rolling5h.ResetAt != now.Add(2*time.Hour).Format(time.RFC3339) {
		t.Errorf("rolling_5h reset_at = %q, want the upstream reset time", good.Windows.Rolling5h.ResetAt)
	}
	if good.Windows.Rolling5h.ResetInSeconds != 7200 {
		t.Errorf("rolling_5h reset_in_seconds = %d, want 7200", good.Windows.Rolling5h.ResetInSeconds)
	}

	winRaw, err := json.Marshal(good.Windows)
	if err != nil {
		t.Fatalf("marshal windows: %v", err)
	}
	for _, moneyKey := range []string{`"used"`, `"cap"`, `"remaining"`} {
		if strings.Contains(string(winRaw), moneyKey) {
			t.Errorf("opencode windows carry money field %s: %s", moneyKey, winRaw)
		}
	}

	bad := accounts[1]
	if bad.OK || bad.State != StateError {
		t.Errorf("accounts[1] = %+v, want OK=false state=error", bad)
	}
	if bad.StatusCode != http.StatusUnauthorized {
		t.Errorf("accounts[1].StatusCode = %d, want 401", bad.StatusCode)
	}
	if bad.Error != "opencode upstream returned 401: check opencode_api_key" {
		t.Errorf("accounts[1].Error = %q, want the check-opencode_api_key hint", bad.Error)
	}

	raw, err := json.Marshal(accounts)
	if err != nil {
		t.Fatalf("marshal accounts: %v", err)
	}
	for _, leak := range []string{"oc_sk_good-1111", "oc_sk_bad-9999", "LEAKY_BODY"} {
		if strings.Contains(string(raw), leak) {
			t.Errorf("serialized accounts leak %q: %s", leak, raw)
		}
	}
}

// OpenCode state thresholds: <80 online, >=80 warning, 100%/status exceeded.
func TestQueryOpenCodeAccounts_StateThresholds(t *testing.T) {
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

	tests := []struct {
		name    string
		percent float64
		status  string
		want    string
	}{
		{name: "79 percent is online", percent: 79, status: "ok", want: StateOnline},
		{name: "80 percent warns", percent: 80, status: "ok", want: StateWarning},
		{name: "100 percent is exceeded", percent: 100, status: "ok", want: StateExceeded},
		{name: "upstream exceeded status wins", percent: 10, status: "exceeded", want: StateExceeded},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			body := fmt.Sprintf(`{"usage":{"rolling":{"status":%q,"percent":%v}}}`, tt.status, tt.percent)
			ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(body))
			}))
			defer ts.Close()

			SetHostCaller(nil)
			SetDefaultHTTPClient(ts.Client())
			defer SetDefaultHTTPClient(&http.Client{Timeout: 15 * time.Second})

			accounts := QueryOpenCodeAccounts(context.Background(), ts.URL, []Credential{{APIKey: "oc_sk_good-1111"}}, "", now)
			if len(accounts) != 1 {
				t.Fatalf("len(accounts) = %d, want 1", len(accounts))
			}
			if !accounts[0].OK {
				t.Fatalf("account = %+v, want OK=true", accounts[0])
			}
			if accounts[0].State != tt.want {
				t.Errorf("State = %q, want %q", accounts[0].State, tt.want)
			}
		})
	}
}
