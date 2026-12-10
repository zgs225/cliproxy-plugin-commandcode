package plugin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"math/rand"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// DefaultDeepSeekAPIBase is the official DeepSeek API base URL.
const DefaultDeepSeekAPIBase = "https://api.deepseek.com"

// ---------------------------------------------------------------------------
// v0.6.0 DeepSeek official provider.
//
// The ONLY documented account endpoint is GET {base}/user/balance with
// `Authorization: Bearer sk-...`. It returns is_available plus a multi-currency
// balance_infos[]; there is no usage/billing API for an account key. Balance is
// account-wide (all keys of one account see the same number), so consumption is
// derived locally from sampled balance deltas (see deepseek_history.go).
//
// The platform.deepseek.com web-console API is deliberately NOT used: it needs
// a browser session token plus a spoofed Mozilla UA and has no stability
// promise (research 2026-01, see docs/v0.6.0-multi-account-plan.md §1.2).
// ---------------------------------------------------------------------------

// Sampler tuning (magpie-compatible).
const (
	deepSeekCredentialSpacing = 50 * time.Millisecond
	deepSeekBackoffBase       = 5 * time.Second
	deepSeekBackoffMax        = 15 * time.Minute
	deepSeekBackoffJitter     = 0.25
)

// deepSeekCreditExhaustedBody matches a 429 body that really means "out of
// credit" (a business state), not a rate limit.
var deepSeekCreditExhaustedBody = regexp.MustCompile(`(?i)insufficient balance|余额不足|欠费`)

// deepSeekCreditExhausted reports whether a 429 body signals credit exhaustion.
func deepSeekCreditExhausted(body string) bool {
	return deepSeekCreditExhaustedBody.MatchString(body)
}

// FetchDeepSeekBalanceRaw performs GET {apiBase}/user/balance and returns the
// raw body plus the upstream status code. It reuses doUpstreamRequest so the
// host.http.do bridge and the net/http fallback both work.
func FetchDeepSeekBalanceRaw(ctx context.Context, apiBase, apiKey, hostCallbackID string) ([]byte, int, error) {
	apiKey = strings.TrimSpace(apiKey)
	if apiKey == "" {
		return nil, http.StatusBadRequest, errors.New("missing deepseek_api_key: please configure deepseek_api_key or deepseek_api_keys")
	}
	if apiBase == "" {
		apiBase = DefaultDeepSeekAPIBase
	}
	url := strings.TrimRight(apiBase, "/") + "/user/balance"

	headers := map[string][]string{
		"Authorization": {"Bearer " + apiKey},
		"Accept":        {"application/json"},
		"User-Agent":    {fmt.Sprintf("cliproxy-plugin-commandcode/%s", PluginVersion)},
	}
	return doUpstreamRequest(ctx, http.MethodGet, url, headers, hostCallbackID)
}

// deepSeekBalanceEndpoint builds {apiBase}/user/balance with the default base.
func deepSeekBalanceEndpoint(apiBase string) string {
	if strings.TrimSpace(apiBase) == "" {
		apiBase = DefaultDeepSeekAPIBase
	}
	return strings.TrimRight(apiBase, "/") + "/user/balance"
}

// ParseDeepSeekBalance parses the upstream balance payload into BalanceData.
//
// Requirements:
//   - money arrives as JSON strings ("53.57") but numbers must be tolerated;
//   - multiple currencies: every balance_infos[] entry is kept in display order
//     (positive total first, then by currency code);
//   - symbol map: CNY|RMB -> ¥, USD -> $, unknown -> "<CODE> ";
//   - primary currency = first positive entry, else CNY, else the first entry;
//   - an empty balance_infos[] is an error, not a zero balance;
//   - is_available is preserved as BalanceData.Available.
func ParseDeepSeekBalance(raw []byte) (*BalanceData, error) {
	if len(raw) == 0 {
		return nil, errors.New("empty response body from upstream")
	}
	var upstream UpstreamDeepSeekBalance
	if err := json.Unmarshal(raw, &upstream); err != nil {
		return nil, fmt.Errorf("unmarshal deepseek balance response: %w", err)
	}
	if len(upstream.BalanceInfos) == 0 {
		return nil, errors.New("deepseek balance response contains no balance_infos")
	}

	parsed := make([]deepSeekParsedEntry, 0, len(upstream.BalanceInfos))
	for _, info := range upstream.BalanceInfos {
		currency := strings.ToUpper(strings.TrimSpace(info.Currency))
		if currency == "" {
			continue // a currency-less row cannot be displayed or tracked
		}
		total, err := deepSeekMoneyValue(info.Total)
		if err != nil {
			continue // magpie skips unparsable rows instead of failing the account
		}
		granted, err := deepSeekMoneyValue(info.Granted)
		if err != nil {
			granted = 0
		}
		toppedUp, err := deepSeekMoneyValue(info.ToppedUp)
		if err != nil {
			toppedUp = 0
		}
		parsed = append(parsed, deepSeekParsedEntry{
			entry: BalanceEntry{
				Currency: currency,
				Symbol:   deepSeekCurrencySymbol(currency),
				Total:    FormatMoney(total),
				Granted:  FormatMoney(granted),
				ToppedUp: FormatMoney(toppedUp),
			},
			total: total,
		})
	}
	if len(parsed) == 0 {
		return nil, errors.New("deepseek balance response contains no parsable balance_infos")
	}

	// Positive totals first, then by currency code.
	sort.SliceStable(parsed, func(i, j int) bool {
		a, b := parsed[i], parsed[j]
		if aPos, bPos := a.total > 0, b.total > 0; aPos != bPos {
			return aPos
		}
		return a.entry.Currency < b.entry.Currency
	})

	out := &BalanceData{
		Available: upstream.IsAvailable,
		Entries:   make([]BalanceEntry, 0, len(parsed)),
	}
	for _, p := range parsed {
		out.Entries = append(out.Entries, p.entry)
	}

	// Primary currency: first positive entry, else CNY, else the first entry.
	for _, p := range parsed {
		if p.total > 0 {
			out.PrimaryCurrency = p.entry.Currency
			break
		}
	}
	if out.PrimaryCurrency == "" {
		for _, p := range parsed {
			if p.entry.Currency == "CNY" {
				out.PrimaryCurrency = "CNY"
				break
			}
		}
	}
	if out.PrimaryCurrency == "" {
		out.PrimaryCurrency = out.Entries[0].Currency
	}
	return out, nil
}

// deepSeekParsedEntry is one parsed balance row (float total kept for ordering).
type deepSeekParsedEntry struct {
	entry BalanceEntry
	total float64
}

// deepSeekMoneyValue converts a JSON string/number money field to a float.
func deepSeekMoneyValue(raw json.RawMessage) (float64, error) {
	s := strings.TrimSpace(string(raw))
	if s == "" || s == "null" {
		return 0, nil
	}
	s = strings.Trim(s, `"`)
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, nil
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, fmt.Errorf("parse money %q: %w", string(raw), err)
	}
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, fmt.Errorf("parse money %q: not a finite number", string(raw))
	}
	return v, nil
}

// deepSeekCurrencySymbol maps a currency code to its display symbol. Unknown
// codes render as "<CODE> " so the number is never ambiguous.
func deepSeekCurrencySymbol(currency string) string {
	code := strings.ToUpper(strings.TrimSpace(currency))
	switch code {
	case "CNY", "RMB":
		return "¥"
	case "USD":
		return "$"
	default:
		return code + " "
	}
}

// QueryDeepSeekAccounts queries one Account per credential, in input order.
// Each account:
//   - key_id = MaskAPIKey(key), label = cred.Label or fallback to key_id;
//   - balance from the upstream payload, spend/trend from store;
//   - state mapping: online / disabled / exhausted / offline / error (see
//     docs/v0.6.0-multi-account-plan.md §4.5); never render 0 on failure and
//     never echo the upstream body on 401;
//   - a single credential's failure must not affect the others.
func QueryDeepSeekAccounts(ctx context.Context, apiBase string, creds []Credential, store *DeepSeekStore, hostCallbackID string, now time.Time) []Account {
	if now.IsZero() {
		now = time.Now()
	}
	asOf := now.Format(time.RFC3339)

	accounts := make([]Account, 0, len(creds))
	for _, cred := range creds {
		key := strings.TrimSpace(cred.APIKey)
		keyID := MaskAPIKey(key)
		account := Account{
			KeyID: keyID,
			Label: LabelForKey(cred.Label, keyID),
			AsOf:  asOf,
			State: StateOffline,
		}
		if store != nil {
			account.LastSuccess = store.LastSuccess(keyID)
		}
		accounts = append(accounts, account)
	}

	for i, cred := range creds {
		key := strings.TrimSpace(cred.APIKey)
		if key == "" {
			// Empty credential: local configuration error, no upstream call.
			accounts[i].State = StateError
			accounts[i].StatusCode = http.StatusBadRequest
			accounts[i].Error = "missing deepseek_api_key: please configure deepseek_api_key or deepseek_api_keys"
			continue
		}

		body, status, err := FetchDeepSeekBalanceRaw(ctx, apiBase, key, hostCallbackID)
		if err != nil {
			accounts[i].State = StateOffline
			accounts[i].StatusCode = status
			accounts[i].Error = "deepseek balance request failed: " + err.Error()
			continue
		}
		switch {
		case status == http.StatusUnauthorized:
			accounts[i].State = StateError
			accounts[i].StatusCode = status
			// Never echo the upstream body (it may contain secrets).
			accounts[i].Error = "deepseek upstream returned 401: check deepseek_api_key"
			continue
		case status != http.StatusOK:
			accounts[i].State = StateError
			accounts[i].StatusCode = status
			accounts[i].Error = fmt.Sprintf("deepseek upstream returned %d", status)
			continue
		}

		balance, err := ParseDeepSeekBalance(body)
		if err != nil {
			accounts[i].State = StateOffline
			accounts[i].StatusCode = status
			accounts[i].Error = "deepseek balance parse failed: " + err.Error()
			continue
		}

		keyID := accounts[i].KeyID
		accounts[i].OK = true
		accounts[i].StatusCode = status
		accounts[i].Balance = balance

		if store != nil {
			for _, entry := range balance.Entries {
				// Record every currency so each series has the history needed to
				// derive consumption deltas.
				_ = store.Record(keyID, entry.Currency, now, entry.Total, entry.Granted, entry.ToppedUp)
			}
			store.MarkSuccess(keyID, now)
			accounts[i].LastSuccess = store.LastSuccess(keyID)
		}

		primary := balance.PrimaryCurrency
		var primaryTotal float64
		for _, entry := range balance.Entries {
			if entry.Currency == primary {
				if v, err := strconv.ParseFloat(entry.Total, 64); err == nil {
					primaryTotal = v
				}
				break
			}
		}
		if store != nil {
			accounts[i].Spend = store.Spend(keyID, primary, deepSeekCurrencySymbol(primary), now)
		}

		switch {
		case primaryTotal <= 0:
			accounts[i].State = StateExhausted
		case !balance.Available:
			accounts[i].State = StateDisabled
		default:
			accounts[i].State = StateOnline
		}
	}
	return accounts
}

// ---------------------------------------------------------------------------
// Background sampler.
// ---------------------------------------------------------------------------

var (
	deepSeekSamplerMu     sync.Mutex
	deepSeekSamplerCancel context.CancelFunc
	deepSeekSamplerDone   chan struct{}
	deepSeekSamplerStore  *DeepSeekStore
	deepSeekSamplerKey    string
)

// StartDeepSeekSampler starts (or re-syncs) the background balance sampler.
// Called from plugin.register/reconfigure with the live config.
// Contract:
//   - interval = cfg.GetSampleInterval(); 0 disables sampling entirely;
//   - idempotent: calling twice must not start two goroutines (the previous
//     goroutine is cancelled and awaited before the new one starts, so a
//     reconfigure picks up new keys without leaking goroutines);
//   - uses net/http ONLY (host.http.do needs a request context);
//   - StopDeepSeekSampler cancels the goroutine.
func StartDeepSeekSampler(cfg *PluginConfig) {
	if cfg == nil {
		return
	}
	interval := cfg.GetSampleInterval()
	creds := cfg.GetDeepSeekCreds()
	apiBase := cfg.GetDeepSeekAPIBase()
	stateDir := cfg.GetStateDir()
	granularity := cfg.GetPointGranularity()
	historyDays := cfg.GetHistoryDays()

	deepSeekSamplerMu.Lock()
	defer deepSeekSamplerMu.Unlock()

	// Stop the previous generation (if any) and wait for it to exit.
	deepSeekSamplerStopLocked()

	if interval <= 0 || len(creds) == 0 {
		return
	}

	store := deepSeekStoreLocked(stateDir, granularity, historyDays)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	deepSeekSamplerCancel = cancel
	deepSeekSamplerDone = done

	go func() {
		defer close(done)
		deepSeekSamplerLoop(ctx, apiBase, creds, store, interval)
	}()
}

// deepSeekStoreLocked returns the shared store for the given identity,
// creating and loading it on first use. Callers must hold deepSeekSamplerMu.
func deepSeekStoreLocked(stateDir string, granularity time.Duration, historyDays int) *DeepSeekStore {
	storeKey := fmt.Sprintf("%s|%s|%d", stateDir, granularity, historyDays)
	if deepSeekSamplerStore == nil || deepSeekSamplerKey != storeKey {
		store := NewDeepSeekStore(stateDir, granularity, historyDays)
		_ = store.Load()
		deepSeekSamplerStore = store
		deepSeekSamplerKey = storeKey
	}
	return deepSeekSamplerStore
}

// DeepSeekStoreFor returns the shared balance store for cfg so the management
// handlers and the background sampler read/write the same history series.
func DeepSeekStoreFor(cfg *PluginConfig) *DeepSeekStore {
	if cfg == nil {
		return nil
	}
	deepSeekSamplerMu.Lock()
	defer deepSeekSamplerMu.Unlock()
	return deepSeekStoreLocked(cfg.GetStateDir(), cfg.GetPointGranularity(), cfg.GetHistoryDays())
}

// StopDeepSeekSampler stops the background sampler if running.
func StopDeepSeekSampler() {
	deepSeekSamplerMu.Lock()
	defer deepSeekSamplerMu.Unlock()
	deepSeekSamplerStopLocked()
}

func deepSeekSamplerStopLocked() {
	cancel := deepSeekSamplerCancel
	done := deepSeekSamplerDone
	deepSeekSamplerCancel = nil
	deepSeekSamplerDone = nil
	if cancel == nil {
		return
	}
	cancel()
	if done != nil {
		<-done
	}
}

// deepSeekSamplerLoop samples every credential immediately, then once per
// interval, until ctx is cancelled.
func deepSeekSamplerLoop(ctx context.Context, apiBase string, creds []Credential, store *DeepSeekStore, interval time.Duration) {
	backoff := deepSeekSamplerState{until: map[string]time.Time{}, attempt: map[string]int{}}
	for {
		deepSeekSampleOnce(ctx, apiBase, creds, store, &backoff)
		select {
		case <-ctx.Done():
			return
		case <-time.After(interval):
		}
	}
}

// deepSeekSamplerState tracks the per-credential 429 backoff.
type deepSeekSamplerState struct {
	until   map[string]time.Time
	attempt map[string]int
}

// deepSeekSampleOnce queries every credential once, 50ms apart, honouring the
// per-credential backoff. Failures are logged nowhere and never abort the loop.
func deepSeekSampleOnce(ctx context.Context, apiBase string, creds []Credential, store *DeepSeekStore, state *deepSeekSamplerState) {
	now := time.Now()
	sent := false
	for _, cred := range creds {
		if ctx.Err() != nil {
			return
		}
		key := strings.TrimSpace(cred.APIKey)
		if key == "" {
			continue
		}
		keyID := MaskAPIKey(key)
		if until, ok := state.until[keyID]; ok && now.Before(until) {
			continue // still in backoff
		}
		if sent {
			// Same-origin spacing: stay friendly to api.deepseek.com.
			if !deepSeekSleep(ctx, deepSeekCredentialSpacing) {
				return
			}
		}
		sent = true

		body, header, status, err := deepSeekDoHTTPBalance(ctx, apiBase, key)
		sampledAt := time.Now()
		switch {
		case err != nil:
			// Transport errors: keep the last known value, retry next interval.
			continue
		case status == http.StatusTooManyRequests:
			if deepSeekCreditExhausted(string(body)) {
				// Credit exhaustion, not a rate limit: no backoff, no fabrication.
				state.attempt[keyID] = 0
				delete(state.until, keyID)
				continue
			}
			state.attempt[keyID]++
			delay := deepSeekBackoffDelay(state.attempt[keyID], header, sampledAt)
			state.until[keyID] = sampledAt.Add(delay)
			continue
		case status != http.StatusOK:
			continue
		}

		balance, parseErr := ParseDeepSeekBalance(body)
		if parseErr != nil {
			continue
		}
		for _, entry := range balance.Entries {
			_ = store.Record(keyID, entry.Currency, sampledAt, entry.Total, entry.Granted, entry.ToppedUp)
		}
		store.MarkSuccess(keyID, sampledAt)
		state.attempt[keyID] = 0
		delete(state.until, keyID)
	}
}

// deepSeekSleep waits for d unless ctx is cancelled first.
func deepSeekSleep(ctx context.Context, d time.Duration) bool {
	if d <= 0 {
		return ctx.Err() == nil
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

// deepSeekBackoffDelay returns the 429 backoff for the given attempt (1-based):
// Retry-After when present, else 5s doubling up to 15min, both with ±25% jitter.
func deepSeekBackoffDelay(attempt int, header http.Header, now time.Time) time.Duration {
	if d, ok := deepSeekParseRetryAfter(header, now); ok {
		return d
	}
	if attempt < 1 {
		attempt = 1
	}
	delay := deepSeekBackoffBase
	for i := 1; i < attempt && delay < deepSeekBackoffMax; i++ {
		delay *= 2
	}
	if delay > deepSeekBackoffMax {
		delay = deepSeekBackoffMax
	}
	return deepSeekJitter(delay)
}

// deepSeekJitter spreads a duration by ±25%.
func deepSeekJitter(d time.Duration) time.Duration {
	if d <= 0 {
		return d
	}
	factor := 1 + (rand.Float64()*2-1)*deepSeekBackoffJitter
	return time.Duration(float64(d) * factor)
}

// deepSeekParseRetryAfter parses a Retry-After header (delta-seconds or HTTP
// date). It returns ok=false when the header is absent or unusable.
func deepSeekParseRetryAfter(header http.Header, now time.Time) (time.Duration, bool) {
	if header == nil {
		return 0, false
	}
	raw := strings.TrimSpace(header.Get("Retry-After"))
	if raw == "" {
		return 0, false
	}
	if secs, err := strconv.ParseFloat(raw, 64); err == nil {
		if secs < 0 || math.IsNaN(secs) || math.IsInf(secs, 0) {
			return 0, false
		}
		d := time.Duration(secs * float64(time.Second))
		if d > deepSeekBackoffMax {
			d = deepSeekBackoffMax
		}
		return d, true
	}
	if when, err := http.ParseTime(raw); err == nil {
		d := when.Sub(now)
		if d < 0 {
			d = 0
		}
		if d > deepSeekBackoffMax {
			d = deepSeekBackoffMax
		}
		return d, true
	}
	return 0, false
}

// deepSeekDoHTTPBalance performs the balance GET with net/http only. The
// sampler must not use host.http.do because that path cannot carry a request
// context (it would survive shutdown).
func deepSeekDoHTTPBalance(ctx context.Context, apiBase, apiKey string) ([]byte, http.Header, int, error) {
	url := deepSeekBalanceEndpoint(apiBase)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, nil, 0, err
	}
	req.Header.Set("Authorization", "Bearer "+apiKey)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", fmt.Sprintf("cliproxy-plugin-commandcode/%s", PluginVersion))

	res, err := defaultHTTPClient.Do(req)
	if err != nil {
		return nil, nil, 0, err
	}
	defer func() { _ = res.Body.Close() }()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		return nil, res.Header, res.StatusCode, err
	}
	return body, res.Header, res.StatusCode, nil
}
