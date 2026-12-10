package plugin

import (
	"strings"
	"testing"
)

// TestQuotaPageVersionMatchesPluginVersion keeps the page's visible version tag
// and PluginVersion from drifting apart (the page is a Go raw string, so
// nothing else would catch it).
func TestQuotaPageVersionMatchesPluginVersion(t *testing.T) {
	if got := "v" + PluginVersion; !strings.Contains(QuotaPageHTML, got) {
		t.Errorf("QuotaPageHTML is missing version tag %q", got)
	}
}

// TestQuotaPageStructure guards the page contract: the three grid ids the
// management tests and pagecheck rely on, the pieces that pagecheck's
// undeclared-identifier / DOM-id guards cannot see, and the v0.6.0 aggregate
// UI that must never come back.
func TestQuotaPageStructure(t *testing.T) {
	for _, id := range []string{"ccAccounts", "ocAccounts", "dsAccounts", "emptyState", "emptySub", "emptyRetry"} {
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
	}
	for _, needle := range mustContain {
		if !strings.Contains(QuotaPageHTML, needle) {
			t.Errorf("QuotaPageHTML is missing %q", needle)
		}
	}

	mustNotContain := []string{
		"all-provider-card",
		"allBadge",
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

// TestGetQuotaPageHTMLReturnsPage ensures the accessor serves exactly the
// embedded bytes (the management route sends these as the response body).
func TestGetQuotaPageHTMLReturnsPage(t *testing.T) {
	if got := string(GetQuotaPageHTML()); got != QuotaPageHTML {
		t.Error("GetQuotaPageHTML() does not match QuotaPageHTML")
	}
}
