package plugin

import (
	"encoding/base64"
)

// QuotaPageHTML contains the full standalone HTML/CSS/JS single-file QuotaCard UI.
//
// v0.6.0: one independent card per credential (renderAccountCard), no
// provider-level status badge, no cross-account aggregation and no provider
// box. The All tab is a plain-text section heading per provider followed by
// each account's own card.
const QuotaPageHTML = `<!DOCTYPE html>
<html lang="zh-CN">
<head>
  <meta charset="UTF-8" />
  <meta name="viewport" content="width=device-width, initial-scale=1.0" />
  <title>用量配额 - CLIProxyAPI</title>
  <style>
    :root {
      --bg-page: #f8fafc;
      --bg-card: #ffffff;
      --bg-subtle: #f1f5f9;
      --border-color: #e2e8f0;
      --text-main: #0f172a;
      --text-muted: #64748b;
      --text-dim: #94a3b8;
      --primary: #3b82f6;
      --primary-hover: #2563eb;
      --primary-subtle: #eff6ff;
      --success: #10b981;
      --success-subtle: #ecfdf5;
      --warning: #f59e0b;
      --warning-subtle: #fffbeb;
      --danger: #ef4444;
      --danger-subtle: #fef2f2;
      --shadow-sm: 0 1px 2px 0 rgb(0 0 0 / 0.05);
      --shadow-md: 0 4px 6px -1px rgb(0 0 0 / 0.1), 0 2px 4px -2px rgb(0 0 0 / 0.1);
      --radius-sm: 6px;
      --radius-md: 10px;
      --radius-lg: 16px;
    }

    /* Auto mode fallback: when no explicit data-theme is set, follow OS dark preference */
    @media (prefers-color-scheme: dark) {
      :root:not([data-theme="light"]):not([data-theme="white"]) {
        --bg-page: #0b0f19;
        --bg-card: #151d30;
        --bg-subtle: #1e293b;
        --border-color: #334155;
        --text-main: #f8fafc;
        --text-muted: #94a3b8;
        --text-dim: #64748b;
        --primary: #60a5fa;
        --primary-hover: #3b82f6;
        --primary-subtle: rgba(59, 130, 246, 0.12);
        --success: #34d399;
        --success-subtle: rgba(16, 185, 129, 0.12);
        --warning: #fbbf24;
        --warning-subtle: rgba(245, 158, 11, 0.12);
        --danger: #f87171;
        --danger-subtle: rgba(239, 68, 68, 0.12);
        --shadow-sm: 0 1px 2px 0 rgb(0 0 0 / 0.3);
        --shadow-md: 0 4px 6px -1px rgb(0 0 0 / 0.4);
      }
    }

    /* Explicit dark theme from Management Center */
    :root[data-theme="dark"] {
      --bg-page: #0b0f19;
      --bg-card: #151d30;
      --bg-subtle: #1e293b;
      --border-color: #334155;
      --text-main: #f8fafc;
      --text-muted: #94a3b8;
      --text-dim: #64748b;
      --primary: #60a5fa;
      --primary-hover: #3b82f6;
      --primary-subtle: rgba(59, 130, 246, 0.12);
      --success: #34d399;
      --success-subtle: rgba(16, 185, 129, 0.12);
      --warning: #fbbf24;
      --warning-subtle: rgba(245, 158, 11, 0.12);
      --danger: #f87171;
      --danger-subtle: rgba(239, 68, 68, 0.12);
      --shadow-sm: 0 1px 2px 0 rgb(0 0 0 / 0.3);
      --shadow-md: 0 4px 6px -1px rgb(0 0 0 / 0.4);
    }

    /* Explicit white / light theme from Management Center: overrides OS dark preference */
    :root[data-theme="white"],
    :root[data-theme="light"] {
      --bg-page: #f8fafc;
      --bg-card: #ffffff;
      --bg-subtle: #f1f5f9;
      --border-color: #e2e8f0;
      --text-main: #0f172a;
      --text-muted: #64748b;
      --text-dim: #94a3b8;
      --primary: #3b82f6;
      --primary-hover: #2563eb;
      --primary-subtle: #eff6ff;
      --success: #10b981;
      --success-subtle: #ecfdf5;
      --warning: #f59e0b;
      --warning-subtle: #fffbeb;
      --danger: #ef4444;
      --danger-subtle: #fef2f2;
      --shadow-sm: 0 1px 2px 0 rgb(0 0 0 / 0.05);
      --shadow-md: 0 4px 6px -1px rgb(0 0 0 / 0.1), 0 2px 4px -2px rgb(0 0 0 / 0.1);
    }

    * {
      box-sizing: border-box;
      margin: 0;
      padding: 0;
    }

    body {
      font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, "Helvetica Neue", Arial, sans-serif;
      background-color: var(--bg-page);
      color: var(--text-main);
      min-height: 100vh;
      padding: 24px 16px;
      display: flex;
      justify-content: center;
      align-items: flex-start;
      line-height: 1.5;
    }

    .container {
      width: 100%;
      max-width: 860px;
      margin: 0 auto;
    }

    .header-card {
      background: var(--bg-card);
      border: 1px solid var(--border-color);
      border-radius: var(--radius-lg);
      padding: 20px 24px;
      margin-bottom: 20px;
      box-shadow: var(--shadow-sm);
      display: flex;
      justify-content: space-between;
      align-items: center;
      flex-wrap: wrap;
      gap: 16px;
    }

    .brand-section {
      display: flex;
      align-items: center;
      gap: 14px;
    }

    .brand-icon {
      width: 44px;
      height: 44px;
      border-radius: var(--radius-md);
      background: linear-gradient(135deg, #3b82f6, #8b5cf6);
      display: flex;
      align-items: center;
      justify-content: center;
      color: white;
      box-shadow: 0 4px 10px rgba(59, 130, 246, 0.3);
    }

    .brand-icon svg {
      width: 26px;
      height: 26px;
    }

    .brand-title {
      font-size: 20px;
      font-weight: 700;
      color: var(--text-main);
      display: flex;
      align-items: center;
      gap: 8px;
    }

    .version-tag {
      font-size: 11px;
      font-weight: 600;
      padding: 2px 8px;
      border-radius: 9999px;
      background: var(--primary-subtle);
      color: var(--primary);
      border: 1px solid var(--primary);
    }

    .plan-tag {
      font-size: 11px;
      font-weight: 700;
      padding: 2px 10px;
      border-radius: 9999px;
      background: linear-gradient(135deg, rgba(139, 92, 246, 0.15), rgba(59, 130, 246, 0.15));
      color: #8b5cf6;
      border: 1px solid rgba(139, 92, 246, 0.35);
      display: inline-flex;
      align-items: center;
      gap: 4px;
      letter-spacing: 0.3px;
      white-space: nowrap;
    }

    :root[data-theme="dark"] .plan-tag {
      background: linear-gradient(135deg, rgba(167, 139, 250, 0.2), rgba(96, 165, 250, 0.2));
      color: #c084fc;
      border-color: rgba(167, 139, 250, 0.45);
    }

    @media (prefers-color-scheme: dark) {
      :root:not([data-theme="light"]):not([data-theme="white"]) .plan-tag {
        background: linear-gradient(135deg, rgba(167, 139, 250, 0.2), rgba(96, 165, 250, 0.2));
        color: #c084fc;
        border-color: rgba(167, 139, 250, 0.45);
      }
    }

    .action-group {
      display: flex;
      align-items: center;
      gap: 10px;
    }

    /* Per-account status chip only: never provider-level */
    .status-badge {
      display: inline-flex;
      align-items: center;
      gap: 6px;
      font-size: 12px;
      font-weight: 600;
      padding: 3px 10px;
      border-radius: 9999px;
      background: var(--bg-subtle);
      color: var(--text-muted);
      border: 1px solid var(--border-color);
      white-space: nowrap;
    }

    .status-dot {
      width: 7px;
      height: 7px;
      border-radius: 50%;
      background: var(--text-dim);
    }

    .status-badge.online .status-dot { background: var(--success); }
    .status-badge.online { background: var(--success-subtle); color: var(--success); border-color: rgba(16, 185, 129, 0.3); }

    .status-badge.warning .status-dot { background: var(--warning); }
    .status-badge.warning { background: var(--warning-subtle); color: var(--warning); border-color: rgba(245, 158, 11, 0.3); }

    .status-badge.exceeded .status-dot { background: var(--danger); }
    .status-badge.exceeded { background: var(--danger-subtle); color: var(--danger); border-color: rgba(239, 68, 68, 0.3); }

    .btn {
      display: inline-flex;
      align-items: center;
      gap: 6px;
      font-size: 13px;
      font-weight: 600;
      padding: 8px 14px;
      border-radius: var(--radius-md);
      cursor: pointer;
      transition: all 0.2s ease;
      border: 1px solid var(--border-color);
      background: var(--bg-card);
      color: var(--text-main);
      outline: none;
    }

    .btn:hover {
      background: var(--bg-subtle);
      border-color: var(--primary);
    }

    .btn-primary {
      background: var(--primary);
      color: white;
      border-color: var(--primary);
    }

    .btn-primary:hover {
      background: var(--primary-hover);
      border-color: var(--primary-hover);
    }

    .btn svg {
      width: 15px;
      height: 15px;
    }

    .spin {
      animation: spin 1s linear infinite;
    }

    @keyframes spin {
      from { transform: rotate(0deg); }
      to { transform: rotate(360deg); }
    }

    /* Error / Warning Alert Banner */
    .alert {
      display: none;
      padding: 14px 18px;
      border-radius: var(--radius-md);
      margin-bottom: 20px;
      font-size: 13px;
      align-items: center;
      gap: 10px;
      border: 1px solid transparent;
    }

    .alert.show {
      display: flex;
    }

    .alert-danger {
      background: var(--danger-subtle);
      color: var(--danger);
      border-color: rgba(239, 68, 68, 0.3);
    }

    .alert-warning {
      background: var(--warning-subtle);
      color: var(--warning);
      border-color: rgba(245, 158, 11, 0.3);
    }

    /* Drawer / Settings */
    .settings-drawer {
      display: none;
      background: var(--bg-card);
      border: 1px solid var(--border-color);
      border-radius: var(--radius-lg);
      padding: 20px;
      margin-bottom: 20px;
      box-shadow: var(--shadow-sm);
    }

    .settings-drawer.open {
      display: block;
    }

    .drawer-title {
      font-size: 15px;
      font-weight: 700;
      margin-bottom: 14px;
      display: flex;
      justify-content: space-between;
      align-items: center;
    }

    .form-grid {
      display: grid;
      grid-template-columns: 1fr 1fr;
      gap: 14px;
    }

    .form-grid.three {
      grid-template-columns: 1fr 1fr 1fr;
      margin-top: 14px;
    }

    @media (max-width: 700px) {
      .form-grid,
      .form-grid.three {
        grid-template-columns: 1fr;
      }
    }

    .form-group {
      display: flex;
      flex-direction: column;
      gap: 6px;
    }

    .form-group label {
      font-size: 12px;
      font-weight: 600;
      color: var(--text-muted);
    }

    .form-control {
      background: var(--bg-subtle);
      border: 1px solid var(--border-color);
      border-radius: var(--radius-sm);
      padding: 8px 12px;
      font-size: 13px;
      color: var(--text-main);
      outline: none;
      font-family: monospace;
    }

    .form-control:focus {
      border-color: var(--primary);
    }

    textarea.form-control {
      resize: vertical;
    }

    .form-hint {
      font-size: 11px;
      color: var(--text-dim);
    }

    /* Tab bar */
    .tab-bar {
      display: flex;
      gap: 6px;
      background: var(--bg-card);
      border: 1px solid var(--border-color);
      border-radius: var(--radius-lg);
      padding: 6px;
      margin-bottom: 20px;
      box-shadow: var(--shadow-sm);
      flex-wrap: wrap;
    }

    .tab-btn {
      flex: 1 1 auto;
      border: none;
      background: transparent;
      color: var(--text-muted);
      font-size: 13px;
      font-weight: 600;
      padding: 8px 12px;
      border-radius: var(--radius-md);
      cursor: pointer;
      transition: all 0.2s ease;
      font-family: inherit;
      white-space: nowrap;
    }

    .tab-btn:hover {
      color: var(--text-main);
      background: var(--bg-subtle);
    }

    .tab-btn.active {
      background: var(--primary);
      color: #fff;
    }

    .tab-section {
      display: none;
    }

    .tab-section.active {
      display: block;
    }

    /* All tab provider heading: plain text only — no border, background, card
       or badge. Accounts below are never boxed together. */
    .provider-head {
      font-size: 13px;
      font-weight: 700;
      color: var(--text-muted);
      letter-spacing: 0.3px;
      margin: 18px 2px 10px;
    }

    .provider-head:first-child {
      margin-top: 0;
    }

    /* Provider-level failure line, shown inside that provider section only */
    .err-line {
      display: none;
      font-size: 12px;
      color: var(--danger);
      background: var(--danger-subtle);
      border: 1px solid rgba(239, 68, 68, 0.3);
      border-radius: var(--radius-sm);
      padding: 8px 10px;
      margin-bottom: 10px;
      word-break: break-all;
    }

    .err-line.show {
      display: block;
    }

    .empty-hint {
      font-size: 12.5px;
      color: var(--text-dim);
      padding: 4px 2px 10px;
    }

    .acct-list {
      display: flex;
      flex-direction: column;
    }

    /* One self-contained card per account (own border/background/padding) */
    .acct-card {
      background: var(--bg-card);
      border: 1px solid var(--border-color);
      border-radius: var(--radius-lg);
      padding: 16px 18px;
      box-shadow: var(--shadow-sm);
      display: flex;
      flex-direction: column;
      gap: 10px;
      margin-bottom: 12px;
    }

    /* offline/error: keep previous numbers but grey the card out */
    .acct-card.is-down {
      filter: grayscale(0.6);
      opacity: 0.72;
    }

    .acct-head {
      display: flex;
      align-items: center;
      justify-content: space-between;
      gap: 10px;
    }

    .acct-id {
      display: flex;
      align-items: center;
      gap: 8px;
      flex-wrap: wrap;
      min-width: 0;
    }

    .acct-label {
      font-size: 14px;
      font-weight: 700;
      color: var(--text-main);
    }

    .acct-key {
      font-family: monospace;
      font-size: 11px;
      color: var(--text-dim);
    }

    .acct-note {
      font-size: 11.5px;
      color: var(--text-muted);
      word-break: break-word;
    }

    .acct-rows {
      display: flex;
      flex-direction: column;
      gap: 8px;
    }

    /* Window row: name | bar (minmax(0,1fr) so long timers never squeeze it)
       | right-aligned percent | left-aligned countdown */
    .oc-win-row {
      display: grid;
      grid-template-columns: 84px minmax(0, 1fr) 52px 96px;
      align-items: center;
      gap: 10px;
    }

    @media (max-width: 640px) {
      .oc-win-row {
        grid-template-columns: 84px minmax(0, 1fr) 48px;
      }
      .oc-win-reset {
        display: none;
      }
    }

    .oc-win-name {
      font-size: 12px;
      font-weight: 600;
      color: var(--text-muted);
      white-space: nowrap;
    }

    .oc-win-bar {
      height: 8px;
    }

    .oc-win-pct {
      font-size: 13px;
      font-weight: 700;
      color: var(--text-main);
      white-space: nowrap;
      text-align: right;
      font-feature-settings: "tnum";
    }

    .oc-win-pct.warn { color: var(--warning); }
    .oc-win-pct.bad { color: var(--danger); }

    .oc-win-reset {
      font-size: 12px;
      text-align: left;
      white-space: nowrap;
      font-feature-settings: "tnum";
    }

    .countdown-timer {
      font-size: 12px;
      font-weight: 700;
      color: var(--text-main);
      font-family: monospace;
      letter-spacing: 0.5px;
    }

    /* Command Code money sub-line: aligned under the progress bar */
    .acct-win-money {
      font-size: 11.5px;
      color: var(--text-dim);
      padding-left: 94px;
      margin-top: -4px;
      font-feature-settings: "tnum";
    }

    /* Label/value lines: credits, balance, spend, trend, samples */
    .acct-kv {
      display: flex;
      gap: 10px;
      align-items: baseline;
      font-size: 12.5px;
    }

    .acct-kv-label {
      flex: 0 0 auto;
      min-width: 34px;
      color: var(--text-muted);
      font-weight: 600;
    }

    .acct-kv-val {
      color: var(--text-main);
      font-feature-settings: "tnum";
      word-break: break-word;
    }

    /* Progress bar */
    .progress-track {
      width: 100%;
      height: 12px;
      background: var(--bg-subtle);
      border-radius: 9999px;
      overflow: hidden;
      position: relative;
    }

    .progress-bar {
      height: 100%;
      border-radius: 9999px;
      transition: width 0.6s cubic-bezier(0.4, 0, 0.2, 1), background 0.3s ease;
      width: 0%;
      background: linear-gradient(90deg, #10b981, #06b6d4);
    }

    .progress-bar.warning {
      background: linear-gradient(90deg, #f59e0b, #fbbf24);
    }

    .progress-bar.danger {
      background: linear-gradient(90deg, #ef4444, #f87171);
    }

    /* Footer */
    .footer-bar {
      display: flex;
      justify-content: space-between;
      align-items: center;
      flex-wrap: wrap;
      gap: 12px;
      padding: 12px 8px;
      font-size: 12px;
      color: var(--text-dim);
    }
  </style>
</head>
<body>
  <div class="container">
    <!-- Header Card -->
    <div class="header-card">
      <div class="brand-section">
        <div class="brand-icon">
          <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
            <polyline points="16 18 22 12 16 6"></polyline>
            <polyline points="8 6 2 12 8 18"></polyline>
          </svg>
        </div>
        <div>
          <div class="brand-title">
            用量配额
            <span class="version-tag">v0.6.0</span>
          </div>
        </div>
      </div>

      <div class="action-group">
        <button id="btnSettings" class="btn" title="配置选项">
          <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
            <circle cx="12" cy="12" r="3"></circle>
            <path d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 0 1 0 2.83 2 2 0 0 1-2.83 0l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 0 1-2 2 2 2 0 0 1-2-2v-.09A1.65 1.65 0 0 0 9 19.4a1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 0 1-2.83 0 2 2 0 0 1 0-2.83l.06-.06a1.65 1.65 0 0 0 .33-1.82 1.65 1.65 0 0 0-1.51-1H3a2 2 0 0 1-2-2 2 2 0 0 1 2-2h.09A1.65 1.65 0 0 0 4.6 9a1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 0 1 0-2.83 2 2 0 0 1 2.83 0l.06.06a1.65 1.65 0 0 0 1.82.33H9a1.65 1.65 0 0 0 1-1.51V3a2 2 0 0 1 2-2 2 2 0 0 1 2 2v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 0 1 2.83 0 2 2 0 0 1 0 2.83l-.06.06a1.65 1.65 0 0 0-.33 1.82V9a1.65 1.65 0 0 0 1.51 1H21a2 2 0 0 1 2 2 2 2 0 0 1-2 2h-.09a1.65 1.65 0 0 0-1.51 1z"></path>
          </svg>
        </button>

        <button id="btnRefresh" class="btn btn-primary">
          <svg id="refreshIcon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
            <polyline points="23 4 23 10 17 10"></polyline>
            <polyline points="1 20 1 14 7 14"></polyline>
            <path d="M3.51 9a9 9 0 0 1 14.85-3.36L23 10M1 14l4.64 4.36A9 9 0 0 0 20.49 15"></path>
          </svg>
          刷新
        </button>
      </div>
    </div>

    <!-- Tab Bar: All is the default tab (no hash) -->
    <div id="tabBar" class="tab-bar">
      <button type="button" class="tab-btn active" data-tab="all">All</button>
      <button type="button" class="tab-btn" data-tab="commandcode">Command Code</button>
      <button type="button" class="tab-btn" data-tab="opencode">OpenCode Go</button>
      <button type="button" class="tab-btn" data-tab="deepseek">DeepSeek 官方</button>
    </div>

    <!-- Alert Message -->
    <div id="alertBox" class="alert alert-danger">
      <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><circle cx="12" cy="12" r="10"></circle><line x1="12" y1="8" x2="12" y2="12"></line><line x1="12" y1="16" x2="12.01" y2="16"></line></svg>
      <span id="alertMsg">加载失败</span>
    </div>

    <!-- Settings Drawer -->
    <div id="settingsDrawer" class="settings-drawer">
      <div class="drawer-title">
        <span>诊断与访问配置</span>
        <button id="btnCloseSettings" class="btn" style="padding:4px 8px;">关闭</button>
      </div>
      <div class="form-grid">
        <div class="form-group">
          <label for="inputMgmtKey">CLIProxyAPI 管理密钥 (Management Key)</label>
          <input type="password" id="inputMgmtKey" class="form-control" placeholder="留空则自动从浏览器 localStorage 探测" />
        </div>
        <div class="form-group">
          <label for="inputSessionToken">Command Code 会话 Token (Session Token 测试)</label>
          <input type="password" id="inputSessionToken" class="form-control" placeholder="覆盖测试: __Secure-commandcode_prod_.session_token" />
        </div>
      </div>
      <div class="form-grid three">
        <div class="form-group">
          <label for="inputCommandCodeKeys">Command Code Keys</label>
          <textarea id="inputCommandCodeKeys" class="form-control" rows="3" placeholder="每行一个 user_..."></textarea>
          <span class="form-hint">每行一个 key；仅当次请求生效，不持久化</span>
        </div>
        <div class="form-group">
          <label for="inputOpenCodeKeys">OpenCode Go Keys</label>
          <textarea id="inputOpenCodeKeys" class="form-control" rows="3" placeholder="每行一个 oc_sk_..."></textarea>
          <span class="form-hint">每行一个 key；仅当次请求生效，不持久化</span>
        </div>
        <div class="form-group">
          <label for="inputDeepSeekKeys">DeepSeek Keys</label>
          <textarea id="inputDeepSeekKeys" class="form-control" rows="3" placeholder="每行一个 sk-..."></textarea>
          <span class="form-hint">每行一个 key；仅当次请求生效，不持久化</span>
        </div>
      </div>
      <div style="margin-top: 14px; display: flex; justify-content: flex-end; gap: 10px;">
        <button id="btnSaveConfig" class="btn btn-primary">保存并重新获取用量</button>
      </div>
    </div>

    <!-- Tab: All — plain text heading per provider, then each account's own card -->
    <div id="sectionAll" class="tab-section active">
      <div class="provider-head">Command Code</div>
      <div id="allErrorCommandcode" class="err-line"></div>
      <div id="allBodyCommandcode" class="acct-list">尚未加载</div>

      <div class="provider-head">OpenCode Go</div>
      <div id="allErrorOpencode" class="err-line"></div>
      <div id="allBodyOpencode" class="acct-list">尚未加载</div>

      <div class="provider-head">DeepSeek 官方</div>
      <div id="allErrorDeepseek" class="err-line"></div>
      <div id="allBodyDeepseek" class="acct-list">尚未加载</div>
    </div>

    <!-- Tab: Command Code -->
    <div id="sectionCommandcode" class="tab-section">
      <div id="ccError" class="err-line"></div>
      <div id="ccAccounts" class="acct-list">尚未加载</div>
    </div>

    <!-- Tab: OpenCode Go -->
    <div id="sectionOpencode" class="tab-section">
      <div id="ocError" class="err-line"></div>
      <div id="ocAccounts" class="acct-list">尚未加载</div>
    </div>

    <!-- Tab: DeepSeek 官方 -->
    <div id="sectionDeepseek" class="tab-section">
      <div id="dsError" class="err-line"></div>
      <div id="dsAccounts" class="acct-list">尚未加载</div>
    </div>

    <!-- Footer Status -->
    <div class="footer-bar">
      <div>最后同步时间: <span id="lastUpdated">-</span></div>
      <div>数据源: Command Code · OpenCode Go · DeepSeek 官方</div>
    </div>
  </div>

  <script>
    (function () {
      "use strict";

      const ALL_ENDPOINT = "/v0/management/plugins/commandcode/all";

      // Elements
      const btnRefresh = document.getElementById("btnRefresh");
      const refreshIcon = document.getElementById("refreshIcon");
      const btnSettings = document.getElementById("btnSettings");
      const btnCloseSettings = document.getElementById("btnCloseSettings");
      const btnSaveConfig = document.getElementById("btnSaveConfig");
      const tabBar = document.getElementById("tabBar");
      const settingsDrawer = document.getElementById("settingsDrawer");
      const inputMgmtKey = document.getElementById("inputMgmtKey");
      const inputSessionToken = document.getElementById("inputSessionToken");
      const inputCommandCodeKeys = document.getElementById("inputCommandCodeKeys");
      const inputOpenCodeKeys = document.getElementById("inputOpenCodeKeys");
      const inputDeepSeekKeys = document.getElementById("inputDeepSeekKeys");
      const alertBox = document.getElementById("alertBox");
      const alertMsg = document.getElementById("alertMsg");
      const lastUpdated = document.getElementById("lastUpdated");

      // One section per tab
      const sectionAll = document.getElementById("sectionAll");
      const sectionCommandcode = document.getElementById("sectionCommandcode");
      const sectionOpencode = document.getElementById("sectionOpencode");
      const sectionDeepseek = document.getElementById("sectionDeepseek");

      // Per-provider card containers + inline error lines (tab view and All tab)
      const ccAccounts = document.getElementById("ccAccounts");
      const ccError = document.getElementById("ccError");
      const ocAccounts = document.getElementById("ocAccounts");
      const ocError = document.getElementById("ocError");
      const dsAccounts = document.getElementById("dsAccounts");
      const dsError = document.getElementById("dsError");

      const allBodyCommandcode = document.getElementById("allBodyCommandcode");
      const allErrorCommandcode = document.getElementById("allErrorCommandcode");
      const allBodyOpencode = document.getElementById("allBodyOpencode");
      const allErrorOpencode = document.getElementById("allErrorOpencode");
      const allBodyDeepseek = document.getElementById("allBodyDeepseek");
      const allErrorDeepseek = document.getElementById("allErrorDeepseek");

      const TABS = ["all", "commandcode", "opencode", "deepseek"];

      const SECTION_BY_TAB = {
        all: sectionAll,
        commandcode: sectionCommandcode,
        opencode: sectionOpencode,
        deepseek: sectionDeepseek
      };

      // Each provider renders into its own tab container and into the All tab;
      // accounts are concatenated, never wrapped in a shared box.
      const PROVIDER_SLOTS = {
        commandcode: { tab: ccAccounts, tabErr: ccError, all: allBodyCommandcode, allErr: allErrorCommandcode },
        opencode: { tab: ocAccounts, tabErr: ocError, all: allBodyOpencode, allErr: allErrorOpencode },
        deepseek: { tab: dsAccounts, tabErr: dsError, all: allBodyDeepseek, allErr: allErrorDeepseek }
      };

      // Uniform window order for commandcode and opencode
      const WINDOW_DEFS = [
        { name: "Rolling 5h", key: "rolling_5h" },
        { name: "Weekly", key: "weekly" },
        { name: "Monthly", key: "monthly" }
      ];

      // Per-account chip text: one chip per card, derived from that account only
      const STATE_CHIPS = {
        online: { cls: "online", text: "正常" },
        warning: { cls: "warning", text: "紧张" },
        exceeded: { cls: "exceeded", text: "超限" },
        exhausted: { cls: "exceeded", text: "已耗尽" },
        disabled: { cls: "warning", text: "已停用" },
        offline: { cls: "exceeded", text: "离线" },
        error: { cls: "exceeded", text: "查询失败" }
      };

      function pad(n) {
        return n < 10 ? "0" + n : String(n);
      }

      function esc(s) {
        return String(s === null || s === undefined ? "" : s)
          .replace(/&/g, "&amp;")
          .replace(/</g, "&lt;")
          .replace(/>/g, "&gt;")
          .replace(/"/g, "&quot;");
      }

      function getStoredManagementKey() {
        if (inputMgmtKey.value.trim()) {
          return inputMgmtKey.value.trim();
        }
        const keys = ["management_key", "managementKey", "cpa_management_key", "token"];
        for (let i = 0; i < keys.length; i++) {
          const val = localStorage.getItem(keys[i]);
          if (val && val.trim()) {
            return val.trim();
          }
        }
        return "";
      }

      function showAlert(message, isWarning) {
        alertMsg.textContent = message;
        alertBox.className = isWarning ? "alert alert-warning show" : "alert alert-danger show";
      }

      function hideAlert() {
        alertBox.className = "alert";
      }

      function splitKeys(text) {
        const raw = String(text === null || text === undefined ? "" : text).split("\n");
        const out = [];
        for (let i = 0; i < raw.length; i++) {
          const v = raw[i].trim();
          if (v) {
            out.push(v);
          }
        }
        return out;
      }

      // Returns a clamped number in [0,100], or null when missing/invalid.
      // Missing data must never be rendered as 0.
      function clampPercent(v) {
        if (v === null || v === undefined || v === "") {
          return null;
        }
        const n = Number(v);
        if (!isFinite(n)) {
          return null;
        }
        return Math.min(100, Math.max(0, n));
      }

      // Unknown status values never error: only an explicit exceeded flag or
      // status "exceeded", or percent >= 100, count as exceeded.
      function levelOf(pct, isExceeded) {
        if (isExceeded || (pct !== null && pct >= 100)) {
          return "exceeded";
        }
        if (pct !== null && pct >= 80) {
          return "warning";
        }
        return "online";
      }

      // Command Code amounts are denominated in USD; missing values render "-"
      // (never "$0.00", which would fake real data).
      function fmtUSD(v) {
        if (v === null || v === undefined || v === "") {
          return "-";
        }
        const n = Number(v);
        if (!isFinite(n)) {
          return esc(v);
        }
        return "$" + n.toFixed(2);
      }

      // DeepSeek money carries its own currency symbol from the contract
      function fmtMoney(symbol, v) {
        if (v === null || v === undefined || v === "") {
          return "-";
        }
        const n = Number(v);
        const num = isFinite(n) ? n.toFixed(2) : String(v);
        return esc(symbol || "") + esc(num);
      }

      function fmtTime(iso) {
        if (!iso) {
          return "-";
        }
        const t = new Date(iso);
        if (isNaN(t.getTime())) {
          return "-";
        }
        const now = new Date();
        const sameDay = t.getFullYear() === now.getFullYear() &&
          t.getMonth() === now.getMonth() &&
          t.getDate() === now.getDate();
        const hms = pad(t.getHours()) + ":" + pad(t.getMinutes()) + ":" + pad(t.getSeconds());
        if (sameDay) {
          return hms;
        }
        return (t.getMonth() + 1) + "-" + pad(t.getDate()) + " " + hms;
      }

      function agoOf(iso) {
        if (!iso) {
          return "";
        }
        const t = new Date(iso);
        if (isNaN(t.getTime())) {
          return "";
        }
        const diff = Date.now() - t.getTime();
        if (diff < 60000) {
          return "刚刚";
        }
        const mins = Math.floor(diff / 60000);
        if (mins < 60) {
          return mins + " 分钟前";
        }
        const hours = Math.floor(mins / 60);
        if (hours < 24) {
          return hours + " 小时前";
        }
        return Math.floor(hours / 24) + " 天前";
      }

      function lastSuccessText(iso) {
        if (!iso) {
          return "";
        }
        const t = fmtTime(iso);
        if (t === "-") {
          return "";
        }
        const ago = agoOf(iso);
        return t + (ago ? "（" + ago + "）" : "");
      }

      function formatCountdown(targetDate) {
        if (!targetDate) {
          return "-";
        }
        const diff = targetDate.getTime() - Date.now();
        if (diff <= 0) {
          return "已可重置";
        }
        const days = Math.floor(diff / (1000 * 60 * 60 * 24));
        const hours = Math.floor((diff % (1000 * 60 * 60 * 24)) / (1000 * 60 * 60));
        const minutes = Math.floor((diff % (1000 * 60 * 60)) / (1000 * 60));
        const seconds = Math.floor((diff % (1000 * 60)) / 1000);
        if (days > 0) {
          return days + "天 " + pad(hours) + ":" + pad(minutes) + ":" + pad(seconds);
        }
        return pad(hours) + ":" + pad(minutes) + ":" + pad(seconds);
      }

      // Resolve one countdown element's target. data-reset-at wins; otherwise
      // data-reset-secs is converted once and rewritten as data-reset-at so the
      // countdown does not drift on every tick.
      function resolveTarget(el) {
        const at = el.getAttribute("data-reset-at");
        if (at) {
          const t = new Date(at);
          if (!isNaN(t.getTime())) {
            return t;
          }
        }
        const secs = Number(el.getAttribute("data-reset-secs"));
        if (secs > 0) {
          const target = new Date(Date.now() + secs * 1000);
          el.setAttribute("data-reset-at", target.toISOString());
          el.removeAttribute("data-reset-secs");
          return target;
        }
        return null;
      }

      // One timer loop walks every card's window rows (no per-element globals)
      function updateTimers() {
        const els = document.querySelectorAll(".oc-win-reset");
        for (let i = 0; i < els.length; i++) {
          const el = els[i];
          const target = resolveTarget(el);
          el.textContent = target ? formatCountdown(target) : "-";
        }
      }

      function chipFor(account, state) {
        if (state === "error" && account.status_code === 401) {
          return { cls: "exceeded", text: "凭据无效" };
        }
        return STATE_CHIPS[state] || STATE_CHIPS.error;
      }

      // Three-state note: disabled/exhausted explain themselves, offline/error
      // keep the previous numbers and state when they were last good.
      function noteFor(account, state) {
        const last = lastSuccessText(account.last_success);
        const code = account.status_code ? "上游 " + account.status_code : "";
        if (state === "offline") {
          const parts = ["离线"];
          if (code) {
            parts.push(code);
          }
          if (last) {
            parts.push("最后成功 " + last);
          }
          return parts.join(" · ");
        }
        if (state === "error") {
          if (account.status_code === 401) {
            return "凭据无效，请检查该 key 或从配置中移除" + (last ? " · 最后成功 " + last : "");
          }
          const parts = ["查询失败"];
          if (code) {
            parts.push(code);
          }
          if (last) {
            parts.push("最后成功 " + last);
          }
          return parts.join(" · ");
        }
        if (state === "disabled") {
          return "上游报告该账号已停用";
        }
        if (state === "exhausted") {
          return "上游报告该账号额度已耗尽";
        }
        return "";
      }

      function resetAttrs(win) {
        if (win.reset_at) {
          const t = new Date(win.reset_at);
          if (!isNaN(t.getTime())) {
            return ' data-reset-at="' + esc(t.toISOString()) + '"';
          }
        }
        if (win.reset_in_seconds > 0) {
          return ' data-reset-secs="' + esc(String(win.reset_in_seconds)) + '"';
        }
        return "";
      }

      function kvRow(label, valueHtml) {
        return '<div class="acct-kv"><span class="acct-kv-label">' + esc(label) +
          '</span><span class="acct-kv-val">' + valueHtml + '</span></div>';
      }

      // commandcode: money columns when used/cap are present, percent always,
      // countdown from reset_at or reset_in_seconds. opencode: percent only.
      function windowRows(provider, windows) {
        let out = "";
        for (let i = 0; i < WINDOW_DEFS.length; i++) {
          const def = WINDOW_DEFS[i];
          const win = windows && windows[def.key] ? windows[def.key] : null;
          const pct = win ? clampPercent(win.percent) : null;
          const isExceeded = win ? (win.exceeded === true || win.status === "exceeded") : false;
          const level = win ? levelOf(pct, isExceeded) : "";
          const barCls = level === "exceeded" ? " danger" : level === "warning" ? " warning" : "";
          const pctCls = level === "exceeded" ? " bad" : (pct !== null && pct >= 80 ? " warn" : "");
          const pctText = pct === null ? "-" : Math.round(pct) + "%";
          const width = pct === null ? 0 : pct;
          out += '<div class="oc-win-row">' +
            '<span class="oc-win-name">' + def.name + '</span>' +
            '<div class="progress-track oc-win-bar"><div class="progress-bar' + barCls + '" style="width:' + width + '%"></div></div>' +
            '<span class="oc-win-pct' + pctCls + '">' + pctText + '</span>' +
            '<span class="oc-win-reset countdown-timer"' + (win ? resetAttrs(win) : "") + '>-</span>' +
            '</div>';
          if (provider === "commandcode" && win && (win.used || win.cap || win.remaining)) {
            let money = "已用 " + fmtUSD(win.used) + " / " + fmtUSD(win.cap);
            if (win.remaining) {
              money += " · 剩余 " + fmtUSD(win.remaining);
            }
            out += '<div class="acct-win-money">' + money + '</div>';
          }
        }
        return out;
      }

      function creditsRow(credits) {
        if (!credits) {
          return "";
        }
        const parts = [];
        if (credits.monthly) {
          parts.push("月度 " + fmtUSD(credits.monthly));
        }
        if (credits.opensource) {
          parts.push("赠送 " + fmtUSD(credits.opensource));
        }
        if (credits.available) {
          parts.push("可用 " + fmtUSD(credits.available));
        }
        if (parts.length === 0) {
          return "";
        }
        return kvRow("额度", parts.join(" · "));
      }

      // DeepSeek: balance (multi-currency joined with " · ") + derived spend
      function deepSeekBlock(account) {
        const bal = account.balance;
        const spend = account.spend;
        let out = "";

        let primary = null;
        const parts = [];
        if (bal && Array.isArray(bal.entries)) {
          for (let i = 0; i < bal.entries.length; i++) {
            const e = bal.entries[i];
            if (e && !primary && e.currency === bal.primary_currency) {
              primary = e;
            }
            if (e) {
              parts.push(fmtMoney(e.symbol, e.total));
            }
          }
          if (!primary && bal.entries.length > 0) {
            primary = bal.entries[0];
          }
        }
        out += kvRow("余额", parts.length > 0 ? parts.join(" · ") : "-");

        const split = [];
        if (primary) {
          split.push("充值 " + fmtMoney(primary.symbol, primary.topped_up));
          split.push("赠送 " + fmtMoney(primary.symbol, primary.granted));
        }
        out += kvRow("分项", split.length > 0 ? split.join(" · ") : "-");

        const sym = (spend && spend.symbol) || (primary ? primary.symbol : "");
        if (spend) {
          out += kvRow("消费",
            "今日 " + fmtMoney(sym, spend.today) +
            " · 近7天 " + fmtMoney(sym, spend.last_7d) +
            " · 近30天 " + fmtMoney(sym, spend.last_30d));
        } else {
          out += kvRow("消费", "-");
        }

        // 已用尽 when the upstream says so or the primary balance is <= 0
        let usedUp = String(account.state || "") === "exhausted";
        if (primary && primary.total !== undefined && primary.total !== null && primary.total !== "") {
          const totalNum = Number(primary.total);
          if (isFinite(totalNum) && totalNum <= 0) {
            usedUp = true;
          }
        }
        const trend = [];
        if (spend && spend.per_day) {
          trend.push("日均 " + fmtMoney(sym, spend.per_day));
        }
        if (spend && spend.runs_out_at) {
          const d = new Date(spend.runs_out_at);
          const day = isNaN(d.getTime())
            ? "-"
            : d.getFullYear() + "-" + pad(d.getMonth() + 1) + "-" + pad(d.getDate());
          const days = typeof spend.runs_out_days === "number" && spend.runs_out_days > 0
            ? spend.runs_out_days
            : null;
          trend.push((days !== null ? "预计 " + days + " 天后用尽" : "预计用尽") + " (" + day + ")");
        } else if (usedUp) {
          trend.push("已用尽");
        }
        out += kvRow("趋势", trend.length > 0 ? trend.join(" · ") : "-");

        const sampled = [];
        if (spend && typeof spend.points === "number") {
          sampled.push(spend.points + " 点");
        }
        const last = lastSuccessText(account.last_success);
        if (last) {
          sampled.push("最后成功 " + last);
        }
        out += kvRow("采样", sampled.length > 0 ? sampled.join(" · ") : "-");
        return out;
      }

      // ONE shared renderer: every tab goes through this and each account gets
      // its own self-contained card. No provider-level status, no cross-account
      // math anywhere.
      function renderAccountCard(provider, account) {
        const acc = account || {};
        const state = acc.state ? String(acc.state) : (acc.ok ? "online" : "error");
        const chip = chipFor(acc, state);
        const isDown = state === "offline" || state === "error";
        const keyId = acc.key_id ? String(acc.key_id) : "";
        const label = acc.label ? String(acc.label) : (keyId || "-");

        let html = '<div class="acct-card' + (isDown ? " is-down" : "") + '">';
        html += '<div class="acct-head"><div class="acct-id">';
        if (keyId && keyId !== label) {
          html += '<span class="acct-label">' + esc(label) + '</span>' +
            '<span class="acct-key">' + esc(keyId) + '</span>';
        } else {
          html += '<span class="acct-label">' + esc(label) + '</span>' +
            '<span class="acct-key">' + esc(keyId || label) + '</span>';
        }
        const plan = acc.plan;
        if (provider === "commandcode" && plan && (plan.name || plan.code)) {
          html += '<span class="plan-tag">Plan: ' + esc(plan.name || plan.code) + '</span>';
        }
        html += '</div><span class="status-badge ' + chip.cls + '"><span class="status-dot"></span>' +
          '<span>' + esc(chip.text) + '</span></span></div>';

        const note = noteFor(acc, state);
        if (note) {
          html += '<div class="acct-note">' + esc(note) + '</div>';
        }

        if (provider === "commandcode" || provider === "opencode") {
          html += '<div class="acct-rows">' + windowRows(provider, acc.windows) + '</div>';
          if (provider === "commandcode") {
            html += creditsRow(acc.credits);
          }
        } else {
          html += deepSeekBlock(acc);
        }

        html += '</div>';
        return html;
      }

      function setErrLine(el, msg) {
        if (msg) {
          el.textContent = String(msg);
          el.classList.add("show");
        } else {
          el.textContent = "";
          el.classList.remove("show");
        }
      }

      // Renders one provider group: each account card, plus a provider-level
      // failure line inside that provider section only.
      function paintProvider(provider, payload, providerErr) {
        const slot = PROVIDER_SLOTS[provider];
        if (!slot) {
          return;
        }
        const accounts = payload && Array.isArray(payload.accounts) ? payload.accounts : [];
        let cards = "";
        for (let i = 0; i < accounts.length; i++) {
          cards += renderAccountCard(provider, accounts[i]);
        }
        const body = cards || '<div class="empty-hint">暂无账号数据</div>';
        slot.tab.innerHTML = body;
        slot.all.innerHTML = body;
        const errMsg = providerErr || (payload && payload.error) || "";
        setErrLine(slot.tabErr, errMsg);
        setErrLine(slot.allErr, errMsg);
      }

      function paintAllProvidersWithError(msg) {
        paintProvider("commandcode", null, msg);
        paintProvider("opencode", null, msg);
        paintProvider("deepseek", null, msg);
      }

      function tabFromHash(raw) {
        const name = String(raw === null || raw === undefined ? "" : raw).replace(/^#/, "");
        for (let i = 0; i < TABS.length; i++) {
          if (TABS[i] === name) {
            return name;
          }
        }
        return "all";
      }

      function setActiveTab(tab, updateHash) {
        const target = SECTION_BY_TAB[tab] ? tab : "all";
        const btns = document.querySelectorAll(".tab-btn");
        for (let i = 0; i < btns.length; i++) {
          btns[i].classList.toggle("active", btns[i].getAttribute("data-tab") === target);
        }
        for (let i = 0; i < TABS.length; i++) {
          SECTION_BY_TAB[TABS[i]].classList.toggle("active", TABS[i] === target);
        }
        if (updateHash) {
          if (target === "all") {
            // All is the default tab: no hash
            history.replaceState(null, "", location.pathname + location.search);
          } else {
            location.hash = target;
          }
        }
      }

      // Single request for all three providers; each group is rendered from its
      // own payload and a provider-level failure stays inside that section.
      async function fetchUsage() {
        refreshIcon.classList.add("spin");
        btnRefresh.disabled = true;

        const mgmtKey = getStoredManagementKey();
        const headers = {
          "Accept": "application/json",
          "Content-Type": "application/json"
        };
        if (mgmtKey) {
          headers["Authorization"] = "Bearer " + mgmtKey;
          headers["X-Management-Key"] = mgmtKey;
        }

        // Overrides affect this request only and are never persisted
        const bodyObj = {};
        const sessionToken = inputSessionToken.value.trim();
        const ccKeys = splitKeys(inputCommandCodeKeys.value);
        const ocKeys = splitKeys(inputOpenCodeKeys.value);
        const dsKeys = splitKeys(inputDeepSeekKeys.value);
        if (sessionToken) {
          bodyObj.session_token = sessionToken;
        }
        if (ccKeys.length > 0) {
          bodyObj.commandcode_api_keys = ccKeys;
        }
        if (ocKeys.length > 0) {
          bodyObj.opencode_api_keys = ocKeys;
        }
        if (dsKeys.length > 0) {
          bodyObj.deepseek_api_keys = dsKeys;
        }

        try {
          const res = await fetch(ALL_ENDPOINT, {
            method: "POST",
            headers: headers,
            body: JSON.stringify(bodyObj)
          });

          if (res.status === 401 || res.status === 403) {
            settingsDrawer.classList.add("open");
            showAlert("需要 CLIProxyAPI 管理密钥 (401/403)。请在设置中填入 Management Key 并保存。", true);
            return;
          }

          let json = null;
          try {
            json = await res.json();
          } catch (e) {
            json = null;
          }
          if (!json) {
            const msg = "获取配额失败 (HTTP " + res.status + ")";
            paintAllProvidersWithError(msg);
            showAlert(msg);
            return;
          }

          const providers = json.providers || {};
          const errs = json.errors || {};
          paintProvider("commandcode", providers.commandcode, errs.commandcode);
          paintProvider("opencode", providers.opencode, errs.opencode);
          paintProvider("deepseek", providers.deepseek, errs.deepseek);

          if (json.ok === false) {
            showAlert("所有数据源查询失败，请检查配置或凭据。");
          } else {
            hideAlert();
          }

          const ts = json.updated_at ? new Date(json.updated_at) : new Date();
          lastUpdated.textContent = isNaN(ts.getTime()) ? new Date().toLocaleString() : ts.toLocaleString();
          updateTimers();
        } catch (err) {
          const msg = "网络或同源请求错误: " + err.message;
          paintAllProvidersWithError(msg);
          showAlert(msg);
        } finally {
          refreshIcon.classList.remove("spin");
          btnRefresh.disabled = false;
        }
      }

      // Event Listeners
      btnRefresh.addEventListener("click", fetchUsage);

      btnSettings.addEventListener("click", function () {
        settingsDrawer.classList.toggle("open");
      });

      btnCloseSettings.addEventListener("click", function () {
        settingsDrawer.classList.remove("open");
      });

      btnSaveConfig.addEventListener("click", function () {
        const key = inputMgmtKey.value.trim();
        if (key) {
          localStorage.setItem("management_key", key);
        }
        fetchUsage();
      });

      // Tab switching + hash routing (#commandcode | #opencode | #deepseek)
      const tabBtns = tabBar.querySelectorAll(".tab-btn");
      for (let i = 0; i < tabBtns.length; i++) {
        tabBtns[i].addEventListener("click", function (ev) {
          const btn = ev.currentTarget;
          setActiveTab(btn.getAttribute("data-tab"), true);
        });
      }

      function syncTheme() {
        let themeSetting = null;

        // 1. Try reading from parent window (if same-origin iframe)
        try {
          if (window.parent && window.parent !== window && window.parent.document) {
            const parentTheme = window.parent.document.documentElement.getAttribute("data-theme");
            if (parentTheme) {
              themeSetting = parentTheme;
            }
          }
        } catch (e) {}

        // 2. Try reading from localStorage['cli-proxy-theme']
        if (!themeSetting) {
          try {
            const stored = localStorage.getItem("cli-proxy-theme");
            if (stored) {
              const parsed = JSON.parse(stored);
              if (parsed && parsed.state) {
                if (parsed.state.theme) {
                  themeSetting = parsed.state.theme;
                }
                if (parsed.state.resolvedTheme && themeSetting === "auto") {
                  themeSetting = parsed.state.resolvedTheme;
                }
              }
            }
          } catch (e) {}
        }

        // 3. Fallback to own html attribute
        if (!themeSetting) {
          themeSetting = document.documentElement.getAttribute("data-theme");
        }

        // Apply theme to documentElement
        const docEl = document.documentElement;
        if (themeSetting === "dark") {
          docEl.setAttribute("data-theme", "dark");
        } else if (themeSetting === "white" || themeSetting === "light") {
          docEl.setAttribute("data-theme", themeSetting);
        } else {
          // auto or unset: check system preference
          const isDark = window.matchMedia && window.matchMedia("(prefers-color-scheme: dark)").matches;
          if (isDark) {
            docEl.setAttribute("data-theme", "dark");
          } else {
            docEl.setAttribute("data-theme", "light");
          }
        }
      }

      // Initialize theme and sync listeners
      syncTheme();
      window.addEventListener("storage", function (e) {
        if (e.key === "cli-proxy-theme") {
          syncTheme();
        }
      });
      if (window.matchMedia) {
        window.matchMedia("(prefers-color-scheme: dark)").addEventListener("change", syncTheme);
      }
      setInterval(syncTheme, 2000);

      // Single countdown loop for every card's window rows
      setInterval(updateTimers, 1000);

      // Init on load
      const initKey = localStorage.getItem("management_key") || localStorage.getItem("cpa_management_key");
      if (initKey) {
        inputMgmtKey.value = initKey;
      }

      // Restore the tab from the hash; no hash means the All tab
      setActiveTab(tabFromHash(location.hash), false);
      window.addEventListener("hashchange", function () {
        setActiveTab(tabFromHash(location.hash), false);
      });

      // Initial fetch
      fetchUsage();
    })();
  </script>
</body>
</html>
`

// GetQuotaPageHTML returns the raw HTML bytes.
func GetQuotaPageHTML() []byte {
	return []byte(QuotaPageHTML)
}

// GetQuotaPageBase64 returns the base64-encoded Quota page HTML.
func GetQuotaPageBase64() string {
	return base64.StdEncoding.EncodeToString([]byte(QuotaPageHTML))
}
