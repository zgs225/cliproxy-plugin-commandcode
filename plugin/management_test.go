package plugin

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
)

// ---------------------------------------------------------------------------
// Test fixtures: one fake upstream that answers all four providers.
// ---------------------------------------------------------------------------

// fakeCall records one request that reached the fake upstream.
type fakeCall struct {
	provider string
	path     string
	auth     string
	cookie   string
}

// fakeProviders serves Command Code (/alpha/*, /internal/*), OpenCode Go
// (/usage) and DeepSeek (/user/balance) from a single httptest server, so one
// test can place good and bad credentials side by side.
//
// Credential behaviour is keyed off the credential text:
//   - contains "bad"  -> 401 whose body echoes the credential plus a marker
//     (proves the response never reflects the upstream body);
//   - contains "boom" -> 500;
//   - otherwise       -> a valid, now-relative payload.
type fakeProviders struct {
	t *testing.T

	server *httptest.Server

	mu    sync.Mutex
	calls []fakeCall

	creditsBody  string
	summaryBody  string
	openCodeBody string
	openKodoBody string
	deepSeekBody string
}

func newFakeProviders(t *testing.T) *fakeProviders {
	t.Helper()
	now := time.Now().UTC()
	f := &fakeProviders{
		t: t,
		// resetAt stamps are relative to now so no test ever depends on a
		// hardcoded calendar date.
		creditsBody: fmt.Sprintf(
			`{"credits":{"monthlyCredits":100.0,"opensourceMonthlyCredits":0.0},`+
				`"windowLimits":{"limited":true,`+
				`"fiveHour":{"used":10,"cap":100,"exceeded":false,"resetAt":%d},`+
				`"weekly":{"used":20,"cap":200,"exceeded":false,"resetAt":%d}}}`,
			now.Add(2*time.Hour).Unix(), now.Add(48*time.Hour).Unix()),
		summaryBody: `{"totalCount":3,"totalCost":12.5,"totalCredits":87.5,"totalMonthlyCredits":12.5,"totalPurchasedCredits":0,"periodBasis":"monthly"}`,
		openCodeBody: fmt.Sprintf(
			`{"usage":{"rolling":{"status":"ok","percent":10,"resetsAt":%q},`+
				`"weekly":{"status":"ok","percent":20,"resetsAt":%q},`+
				`"monthly":{"status":"ok","percent":30,"resetsAt":%q}}}`,
			now.Add(2*time.Hour).Format(time.RFC3339),
			now.Add(48*time.Hour).Format(time.RFC3339),
			now.Add(240*time.Hour).Format(time.RFC3339)),
		openKodoBody: fmt.Sprintf(
			`{"plan":"Pro","plan_code":"pro",`+
				`"plan_used_pct":30,"window_5h_used_pct":10,"window_7d_used_pct":20,`+
				`"resets_5h_at":%q,"resets_7d_at":%q,"period_end":%q,`+
				`"requests_5h":10,"requests_7d":50,"requests_limit_5h":1000,`+
				`"model_window":{"model":"kodo-pro","used":5,"limit":100},`+
				`"model_windows":[{"model":"kodo-pro","used":5,"limit":100},{"model":"kodo-mini","used":2,"limit":200}]}`,
			now.Add(2*time.Hour).Format(time.RFC3339),
			now.Add(48*time.Hour).Format(time.RFC3339),
			now.Add(240*time.Hour).Format(time.RFC3339)),
		deepSeekBody: `{"is_available":true,"balance_infos":[{"currency":"CNY","total_balance":"53.57","granted_balance":"10.00","topped_up_balance":"43.57"}]}`,
	}
	f.server = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.server.Close)
	return f
}

func (f *fakeProviders) serve(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	provider := ""
	switch path {
	case "/alpha/billing/credits", "/alpha/usage/summary",
		"/internal/billing/credits", "/internal/usage/summary":
		provider = ProviderCommandCode
	case "/usage":
		provider = ProviderOpenCode
	case "/api/plugin/usage":
		provider = ProviderOpenKodo
	case "/user/balance":
		provider = ProviderDeepSeek
	default:
		http.NotFound(w, r)
		return
	}

	auth := r.Header.Get("Authorization")
	cookie := r.Header.Get("Cookie")
	cred := strings.TrimPrefix(auth, "Bearer ")
	if cred == "" {
		cred = cookie
	}

	f.mu.Lock()
	f.calls = append(f.calls, fakeCall{provider: provider, path: path, auth: auth, cookie: cookie})
	f.mu.Unlock()

	switch {
	case strings.Contains(cred, "bad"):
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"invalid credential ` + cred + ` secret-marker"}`))
	case strings.Contains(cred, "boom"):
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`upstream exploded`))
	}

	w.Header().Set("Content-Type", "application/json")
	switch path {
	case "/alpha/billing/credits", "/internal/billing/credits":
		_, _ = w.Write([]byte(f.creditsBody))
	case "/alpha/usage/summary", "/internal/usage/summary":
		_, _ = w.Write([]byte(f.summaryBody))
	case "/usage":
		_, _ = w.Write([]byte(f.openCodeBody))
	case "/api/plugin/usage":
		_, _ = w.Write([]byte(f.openKodoBody))
	default:
		_, _ = w.Write([]byte(f.deepSeekBody))
	}
}

// callsFor returns the upstream calls recorded for one provider.
func (f *fakeProviders) callsFor(provider string) []fakeCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]fakeCall, 0, len(f.calls))
	for _, call := range f.calls {
		if call.provider == provider {
			out = append(out, call)
		}
	}
	return out
}

// mccRestoreGlobals snapshots the package HTTP globals and restores them after
// the test, so a fake client or host caller never leaks into a peer test.
func mccRestoreGlobals(t *testing.T) {
	t.Helper()
	prevClient := defaultHTTPClient
	prevHost := hostCaller
	t.Cleanup(func() {
		SetDefaultHTTPClient(prevClient)
		SetHostCaller(prevHost)
	})
	SetHostCaller(nil)
}

// mccTestConfig builds a config pointing all four providers at the fake
// upstream with an isolated state dir.
func mccTestConfig(t *testing.T, upstreamURL string) *PluginConfig {
	t.Helper()
	return &PluginConfig{
		APIBase:          upstreamURL,
		OpenCodeAPIBase:  upstreamURL,
		OpenKodoAPIBase:  upstreamURL,
		DeepSeekAPIBase:  upstreamURL,
		StateDir:         t.TempDir(),
		PointGranularity: time.Minute,
		HistoryDays:      DefaultDeepSeekHistoryDays,
	}
}

// mccCall dispatches one management request and returns status + raw body.
func mccCall(t *testing.T, method, path string, body []byte, query map[string][]string, cfg *PluginConfig) (int, []byte) {
	t.Helper()
	resp, err := HandleManagement(context.Background(), ManagementRequest{
		Method: method,
		Path:   path,
		Body:   body,
		Query:  query,
	}, cfg)
	if err != nil {
		t.Fatalf("HandleManagement(%s %s) error: %v", method, path, err)
	}
	ct := resp.Headers["Content-Type"]
	if len(ct) == 0 || !strings.Contains(ct[0], "application/json") {
		t.Fatalf("Content-Type = %v, want application/json", ct)
	}
	return resp.StatusCode, resp.Body
}

// mccProviderAccounts decodes a ProviderAccounts body.
func mccProviderAccounts(t *testing.T, body []byte) ProviderAccounts {
	t.Helper()
	var got ProviderAccounts
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatalf("decode ProviderAccounts: %v (body=%s)", err, body)
	}
	return got
}

// mccAllProviders decodes an AllProvidersResponse body.
func mccAllProviders(t *testing.T, body []byte) AllProvidersResponse {
	t.Helper()
	var got AllProvidersResponse
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatalf("decode AllProvidersResponse: %v (body=%s)", err, body)
	}
	return got
}

// mccPostBody builds a POST body holding one provider's key list.
func mccPostBody(field string, keys []string) []byte {
	body, err := json.Marshal(map[string]any{field: keys})
	if err != nil {
		panic(err)
	}
	return body
}

// mccDecodeAccounts decodes the raw account objects of a body so tests can
// assert field presence (not just non-zero values).
func mccDecodeAccounts(t *testing.T, body []byte, providers ...string) map[string][]map[string]any {
	t.Helper()
	var doc struct {
		Providers map[string]struct {
			Accounts []map[string]any `json:"accounts"`
		} `json:"providers"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		t.Fatalf("decode raw accounts: %v", err)
	}
	out := make(map[string][]map[string]any, len(providers))
	for _, provider := range providers {
		out[provider] = doc.Providers[provider].Accounts
	}
	return out
}

// mockOpencodeUsageJSON is the shared OpenCode Go usage fixture. It lives here
// because management_test.go has always hosted it and usage_test.go still
// references it; the reset timestamps are relative to process start so no test
// depends on a hardcoded calendar date.
var mockOpencodeUsageJSON = mockOpenCodeUsageJSONFixture()

func mockOpenCodeUsageJSONFixture() string {
	now := time.Now().UTC()
	ts := func(d time.Duration) string {
		return now.Add(d).Format("2006-01-02T15:04:05.000Z")
	}
	return fmt.Sprintf(`{"usage":{
	"rolling": {"status":"ok","percent":4, "resetsAt":"%s"},
	"weekly":  {"status":"ok","percent":46,"resetsAt":"%s"},
	"monthly": {"status":"ok","percent":23,"resetsAt":"%s"}
}}`, ts(2*time.Hour), ts(72*time.Hour), ts(30*24*time.Hour))
}

// ---------------------------------------------------------------------------
// Route table and resource page.
// ---------------------------------------------------------------------------

func TestRegisterManagement_Routes(t *testing.T) {
	resp, err := RegisterManagement()
	if err != nil {
		t.Fatalf("RegisterManagement error: %v", err)
	}

	want := []ManagementRoute{
		{Method: http.MethodGet, Path: "/plugins/commandcode/usage"},
		{Method: http.MethodPost, Path: "/plugins/commandcode/usage"},
		{Method: http.MethodGet, Path: "/plugins/commandcode/opencode/usage"},
		{Method: http.MethodPost, Path: "/plugins/commandcode/opencode/usage"},
		{Method: http.MethodGet, Path: "/plugins/commandcode/openkodo/usage"},
		{Method: http.MethodPost, Path: "/plugins/commandcode/openkodo/usage"},
		{Method: http.MethodGet, Path: "/plugins/commandcode/deepseek/usage"},
		{Method: http.MethodPost, Path: "/plugins/commandcode/deepseek/usage"},
		{Method: http.MethodGet, Path: "/plugins/commandcode/all"},
		{Method: http.MethodPost, Path: "/plugins/commandcode/all"},
	}
	if len(resp.Routes) != len(want) {
		t.Fatalf("len(Routes) = %d, want %d (%+v)", len(resp.Routes), len(want), resp.Routes)
	}
	for i, w := range want {
		got := resp.Routes[i]
		if got.Method != w.Method || got.Path != w.Path {
			t.Errorf("route %d = %s %s, want %s %s", i, got.Method, got.Path, w.Method, w.Path)
		}
		if strings.TrimSpace(got.Description) == "" {
			t.Errorf("route %d (%s %s) has no Description", i, got.Method, got.Path)
		}
		if got.Menu != "" {
			t.Errorf("route %d (%s %s) Menu = %q, want empty", i, got.Method, got.Path, got.Menu)
		}
	}

	if len(resp.Resources) != 1 {
		t.Fatalf("len(Resources) = %d, want 1", len(resp.Resources))
	}
	resource := resp.Resources[0]
	if resource.Path != "/quota" || resource.Menu != "用量配额" {
		t.Errorf("resource = %+v", resource)
	}
	if resource.Description != "Command Code + OpenCode Go + OpenKodo + DeepSeek 官方 用量与限额卡片" {
		t.Errorf("resource.Description = %q", resource.Description)
	}
}

func TestHandleManagement_QuotaResource(t *testing.T) {
	mccRestoreGlobals(t)

	for _, path := range []string{"/quota", "/quota/", "/v0/resource/plugins/commandcode/quota"} {
		resp, err := HandleManagement(context.Background(), ManagementRequest{
			Method: http.MethodGet,
			Path:   path,
		}, nil)
		if err != nil {
			t.Fatalf("HandleManagement(%s) error: %v", path, err)
		}
		if resp.StatusCode != http.StatusOK {
			t.Errorf("%s: StatusCode = %d, want 200", path, resp.StatusCode)
		}
		ct := resp.Headers["Content-Type"]
		if len(ct) == 0 || !strings.Contains(ct[0], "text/html") {
			t.Errorf("%s: Content-Type = %v, want text/html", path, ct)
		}

		page := string(resp.Body)
		mustContain := []string{
			"用量配额",
			"v0.7.0",
			"ccAccounts",
			"ocAccounts",
			"dsAccounts",
		}
		for _, needle := range mustContain {
			if !strings.Contains(page, needle) {
				t.Errorf("%s: page is missing %q", path, needle)
			}
		}
		// v0.6.0 deleted the provider-box wrapper, the worst-of badge and the
		// cross-account credit total.
		mustNotContain := []string{
			"all-provider-card",
			"allBadge",
			"valTotalCredits",
		}
		for _, needle := range mustNotContain {
			if strings.Contains(page, needle) {
				t.Errorf("%s: page still contains v0.5.0 aggregate %q", path, needle)
			}
		}
	}
}

func TestHandleManagement_Routing(t *testing.T) {
	mccRestoreGlobals(t)
	upstream := newFakeProviders(t)
	SetDefaultHTTPClient(upstream.server.Client())

	cfg := mccTestConfig(t, upstream.server.URL)
	cfg.CommandCodeCreds = []Credential{{APIKey: "cc-good-000000001"}}
	cfg.OpenCodeCreds = []Credential{{APIKey: "oc-good-000000001"}}
	cfg.OpenKodoCreds = []Credential{{APIKey: "openkodo-good-000000001"}}
	cfg.DeepSeekCreds = []Credential{{APIKey: "ds-good-000000001"}}

	t.Run("provider sub-paths are not swallowed by the commandcode handler", func(t *testing.T) {
		cases := []struct {
			path  string
			label string
		}{
			{pathOpenCodeUsage, ProviderLabelOpenCode},
			{pathOpenKodoUsage, ProviderLabelOpenKodo},
			{pathDeepSeekUsage, ProviderLabelDeepSeek},
			{pathCommandCodeUsage, ProviderLabelCommandCode},
		}
		for _, tc := range cases {
			status, body := mccCall(t, http.MethodGet, tc.path, nil, nil, cfg)
			if status != http.StatusOK {
				t.Fatalf("%s: status = %d, want 200 (body=%s)", tc.path, status, body)
			}
			got := mccProviderAccounts(t, body)
			if got.Provider != tc.label {
				t.Errorf("%s: provider = %q, want %q", tc.path, got.Provider, tc.label)
			}
		}
	})

	t.Run("host prefixed paths still route", func(t *testing.T) {
		for _, path := range []string{pathOpenCodeUsage, pathOpenKodoUsage, pathDeepSeekUsage} {
			status, body := mccCall(t, http.MethodGet, "/v0/management"+path, nil, nil, cfg)
			if status != http.StatusOK {
				t.Fatalf("prefixed %s: status = %d (body=%s)", path, status, body)
			}
		}
	})

	t.Run("unknown path is 404", func(t *testing.T) {
		status, _ := mccCall(t, http.MethodGet, "/plugins/commandcode/nope", nil, nil, cfg)
		if status != http.StatusNotFound {
			t.Errorf("status = %d, want 404", status)
		}
	})

	t.Run("unsupported method is 405", func(t *testing.T) {
		for _, tc := range []struct{ method, path string }{
			{http.MethodPut, pathAllProviders},
			{http.MethodDelete, pathCommandCodeUsage},
			{http.MethodPatch, pathOpenCodeUsage},
			{http.MethodPut, pathOpenKodoUsage},
			{http.MethodPut, pathDeepSeekUsage},
		} {
			status, _ := mccCall(t, tc.method, tc.path, nil, nil, cfg)
			if status != http.StatusMethodNotAllowed {
				t.Errorf("%s %s: status = %d, want 405", tc.method, tc.path, status)
			}
		}
	})
}

func TestHandleManagement_OpenKodoPostOverridePrecedenceAndNoPersistence(t *testing.T) {
	mccRestoreGlobals(t)
	upstream := newFakeProviders(t)
	SetDefaultHTTPClient(upstream.server.Client())

	cfg := mccTestConfig(t, upstream.server.URL)
	cfg.OpenKodoCreds = []Credential{{APIKey: "openkodo-good-config-0001"}}

	body, err := json.Marshal(map[string]any{
		"openkodo_api_keys": []string{"openkodo-bad-post-0001"},
		"openkodo_api_key":  "openkodo-good-scalar-0001",
	})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	status, respBody := mccCall(t, http.MethodPost, pathOpenKodoUsage, body, nil, cfg)
	if status != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502 (list override with a bad key should win; body=%s)", status, respBody)
	}
	got := mccProviderAccounts(t, respBody)
	if len(got.Accounts) != 1 || got.Accounts[0].KeyID != MaskAPIKey("openkodo-bad-post-0001") {
		t.Errorf("accounts = %+v, want the list override key", got.Accounts)
	}

	calls := upstream.callsFor(ProviderOpenKodo)
	if len(calls) == 0 || calls[len(calls)-1].auth != "Bearer openkodo-bad-post-0001" {
		t.Errorf("openkodo upstream calls = %+v, want the list override key", calls)
	}
	if len(cfg.OpenKodoCreds) != 1 || cfg.OpenKodoCreds[0].APIKey != "openkodo-good-config-0001" {
		t.Errorf("POST override persisted into config: %+v", cfg.OpenKodoCreds)
	}

	// A subsequent GET uses the config credential again, not the override.
	status, respBody = mccCall(t, http.MethodGet, pathOpenKodoUsage, nil, nil, cfg)
	if status != http.StatusOK {
		t.Fatalf("GET after override: status = %d, want 200 (body=%s)", status, respBody)
	}
	got = mccProviderAccounts(t, respBody)
	if len(got.Accounts) != 1 || got.Accounts[0].KeyID != MaskAPIKey("openkodo-good-config-0001") {
		t.Errorf("GET after override accounts = %+v, want the config key", got.Accounts)
	}
}

// ---------------------------------------------------------------------------
// Per-provider handler matrix.
// ---------------------------------------------------------------------------

// providerMatrixCase describes one provider endpoint for the shared matrix.
type providerMatrixCase struct {
	name     string
	provider string
	path     string
	// credsField is the POST body field carrying the credential list.
	credsField string
	assign     func(cfg *PluginConfig, creds []Credential)
	noCreds    string // local-missing error prefix
	check      func(t *testing.T, acc Account)
}

func providerMatrixCases() []providerMatrixCase {
	checkCommandCode := func(t *testing.T, acc Account) {
		t.Helper()
		if acc.Plan == nil {
			t.Error("plan missing")
		}
		if acc.Credits == nil {
			t.Fatal("credits missing")
		}
		if acc.Credits.Monthly != "100.00" || acc.Credits.Opensource != "0.00" || acc.Credits.Available != "100.00" {
			t.Errorf("credits = %+v", acc.Credits)
		}
		if acc.Windows == nil || acc.Windows.Rolling5h == nil || acc.Windows.Weekly == nil {
			t.Fatalf("windows = %+v", acc.Windows)
		}
		if acc.Windows.Monthly == nil {
			t.Error("monthly window missing (billing summary not applied)")
		}
		if acc.Windows.Rolling5h.Percent != 10 {
			t.Errorf("rolling percent = %v, want 10", acc.Windows.Rolling5h.Percent)
		}
		if acc.Windows.Rolling5h.Used != "10.00" || acc.Windows.Rolling5h.Cap != "100.00" {
			t.Errorf("rolling money = %q/%q", acc.Windows.Rolling5h.Used, acc.Windows.Rolling5h.Cap)
		}
	}

	checkOpenCode := func(t *testing.T, acc Account) {
		t.Helper()
		if acc.Windows == nil || acc.Windows.Rolling5h == nil || acc.Windows.Weekly == nil || acc.Windows.Monthly == nil {
			t.Fatalf("windows = %+v", acc.Windows)
		}
		if acc.Windows.Rolling5h.Percent != 10 || acc.Windows.Weekly.Percent != 20 || acc.Windows.Monthly.Percent != 30 {
			t.Errorf("percents = %v/%v/%v", acc.Windows.Rolling5h.Percent, acc.Windows.Weekly.Percent, acc.Windows.Monthly.Percent)
		}
		if acc.Windows.Rolling5h.Used != "" {
			t.Errorf("opencode window carries money %q, want omitted", acc.Windows.Rolling5h.Used)
		}
		if acc.Credits != nil || acc.Plan != nil {
			t.Errorf("opencode account must not carry commandcode plan/credits: %+v", acc)
		}
	}

	checkOpenKodo := func(t *testing.T, acc Account) {
		t.Helper()
		if acc.Plan == nil || acc.Plan.Name != "Pro" || acc.Plan.Code != "pro" {
			t.Errorf("plan = %+v, want Pro/pro", acc.Plan)
		}
		if acc.Windows == nil || acc.Windows.Rolling5h == nil || acc.Windows.Weekly == nil || acc.Windows.Monthly == nil {
			t.Fatalf("windows = %+v, want all three", acc.Windows)
		}
		if acc.Windows.Rolling5h.Percent != 10 || acc.Windows.Weekly.Percent != 20 || acc.Windows.Monthly.Percent != 30 {
			t.Errorf("percents = %v/%v/%v, want 10/20/30",
				acc.Windows.Rolling5h.Percent, acc.Windows.Weekly.Percent, acc.Windows.Monthly.Percent)
		}
		if acc.OpenKodo == nil {
			t.Fatal("openkodo details missing")
		}
		if acc.OpenKodo.Requests5h != 10 || acc.OpenKodo.Requests7d != 50 || acc.OpenKodo.RequestsLimit5h != 1000 {
			t.Errorf("openkodo requests = %+v", acc.OpenKodo)
		}
		if acc.OpenKodo.ModelWindow == nil || acc.OpenKodo.ModelWindow.Model != "kodo-pro" ||
			acc.OpenKodo.ModelWindow.Used != 5 || acc.OpenKodo.ModelWindow.Limit != 100 {
			t.Errorf("openkodo model_window = %+v", acc.OpenKodo.ModelWindow)
		}
		if len(acc.OpenKodo.ModelWindows) != 2 {
			t.Errorf("openkodo model_windows = %+v, want 2", acc.OpenKodo.ModelWindows)
		}
		if acc.Credits != nil || acc.Balance != nil || acc.Spend != nil {
			t.Errorf("openkodo account must not carry other provider data: %+v", acc)
		}
	}

	checkDeepSeek := func(t *testing.T, acc Account) {
		t.Helper()
		if acc.Balance == nil {
			t.Fatal("balance missing")
		}
		if !acc.Balance.Available {
			t.Error("balance.available = false, want true")
		}
		if len(acc.Balance.Entries) != 1 {
			t.Fatalf("balance entries = %+v", acc.Balance.Entries)
		}
		entry := acc.Balance.Entries[0]
		if entry.Currency != "CNY" || entry.Symbol != "¥" || entry.Total != "53.57" || entry.Granted != "10.00" || entry.ToppedUp != "43.57" {
			t.Errorf("balance entry = %+v", entry)
		}
		if acc.Balance.PrimaryCurrency != "CNY" {
			t.Errorf("primary currency = %q", acc.Balance.PrimaryCurrency)
		}
		if acc.Spend == nil {
			t.Fatal("spend missing")
		}
		if acc.Spend.Basis != spendBasisBalanceDelta {
			t.Errorf("spend basis = %q", acc.Spend.Basis)
		}
		if acc.Spend.Currency != "CNY" || acc.Spend.Symbol != "¥" {
			t.Errorf("spend currency/symbol = %q/%q", acc.Spend.Currency, acc.Spend.Symbol)
		}
		if acc.Spend.Today == "" || acc.Spend.Last7d == "" || acc.Spend.Last30d == "" {
			t.Errorf("spend windows incomplete: %+v", acc.Spend)
		}
		if acc.Windows != nil || acc.Plan != nil || acc.Credits != nil {
			t.Errorf("deepseek account must not carry commandcode windows: %+v", acc)
		}
	}

	return []providerMatrixCase{
		{
			name:       "commandcode",
			provider:   ProviderCommandCode,
			path:       pathCommandCodeUsage,
			credsField: "commandcode_api_keys",
			assign: func(cfg *PluginConfig, creds []Credential) {
				cfg.CommandCodeCreds = creds
			},
			noCreds: "no commandcode",
			check:   checkCommandCode,
		},
		{
			name:       "opencode",
			provider:   ProviderOpenCode,
			path:       pathOpenCodeUsage,
			credsField: "opencode_api_keys",
			assign: func(cfg *PluginConfig, creds []Credential) {
				cfg.OpenCodeCreds = creds
			},
			noCreds: "no opencode",
			check:   checkOpenCode,
		},
		{
			name:       "openkodo",
			provider:   ProviderOpenKodo,
			path:       pathOpenKodoUsage,
			credsField: "openkodo_api_keys",
			assign: func(cfg *PluginConfig, creds []Credential) {
				cfg.OpenKodoCreds = creds
			},
			noCreds: "no openkodo",
			check:   checkOpenKodo,
		},
		{
			name:       "deepseek",
			provider:   ProviderDeepSeek,
			path:       pathDeepSeekUsage,
			credsField: "deepseek_api_keys",
			assign: func(cfg *PluginConfig, creds []Credential) {
				cfg.DeepSeekCreds = creds
			},
			noCreds: "no deepseek",
			check:   checkDeepSeek,
		},
	}
}

func TestHandleManagement_ProviderMatrix(t *testing.T) {
	mccRestoreGlobals(t)
	upstream := newFakeProviders(t)
	SetDefaultHTTPClient(upstream.server.Client())

	for _, tc := range providerMatrixCases() {
		t.Run(tc.name, func(t *testing.T) {
			good := []string{tc.name + "-good-0000000001", tc.name + "-good-0000000002"}
			// Distinct prefix/suffix so the masked key_id cannot collide with a
			// good key's key_id.
			bad := []string{tc.name + "-bad-key-zzzzzzz9"}

			t.Run("two good credentials give two cards", func(t *testing.T) {
				cfg := mccTestConfig(t, upstream.server.URL)
				tc.assign(cfg, []Credential{{APIKey: good[0], Label: "主号"}, {APIKey: good[1]}})

				status, body := mccCall(t, http.MethodGet, tc.path, nil, nil, cfg)
				if status != http.StatusOK {
					t.Fatalf("status = %d, want 200 (body=%s)", status, body)
				}
				got := mccProviderAccounts(t, body)
				if !got.OK {
					t.Error("ok = false, want true")
				}
				if got.Provider != providerLabel(tc.provider) {
					t.Errorf("provider = %q, want %q", got.Provider, providerLabel(tc.provider))
				}
				if len(got.Accounts) != 2 {
					t.Fatalf("accounts = %d, want 2", len(got.Accounts))
				}
				if got.Accounts[0].Label != "主号" {
					t.Errorf("label override lost: %q", got.Accounts[0].Label)
				}
				if got.Accounts[1].Label != MaskAPIKey(good[1]) {
					t.Errorf("label fallback = %q, want %q", got.Accounts[1].Label, MaskAPIKey(good[1]))
				}
				for i, acc := range got.Accounts {
					if acc.KeyID != MaskAPIKey(good[i]) {
						t.Errorf("account[%d].key_id = %q, want %q", i, acc.KeyID, MaskAPIKey(good[i]))
					}
					if !acc.OK || acc.State != StateOnline {
						t.Errorf("account[%d] = ok:%v state:%q err:%q", i, acc.OK, acc.State, acc.Error)
					}
					if acc.AsOf != got.UpdatedAt {
						t.Errorf("account[%d].as_of = %q, want %q", i, acc.AsOf, got.UpdatedAt)
					}
					if acc.Error != "" {
						t.Errorf("account[%d].error = %q, want empty", i, acc.Error)
					}
					tc.check(t, acc)
				}
			})

			t.Run("one bad credential is isolated", func(t *testing.T) {
				cfg := mccTestConfig(t, upstream.server.URL)
				tc.assign(cfg, []Credential{{APIKey: good[0]}, {APIKey: good[1]}, {APIKey: bad[0]}})

				status, body := mccCall(t, http.MethodGet, tc.path, nil, nil, cfg)
				if status != http.StatusOK {
					t.Fatalf("status = %d, want 200 (body=%s)", status, body)
				}
				got := mccProviderAccounts(t, body)
				if !got.OK || got.Error != "" {
					t.Errorf("ok = %v, provider error = %q", got.OK, got.Error)
				}
				if len(got.Accounts) != 3 {
					t.Fatalf("accounts = %d, want 3", len(got.Accounts))
				}
				for i := 0; i < 2; i++ {
					if !got.Accounts[i].OK {
						t.Errorf("account[%d] should stay healthy: %+v", i, got.Accounts[i])
					}
				}
				last := got.Accounts[2]
				if last.OK {
					t.Error("bad account reports ok = true")
				}
				if last.State != StateError {
					t.Errorf("bad account state = %q, want %q", last.State, StateError)
				}
				if last.StatusCode != http.StatusUnauthorized {
					t.Errorf("bad account status_code = %d, want 401", last.StatusCode)
				}
				if !strings.Contains(last.Error, "401") {
					t.Errorf("bad account error = %q, want the 401 hint", last.Error)
				}
				// The upstream body echoed the raw credential; it must never
				// reach our response.
				if strings.Contains(last.Error, "secret-marker") || strings.Contains(string(body), "secret-marker") {
					t.Error("response echoed the upstream body")
				}
				if strings.Contains(string(body), bad[0]) {
					t.Error("response echoed the raw credential")
				}
			})

			t.Run("all credentials bad is 502", func(t *testing.T) {
				cfg := mccTestConfig(t, upstream.server.URL)
				tc.assign(cfg, []Credential{{APIKey: bad[0]}})

				status, body := mccCall(t, http.MethodGet, tc.path, nil, nil, cfg)
				if status != http.StatusBadGateway {
					t.Fatalf("status = %d, want 502 (body=%s)", status, body)
				}
				got := mccProviderAccounts(t, body)
				if got.OK {
					t.Error("ok = true, want false")
				}
				if got.Error == "" {
					t.Error("provider error is empty on total failure")
				}
				if len(got.Accounts) != 1 {
					t.Errorf("accounts = %d, want 1", len(got.Accounts))
				}
			})

			t.Run("no credentials is 400 with the local prefix", func(t *testing.T) {
				cfg := mccTestConfig(t, upstream.server.URL)

				status, body := mccCall(t, http.MethodGet, tc.path, nil, nil, cfg)
				if status != http.StatusBadRequest {
					t.Fatalf("status = %d, want 400 (body=%s)", status, body)
				}
				got := mccProviderAccounts(t, body)
				if got.OK {
					t.Error("ok = true, want false")
				}
				if !strings.HasPrefix(got.Error, tc.noCreds) {
					t.Errorf("error = %q, want prefix %q", got.Error, tc.noCreds)
				}
				if len(got.Accounts) != 0 {
					t.Errorf("accounts = %d, want 0", len(got.Accounts))
				}
				if !isLocalCredentialError(got.Error) {
					t.Errorf("isLocalCredentialError(%q) = false", got.Error)
				}
			})

			t.Run("post override wins over config", func(t *testing.T) {
				cfg := mccTestConfig(t, upstream.server.URL)
				tc.assign(cfg, []Credential{{APIKey: good[0]}})

				status, body := mccCall(t, http.MethodPost, tc.path, mccPostBody(tc.credsField, []string{bad[0]}), nil, cfg)
				if status != http.StatusBadGateway {
					t.Fatalf("status = %d, want 502 (body=%s)", status, body)
				}
				got := mccProviderAccounts(t, body)
				if len(got.Accounts) != 1 {
					t.Fatalf("accounts = %d, want 1", len(got.Accounts))
				}
				if got.Accounts[0].KeyID != MaskAPIKey(bad[0]) {
					t.Errorf("key_id = %q, want the overridden key %q", got.Accounts[0].KeyID, MaskAPIKey(bad[0]))
				}
				if got.Accounts[0].KeyID == MaskAPIKey(good[0]) {
					t.Error("config credential leaked into an overridden request")
				}
			})

			t.Run("post scalar legacy field is accepted", func(t *testing.T) {
				cfg := mccTestConfig(t, upstream.server.URL)
				field := strings.TrimSuffix(tc.credsField, "s")
				body, err := json.Marshal(map[string]any{field: good[0]})
				if err != nil {
					t.Fatalf("marshal: %v", err)
				}
				status, respBody := mccCall(t, http.MethodPost, tc.path, body, nil, cfg)
				if status != http.StatusOK {
					t.Fatalf("status = %d, want 200 (body=%s)", status, respBody)
				}
				got := mccProviderAccounts(t, respBody)
				if len(got.Accounts) != 1 || got.Accounts[0].KeyID != MaskAPIKey(good[0]) {
					t.Errorf("accounts = %+v", got.Accounts)
				}
			})

			t.Run("get never accepts credentials from the query string", func(t *testing.T) {
				cfg := mccTestConfig(t, upstream.server.URL)
				query := map[string][]string{
					tc.credsField:                          {good[0]},
					strings.TrimSuffix(tc.credsField, "s"): {good[0]},
					"session_token":                        {"query-session-token-value"},
				}
				status, body := mccCall(t, http.MethodGet, tc.path, nil, query, cfg)
				if status != http.StatusBadRequest {
					t.Fatalf("status = %d, want 400 (body=%s)", status, body)
				}
				got := mccProviderAccounts(t, body)
				if !strings.HasPrefix(got.Error, tc.noCreds) {
					t.Errorf("error = %q, want the local-missing prefix", got.Error)
				}
				if strings.Contains(string(body), "query-session-token-value") || strings.Contains(string(body), good[0]) {
					t.Error("query-string secret leaked into the response")
				}
			})
		})
	}
}

// TestHandleManagement_CommandCodeSessionCookie covers the legacy cookie path:
// a session token without any API key still produces exactly one card.
func TestHandleManagement_CommandCodeSessionCookie(t *testing.T) {
	mccRestoreGlobals(t)
	upstream := newFakeProviders(t)
	SetDefaultHTTPClient(upstream.server.Client())

	const token = "cc-cookie-good-session-token"
	cfg := mccTestConfig(t, upstream.server.URL)
	cfg.SessionToken = token

	status, body := mccCall(t, http.MethodGet, pathCommandCodeUsage, nil, nil, cfg)
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body=%s)", status, body)
	}
	got := mccProviderAccounts(t, body)
	if !got.OK {
		t.Fatalf("ok = false: %q", got.Error)
	}
	if len(got.Accounts) != 1 {
		t.Fatalf("accounts = %d, want 1", len(got.Accounts))
	}
	acc := got.Accounts[0]
	if acc.Label != "session token" {
		t.Errorf("label = %q, want %q", acc.Label, "session token")
	}
	if acc.KeyID != MaskAPIKey(token) {
		t.Errorf("key_id = %q, want %q", acc.KeyID, MaskAPIKey(token))
	}
	if !acc.OK || acc.Plan == nil {
		t.Errorf("account = %+v", acc)
	}

	calls := upstream.callsFor(ProviderCommandCode)
	if len(calls) == 0 {
		t.Fatal("no commandcode upstream call recorded")
	}
	if calls[0].path != "/internal/billing/credits" {
		t.Errorf("first call path = %q, want the cookie endpoint", calls[0].path)
	}
	if !strings.Contains(calls[0].cookie, "__Secure-commandcode_prod_.session_token="+token) {
		t.Errorf("cookie = %q, want the session cookie", calls[0].cookie)
	}

	// The raw session token must never appear in the response.
	if strings.Contains(string(body), token) {
		t.Error("response echoed the raw session token")
	}
}

// TestHandleManagement_DeepSeekStateAndRedaction covers the DeepSeek specifics:
// balance + derived spend from a temp state dir, and a 401 that never echoes
// the upstream body.
func TestHandleManagement_DeepSeekStateAndRedaction(t *testing.T) {
	mccRestoreGlobals(t)
	upstream := newFakeProviders(t)
	SetDefaultHTTPClient(upstream.server.Client())

	cfg := mccTestConfig(t, upstream.server.URL)
	badKey := "ds-bad-00000000401"
	cfg.DeepSeekCreds = []Credential{{APIKey: "ds-good-00000000001", Label: "官方主号"}, {APIKey: badKey}}

	status, body := mccCall(t, http.MethodGet, pathDeepSeekUsage, nil, nil, cfg)
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body=%s)", status, body)
	}
	got := mccProviderAccounts(t, body)
	if len(got.Accounts) != 2 {
		t.Fatalf("accounts = %d, want 2", len(got.Accounts))
	}

	good := got.Accounts[0]
	if !good.OK || good.State != StateOnline {
		t.Fatalf("good account = %+v", good)
	}
	if good.Balance == nil || good.Spend == nil {
		t.Fatal("good account is missing balance/spend")
	}
	if good.LastSuccess == "" {
		t.Error("last_success not recorded")
	}

	// The state dir must actually hold the history file after a success.
	stateDir := cfg.StateDir
	if _, err := os.Stat(filepath.Join(stateDir, deepSeekHistoryFileName)); err != nil {
		t.Errorf("history file not written to the temp state dir: %v", err)
	}

	bad := got.Accounts[1]
	if bad.OK || bad.State != StateError || bad.StatusCode != http.StatusUnauthorized {
		t.Errorf("bad account = %+v", bad)
	}
	if bad.Balance != nil || bad.Spend != nil {
		t.Errorf("failed account fabricated balance/spend: %+v", bad)
	}
	if strings.Contains(bad.Error, "secret-marker") || strings.Contains(string(body), "secret-marker") {
		t.Error("401 echoed the upstream body")
	}
	if strings.Contains(string(body), badKey) {
		t.Error("response echoed the raw key")
	}
}

// ---------------------------------------------------------------------------
// /all (four providers).
// ---------------------------------------------------------------------------

// allTestConfig wires one credential per provider against the fake upstream.
func allTestConfig(t *testing.T, upstreamURL string) *PluginConfig {
	t.Helper()
	cfg := mccTestConfig(t, upstreamURL)
	cfg.CommandCodeCreds = []Credential{{APIKey: "cc-good-00000000001", Label: "主号"}, {APIKey: "cc-good-00000000002"}}
	cfg.OpenCodeCreds = []Credential{{APIKey: "oc-good-00000000001"}}
	cfg.OpenKodoCreds = []Credential{{APIKey: "openkodo-good-00000000001"}}
	cfg.DeepSeekCreds = []Credential{{APIKey: "ds-good-00000000001", Label: "官方主号"}}
	return cfg
}

func TestHandleManagement_AllProviders(t *testing.T) {
	mccRestoreGlobals(t)
	upstream := newFakeProviders(t)
	SetDefaultHTTPClient(upstream.server.Client())

	t.Run("all four providers are present with their accounts", func(t *testing.T) {
		cfg := allTestConfig(t, upstream.server.URL)

		status, body := mccCall(t, http.MethodGet, pathAllProviders, nil, nil, cfg)
		if status != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body=%s)", status, body)
		}
		got := mccAllProviders(t, body)
		if !got.OK {
			t.Errorf("ok = false, errors = %+v", got.Errors)
		}
		if len(got.Errors) != 0 {
			t.Errorf("errors = %+v, want none", got.Errors)
		}
		wantCounts := map[string]int{
			ProviderCommandCode: 2,
			ProviderOpenCode:    1,
			ProviderOpenKodo:    1,
			ProviderDeepSeek:    1,
		}
		if len(got.Providers) != len(wantCounts) {
			t.Fatalf("providers = %d, want %d", len(got.Providers), len(wantCounts))
		}
		for provider, wantCount := range wantCounts {
			entry, ok := got.Providers[provider]
			if !ok {
				t.Errorf("provider %q missing from the response", provider)
				continue
			}
			if !entry.OK {
				t.Errorf("%s: ok = false (%q)", provider, entry.Error)
			}
			if entry.Provider != providerLabel(provider) {
				t.Errorf("%s: label = %q, want %q", provider, entry.Provider, providerLabel(provider))
			}
			if len(entry.Accounts) != wantCount {
				t.Errorf("%s: accounts = %d, want %d", provider, len(entry.Accounts), wantCount)
			}
			if entry.UpdatedAt != got.UpdatedAt {
				t.Errorf("%s: updated_at = %q, want %q", provider, entry.UpdatedAt, got.UpdatedAt)
			}
		}
	})

	t.Run("one failing provider leaves the others intact", func(t *testing.T) {
		cfg := allTestConfig(t, upstream.server.URL)
		cfg.CommandCodeCreds = []Credential{{APIKey: "cc-bad-00000000001"}}

		status, body := mccCall(t, http.MethodGet, pathAllProviders, nil, nil, cfg)
		if status != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body=%s)", status, body)
		}
		got := mccAllProviders(t, body)
		if !got.OK {
			t.Error("ok = false, want true (two providers still work)")
		}
		if _, ok := got.Errors[ProviderCommandCode]; !ok {
			t.Errorf("errors = %+v, want a commandcode entry", got.Errors)
		}
		if len(got.Errors) != 1 {
			t.Errorf("errors = %+v, want exactly one entry", got.Errors)
		}
		if got.Providers[ProviderCommandCode].OK {
			t.Error("commandcode reported ok = true")
		}
		if got.Providers[ProviderCommandCode].Error == "" {
			t.Error("commandcode provider error is empty")
		}
		if !got.Providers[ProviderOpenCode].OK || len(got.Providers[ProviderOpenCode].Accounts) != 1 {
			t.Errorf("opencode was damaged: %+v", got.Providers[ProviderOpenCode])
		}
		if !got.Providers[ProviderOpenKodo].OK || len(got.Providers[ProviderOpenKodo].Accounts) != 1 {
			t.Errorf("openkodo was damaged: %+v", got.Providers[ProviderOpenKodo])
		}
		if !got.Providers[ProviderDeepSeek].OK || len(got.Providers[ProviderDeepSeek].Accounts) != 1 {
			t.Errorf("deepseek was damaged: %+v", got.Providers[ProviderDeepSeek])
		}
	})

	t.Run("all providers missing credentials is 400", func(t *testing.T) {
		cfg := mccTestConfig(t, upstream.server.URL)

		status, body := mccCall(t, http.MethodGet, pathAllProviders, nil, nil, cfg)
		if status != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400 (body=%s)", status, body)
		}
		got := mccAllProviders(t, body)
		if got.OK {
			t.Error("ok = true, want false")
		}
		if len(got.Providers) != 4 {
			t.Errorf("providers = %d, want 4", len(got.Providers))
		}
		for provider, entry := range got.Providers {
			if len(entry.Accounts) != 0 {
				t.Errorf("%s: accounts = %d, want 0", provider, len(entry.Accounts))
			}
		}
		wantPrefix := map[string]string{
			ProviderCommandCode: "no commandcode",
			ProviderOpenCode:    "no opencode",
			ProviderOpenKodo:    "no openkodo",
			ProviderDeepSeek:    "no deepseek",
		}
		if len(got.Errors) != len(wantPrefix) {
			t.Fatalf("errors = %+v, want %d entries", got.Errors, len(wantPrefix))
		}
		for provider, prefix := range wantPrefix {
			msg, ok := got.Errors[provider]
			if !ok {
				t.Errorf("errors is missing %q", provider)
				continue
			}
			if !strings.HasPrefix(msg, prefix) {
				t.Errorf("errors[%s] = %q, want prefix %q", provider, msg, prefix)
			}
		}
	})

	t.Run("all providers failing upstream is 502", func(t *testing.T) {
		cfg := mccTestConfig(t, upstream.server.URL)
		cfg.CommandCodeCreds = []Credential{{APIKey: "cc-bad-00000000001"}}
		cfg.OpenCodeCreds = []Credential{{APIKey: "oc-bad-00000000001"}}
		cfg.OpenKodoCreds = []Credential{{APIKey: "openkodo-bad-00000000001"}}
		cfg.DeepSeekCreds = []Credential{{APIKey: "ds-bad-00000000001"}}

		status, body := mccCall(t, http.MethodGet, pathAllProviders, nil, nil, cfg)
		if status != http.StatusBadGateway {
			t.Fatalf("status = %d, want 502 (body=%s)", status, body)
		}
		got := mccAllProviders(t, body)
		if got.OK {
			t.Error("ok = true, want false")
		}
		want := []string{ProviderCommandCode, ProviderOpenCode, ProviderOpenKodo, ProviderDeepSeek}
		if len(got.Errors) != len(want) {
			t.Fatalf("errors = %+v, want exactly %d entries", got.Errors, len(want))
		}
		for _, provider := range want {
			if _, ok := got.Errors[provider]; !ok {
				t.Errorf("errors is missing %q", provider)
			}
			if got.Providers[provider] == nil || got.Providers[provider].OK {
				t.Errorf("%s should report ok = false", provider)
			}
		}
		for key := range got.Errors {
			if key != ProviderCommandCode && key != ProviderOpenCode && key != ProviderOpenKodo && key != ProviderDeepSeek {
				t.Errorf("unexpected errors key %q", key)
			}
		}
	})

	t.Run("post overrides apply to every provider", func(t *testing.T) {
		cfg := mccTestConfig(t, upstream.server.URL) // empty config
		body, err := json.Marshal(map[string]any{
			"commandcode_api_keys": []string{"cc-good-00000000001"},
			"opencode_api_keys":    []string{"oc-good-00000000001"},
			"openkodo_api_keys":    []string{"openkodo-good-00000000001"},
			"deepseek_api_keys":    []string{"ds-good-00000000001"},
		})
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}

		status, respBody := mccCall(t, http.MethodPost, pathAllProviders, body, nil, cfg)
		if status != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body=%s)", status, respBody)
		}
		got := mccAllProviders(t, respBody)
		for _, provider := range []string{ProviderCommandCode, ProviderOpenCode, ProviderOpenKodo, ProviderDeepSeek} {
			if !got.Providers[provider].OK || len(got.Providers[provider].Accounts) != 1 {
				t.Errorf("%s = %+v", provider, got.Providers[provider])
			}
		}
		if len(got.Errors) != 0 {
			t.Errorf("errors = %+v, want none", got.Errors)
		}
	})
}

// ---------------------------------------------------------------------------
// Contract guards (recursive scan of the /all payload).
// ---------------------------------------------------------------------------

// bannedAggregateKey matches any key that would express a cross-account
// aggregate. The v0.6.0 contract must not be able to represent one.
var bannedAggregateKey = regexp.MustCompile(`^(total|subtotal|overall|worst|sum)$`)

// walkJSONTree visits every key/value pair of a decoded JSON document.
func walkJSONTree(node any, path string, visit func(parentPath, key string, value any)) {
	switch typed := node.(type) {
	case map[string]any:
		for key, child := range typed {
			visit(path, key, child)
			walkJSONTree(child, path+"."+key, visit)
		}
	case []any:
		for _, child := range typed {
			walkJSONTree(child, path+"[]", visit)
		}
	}
}

func TestManagementResponseContract_AllProviders(t *testing.T) {
	mccRestoreGlobals(t)
	upstream := newFakeProviders(t)
	SetDefaultHTTPClient(upstream.server.Client())

	cfg := allTestConfig(t, upstream.server.URL)
	rawKeys := []string{
		cfg.CommandCodeCreds[0].APIKey,
		cfg.CommandCodeCreds[1].APIKey,
		cfg.OpenCodeCreds[0].APIKey,
		cfg.OpenKodoCreds[0].APIKey,
		cfg.DeepSeekCreds[0].APIKey,
	}
	sessionToken := "cc-cookie-good-contract-token"
	cfg.SessionToken = sessionToken

	status, body := mccCall(t, http.MethodGet, pathAllProviders, nil, nil, cfg)
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body=%s)", status, body)
	}

	var doc any
	if err := json.Unmarshal(body, &doc); err != nil {
		t.Fatalf("decode /all body: %v", err)
	}

	t.Run("no aggregate key anywhere in the JSON tree", func(t *testing.T) {
		whitelisted := 0
		var offenders []string
		walkJSONTree(doc, "", func(parentPath, key string, _ any) {
			if !bannedAggregateKey.MatchString(strings.ToLower(key)) {
				return
			}
			// Frozen-contract exception: DeepSeek's per-currency balance row
			// carries the upstream "total" amount (BalanceEntry.Total in
			// types.go, §4.2 of the plan). It is that one currency's balance,
			// not an aggregate across accounts or currencies.
			if strings.EqualFold(key, "total") && strings.HasSuffix(parentPath, "balance.entries[]") {
				whitelisted++
				return
			}
			offenders = append(offenders, parentPath+"."+key)
		})
		if len(offenders) > 0 {
			t.Errorf("aggregate keys found: %v", offenders)
		}
		if whitelisted == 0 {
			t.Error("guard is vacuous: the DeepSeek balance entries were not exercised")
		}
	})

	t.Run("no raw credential or session token in the body", func(t *testing.T) {
		secrets := append([]string{sessionToken}, rawKeys...)
		for _, secret := range secrets {
			if secret == "" {
				continue
			}
			pattern := regexp.MustCompile(regexp.QuoteMeta(secret))
			if loc := pattern.FindIndex(body); loc != nil {
				t.Errorf("response body leaks %q at offset %d", secret, loc[0])
			}
		}
	})

	t.Run("every account carries the required card fields", func(t *testing.T) {
		accounts := mccDecodeAccounts(t, body, ProviderCommandCode, ProviderOpenCode, ProviderOpenKodo, ProviderDeepSeek)
		total := 0
		for provider, list := range accounts {
			if len(list) == 0 {
				t.Errorf("%s: no accounts decoded", provider)
			}
			for i, acc := range list {
				total++
				for _, field := range []string{"key_id", "label", "ok", "state", "as_of"} {
					value, ok := acc[field]
					if !ok {
						t.Errorf("%s[%d]: missing %q", provider, i, field)
						continue
					}
					if field == "ok" {
						if _, isBool := value.(bool); !isBool {
							t.Errorf("%s[%d].ok = %v, want a bool", provider, i, value)
						}
						continue
					}
					if str, isStr := value.(string); !isStr || strings.TrimSpace(str) == "" {
						t.Errorf("%s[%d].%s = %v, want a non-empty string", provider, i, field, value)
					}
				}
			}
		}
		if total != 5 {
			t.Errorf("scanned %d accounts, want 5", total)
		}
	})
}

func TestIsLocalCredentialError(t *testing.T) {
	tests := []struct {
		msg  string
		want bool
	}{
		{"session_token is required. Configure ...", true},
		{"no commandcode api keys configured. ...", true},
		{"no opencode api keys configured. ...", true},
		{"no openkodo api keys configured. ...", true},
		{"no deepseek api keys configured. ...", true},
		{"all 2 opencode account queries failed: opencode upstream returned 401", false},
		{"commandcode upstream returned 401: check commandcode_api_key", false},
		{"", false},
	}
	for _, tt := range tests {
		if got := isLocalCredentialError(tt.msg); got != tt.want {
			t.Errorf("isLocalCredentialError(%q) = %v, want %v", tt.msg, got, tt.want)
		}
	}
}
