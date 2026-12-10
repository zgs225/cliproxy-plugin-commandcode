package plugin

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// dsTestRestoreHTTP snapshots and restores the package HTTP globals so tests do
// not leak a fake client/caller into their peers.
func dsTestRestoreHTTP(t *testing.T) {
	t.Helper()
	prevClient := defaultHTTPClient
	prevHost := hostCaller
	t.Cleanup(func() {
		defaultHTTPClient = prevClient
		hostCaller = prevHost
	})
}

func TestFetchDeepSeekBalanceRaw(t *testing.T) {
	dsTestRestoreHTTP(t)

	var gotPath, gotAuth, gotAccept, gotUA, gotMethod string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotMethod = r.Method
		gotAuth = r.Header.Get("Authorization")
		gotAccept = r.Header.Get("Accept")
		gotUA = r.Header.Get("User-Agent")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"is_available":true,"balance_infos":[]}`))
	}))
	defer srv.Close()

	body, status, err := FetchDeepSeekBalanceRaw(context.Background(), srv.URL, "sk-test-123456", "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200", status)
	}
	if string(body) != `{"is_available":true,"balance_infos":[]}` {
		t.Errorf("body = %s", body)
	}
	if gotPath != "/user/balance" {
		t.Errorf("path = %q, want /user/balance", gotPath)
	}
	if gotMethod != http.MethodGet {
		t.Errorf("method = %q", gotMethod)
	}
	if gotAuth != "Bearer sk-test-123456" {
		t.Errorf("Authorization = %q", gotAuth)
	}
	if gotAccept != "application/json" {
		t.Errorf("Accept = %q", gotAccept)
	}
	if gotUA != "cliproxy-plugin-commandcode/"+PluginVersion {
		t.Errorf("User-Agent = %q", gotUA)
	}
}

func TestFetchDeepSeekBalanceRaw_Errors(t *testing.T) {
	dsTestRestoreHTTP(t)

	t.Run("empty key is rejected without an upstream call", func(t *testing.T) {
		called := false
		SetHostCaller(func(string, []byte) ([]byte, error) {
			called = true
			return nil, nil
		})
		body, status, err := FetchDeepSeekBalanceRaw(context.Background(), "", "   ", "")
		if err == nil {
			t.Fatal("expected an error for an empty key")
		}
		if status != http.StatusBadRequest {
			t.Errorf("status = %d, want 400", status)
		}
		if body != nil {
			t.Errorf("body = %v, want nil", body)
		}
		if called {
			t.Error("upstream must not be called without a key")
		}
	})

	t.Run("host caller bridge is used and carries the bearer token", func(t *testing.T) {
		var seen HostHTTPRequest
		SetHostCaller(func(method string, payload []byte) ([]byte, error) {
			if method != "host.http.do" {
				t.Errorf("method = %q", method)
			}
			if err := json.Unmarshal(payload, &seen); err != nil {
				t.Fatalf("decode host request: %v", err)
			}
			return OkEnvelope(HostHTTPResponse{
				StatusCode: http.StatusOK,
				Headers:    map[string][]string{"Content-Type": {"application/json"}},
				Body:       []byte(`{"is_available":true,"balance_infos":[{"currency":"CNY","total_balance":"1.00","granted_balance":"0.00","topped_up_balance":"1.00"}]}`),
			})
		})

		body, status, err := FetchDeepSeekBalanceRaw(context.Background(), "https://api.deepseek.com/", "sk-abcdef123456", "cb-1")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if status != http.StatusOK {
			t.Fatalf("status = %d", status)
		}
		if !strings.Contains(string(body), "balance_infos") {
			t.Errorf("body = %s", body)
		}
		if seen.URL != "https://api.deepseek.com/user/balance" {
			t.Errorf("url = %q", seen.URL)
		}
		if seen.Method != http.MethodGet {
			t.Errorf("method = %q", seen.Method)
		}
		if got := seen.Headers["Authorization"]; len(got) != 1 || got[0] != "Bearer sk-abcdef123456" {
			t.Errorf("Authorization = %v", got)
		}
		if seen.HostCallbackID != "cb-1" {
			t.Errorf("host callback id = %q", seen.HostCallbackID)
		}
	})

	t.Run("default base is used when apiBase is empty", func(t *testing.T) {
		var seen HostHTTPRequest
		SetHostCaller(func(_ string, payload []byte) ([]byte, error) {
			_ = json.Unmarshal(payload, &seen)
			return OkEnvelope(HostHTTPResponse{StatusCode: http.StatusOK, Body: []byte(`{}`)})
		})
		if _, _, err := FetchDeepSeekBalanceRaw(context.Background(), "", "sk-abcdef123456", ""); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := DefaultDeepSeekAPIBase + "/user/balance"
		if seen.URL != want {
			t.Errorf("url = %q, want %q", seen.URL, want)
		}
	})
}

func TestParseDeepSeekBalance(t *testing.T) {
	tests := []struct {
		name             string
		raw              string
		wantErr          bool
		wantAvailable    bool
		wantPrimary      string
		wantEntries      []BalanceEntry
		wantEntriesCount int
	}{
		{
			name:          "CNY only as strings",
			raw:           `{"is_available":true,"balance_infos":[{"currency":"CNY","total_balance":"53.57","granted_balance":"10.00","topped_up_balance":"43.57"}]}`,
			wantAvailable: true,
			wantPrimary:   "CNY",
			wantEntries: []BalanceEntry{{
				Currency: "CNY", Symbol: "¥", Total: "53.57", Granted: "10.00", ToppedUp: "43.57",
			}},
		},
		{
			name:          "CNY and USD sorted positive first then by code",
			raw:           `{"is_available":true,"balance_infos":[{"currency":"USD","total_balance":"2.5","granted_balance":"0","topped_up_balance":"2.5"},{"currency":"CNY","total_balance":"110.00","granted_balance":"10.00","topped_up_balance":"100.00"}]}`,
			wantAvailable: true,
			wantPrimary:   "CNY",
			wantEntries: []BalanceEntry{
				{Currency: "CNY", Symbol: "¥", Total: "110.00", Granted: "10.00", ToppedUp: "100.00"},
				{Currency: "USD", Symbol: "$", Total: "2.50", Granted: "0.00", ToppedUp: "2.50"},
			},
		},
		{
			name:          "USD only with a negative total sorts after positive and stays negative",
			raw:           `{"is_available":false,"balance_infos":[{"currency":"USD","total_balance":"-0.05","granted_balance":"0","topped_up_balance":"0"},{"currency":"CNY","total_balance":"0.00","granted_balance":"0.00","topped_up_balance":"0.00"}]}`,
			wantAvailable: false,
			wantPrimary:   "CNY",
			wantEntries: []BalanceEntry{
				{Currency: "CNY", Symbol: "¥", Total: "0.00", Granted: "0.00", ToppedUp: "0.00"},
				{Currency: "USD", Symbol: "$", Total: "-0.05", Granted: "0.00", ToppedUp: "0.00"},
			},
		},
		{
			name:          "money as numbers and integers",
			raw:           `{"is_available":true,"balance_infos":[{"currency":"JPY","total_balance":100,"granted_balance":0,"topped_up_balance":100}]}`,
			wantAvailable: true,
			wantPrimary:   "JPY",
			wantEntries: []BalanceEntry{
				{Currency: "JPY", Symbol: "JPY ", Total: "100.00", Granted: "0.00", ToppedUp: "100.00"},
			},
		},
		{
			name:          "missing is_available defaults to false",
			raw:           `{"balance_infos":[{"currency":"CNY","total_balance":"1.00","granted_balance":"0.00","topped_up_balance":"1.00"}]}`,
			wantAvailable: false,
			wantPrimary:   "CNY",
			wantEntries: []BalanceEntry{
				{Currency: "CNY", Symbol: "¥", Total: "1.00", Granted: "0.00", ToppedUp: "1.00"},
			},
		},
		{
			name:          "all zero falls back to CNY even when USD sorts first alphabetically",
			raw:           `{"is_available":true,"balance_infos":[{"currency":"USD","total_balance":"0.00"},{"currency":"CNY","total_balance":"0.00"}]}`,
			wantPrimary:   "CNY",
			wantAvailable: true,
			wantEntries: []BalanceEntry{
				{Currency: "CNY", Symbol: "¥", Total: "0.00", Granted: "0.00", ToppedUp: "0.00"},
				{Currency: "USD", Symbol: "$", Total: "0.00", Granted: "0.00", ToppedUp: "0.00"},
			},
		},
		{
			name:          "no CNY and no positive falls back to the first entry",
			raw:           `{"is_available":true,"balance_infos":[{"currency":"EUR","total_balance":"0.00"},{"currency":"USD","total_balance":"-1.00"}]}`,
			wantPrimary:   "EUR",
			wantAvailable: true,
			wantEntries: []BalanceEntry{
				{Currency: "EUR", Symbol: "EUR ", Total: "0.00", Granted: "0.00", ToppedUp: "0.00"},
				{Currency: "USD", Symbol: "$", Total: "-1.00", Granted: "0.00", ToppedUp: "0.00"},
			},
		},
		{
			name:          "unparsable row is skipped, valid rows survive",
			raw:           `{"is_available":true,"balance_infos":[{"currency":"CNY","total_balance":"abc"},{"currency":"USD","total_balance":"1.00"}]}`,
			wantPrimary:   "USD",
			wantAvailable: true,
			wantEntries: []BalanceEntry{
				{Currency: "USD", Symbol: "$", Total: "1.00", Granted: "0.00", ToppedUp: "0.00"},
			},
		},
		{
			name:    "empty balance_infos is an error, not zero",
			raw:     `{"is_available":true,"balance_infos":[]}`,
			wantErr: true,
		},
		{
			name:    "missing balance_infos is an error",
			raw:     `{"is_available":true}`,
			wantErr: true,
		},
		{
			name:    "non-JSON body is an error",
			raw:     `<html>blocked</html>`,
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseDeepSeekBalance([]byte(tt.raw))
			if tt.wantErr {
				if err == nil {
					t.Fatalf("expected error, got %+v", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got.Available != tt.wantAvailable {
				t.Errorf("available = %v, want %v", got.Available, tt.wantAvailable)
			}
			if got.PrimaryCurrency != tt.wantPrimary {
				t.Errorf("primary = %q, want %q", got.PrimaryCurrency, tt.wantPrimary)
			}
			if len(got.Entries) != len(tt.wantEntries) {
				t.Fatalf("entries = %d (%+v), want %d", len(got.Entries), got.Entries, len(tt.wantEntries))
			}
			for i, want := range tt.wantEntries {
				if got.Entries[i] != want {
					t.Errorf("entry[%d] = %+v, want %+v", i, got.Entries[i], want)
				}
			}
		})
	}
}

func TestParseDeepSeekBalance_MoneyTypesAgree(t *testing.T) {
	asString := `{"is_available":true,"balance_infos":[{"currency":"CNY","total_balance":"12.34","granted_balance":"1.00","topped_up_balance":"11.34"}]}`
	asNumber := `{"is_available":true,"balance_infos":[{"currency":"CNY","total_balance":12.34,"granted_balance":1,"topped_up_balance":11.34}]}`

	a, err := ParseDeepSeekBalance([]byte(asString))
	if err != nil {
		t.Fatalf("string money: %v", err)
	}
	b, err := ParseDeepSeekBalance([]byte(asNumber))
	if err != nil {
		t.Fatalf("number money: %v", err)
	}
	if len(a.Entries) != 1 || len(b.Entries) != 1 {
		t.Fatalf("entries: %v / %v", a.Entries, b.Entries)
	}
	if a.Entries[0] != b.Entries[0] {
		t.Errorf("string entry %+v != number entry %+v", a.Entries[0], b.Entries[0])
	}
}

// dsTestBalanceServer serves /user/balance keyed by the bearer token.
func dsTestBalanceServer(t *testing.T, handler func(w http.ResponseWriter, r *http.Request, key string)) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		handler(w, r, key)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestQueryDeepSeekAccounts(t *testing.T) {
	dsTestRestoreHTTP(t)

	const bodyOK = `{"is_available":true,"balance_infos":[{"currency":"CNY","total_balance":"53.57","granted_balance":"10.00","topped_up_balance":"43.57"}]}`
	const bodyDisabled = `{"is_available":false,"balance_infos":[{"currency":"CNY","total_balance":"12.00","granted_balance":"0.00","topped_up_balance":"12.00"}]}`
	const bodyZero = `{"is_available":true,"balance_infos":[{"currency":"CNY","total_balance":"0.00","granted_balance":"0.00","topped_up_balance":"0.00"}]}`

	srv := dsTestBalanceServer(t, func(w http.ResponseWriter, r *http.Request, key string) {
		switch key {
		case "sk-good-000000000001":
			_, _ = w.Write([]byte(bodyOK))
		case "sk-disabled-00000002":
			_, _ = w.Write([]byte(bodyDisabled))
		case "sk-zero-00000000003":
			_, _ = w.Write([]byte(bodyZero))
		case "sk-bad-000000000004":
			w.WriteHeader(http.StatusUnauthorized)
			// A hostile upstream body: it must never reach the response.
			_, _ = w.Write([]byte(`{"error":"invalid key sk-bad-000000000004 super-secret"}`))
		case "sk-ratelimit-0000005":
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":"slow down"}`))
		case "sk-servererror-00006":
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`oops`))
		case "sk-notjson-00000007":
			_, _ = w.Write([]byte(`<html>blocked</html>`))
		default:
			w.WriteHeader(http.StatusTeapot)
		}
	})

	creds := []Credential{
		{APIKey: "sk-good-000000000001", Label: "主号"},
		{APIKey: "sk-disabled-00000002"},
		{APIKey: "sk-zero-00000000003", Label: "空号"},
		{APIKey: "sk-bad-000000000004"},
		{APIKey: "sk-ratelimit-0000005"},
		{APIKey: "sk-servererror-00006"},
		{APIKey: "sk-notjson-00000007"},
	}

	dir := t.TempDir()
	store := NewDeepSeekStore(dir, time.Minute, DefaultDeepSeekHistoryDays)
	if err := store.Load(); err != nil {
		t.Fatalf("load store: %v", err)
	}

	now := time.Now()
	accounts := QueryDeepSeekAccounts(context.Background(), srv.URL, creds, store, "", now)
	if len(accounts) != len(creds) {
		t.Fatalf("accounts = %d, want %d", len(accounts), len(creds))
	}

	// Input order must be preserved and each account must carry its own identity.
	for i := range creds {
		wantKeyID := MaskAPIKey(creds[i].APIKey)
		if accounts[i].KeyID != wantKeyID {
			t.Errorf("account[%d].KeyID = %q, want %q", i, accounts[i].KeyID, wantKeyID)
		}
		if accounts[i].AsOf != now.Format(time.RFC3339) {
			t.Errorf("account[%d].AsOf = %q", i, accounts[i].AsOf)
		}
		if accounts[i].Label == "" {
			t.Errorf("account[%d].Label is empty", i)
		}
	}
	if accounts[0].Label != "主号" {
		t.Errorf("label override lost: %q", accounts[0].Label)
	}
	if accounts[1].Label != MaskAPIKey("sk-disabled-00000002") {
		t.Errorf("label fallback = %q", accounts[1].Label)
	}

	type want struct {
		state      string
		statusCode int
		ok         bool
		hasBalance bool
		hasSpend   bool
		errSubstr  string
	}
	wants := []want{
		{state: StateOnline, statusCode: 200, ok: true, hasBalance: true, hasSpend: true},
		{state: StateDisabled, statusCode: 200, ok: true, hasBalance: true, hasSpend: true},
		{state: StateExhausted, statusCode: 200, ok: true, hasBalance: true, hasSpend: true},
		{state: StateError, statusCode: 401, errSubstr: "deepseek upstream returned 401: check deepseek_api_key"},
		{state: StateError, statusCode: 429, errSubstr: "deepseek upstream returned 429"},
		{state: StateError, statusCode: 500, errSubstr: "deepseek upstream returned 500"},
		{state: StateOffline, statusCode: 200, errSubstr: "parse failed"},
	}
	for i, w := range wants {
		acc := accounts[i]
		if acc.State != w.state {
			t.Errorf("account[%d].State = %q, want %q (err=%q)", i, acc.State, w.state, acc.Error)
		}
		if acc.OK != w.ok {
			t.Errorf("account[%d].OK = %v, want %v", i, acc.OK, w.ok)
		}
		if acc.StatusCode != w.statusCode {
			t.Errorf("account[%d].StatusCode = %d, want %d", i, acc.StatusCode, w.statusCode)
		}
		if w.errSubstr != "" && !strings.Contains(acc.Error, w.errSubstr) {
			t.Errorf("account[%d].Error = %q, want substring %q", i, acc.Error, w.errSubstr)
		}
		if w.errSubstr == "" && acc.Error != "" {
			t.Errorf("account[%d].Error = %q, want empty", i, acc.Error)
		}
		if (acc.Balance != nil) != w.hasBalance {
			t.Errorf("account[%d].Balance present = %v, want %v", i, acc.Balance != nil, w.hasBalance)
		}
		if (acc.Spend != nil) != w.hasSpend {
			t.Errorf("account[%d].Spend present = %v, want %v", i, acc.Spend != nil, w.hasSpend)
		}
	}

	// A failed account must never fabricate balances and must never echo the body.
	for _, i := range []int{3, 4, 5, 6} {
		if accounts[i].Balance != nil || accounts[i].Spend != nil {
			t.Errorf("failed account[%d] fabricated balance/spend: %+v / %+v", i, accounts[i].Balance, accounts[i].Spend)
		}
		if strings.Contains(accounts[i].Error, "super-secret") {
			t.Errorf("failed account[%d] echoed the upstream body: %q", i, accounts[i].Error)
		}
	}

	// Successful accounts record their samples and expose a balance-delta spend.
	good := accounts[0]
	if good.Balance.PrimaryCurrency != "CNY" {
		t.Errorf("primary = %q", good.Balance.PrimaryCurrency)
	}
	if good.Spend.Basis != spendBasisBalanceDelta {
		t.Errorf("spend basis = %q", good.Spend.Basis)
	}
	if good.Spend.Currency != "CNY" || good.Spend.Symbol != "¥" {
		t.Errorf("spend currency/symbol = %q/%q", good.Spend.Currency, good.Spend.Symbol)
	}
	if good.LastSuccess != now.UTC().Format(time.RFC3339) {
		t.Errorf("last_success = %q, want %q", good.LastSuccess, now.UTC().Format(time.RFC3339))
	}
	if got := store.LastSuccess(MaskAPIKey("sk-good-000000000001")); got == "" {
		t.Error("store did not record the successful sample")
	}
	if got := store.LastSuccess(MaskAPIKey("sk-bad-000000000004")); got != "" {
		t.Errorf("failed account recorded a success: %q", got)
	}
}

func TestQueryDeepSeekAccounts_KeepsLastSuccessOnFailure(t *testing.T) {
	dsTestRestoreHTTP(t)

	var fail atomic.Bool
	srv := dsTestBalanceServer(t, func(w http.ResponseWriter, r *http.Request, key string) {
		if fail.Load() {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		_, _ = w.Write([]byte(`{"is_available":true,"balance_infos":[{"currency":"CNY","total_balance":"8.00","granted_balance":"0.00","topped_up_balance":"8.00"}]}`))
	})

	store := NewDeepSeekStore(t.TempDir(), time.Minute, DefaultDeepSeekHistoryDays)
	if err := store.Load(); err != nil {
		t.Fatalf("load: %v", err)
	}
	creds := []Credential{{APIKey: "sk-first-00000000001"}}

	first := time.Now().Add(-time.Hour)
	okAccounts := QueryDeepSeekAccounts(context.Background(), srv.URL, creds, store, "", first)
	if len(okAccounts) != 1 || !okAccounts[0].OK {
		t.Fatalf("first query: %+v", okAccounts)
	}
	lastSuccess := okAccounts[0].LastSuccess
	if lastSuccess == "" {
		t.Fatal("last_success not set after a successful query")
	}

	fail.Store(true)
	failed := QueryDeepSeekAccounts(context.Background(), srv.URL, creds, store, "", time.Now())
	if len(failed) != 1 {
		t.Fatalf("accounts = %d", len(failed))
	}
	if failed[0].State != StateError {
		t.Errorf("state = %q, want error", failed[0].State)
	}
	if failed[0].LastSuccess != lastSuccess {
		t.Errorf("last_success = %q, want %q", failed[0].LastSuccess, lastSuccess)
	}
	if failed[0].Balance != nil || failed[0].Spend != nil {
		t.Errorf("failure fabricated data: %+v", failed[0])
	}
}

func TestQueryDeepSeekAccounts_EmptyCredentialAndTransportError(t *testing.T) {
	dsTestRestoreHTTP(t)

	closed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	closedURL := closed.URL
	closed.Close() // transport error on every request

	store := NewDeepSeekStore(t.TempDir(), time.Minute, DefaultDeepSeekHistoryDays)
	_ = store.Load()

	accounts := QueryDeepSeekAccounts(context.Background(), closedURL, []Credential{{APIKey: ""}, {APIKey: "sk-abcdef123456"}}, store, "", time.Now())
	if len(accounts) != 2 {
		t.Fatalf("accounts = %d", len(accounts))
	}
	if accounts[0].State != StateError || accounts[0].StatusCode != http.StatusBadRequest {
		t.Errorf("empty credential = %+v", accounts[0])
	}
	if !strings.Contains(accounts[0].Error, "missing deepseek_api_key") {
		t.Errorf("error = %q", accounts[0].Error)
	}
	if accounts[1].State != StateOffline {
		t.Errorf("transport error state = %q, want offline", accounts[1].State)
	}
	if accounts[1].Balance != nil {
		t.Error("transport error fabricated a balance")
	}
}

func TestDeepSeekCreditExhausted(t *testing.T) {
	tests := []struct {
		body string
		want bool
	}{
		{"insufficient balance", true},
		{"Insufficient Balance, please top up", true},
		{"余额不足", true},
		{"账户欠费", true},
		{`{"error":"rate limit exceeded"}`, false},
		{"", false},
	}
	for _, tt := range tests {
		if got := deepSeekCreditExhausted(tt.body); got != tt.want {
			t.Errorf("deepSeekCreditExhausted(%q) = %v, want %v", tt.body, got, tt.want)
		}
	}
}

func TestDeepSeekParseRetryAfter(t *testing.T) {
	now := time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)
	tests := []struct {
		name   string
		header string
		want   time.Duration
		ok     bool
	}{
		{name: "seconds", header: "120", want: 120 * time.Second, ok: true},
		{name: "zero seconds", header: "0", want: 0, ok: true},
		{name: "http date in the future", header: "Wed, 04 Mar 2026 05:08:07 GMT", want: 2 * time.Minute, ok: true},
		{name: "http date in the past clamps to zero", header: "Wed, 04 Mar 2026 05:00:00 GMT", want: 0, ok: true},
		{name: "absent", header: "", ok: false},
		{name: "garbage", header: "soon", ok: false},
		{name: "negative", header: "-5", ok: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			header := http.Header{}
			if tt.header != "" {
				header.Set("Retry-After", tt.header)
			}
			got, ok := deepSeekParseRetryAfter(header, now)
			if ok != tt.ok {
				t.Fatalf("ok = %v, want %v", ok, tt.ok)
			}
			if ok && got != tt.want {
				t.Errorf("duration = %v, want %v", got, tt.want)
			}
		})
	}

	// A nil header must not panic.
	if _, ok := deepSeekParseRetryAfter(nil, now); ok {
		t.Error("nil header must not produce a delay")
	}
}

func TestDeepSeekBackoffDelay(t *testing.T) {
	now := time.Now()
	empty := http.Header{}

	// Exponential growth with ±25% jitter, capped at 15 minutes.
	for attempt := 1; attempt <= 12; attempt++ {
		got := deepSeekBackoffDelay(attempt, empty, now)
		base := deepSeekBackoffBase
		for i := 1; i < attempt && base < deepSeekBackoffMax; i++ {
			base *= 2
		}
		if base > deepSeekBackoffMax {
			base = deepSeekBackoffMax
		}
		lo := time.Duration(float64(base) * 0.75)
		hi := time.Duration(float64(base) * 1.25)
		if got < lo || got > hi {
			t.Errorf("attempt %d: delay = %v, want within [%v, %v]", attempt, got, lo, hi)
		}
	}

	// Retry-After wins over the exponential ladder.
	header := http.Header{}
	header.Set("Retry-After", "42")
	if got := deepSeekBackoffDelay(9, header, now); got != 42*time.Second {
		t.Errorf("retry-after delay = %v, want 42s", got)
	}
}

func TestDeepSeekSampler(t *testing.T) {
	dsTestRestoreHTTP(t)
	t.Cleanup(StopDeepSeekSampler)

	var (
		mu       sync.Mutex
		requests []string
		inFlight int32
		maxIn    int32
	)
	srv := dsTestBalanceServer(t, func(w http.ResponseWriter, r *http.Request, key string) {
		cur := atomic.AddInt32(&inFlight, 1)
		for {
			old := atomic.LoadInt32(&maxIn)
			if cur <= old || atomic.CompareAndSwapInt32(&maxIn, old, cur) {
				break
			}
		}
		mu.Lock()
		requests = append(requests, key)
		mu.Unlock()
		time.Sleep(5 * time.Millisecond)
		atomic.AddInt32(&inFlight, -1)
		_, _ = w.Write([]byte(`{"is_available":true,"balance_infos":[{"currency":"CNY","total_balance":"7.00","granted_balance":"0.00","topped_up_balance":"7.00"}]}`))
	})

	dir := t.TempDir()
	cfg := NewPlugin().Config()
	if err := cfg.UpdateFromYAML([]byte(fmt.Sprintf("deepseek_api_keys:\n  - sk-sampler-0000001\n  - sk-sampler-0000002\ndeepseek_api_base: %q\nstate_dir: %q\ndeepseek_sample_interval: 1m\n", srv.URL, dir))); err != nil {
		t.Fatalf("config: %v", err)
	}

	StartDeepSeekSampler(cfg)
	waitFor(t, 3*time.Second, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(requests) >= 2
	})

	// Idempotency: a second Start must not double the sampler.
	StartDeepSeekSampler(cfg)
	waitFor(t, 3*time.Second, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(requests) >= 4
	})

	store := NewDeepSeekStore(dir, cfg.GetPointGranularity(), cfg.GetHistoryDays())
	if err := store.Load(); err != nil {
		t.Fatalf("load: %v", err)
	}
	if got := store.LastSuccess(MaskAPIKey("sk-sampler-0000001")); got == "" {
		t.Error("sampler did not mark success for the first key")
	}
	if data, err := os.ReadFile(store.Path()); err != nil || !strings.Contains(string(data), `"version":1`) {
		t.Errorf("history file = %s, err = %v", data, err)
	}

	StopDeepSeekSampler()
	mu.Lock()
	afterStop := len(requests)
	mu.Unlock()
	time.Sleep(150 * time.Millisecond)
	mu.Lock()
	settled := len(requests)
	mu.Unlock()
	if settled != afterStop {
		t.Errorf("sampler kept running after stop: %d -> %d requests", afterStop, settled)
	}
	// A re-Start cancels the previous generation while one of its requests may
	// still be unwinding, so at most one handover overlap is allowed.
	if max := atomic.LoadInt32(&maxIn); max > 2 {
		t.Errorf("sampler issued %d concurrent requests, want serialised", max)
	}
}

func TestDeepSeekSampler_DisabledAndStoreResync(t *testing.T) {
	dsTestRestoreHTTP(t)
	t.Cleanup(StopDeepSeekSampler)

	var hits int32
	srv := dsTestBalanceServer(t, func(w http.ResponseWriter, r *http.Request, key string) {
		atomic.AddInt32(&hits, 1)
		_, _ = w.Write([]byte(`{"is_available":true,"balance_infos":[{"currency":"CNY","total_balance":"1.00"}]}`))
	})

	// interval 0 disables the sampler entirely.
	cfg := NewPlugin().Config()
	cfg.SampleInterval = 0
	if err := cfg.UpdateFromYAML([]byte(fmt.Sprintf("deepseek_api_keys: [sk-disabled-00000001]\ndeepseek_api_base: %q\nstate_dir: %q\n", srv.URL, t.TempDir()))); err != nil {
		t.Fatalf("config: %v", err)
	}
	cfg.SampleInterval = 0
	StartDeepSeekSampler(cfg)
	time.Sleep(200 * time.Millisecond)
	if got := atomic.LoadInt32(&hits); got != 0 {
		t.Errorf("disabled sampler issued %d requests", got)
	}

	// Changing the state dir re-creates the store at the new path.
	dirA := t.TempDir()
	dirB := t.TempDir()
	cfgA := NewPlugin().Config()
	if err := cfgA.UpdateFromYAML([]byte(fmt.Sprintf("deepseek_api_keys: [sk-resync-000000001]\ndeepseek_api_base: %q\nstate_dir: %q\ndeepseek_sample_interval: 1m\n", srv.URL, dirA))); err != nil {
		t.Fatalf("config A: %v", err)
	}
	StartDeepSeekSampler(cfgA)
	if deepSeekSamplerStore == nil || !strings.HasPrefix(deepSeekSamplerStore.Path(), dirA) {
		t.Fatalf("store not rooted at dirA: %+v", deepSeekSamplerStore)
	}
	waitFor(t, 3*time.Second, func() bool { return atomic.LoadInt32(&hits) >= 1 })

	cfgB := NewPlugin().Config()
	if err := cfgB.UpdateFromYAML([]byte(fmt.Sprintf("deepseek_api_keys: [sk-resync-000000001]\ndeepseek_api_base: %q\nstate_dir: %q\ndeepseek_sample_interval: 1m\n", srv.URL, dirB))); err != nil {
		t.Fatalf("config B: %v", err)
	}
	StartDeepSeekSampler(cfgB)
	if deepSeekSamplerStore == nil || !strings.HasPrefix(deepSeekSamplerStore.Path(), dirB) {
		t.Fatalf("store not re-created for dirB: %+v", deepSeekSamplerStore)
	}
	StopDeepSeekSampler()
}

// waitFor polls cond until it succeeds or the timeout elapses.
func waitFor(t *testing.T, timeout time.Duration, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("condition not met within %v", timeout)
}
