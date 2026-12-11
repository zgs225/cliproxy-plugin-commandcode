package plugin

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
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

	// deepSeekHistoryFileName is the state file name inside the state dir.
	deepSeekHistoryFileName = "deepseek-balance.json"
	deepSeekHistoryVersion  = 1

	// spendBasisBalanceDelta labels the derived consumption metric.
	spendBasisBalanceDelta = "balance-delta"

	// Trend (magpie) parameters.
	spendForecastWindow  = 7 * 24 * time.Hour
	spendLongestWindow   = 30 * 24 * time.Hour
	spendMinFitSpan      = 24 * time.Hour
	spendMinFitPoints    = 3
	spendMaxForecastDays = 365.0
	secondsPerDay        = 86400.0
)

// balancePoint is one sampled balance.
type balancePoint struct {
	At       int64  `json:"t"`
	Total    string `json:"total"`
	Granted  string `json:"granted"`
	ToppedUp string `json:"topped_up"`
}

// deepSeekSeries is one "<key_id>|<currency>" series on disk.
type deepSeekSeries struct {
	Points      []balancePoint `json:"points"`
	LastSuccess int64          `json:"last_success"`
}

// deepSeekHistoryFile is the on-disk schema:
//
//	{"version":1,"keys":{"<key_id>|<currency>":{"points":[...],"last_success":unix}}}
type deepSeekHistoryFile struct {
	Version int                        `json:"version"`
	Keys    map[string]*deepSeekSeries `json:"keys"`
}

// DeepSeekStore is the on-disk balance history. All methods must be safe for
// concurrent use.
type DeepSeekStore struct {
	mu          sync.Mutex
	dir         string
	path        string
	granularity time.Duration
	historyDays int

	data   deepSeekHistoryFile
	loaded bool
	// pending keeps a successful-sample timestamp for a key that has no
	// currency series yet (e.g. the upstream returned no balance_infos and the
	// account was still reachable). Applied when Record first creates a series.
	pending map[string]int64

	lastErr error
}

// NewDeepSeekStore creates a store rooted at dir. granularity is the minimum
// spacing between persisted points; historyDays is the retention window.
func NewDeepSeekStore(dir string, granularity time.Duration, historyDays int) *DeepSeekStore {
	if granularity <= 0 {
		granularity = DefaultDeepSeekPointGranularity
	}
	if historyDays <= 0 {
		historyDays = DefaultDeepSeekHistoryDays
	}
	dir = strings.TrimSpace(dir)
	return &DeepSeekStore{
		dir:         dir,
		path:        filepath.Join(dir, deepSeekHistoryFileName),
		granularity: granularity,
		historyDays: historyDays,
		data:        emptyDeepSeekHistory(),
		pending:     map[string]int64{},
	}
}

func emptyDeepSeekHistory() deepSeekHistoryFile {
	return deepSeekHistoryFile{Version: deepSeekHistoryVersion, Keys: map[string]*deepSeekSeries{}}
}

// Path returns the history file path (used for diagnostics and tests).
func (s *DeepSeekStore) Path() string {
	if s == nil {
		return ""
	}
	return s.path
}

// Load reads the history file (creating the directory if needed). A missing file
// is not an error. A corrupt file falls back to the .bak copy, then to empty.
func (s *DeepSeekStore) Load() error {
	if s == nil {
		return errors.New("deepseek store: nil store")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loadLocked()
}

func (s *DeepSeekStore) loadLocked() error {
	s.data = emptyDeepSeekHistory()
	if s.pending == nil {
		s.pending = map[string]int64{}
	}
	s.loaded = true
	if s.dir != "" {
		if err := os.MkdirAll(s.dir, 0o755); err != nil {
			s.lastErr = fmt.Errorf("deepseek history: create state dir %s: %w", s.dir, err)
			return s.lastErr
		}
	}

	raw, err := os.ReadFile(s.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			// Missing primary file: nothing to restore. Do not resurrect a stale
			// .bak here, a legitimately deleted history must stay deleted.
			return nil
		}
		if _, ok := s.readBackupLocked(); ok {
			return nil
		}
		s.lastErr = fmt.Errorf("deepseek history: read %s: %w", s.path, err)
		return nil
	}
	if err := s.decodeLocked(raw); err != nil {
		// Corrupt primary: fall back to the last good copy, else start empty.
		if _, ok := s.readBackupLocked(); ok {
			return nil
		}
		s.data = emptyDeepSeekHistory()
		s.lastErr = fmt.Errorf("deepseek history: corrupt %s: %w", s.path, err)
		return nil
	}
	return nil
}

// readBackupLocked replaces the in-memory state with the .bak copy when it
// parses. Returns the restore error (nil on success) and whether it succeeded.
func (s *DeepSeekStore) readBackupLocked() (error, bool) {
	raw, err := os.ReadFile(s.path + ".bak")
	if err != nil {
		return err, false
	}
	if err := s.decodeLocked(raw); err != nil {
		return err, false
	}
	return nil, true
}

func (s *DeepSeekStore) decodeLocked(raw []byte) error {
	var parsed deepSeekHistoryFile
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return err
	}
	if parsed.Keys == nil {
		parsed.Keys = map[string]*deepSeekSeries{}
	}
	for _, series := range parsed.Keys {
		if series == nil {
			continue
		}
		if len(series.Points) == 0 {
			series.Points = []balancePoint{}
			continue
		}
		sort.SliceStable(series.Points, func(i, j int) bool { return series.Points[i].At < series.Points[j].At })
	}
	if parsed.Version == 0 {
		parsed.Version = deepSeekHistoryVersion
	}
	s.data = parsed
	return nil
}

// ensureLoadedLocked loads from disk once when the caller skipped Load.
func (s *DeepSeekStore) ensureLoadedLocked() {
	if s.loaded {
		return
	}
	_ = s.loadLocked()
}

// bucketOf maps a unix timestamp to its granularity bucket.
func (s *DeepSeekStore) bucketOf(unix int64) int64 {
	step := int64(s.granularity / time.Second)
	if step <= 0 {
		step = int64(DefaultDeepSeekPointGranularity / time.Second)
	}
	if unix >= 0 {
		return unix / step
	}
	// Negative timestamps (before the epoch) need floor division to stay monotonic.
	return -((-unix + step - 1) / step)
}

// Record appends one sample for keyID+currency, respecting the point
// granularity (a new point at most once per granularity bucket), then trims and
// persists. Persist failures must not panic; return them so the caller can log.
func (s *DeepSeekStore) Record(keyID, currency string, at time.Time, total, granted, toppedUp string) error {
	if s == nil {
		return errors.New("deepseek store: nil store")
	}
	keyID = strings.TrimSpace(keyID)
	currency = strings.ToUpper(strings.TrimSpace(currency))
	if keyID == "" {
		return errors.New("deepseek store: empty key id")
	}
	if currency == "" {
		return errors.New("deepseek store: empty currency")
	}
	if at.IsZero() {
		at = time.Now()
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureLoadedLocked()

	seriesKey := keyID + "|" + currency
	series := s.data.Keys[seriesKey]
	if series == nil {
		series = &deepSeekSeries{Points: []balancePoint{}}
		s.data.Keys[seriesKey] = series
	}
	if pending, ok := s.pending[keyID]; ok {
		if pending > series.LastSuccess {
			series.LastSuccess = pending
		}
		delete(s.pending, keyID)
	}

	point := balancePoint{
		At:       at.Unix(),
		Total:    deepSeekNormalizeMoney(total),
		Granted:  deepSeekNormalizeMoney(granted),
		ToppedUp: deepSeekNormalizeMoney(toppedUp),
	}

	replaced := false
	bucket := s.bucketOf(point.At)
	for i := range series.Points {
		if s.bucketOf(series.Points[i].At) == bucket {
			series.Points[i] = point
			replaced = true
			break
		}
	}
	if !replaced {
		series.Points = append(series.Points, point)
	}
	sort.SliceStable(series.Points, func(i, j int) bool { return series.Points[i].At < series.Points[j].At })

	s.pruneSeriesLocked(series, at)
	return s.persistLocked()
}

// pruneSeriesLocked applies the retention window and the per-series point cap.
// `ref` is the reference time for the retention window (the sample timestamp).
func (s *DeepSeekStore) pruneSeriesLocked(series *deepSeekSeries, ref time.Time) {
	if series == nil || len(series.Points) == 0 {
		return
	}
	cutoff := ref.Add(-time.Duration(s.historyDays) * 24 * time.Hour).Unix()
	points := series.Points
	if points[0].At < cutoff {
		idx := 0
		for idx < len(points) && points[idx].At < cutoff {
			idx++
		}
		series.Points = append([]balancePoint{}, points[idx:]...)
	}
	if len(series.Points) > maxPointsPerSeries {
		series.Points = append([]balancePoint{}, series.Points[len(series.Points)-maxPointsPerSeries:]...)
	}
}

// persistLocked trims the whole file under maxFileBytes, then writes it
// atomically (tmp + rename) keeping a .bak copy of the previous content.
func (s *DeepSeekStore) persistLocked() error {
	raw, err := s.marshalCappedLocked()
	if err != nil {
		s.lastErr = fmt.Errorf("deepseek history: marshal: %w", err)
		return s.lastErr
	}
	if s.dir != "" {
		if err := os.MkdirAll(s.dir, 0o755); err != nil {
			s.lastErr = fmt.Errorf("deepseek history: create state dir %s: %w", s.dir, err)
			return s.lastErr
		}
	}
	if err := deepSeekWriteFileAtomic(s.path, raw); err != nil {
		s.lastErr = err
		return err
	}
	s.lastErr = nil
	return nil
}

// marshalCappedLocked marshals the state, dropping the oldest points across all
// series until the serialised size fits in maxFileBytes.
func (s *DeepSeekStore) marshalCappedLocked() ([]byte, error) {
	raw, err := json.Marshal(s.data)
	if err != nil {
		return nil, err
	}
	for i := 0; i < 256 && len(raw) > maxFileBytes; i++ {
		if s.dropOldestPointsLocked() == 0 {
			break
		}
		if raw, err = json.Marshal(s.data); err != nil {
			return nil, err
		}
	}
	return raw, nil
}

// dropOldestPointsLocked removes the oldest ~10% of points across every series
// and returns how many points were dropped.
func (s *DeepSeekStore) dropOldestPointsLocked() int {
	type pointRef struct {
		key string
		idx int
		at  int64
	}
	var refs []pointRef
	for key, series := range s.data.Keys {
		if series == nil {
			continue
		}
		for i := range series.Points {
			refs = append(refs, pointRef{key: key, idx: i, at: series.Points[i].At})
		}
	}
	if len(refs) == 0 {
		return 0
	}
	sort.SliceStable(refs, func(i, j int) bool { return refs[i].at < refs[j].at })
	drop := len(refs) / 10
	if drop < 1 {
		drop = 1
	}
	if drop > len(refs) {
		drop = len(refs)
	}
	toDrop := make(map[string]map[int]bool, len(s.data.Keys))
	for _, ref := range refs[:drop] {
		if toDrop[ref.key] == nil {
			toDrop[ref.key] = map[int]bool{}
		}
		toDrop[ref.key][ref.idx] = true
	}
	for key, indexes := range toDrop {
		series := s.data.Keys[key]
		if series == nil {
			continue
		}
		kept := make([]balancePoint, 0, len(series.Points)-len(indexes))
		for i, point := range series.Points {
			if indexes[i] {
				continue
			}
			kept = append(kept, point)
		}
		series.Points = kept
	}
	return drop
}

// deepSeekWriteFileAtomic writes data to path via "<path>.tmp" + rename and
// keeps the previous content as "<path>.bak".
func deepSeekWriteFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	tmp := path + ".tmp"
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("deepseek history: create state dir %s: %w", dir, err)
	}
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("deepseek history: write %s: %w", tmp, err)
	}
	if prev, err := os.ReadFile(path); err == nil && len(prev) > 0 {
		// Best effort: a missing .bak only costs one generation of recovery.
		_ = os.WriteFile(path+".bak", prev, 0o644)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("deepseek history: rename %s: %w", path, err)
	}
	return nil
}

// snapshotsPointsLocked copies one series' points for lock-free analysis.
func (s *DeepSeekStore) snapshotPointsLocked(keyID, currency string) []balancePoint {
	series := s.data.Keys[keyID+"|"+currency]
	if series == nil || len(series.Points) == 0 {
		return nil
	}
	out := make([]balancePoint, len(series.Points))
	copy(out, series.Points)
	return out
}

// deepSeekNormalizeMoney trims a money string and normalises its decimals.
func deepSeekNormalizeMoney(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "0.00"
	}
	if v, err := strconv.ParseFloat(s, 64); err == nil {
		return FormatMoney(v)
	}
	return s
}

// deepSeekPointValue parses a stored money string; unparsable values count as 0
// so a single bad point can never poison the deltas.
func deepSeekPointValue(raw string) float64 {
	v, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return v
}

// deepSeekWindowSpend sums max(0, prev-total) over the window starting at
// start. The last point before the window is used as the baseline so a window
// that begins mid-interval still measures that interval. count is the number of
// samples inside the window.
func deepSeekWindowSpend(points []balancePoint, start time.Time) (spend float64, topup bool, count int) {
	startUnix := start.Unix()
	first := -1
	for i := range points {
		if points[i].At >= startUnix {
			first = i
			break
		}
	}
	if first < 0 {
		return 0, false, 0
	}
	from := first
	if first > 0 {
		from = first - 1 // baseline sample just before the window
	}
	prev := deepSeekPointValue(points[from].Total)
	for i := from + 1; i < len(points); i++ {
		cur := deepSeekPointValue(points[i].Total)
		if delta := prev - cur; delta > 0 {
			spend += delta
		} else if delta < 0 {
			// A rise is a top-up/refund: it is not negative consumption.
			topup = true
		}
		prev = cur
	}
	// Points counts the samples inside the window (the pre-window baseline is
	// only an anchor, not a window point).
	return spend, topup, len(points) - first
}

// deepSeekRound2 rounds to 2 decimals (span_hours is a coarse fact, not a
// measurement of the sampler's jitter).
func deepSeekRound2(v float64) float64 {
	return math.Round(v*100) / 100
}

// deepSeekWindowFacts builds one SpendWindow for the window starting at start.
// amount is the already formatted sum of the same window, so windows.<w>.amount
// and the flat SpendData field can never disagree.
//
// Covered = a sample exists at or before start (the baseline that makes the
// whole window measurable). Otherwise Since is the first sample inside the
// window and the span is now-Since, i.e. "how much of the window we actually
// observed". points must be sorted by At ascending.
func deepSeekWindowFacts(points []balancePoint, start, now time.Time, amount string) SpendWindow {
	startUnix := start.Unix()
	w := SpendWindow{
		Amount:  amount,
		StartAt: start.UTC().Format(time.RFC3339),
	}
	covered := false
	var since int64
	for i := range points {
		if points[i].At <= startUnix {
			covered = true
			continue
		}
		since = points[i].At // first sample after the window start
		break
	}
	if covered {
		w.Covered = true
		w.SpanHours = deepSeekRound2(now.Sub(start).Hours())
		return w
	}
	if since > 0 {
		sinceAt := time.Unix(since, 0)
		w.Since = sinceAt.UTC().Format(time.RFC3339)
		w.SpanHours = deepSeekRound2(now.Sub(sinceAt).Hours())
	}
	return w
}

// deepSeekTrend is the OLS consumption forecast for one series.
type deepSeekTrend struct {
	PerDay      float64
	RunsOutDays float64
	HasRunsOut  bool
}

// deepSeekFitTrend runs magpie's OLS model over the last 7 days: >=3 points
// spanning >=24h, a top-up rebases the fit baseline, and no forecast when the
// latest total is already <= 0.
func deepSeekFitTrend(points []balancePoint, now time.Time) (deepSeekTrend, bool) {
	windowStart := now.Add(-spendForecastWindow).Unix()
	var window []balancePoint
	for _, point := range points {
		if point.At >= windowStart && point.At <= now.Unix()+int64(time.Hour/time.Second) {
			window = append(window, point)
		}
	}
	if len(window) < spendMinFitPoints {
		return deepSeekTrend{}, false
	}
	// Any balance rise resets the baseline: fit only from the last rise onward.
	base := 0
	for i := 1; i < len(window); i++ {
		if deepSeekPointValue(window[i].Total) > deepSeekPointValue(window[i-1].Total) {
			base = i
		}
	}
	if base > 0 {
		window = window[base:]
	}
	if len(window) < spendMinFitPoints {
		return deepSeekTrend{}, false
	}
	if window[len(window)-1].At-window[0].At < int64(spendMinFitSpan/time.Second) {
		return deepSeekTrend{}, false
	}
	last := deepSeekPointValue(window[len(window)-1].Total)
	if last <= 0 {
		// Already used up: the caller renders "exhausted" instead of a forecast.
		return deepSeekTrend{}, false
	}

	n := float64(len(window))
	var sumX, sumY, sumXY, sumXX float64
	for _, point := range window {
		x := float64(point.At-now.Unix()) / secondsPerDay // days, relative to now
		y := deepSeekPointValue(point.Total)
		sumX += x
		sumY += y
		sumXY += x * y
		sumXX += x * x
	}
	denom := n*sumXX - sumX*sumX
	if math.Abs(denom) < 1e-12 {
		return deepSeekTrend{}, false
	}
	slope := (n*sumXY - sumX*sumY) / denom
	intercept := (sumY - slope*sumX) / n

	trend := deepSeekTrend{PerDay: -slope}
	if trend.PerDay < 0 {
		trend.PerDay = 0
	}
	if slope < 0 && intercept > 0 {
		days := intercept / -slope
		if days < 0 {
			days = 0 // clamps to "now": the line already crossed zero
		}
		if days > spendMaxForecastDays {
			days = spendMaxForecastDays
		}
		trend.RunsOutDays = days
		trend.HasRunsOut = true
	}
	return trend, true
}

// Spend computes the derived consumption for keyID+currency:
//
//	spend(window) = Σ max(0, prev.total - cur.total)   over points in the window
//
// A rise (top-up/refund) contributes 0 and sets TopupSeen. Today is measured
// from local midnight of now, plus rolling 7d/30d windows. When the series does
// not reach the window start, Complete=false and CoveredSince reports the first
// point time. Windows (v0.6.2) repeats the three sums with per-window coverage
// facts: covered, the first observed sample (Since) and the observed span.
// per_day / runs_out_at / runs_out_days follow magpie's model: OLS
// over the last 7 days, requiring >=3 points spanning >=24h, forecast capped at
// 365 days, no forecast when the last total is <= 0 (caller renders "exhausted").
func (s *DeepSeekStore) Spend(keyID, currency, symbol string, now time.Time) *SpendData {
	if s == nil {
		return nil
	}
	keyID = strings.TrimSpace(keyID)
	currency = strings.ToUpper(strings.TrimSpace(currency))
	if keyID == "" || currency == "" {
		return nil
	}
	if now.IsZero() {
		now = time.Now()
	}

	s.mu.Lock()
	s.ensureLoadedLocked()
	points := s.snapshotPointsLocked(keyID, currency)
	s.mu.Unlock()

	if len(points) == 0 {
		return nil
	}
	sort.SliceStable(points, func(i, j int) bool { return points[i].At < points[j].At })

	local := now.In(time.Local)
	todayStart := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, time.Local)
	start7 := now.Add(-7 * 24 * time.Hour)
	start30 := now.Add(-spendLongestWindow)

	todaySpend, _, _ := deepSeekWindowSpend(points, todayStart)
	weekSpend, _, _ := deepSeekWindowSpend(points, start7)
	monthSpend, monthTopup, monthPoints := deepSeekWindowSpend(points, start30)

	// Format each sum exactly once and reuse the string for both the flat field
	// and windows.<w>.amount (contract: they must be byte-identical).
	todayAmount := FormatMoney(todaySpend)
	weekAmount := FormatMoney(weekSpend)
	monthAmount := FormatMoney(monthSpend)

	out := &SpendData{
		Currency:     currency,
		Symbol:       deepSeekCurrencySymbol(currency),
		Today:        todayAmount,
		Last7d:       weekAmount,
		Last30d:      monthAmount,
		Points:       monthPoints,
		Complete:     points[0].At <= start30.Unix(),
		TopupSeen:    monthTopup,
		Basis:        spendBasisBalanceDelta,
		CoveredSince: "",
		Windows: &SpendWindows{
			Today: deepSeekWindowFacts(points, todayStart, now, todayAmount),
			Week:  deepSeekWindowFacts(points, start7, now, weekAmount),
			Month: deepSeekWindowFacts(points, start30, now, monthAmount),
		},
	}
	if sym := strings.TrimSpace(symbol); sym != "" {
		out.Symbol = sym
	}
	if !out.Complete {
		out.CoveredSince = time.Unix(points[0].At, 0).UTC().Format(time.RFC3339)
	}

	if trend, ok := deepSeekFitTrend(points, now); ok {
		out.PerDay = FormatMoney(trend.PerDay)
		if trend.HasRunsOut {
			days := trend.RunsOutDays
			out.RunsOutDays = int(math.Round(days))
			out.RunsOutAt = now.Add(time.Duration(days * float64(24*time.Hour))).UTC().Format(time.RFC3339)
		}
	}
	return out
}

// LastSuccess returns the RFC3339 time of the last successful sample for keyID
// (empty when unknown). Used to render "offline, last known at ...".
func (s *DeepSeekStore) LastSuccess(keyID string) string {
	if s == nil {
		return ""
	}
	keyID = strings.TrimSpace(keyID)
	if keyID == "" {
		return ""
	}
	s.mu.Lock()
	s.ensureLoadedLocked()
	var latest int64
	for key, series := range s.data.Keys {
		if series == nil || !strings.HasPrefix(key, keyID+"|") {
			continue
		}
		if series.LastSuccess > latest {
			latest = series.LastSuccess
		}
	}
	if pending := s.pending[keyID]; pending > latest {
		latest = pending
	}
	s.mu.Unlock()

	if latest <= 0 {
		return ""
	}
	return time.Unix(latest, 0).UTC().Format(time.RFC3339)
}

// MarkSuccess records a successful sample timestamp for keyID.
func (s *DeepSeekStore) MarkSuccess(keyID string, at time.Time) {
	if s == nil {
		return
	}
	keyID = strings.TrimSpace(keyID)
	if keyID == "" {
		return
	}
	if at.IsZero() {
		at = time.Now()
	}
	unix := at.Unix()

	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureLoadedLocked()

	matched := false
	for key, series := range s.data.Keys {
		if series == nil || !strings.HasPrefix(key, keyID+"|") {
			continue
		}
		matched = true
		if unix > series.LastSuccess {
			series.LastSuccess = unix
		}
	}
	if !matched {
		if s.pending == nil {
			s.pending = map[string]int64{}
		}
		if unix > s.pending[keyID] {
			s.pending[keyID] = unix
		}
		return
	}
	if err := s.persistLocked(); err != nil {
		s.lastErr = err
	}
}
