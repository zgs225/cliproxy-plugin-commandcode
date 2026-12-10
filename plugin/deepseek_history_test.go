package plugin

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// dsSample is one now-relative fixture sample.
type dsSample struct {
	at    time.Time
	total string
}

// dsTestNewStore returns a loaded store rooted at a fresh temp dir.
func dsTestNewStore(t *testing.T, granularity time.Duration, historyDays int) *DeepSeekStore {
	t.Helper()
	store := NewDeepSeekStore(t.TempDir(), granularity, historyDays)
	if err := store.Load(); err != nil {
		t.Fatalf("load store: %v", err)
	}
	return store
}

// dsTestRecordAll records the fixture samples for keyID+currency.
func dsTestRecordAll(t *testing.T, store *DeepSeekStore, keyID, currency string, samples []dsSample) {
	t.Helper()
	for _, sample := range samples {
		if err := store.Record(keyID, currency, sample.at, sample.total, "0.00", sample.total); err != nil {
			t.Fatalf("record %v: %v", sample.at, err)
		}
	}
}

// dsTestPoints copies one series out of the store.
func dsTestPoints(t *testing.T, store *DeepSeekStore, keyID, currency string) []balancePoint {
	t.Helper()
	store.mu.Lock()
	defer store.mu.Unlock()
	store.ensureLoadedLocked()
	series := store.data.Keys[keyID+"|"+currency]
	if series == nil {
		return nil
	}
	out := make([]balancePoint, len(series.Points))
	copy(out, series.Points)
	return out
}

func TestDeepSeekStoreGranularityBucketReplace(t *testing.T) {
	store := dsTestNewStore(t, 15*time.Minute, DefaultDeepSeekHistoryDays)
	base := time.Now().Add(-time.Hour).Truncate(15 * time.Minute)

	if err := store.Record("sk-1", "cny", base, "10.00", "0.00", "10.00"); err != nil {
		t.Fatalf("record: %v", err)
	}
	// Same 15m bucket: replaces the existing point instead of appending.
	if err := store.Record("sk-1", "CNY", base.Add(1*time.Minute), "9.5", "0.5", "9.00"); err != nil {
		t.Fatalf("record: %v", err)
	}
	points := dsTestPoints(t, store, "sk-1", "CNY")
	if len(points) != 1 {
		t.Fatalf("points = %d (%+v), want 1", len(points), points)
	}
	want := balancePoint{At: base.Add(time.Minute).Unix(), Total: "9.50", Granted: "0.50", ToppedUp: "9.00"}
	if points[0] != want {
		t.Errorf("point = %+v, want %+v", points[0], want)
	}

	// Next bucket appends.
	if err := store.Record("sk-1", "CNY", base.Add(15*time.Minute), "8", "", ""); err != nil {
		t.Fatalf("record: %v", err)
	}
	points = dsTestPoints(t, store, "sk-1", "CNY")
	if len(points) != 2 {
		t.Fatalf("points = %d (%+v), want 2", len(points), points)
	}
	if points[1].Total != "8.00" || points[1].Granted != "0.00" {
		t.Errorf("second point = %+v", points[1])
	}

	// Currency is normalised to upper case, key id is trimmed.
	if _, ok := store.data.Keys["sk-1|CNY"]; !ok {
		t.Errorf("series key missing, have %v", keysOfDeepSeekStore(store))
	}
	if err := store.Record("  ", "CNY", time.Now(), "1", "0", "1"); err == nil {
		t.Error("empty key must be rejected")
	}
	if err := store.Record("sk-1", "  ", time.Now(), "1", "0", "1"); err == nil {
		t.Error("empty currency must be rejected")
	}
}

func keysOfDeepSeekStore(store *DeepSeekStore) []string {
	store.mu.Lock()
	defer store.mu.Unlock()
	out := make([]string, 0, len(store.data.Keys))
	for key := range store.data.Keys {
		out = append(out, key)
	}
	return out
}

func TestDeepSeekStoreRetentionPrune(t *testing.T) {
	store := dsTestNewStore(t, time.Minute, 1) // 1 day retention
	now := time.Now()

	if err := store.Record("sk-1", "CNY", now.Add(-72*time.Hour), "10.00", "0", "10.00"); err != nil {
		t.Fatalf("record: %v", err)
	}
	if got := len(dsTestPoints(t, store, "sk-1", "CNY")); got != 1 {
		t.Fatalf("points = %d, want the first sample kept", got)
	}
	// Recording "now" prunes everything older than 24h.
	if err := store.Record("sk-1", "CNY", now, "9.00", "0", "9.00"); err != nil {
		t.Fatalf("record: %v", err)
	}
	points := dsTestPoints(t, store, "sk-1", "CNY")
	if len(points) != 1 {
		t.Fatalf("points = %d (%+v), want 1 after retention prune", len(points), points)
	}
	if points[0].At != now.Unix() {
		t.Errorf("point.At = %d, want %d", points[0].At, now.Unix())
	}

	// The pruned file survives a reload.
	reloaded := NewDeepSeekStore(store.dir, time.Minute, 1)
	if err := reloaded.Load(); err != nil {
		t.Fatalf("reload: %v", err)
	}
	if got := len(dsTestPoints(t, reloaded, "sk-1", "CNY")); got != 1 {
		t.Errorf("reloaded points = %d, want 1", got)
	}
}

func TestDeepSeekStorePointCap(t *testing.T) {
	store := dsTestNewStore(t, time.Minute, DefaultDeepSeekHistoryDays)
	now := time.Now()

	// Seed slightly over the cap, then let one Record enforce the limit.
	seeded := make([]balancePoint, 0, maxPointsPerSeries+100)
	for i := 0; i < maxPointsPerSeries+100; i++ {
		seeded = append(seeded, balancePoint{
			At:    now.Add(-time.Duration(maxPointsPerSeries+100-i) * time.Minute).Unix(),
			Total: "10.00", Granted: "0.00", ToppedUp: "10.00",
		})
	}
	store.mu.Lock()
	store.data.Keys["sk-cap|CNY"] = &deepSeekSeries{Points: seeded}
	store.mu.Unlock()

	if err := store.Record("sk-cap", "CNY", now, "9.00", "0", "9.00"); err != nil {
		t.Fatalf("record: %v", err)
	}
	points := dsTestPoints(t, store, "sk-cap", "CNY")
	if len(points) != maxPointsPerSeries {
		t.Fatalf("points = %d, want %d", len(points), maxPointsPerSeries)
	}
	if points[len(points)-1].At != now.Unix() {
		t.Errorf("newest point = %d, want %d", points[len(points)-1].At, now.Unix())
	}

	// The cap holds on disk too.
	raw, err := os.ReadFile(store.Path())
	if err != nil {
		t.Fatalf("read history: %v", err)
	}
	var parsed deepSeekHistoryFile
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatalf("unmarshal history: %v", err)
	}
	if got := len(parsed.Keys["sk-cap|CNY"].Points); got != maxPointsPerSeries {
		t.Errorf("persisted points = %d, want %d", got, maxPointsPerSeries)
	}
}

func TestDeepSeekStoreFileSizeCap(t *testing.T) {
	store := dsTestNewStore(t, time.Minute, DefaultDeepSeekHistoryDays)
	now := time.Now()

	store.mu.Lock()
	total := 0
	for s := 0; s < 8; s++ {
		points := make([]balancePoint, 0, maxPointsPerSeries)
		for i := 0; i < maxPointsPerSeries; i++ {
			points = append(points, balancePoint{
				At:       now.Add(-time.Duration(maxPointsPerSeries-i) * time.Minute).Unix(),
				Total:    "123.45",
				Granted:  "0.00",
				ToppedUp: "123.45",
			})
		}
		currency := fmt.Sprintf("C%02d", s)
		store.data.Keys["sk-big|"+currency] = &deepSeekSeries{Points: points, LastSuccess: now.Unix()}
		total += len(points)
	}
	err := store.persistLocked()
	store.mu.Unlock()
	if err != nil {
		t.Fatalf("persist: %v", err)
	}

	info, err := os.Stat(store.Path())
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if info.Size() > int64(maxFileBytes) {
		t.Errorf("file size = %d, want <= %d", info.Size(), maxFileBytes)
	}

	reloaded := NewDeepSeekStore(store.dir, time.Minute, DefaultDeepSeekHistoryDays)
	if err := reloaded.Load(); err != nil {
		t.Fatalf("reload: %v", err)
	}
	kept := 0
	reloaded.mu.Lock()
	for _, series := range reloaded.data.Keys {
		kept += len(series.Points)
	}
	reloaded.mu.Unlock()
	if kept >= total {
		t.Errorf("kept %d of %d points, expected the oldest to be dropped", kept, total)
	}
	if kept == 0 {
		t.Error("size cap dropped every point")
	}
}

func TestDeepSeekStoreCorruptFileRecovery(t *testing.T) {
	t.Run("recovers from .bak", func(t *testing.T) {
		store := dsTestNewStore(t, time.Minute, DefaultDeepSeekHistoryDays)
		now := time.Now()
		if err := store.Record("sk-1", "CNY", now.Add(-time.Minute), "10.00", "0", "10.00"); err != nil {
			t.Fatalf("record: %v", err)
		}
		// Second write turns the first generation into the .bak copy.
		if err := store.Record("sk-1", "CNY", now, "9.00", "0", "9.00"); err != nil {
			t.Fatalf("record: %v", err)
		}
		if _, err := os.Stat(store.Path() + ".bak"); err != nil {
			t.Fatalf("missing .bak: %v", err)
		}
		if err := os.WriteFile(store.Path(), []byte("{not json"), 0o644); err != nil {
			t.Fatalf("corrupt: %v", err)
		}

		recovered := NewDeepSeekStore(store.dir, time.Minute, DefaultDeepSeekHistoryDays)
		if err := recovered.Load(); err != nil {
			t.Fatalf("load must not fail on a corrupt primary: %v", err)
		}
		if got := len(dsTestPoints(t, recovered, "sk-1", "CNY")); got != 1 {
			t.Fatalf("recovered points = %d, want 1 from .bak", got)
		}
	})

	t.Run("falls back to empty without .bak", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, deepSeekHistoryFileName)
		if err := os.WriteFile(path, []byte("garbage"), 0o644); err != nil {
			t.Fatalf("write: %v", err)
		}
		store := NewDeepSeekStore(dir, time.Minute, DefaultDeepSeekHistoryDays)
		if err := store.Load(); err != nil {
			t.Fatalf("load: %v", err)
		}
		if got := len(store.data.Keys); got != 0 {
			t.Errorf("keys = %d, want empty history", got)
		}
	})

	t.Run("missing file is not an error and creates the dir", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "nested", "state")
		store := NewDeepSeekStore(dir, time.Minute, DefaultDeepSeekHistoryDays)
		if err := store.Load(); err != nil {
			t.Fatalf("load: %v", err)
		}
		info, err := os.Stat(dir)
		if err != nil || !info.IsDir() {
			t.Fatalf("state dir not created: %v", err)
		}
	})
}

func TestDeepSeekStoreAtomicWrite(t *testing.T) {
	store := dsTestNewStore(t, time.Minute, DefaultDeepSeekHistoryDays)
	now := time.Now()

	if err := store.Record("sk-1", "CNY", now.Add(-time.Minute), "10.00", "0", "10.00"); err != nil {
		t.Fatalf("record: %v", err)
	}
	if err := store.Record("sk-1", "CNY", now, "9.00", "0", "9.00"); err != nil {
		t.Fatalf("record: %v", err)
	}

	entries, err := os.ReadDir(store.dir)
	if err != nil {
		t.Fatalf("read dir: %v", err)
	}
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".tmp") {
			t.Errorf("leftover temp file: %s", entry.Name())
			_ = os.Remove(filepath.Join(store.dir, entry.Name())) // keep t.TempDir clean
		}
	}
	if _, err := os.Stat(store.Path() + ".bak"); err != nil {
		t.Errorf("missing .bak copy: %v", err)
	}

	raw, err := os.ReadFile(store.Path())
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	var schema struct {
		Version int `json:"version"`
		Keys    map[string]struct {
			Points []struct {
				T        int64  `json:"t"`
				Total    string `json:"total"`
				Granted  string `json:"granted"`
				ToppedUp string `json:"topped_up"`
			} `json:"points"`
			LastSuccess int64 `json:"last_success"`
		} `json:"keys"`
	}
	if err := json.Unmarshal(raw, &schema); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if schema.Version != 1 {
		t.Errorf("version = %d, want 1", schema.Version)
	}
	series, ok := schema.Keys["sk-1|CNY"]
	if !ok {
		t.Fatalf("missing series, have %v", schema.Keys)
	}
	if len(series.Points) != 2 {
		t.Fatalf("points = %d, want 2", len(series.Points))
	}
	if series.Points[1].Total != "9.00" || series.Points[1].Granted != "0.00" || series.Points[1].ToppedUp != "9.00" {
		t.Errorf("point = %+v", series.Points[1])
	}
	if series.LastSuccess != 0 {
		t.Errorf("last_success = %d, want 0 before MarkSuccess", series.LastSuccess)
	}
}

func TestDeepSeekStoreConcurrentRecord(t *testing.T) {
	store := dsTestNewStore(t, time.Minute, DefaultDeepSeekHistoryDays)
	base := time.Now().Add(-time.Duration(4*60) * time.Minute) // 4h of room

	const goroutines = 8
	const perGoroutine = 20
	var wg sync.WaitGroup
	errs := make(chan error, goroutines*perGoroutine)
	for g := 0; g < goroutines; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := 0; i < perGoroutine; i++ {
				// 1000 minutes apart per goroutine, 1 minute apart within it, so
				// every sample lands in its own 1m bucket.
				at := base.Add(time.Duration(g*1000+i) * time.Minute)
				if err := store.Record("sk-race", "CNY", at, "10.00", "0", "10.00"); err != nil {
					errs <- err
				}
			}
		}(g)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Errorf("concurrent record error: %v", err)
	}

	points := dsTestPoints(t, store, "sk-race", "CNY")
	if len(points) != goroutines*perGoroutine {
		t.Errorf("points = %d, want %d", len(points), goroutines*perGoroutine)
	}
	for i := 1; i < len(points); i++ {
		if points[i-1].At >= points[i].At {
			t.Fatalf("points not sorted at %d: %+v", i, points[i-1:i+1])
		}
	}

	onDisk := NewDeepSeekStore(store.dir, time.Minute, DefaultDeepSeekHistoryDays)
	if err := onDisk.Load(); err != nil {
		t.Fatalf("reload: %v", err)
	}
	if got := len(dsTestPoints(t, onDisk, "sk-race", "CNY")); got != goroutines*perGoroutine {
		t.Errorf("persisted points = %d, want %d", got, goroutines*perGoroutine)
	}
}

func TestDeepSeekStoreLastSuccess(t *testing.T) {
	store := dsTestNewStore(t, time.Minute, DefaultDeepSeekHistoryDays)
	now := time.Now().Truncate(time.Second)

	if got := store.LastSuccess("sk-unknown"); got != "" {
		t.Errorf("LastSuccess(unknown) = %q, want empty", got)
	}

	// MarkSuccess before any series exists is remembered in memory.
	store.MarkSuccess("sk-late", now.Add(-time.Hour))
	if got := store.LastSuccess("sk-late"); got != now.Add(-time.Hour).UTC().Format(time.RFC3339) {
		t.Errorf("pending last_success = %q", got)
	}
	// The first Record adopts the pending timestamp and persists it.
	dsTestRecordAll(t, store, "sk-late", "CNY", []dsSample{{at: now, total: "5.00"}})

	store.MarkSuccess("sk-late", now)
	want := now.UTC().Format(time.RFC3339)
	if got := store.LastSuccess("sk-late"); got != want {
		t.Errorf("LastSuccess = %q, want %q", got, want)
	}

	reloaded := NewDeepSeekStore(store.dir, time.Minute, DefaultDeepSeekHistoryDays)
	if err := reloaded.Load(); err != nil {
		t.Fatalf("reload: %v", err)
	}
	if got := reloaded.LastSuccess("sk-late"); got != want {
		t.Errorf("persisted LastSuccess = %q, want %q", got, want)
	}
	// Another key's series must not leak into this one.
	if got := reloaded.LastSuccess("sk-other"); got != "" {
		t.Errorf("LastSuccess(other) = %q", got)
	}
}

func TestDeepSeekStoreSpend(t *testing.T) {
	now := time.Now()
	local := now.In(time.Local)
	todayStart := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, time.Local)

	tests := []struct {
		name         string
		samples      []dsSample
		wantToday    string
		wantLast7d   string
		wantLast30d  string
		wantPoints   int
		wantComplete bool
		wantTopup    bool
	}{
		{
			name: "only negative deltas accumulate",
			samples: []dsSample{
				{at: todayStart.Add(time.Minute), total: "10.00"},
				{at: todayStart.Add(2 * time.Minute), total: "8.00"},
				{at: todayStart.Add(3 * time.Minute), total: "7.00"},
			},
			wantToday:    "3.00",
			wantLast7d:   "3.00",
			wantLast30d:  "3.00",
			wantPoints:   3,
			wantComplete: false,
		},
		{
			name: "a top-up contributes zero and sets TopupSeen",
			samples: []dsSample{
				{at: todayStart.Add(time.Minute), total: "10.00"},
				{at: todayStart.Add(2 * time.Minute), total: "8.00"},
				{at: todayStart.Add(3 * time.Minute), total: "12.00"},
				{at: todayStart.Add(4 * time.Minute), total: "11.00"},
			},
			wantToday:    "3.00",
			wantLast7d:   "3.00",
			wantLast30d:  "3.00",
			wantPoints:   4,
			wantComplete: false,
			wantTopup:    true,
		},
		{
			name: "a pure top-up is not negative consumption",
			samples: []dsSample{
				{at: todayStart.Add(time.Minute), total: "5.00"},
				{at: todayStart.Add(2 * time.Minute), total: "10.00"},
			},
			wantToday:    "0.00",
			wantLast7d:   "0.00",
			wantLast30d:  "0.00",
			wantPoints:   2,
			wantComplete: false,
			wantTopup:    true,
		},
		{
			name: "short series reports incomplete coverage",
			samples: []dsSample{
				{at: now.Add(-2 * time.Hour), total: "10.00"},
				{at: now.Add(-30 * time.Minute), total: "8.00"},
			},
			wantToday:    "2.00",
			wantLast7d:   "2.00",
			wantLast30d:  "2.00",
			wantPoints:   2,
			wantComplete: false,
		},
		{
			name: "30d coverage marks the windows complete and uses a pre-window baseline",
			samples: []dsSample{
				{at: now.Add(-40 * 24 * time.Hour), total: "50.00"},
				{at: now.Add(-20 * 24 * time.Hour), total: "40.00"},
				{at: now.Add(-time.Hour), total: "35.00"},
			},
			wantToday:    "",
			wantLast7d:   "5.00",
			wantLast30d:  "15.00",
			wantPoints:   2,
			wantComplete: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := dsTestNewStore(t, time.Minute, DefaultDeepSeekHistoryDays)
			dsTestRecordAll(t, store, "sk-1", "CNY", tt.samples)

			spend := store.Spend("sk-1", "CNY", "¥", now)
			if spend == nil {
				t.Fatal("Spend returned nil for a known series")
			}
			if spend.Currency != "CNY" || spend.Symbol != "¥" {
				t.Errorf("currency/symbol = %q/%q", spend.Currency, spend.Symbol)
			}
			if spend.Basis != spendBasisBalanceDelta {
				t.Errorf("basis = %q, want %q", spend.Basis, spendBasisBalanceDelta)
			}
			if tt.wantToday != "" && spend.Today != tt.wantToday {
				// "today" is measured from local midnight; tolerate the fixtures
				// that legitimately fall before it.
				if !(tt.wantToday == "2.00" && spend.Today == "0.00") {
					t.Errorf("Today = %q, want %q", spend.Today, tt.wantToday)
				}
			}
			if spend.Last7d != tt.wantLast7d {
				t.Errorf("Last7d = %q, want %q", spend.Last7d, tt.wantLast7d)
			}
			if spend.Last30d != tt.wantLast30d {
				t.Errorf("Last30d = %q, want %q", spend.Last30d, tt.wantLast30d)
			}
			if spend.Points != tt.wantPoints {
				t.Errorf("Points = %d, want %d", spend.Points, tt.wantPoints)
			}
			if spend.Complete != tt.wantComplete {
				t.Errorf("Complete = %v, want %v", spend.Complete, tt.wantComplete)
			}
			if spend.TopupSeen != tt.wantTopup {
				t.Errorf("TopupSeen = %v, want %v", spend.TopupSeen, tt.wantTopup)
			}
			if tt.wantComplete {
				if spend.CoveredSince != "" {
					t.Errorf("CoveredSince = %q, want empty when complete", spend.CoveredSince)
				}
			} else if spend.CoveredSince == "" {
				t.Error("CoveredSince must be set when the series is incomplete")
			} else if _, err := time.Parse(time.RFC3339, spend.CoveredSince); err != nil {
				t.Errorf("CoveredSince is not RFC3339: %q", spend.CoveredSince)
			}
		})
	}

	// Unknown series / empty identifiers yield nil (no fabricated zeros).
	store := dsTestNewStore(t, time.Minute, DefaultDeepSeekHistoryDays)
	if got := store.Spend("sk-none", "CNY", "", now); got != nil {
		t.Errorf("Spend(unknown) = %+v, want nil", got)
	}
	if got := store.Spend("", "CNY", "", now); got != nil {
		t.Errorf("Spend(empty key) = %+v, want nil", got)
	}
}

func TestDeepSeekStoreSpendForecast(t *testing.T) {
	now := time.Now()

	type sample struct {
		agoDays float64
		total   string
	}
	tests := []struct {
		name              string
		samples           []sample
		wantPerDay        string
		wantRunsOut       bool
		wantRunsOutMinDay int
		wantRunsOutMaxDay int
	}{
		{
			name: "linear decline forecasts runs-out",
			samples: []sample{
				{agoDays: 5, total: "105.00"},
				{agoDays: 4, total: "104.00"},
				{agoDays: 3, total: "103.00"},
				{agoDays: 2, total: "102.00"},
				{agoDays: 1, total: "101.00"},
				{agoDays: 0, total: "100.00"},
			},
			wantPerDay:        "1.00",
			wantRunsOut:       true,
			wantRunsOutMinDay: 99,
			wantRunsOutMaxDay: 101,
		},
		{
			name: "slow decline is capped at 365 days",
			samples: []sample{
				{agoDays: 4, total: "1004.00"},
				{agoDays: 3, total: "1003.00"},
				{agoDays: 2, total: "1002.00"},
				{agoDays: 1, total: "1001.00"},
				{agoDays: 0, total: "1000.00"},
			},
			wantPerDay:        "1.00",
			wantRunsOut:       true,
			wantRunsOutMinDay: 365,
			wantRunsOutMaxDay: 365,
		},
		{
			name: "no forecast once the balance is used up",
			samples: []sample{
				{agoDays: 3, total: "3.00"},
				{agoDays: 2, total: "1.00"},
				{agoDays: 1, total: "0.00"},
				{agoDays: 0, total: "0.00"},
			},
			wantPerDay:  "",
			wantRunsOut: false,
		},
		{
			name: "no forecast with fewer than 3 points",
			samples: []sample{
				{agoDays: 3, total: "10.00"},
				{agoDays: 0, total: "4.00"},
			},
			wantPerDay:  "",
			wantRunsOut: false,
		},
		{
			name: "no forecast when the points span less than 24h",
			samples: []sample{
				{agoDays: 0.5, total: "10.00"},
				{agoDays: 0.25, total: "8.00"},
				{agoDays: 0, total: "6.00"},
			},
			wantPerDay:  "",
			wantRunsOut: false,
		},
		{
			name: "a rising balance has no runs-out",
			samples: []sample{
				{agoDays: 4, total: "10.00"},
				{agoDays: 3, total: "20.00"},
				{agoDays: 2, total: "30.00"},
				{agoDays: 1, total: "40.00"},
				{agoDays: 0, total: "50.00"},
			},
			// Every sample is a rise, so the fit baseline resets to the newest
			// point and there is nothing left to fit: no trend at all.
			wantPerDay:  "",
			wantRunsOut: false,
		},
		{
			name: "a top-up rebases the fit baseline",
			samples: []sample{
				{agoDays: 6, total: "100.00"},
				{agoDays: 5, total: "80.00"},
				{agoDays: 4, total: "60.00"},
				{agoDays: 3, total: "40.00"},
				{agoDays: 2, total: "120.00"},
				{agoDays: 1, total: "119.00"},
				{agoDays: 0.5, total: "118.50"},
			},
			wantPerDay:        "1.00",
			wantRunsOut:       true,
			wantRunsOutMinDay: 115,
			wantRunsOutMaxDay: 121,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := dsTestNewStore(t, time.Minute, DefaultDeepSeekHistoryDays)
			samples := make([]dsSample, 0, len(tt.samples))
			for _, s := range tt.samples {
				samples = append(samples, dsSample{
					at:    now.Add(-time.Duration(s.agoDays * float64(24*time.Hour))),
					total: s.total,
				})
			}
			dsTestRecordAll(t, store, "sk-fit", "CNY", samples)

			spend := store.Spend("sk-fit", "CNY", "", now)
			if spend == nil {
				t.Fatal("Spend returned nil")
			}
			if spend.PerDay != tt.wantPerDay {
				t.Errorf("PerDay = %q, want %q", spend.PerDay, tt.wantPerDay)
			}
			if !tt.wantRunsOut {
				if spend.RunsOutAt != "" || spend.RunsOutDays != 0 {
					t.Errorf("RunsOutAt/Days = %q/%d, want none", spend.RunsOutAt, spend.RunsOutDays)
				}
				return
			}
			if spend.RunsOutAt == "" {
				t.Fatal("RunsOutAt is empty, want a forecast")
			}
			runsOut, err := time.Parse(time.RFC3339, spend.RunsOutAt)
			if err != nil {
				t.Fatalf("RunsOutAt is not RFC3339: %q", spend.RunsOutAt)
			}
			if !runsOut.After(now.Add(-time.Minute)) {
				t.Errorf("RunsOutAt = %v, want not before now", runsOut)
			}
			if runsOut.After(now.Add(366 * 24 * time.Hour)) {
				t.Errorf("RunsOutAt = %v, want within 365 days", runsOut)
			}
			if spend.RunsOutDays < tt.wantRunsOutMinDay || spend.RunsOutDays > tt.wantRunsOutMaxDay {
				t.Errorf("RunsOutDays = %d, want within [%d, %d]", spend.RunsOutDays, tt.wantRunsOutMinDay, tt.wantRunsOutMaxDay)
			}
		})
	}

	// A used-up balance must never produce a negative forecast window.
	store := dsTestNewStore(t, time.Minute, DefaultDeepSeekHistoryDays)
	dsTestRecordAll(t, store, "sk-zero", "CNY", []dsSample{
		{at: now.Add(-3 * 24 * time.Hour), total: "3.00"},
		{at: now.Add(-2 * 24 * time.Hour), total: "1.00"},
		{at: now.Add(-1 * 24 * time.Hour), total: "0.00"},
		{at: now, total: "0.00"},
	})
	spend := store.Spend("sk-zero", "CNY", "", now)
	if spend == nil {
		t.Fatal("Spend returned nil")
	}
	if spend.RunsOutAt != "" || spend.PerDay != "" {
		t.Errorf("used-up balance produced a forecast: %+v", spend)
	}
}
