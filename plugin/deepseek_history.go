package plugin

import (
	"time"
)

// ---------------------------------------------------------------------------
// Balance history store (v0.6.0).
//
// One JSON file per plugin instance, keyed by "<key_id>|<currency>", holding
// balance samples. Consumption and the runs-out forecast are derived from it
// because DeepSeek exposes no usage API.
//
// Hard limits (a v0.5.x bbolt DB once filled the plugin volume: 469MB → .so
// download truncated → SIGBUS at dlopen; never repeat that):
//   - at most maxPointsPerSeries (5000) points per series,
//   - whole file must stay under maxFileBytes (2MB),
//   - retention = cfg.GetHistoryDays() (default 45),
//   - atomic write (tmp + rename) with a .bak copy, corrupt file recovers from .bak,
//   - concurrent writers (two pods during a surge rollout on the same RWO
//     volume) tolerate last-writer-wins.
// ---------------------------------------------------------------------------

const (
	maxPointsPerSeries = 5000
	maxFileBytes       = 2 << 20 // 2 MiB
)

// balancePoint is one sampled balance.
type balancePoint struct {
	At       int64  `json:"t"`
	Total    string `json:"total"`
	Granted  string `json:"granted"`
	ToppedUp string `json:"topped_up"`
}

// DeepSeekStore is the on-disk balance history. All methods must be safe for
// concurrent use.
type DeepSeekStore struct {
	// TODO(batch1-SA-DeepSeek): fields (mu, dir, file path, granularity,
	// historyDays, in-memory map, last save error).
	_ struct{}
}

// NewDeepSeekStore creates a store rooted at dir. granularity is the minimum
// spacing between persisted points; historyDays is the retention window.
//
// TODO(batch1-SA-DeepSeek): implement.
func NewDeepSeekStore(dir string, granularity time.Duration, historyDays int) *DeepSeekStore {
	_ = dir
	_ = granularity
	_ = historyDays
	return &DeepSeekStore{}
}

// Load reads the history file (creating the directory if needed). A missing file
// is not an error. A corrupt file falls back to the .bak copy, then to empty.
//
// TODO(batch1-SA-DeepSeek): implement.
func (s *DeepSeekStore) Load() error { return nil }

// Record appends one sample for keyID+currency, respecting the point
// granularity (a new point at most once per granularity bucket), then trims and
// persists. Persist failures must not panic; return them so the caller can log.
//
// TODO(batch1-SA-DeepSeek): implement.
func (s *DeepSeekStore) Record(keyID, currency string, at time.Time, total, granted, toppedUp string) error {
	_ = keyID
	_ = currency
	_ = at
	_ = total
	_ = granted
	_ = toppedUp
	return nil
}

// Spend computes the derived consumption for keyID+currency:
//
//	spend(window) = Σ max(0, prev.total - cur.total)   over points in the window
//
// A rise (top-up/refund) contributes 0 and sets TopupSeen. Today is measured
// from local midnight of now, plus rolling 7d/30d windows. When the series does
// not reach the window start, Complete=false and CoveredSince reports the first
// point time. per_day / runs_out_at / runs_out_days follow magpie's model: OLS
// over the last 7 days, requiring >=3 points spanning >=24h, forecast capped at
// 365 days, no forecast when the last total is <= 0 (caller renders "exhausted").
//
// TODO(batch1-SA-DeepSeek): implement.
func (s *DeepSeekStore) Spend(keyID, currency, symbol string, now time.Time) *SpendData {
	_ = keyID
	_ = currency
	_ = symbol
	_ = now
	return nil
}

// LastSuccess returns the RFC3339 time of the last successful sample for keyID
// (empty when unknown). Used to render "offline, last known at ...".
//
// TODO(batch1-SA-DeepSeek): implement.
func (s *DeepSeekStore) LastSuccess(keyID string) string {
	_ = keyID
	return ""
}

// MarkSuccess records a successful sample timestamp for keyID.
//
// TODO(batch1-SA-DeepSeek): implement.
func (s *DeepSeekStore) MarkSuccess(keyID string, at time.Time) {
	_ = keyID
	_ = at
}
