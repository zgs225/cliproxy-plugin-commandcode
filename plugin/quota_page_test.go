package plugin

import (
	"strings"
	"testing"
)

// TestQuotaPageVersionMatchesPluginVersion keeps the page's visible version tag
// and PluginVersion from drifting apart (the page is a Go raw string, so
// nothing else would catch it).
func TestQuotaPageVersionMatchesPluginVersion(t *testing.T) {
	tag := "v" + PluginVersion
	for _, want := range []string{
		`<title>用量配额 · QuotaCard ` + tag + `</title>`,
		`<span class="chip-version">` + tag + `</span>`,
	} {
		if !strings.Contains(QuotaPageHTML, want) {
			t.Errorf("QuotaPageHTML is missing version element %q", want)
		}
	}
}

// TestQuotaPageStructure guards the page contract: the three grid ids the
// management tests and pagecheck rely on, the pieces that pagecheck's
// undeclared-identifier / DOM-id guards cannot see, and the v0.6.0 aggregate
// UI that must never come back.
func TestQuotaPageStructure(t *testing.T) {
	for _, id := range []string{"ccAccounts", "ocAccounts", "okAccounts", "dsAccounts", "tabCCAccounts", "tabOCAccounts", "tabOKAccounts", "tabDSAccounts", "tab-openkodo", "panel-openkodo", "emptyState", "emptySub", "emptyRetry"} {
		if got := strings.Count(QuotaPageHTML, `id="`+id+`"`); got != 1 {
			t.Errorf(`strings.Count(id="%s") = %d, want 1`, id, got)
		}
	}

	mustContain := []string{
		"用量配额",
		"时间已过",              // time-progress marker title on the meter track
		"自动刷新",              // auto-refresh interval control
		"quota_autorefresh", // persisted interval key
		"quota_last_all",    // first-paint cache key
		"/v0/management/plugins/commandcode/all",
		"X-Management-Key",
		"prefers-color-scheme",
		"data-theme",
		// cold-load failure state: no cached payload and the first /all
		// request failed -> page-level empty state, not a lingering skeleton.
		"无法获取用量数据",
		"请检查管理密钥后重试",
		"网络或响应解析失败",
		"获取失败",
		// OpenKodo resource page (v0.7.0): tab, panels, grids, drawer override
		// field, and the per-account request guardrail renderer.
		"OpenKodo",
		`data-tab="openkodo"`,
		`data-provider="openkodo"`,
		"okAccounts",
		"tabOKAccounts",
		"okKeys",
		"openkodo_api_keys",
		"openkodoGuardrails",
		"ok-guard-detail",
		"model_window",
		"requests_limit_5h",
	}
	for _, needle := range mustContain {
		if !strings.Contains(QuotaPageHTML, needle) {
			t.Errorf("QuotaPageHTML is missing %q", needle)
		}
	}

	mustNotContain := []string{
		"all-provider-card",
		"allBadge",
		"allBadgeOpenkodo",
		"valTotalCredits",
		"onclick=", // inline handlers are forbidden (CSP-friendly listeners only)
		"<script src",
	}
	for _, needle := range mustNotContain {
		if strings.Contains(QuotaPageHTML, needle) {
			t.Errorf("QuotaPageHTML must not contain %q", needle)
		}
	}

	// The page is embedded in a Go raw string; a backtick would break the file
	// at compile time, but a stray one inside a nested literal must never ship.
	if strings.Contains(QuotaPageHTML, "`") {
		t.Error("QuotaPageHTML must not contain a backtick")
	}
}

// TestQuotaPageColdFailureState pins the cold-load failure surface (no cached
// payload + failed first /all request): one page-level empty state with an
// explanatory cause line and a retry button, never a lingering skeleton.
func TestQuotaPageColdFailureState(t *testing.T) {
	for _, needle := range []string{
		`id="emptyState"`,
		`id="emptySub"`,
		`id="emptyRetry"`,
		"无法获取用量数据",
		"请检查管理密钥后重试",
		"网络或响应解析失败",
		"获取失败",
	} {
		if !strings.Contains(QuotaPageHTML, needle) {
			t.Errorf("QuotaPageHTML is missing cold-failure state %q", needle)
		}
	}
}

// TestQuotaPageSpendWindowHonesty pins the v0.6.2 honest spend rendering: the
// three DeepSeek cells read spend.windows (today / last_7d / last_30d) instead
// of trusting the flat sums, an uncovered window gets the ≈ prefix plus a
// spend-hint line carrying the full explanation, and payloads without
// `windows` (v0.6.1 localStorage cache / older backend) fall back to the flat
// fields with top-level complete + covered_since.
func TestQuotaPageSpendWindowHonesty(t *testing.T) {
	// (a) windows read path and the estimate marker.
	for _, needle := range []string{
		"spend.windows",
		"wins[key]",
		"span_hours",
		"start_at",
		`{ key: "today", label: "今日", whole: "今日" }`,
		`{ key: "last_7d", label: "近 7 天", whole: "7 天" }`,
		`{ key: "last_30d", label: "近 30 天", whole: "30 天" }`,
		`不是完整 " + whole + "（余额差分估算）`,
		"≈",
	} {
		if !strings.Contains(QuotaPageHTML, needle) {
			t.Errorf("QuotaPageHTML is missing spend-window read path %q", needle)
		}
	}

	// (b) the coverage hint: element + CSS rule + copy.
	for _, needle := range []string{
		`h("span", "spend-hint"`,
		".spend-hint{",
		"覆盖 ",
		"分钟",
		"采样覆盖不足",
		"余额差分估算",
	} {
		if !strings.Contains(QuotaPageHTML, needle) {
			t.Errorf("QuotaPageHTML is missing spend hint %q", needle)
		}
	}

	// (c) v0.6.1 fallback branch (no windows: flat sums + series coverage).
	for _, needle := range []string{
		"spanFromSince",
		"spend.complete === true",
		"spend.covered_since",
	} {
		if !strings.Contains(QuotaPageHTML, needle) {
			t.Errorf("QuotaPageHTML is missing legacy spend fallback %q", needle)
		}
	}
}

// TestGetQuotaPageHTMLReturnsPage ensures the accessor serves exactly the
// embedded bytes (the management route sends these as the response body).
func TestGetQuotaPageHTMLReturnsPage(t *testing.T) {
	if got := string(GetQuotaPageHTML()); got != QuotaPageHTML {
		t.Error("GetQuotaPageHTML() does not match QuotaPageHTML")
	}
}
