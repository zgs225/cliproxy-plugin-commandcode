package plugin

import (
	"context"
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

// FetchDeepSeekBalanceRaw performs GET {apiBase}/user/balance and returns the
// raw body plus the upstream status code. It must reuse doUpstreamRequest so the
// host.http.do bridge and the net/http fallback both work.
//
// TODO(batch1-SA-DeepSeek): implement.
func FetchDeepSeekBalanceRaw(ctx context.Context, apiBase, apiKey, hostCallbackID string) ([]byte, int, error) {
	_ = ctx
	_ = apiBase
	_ = apiKey
	_ = hostCallbackID
	return nil, 0, nil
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
//
// TODO(batch1-SA-DeepSeek): implement.
func ParseDeepSeekBalance(raw []byte) (*BalanceData, error) {
	_ = raw
	return nil, nil
}

// QueryDeepSeekAccounts queries one Account per credential, in input order.
// Each account:
//   - key_id = MaskAPIKey(key), label = cred.Label or fallback to key_id;
//   - balance from the upstream payload, spend/trend from store;
//   - state mapping: online / disabled / exhausted / offline / error (see
//     docs/v0.6.0-multi-account-plan.md §4.5); never render 0 on failure and
//     never echo the upstream body on 401;
//   - a single credential's failure must not affect the others.
//
// TODO(batch1-SA-DeepSeek): implement.
func QueryDeepSeekAccounts(ctx context.Context, apiBase string, creds []Credential, store *DeepSeekStore, hostCallbackID string, now time.Time) []Account {
	_ = ctx
	_ = apiBase
	_ = creds
	_ = store
	_ = hostCallbackID
	_ = now
	return nil
}

// StartDeepSeekSampler starts (or re-syncs) the background balance sampler.
// Called from plugin.register/reconfigure with the live config.
// Contract:
//   - interval = cfg.GetSampleInterval(); 0 disables sampling entirely;
//   - idempotent: calling twice must not start two goroutines (sync.Once plus a
//     generation counter / context cancel so a reconfigure picks up new keys);
//   - uses net/http ONLY (host.http.do needs a request context);
//   - StopDeepSeekSampler cancels the goroutine.
//
// TODO(batch1-SA-DeepSeek): implement.
func StartDeepSeekSampler(cfg *PluginConfig) {
	_ = cfg
}

// StopDeepSeekSampler stops the background sampler if running.
//
// TODO(batch1-SA-DeepSeek): implement.
func StopDeepSeekSampler() {}
