package plugin

// QuotaPageHTML contains the full standalone HTML/CSS/JS single-file QuotaCard UI.
//
// v0.7.0 adds the OpenKodo resource page (tab, per-credential cards, 5h
// request guardrails). v0.6.1 "Quota Ledger" redesign, ported from docs/ui-redesign/mockup-a.html:
// a flat dashboard (token palette, card grid, tab strip, settings drawer), one
// self-contained card per credential, no cross-account aggregation, no
// provider-level status. The page fetches POST /v0/management/plugins/commandcode/all,
// keeps the last successful payload in localStorage as a first-paint cache,
// renders only the visible tab, and runs a single 1s countdown loop.
const QuotaPageHTML = `<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>用量配额 · QuotaCard v0.7.0</title>
<style>
:root{
  --sp-1:4px; --sp-2:8px; --sp-3:12px; --sp-4:16px; --sp-5:24px; --sp-6:32px;
  --r-sm:6px; --r-md:10px; --r-full:999px;
  --fs-xs:11px; --fs-sm:12px; --fs-md:13px; --fs-lg:15px; --fs-xl:20px; --fs-hero:28px;
  --font: -apple-system,BlinkMacSystemFont,"Segoe UI",Roboto,"Noto Sans SC","Helvetica Neue",Arial,sans-serif;
  --mono: ui-monospace,SFMono-Regular,"SF Mono",Menlo,Consolas,monospace;
  --bg:#0a0e14; --surface:#10161f; --surface-2:#161f2b; --surface-3:#1c2734;
  --line:#1f2a38; --line-strong:#2c3a4d;
  --fg:#e7eef8; --fg-muted:#97a6bb; --fg-dim:#7a8ba0;
  --accent:#6aa2ff; --accent-soft:rgba(106,162,255,.14);
  --ok:#3ddc97; --ok-bar:#2bb673; --warn:#f2b544; --warn-bar:#d99a2b;
  --crit:#ff6b6b; --crit-bar:#e04848; --info:#59c2ff;
  --shadow:none;
}
:root[data-theme="light"]{
  --bg:#f6f8fb; --surface:#ffffff; --surface-2:#f1f5f9; --surface-3:#e9eff7;
  --line:#e3e9f2; --line-strong:#cbd6e5;
  --fg:#0f172a; --fg-muted:#55657a; --fg-dim:#5d6d82;
  --accent:#2563eb; --accent-soft:#eaf1ff;
  --ok:#0a7a55; --ok-bar:#0e8f66; --warn:#b45309; --warn-bar:#b45309;
  --crit:#c02626; --crit-bar:#c02626; --info:#0b6b9c;
}
/* auto theme carries no data-theme attribute: the OS decides (DESIGN 6) */
@media (prefers-color-scheme: light){
  :root:not([data-theme="dark"]){
    --bg:#f6f8fb; --surface:#ffffff; --surface-2:#f1f5f9; --surface-3:#e9eff7;
    --line:#e3e9f2; --line-strong:#cbd6e5;
    --fg:#0f172a; --fg-muted:#55657a; --fg-dim:#5d6d82;
    --accent:#2563eb; --accent-soft:#eaf1ff;
    --ok:#0a7a55; --ok-bar:#0e8f66; --warn:#b45309; --warn-bar:#b45309;
    --crit:#c02626; --crit-bar:#c02626; --info:#0b6b9c;
  }
}
*,*::before,*::after{box-sizing:border-box}
html{background:var(--bg)}
body{
  margin:0; background:var(--bg); color:var(--fg);
  font-family:var(--font); font-size:var(--fs-md); line-height:1.5;
  font-variant-numeric:tabular-nums; -webkit-font-smoothing:antialiased;
}
button,select,input,textarea{font:inherit;color:inherit}
[hidden]{display:none!important}
.sr-only{position:absolute;width:1px;height:1px;padding:0;margin:-1px;overflow:hidden;clip:rect(0 0 0 0);white-space:nowrap;border:0}
:focus-visible{outline:2px solid var(--accent);outline-offset:2px;border-radius:var(--r-sm)}

.app{max-width:1080px;margin:0 auto;padding:var(--sp-4) var(--sp-5) var(--sp-6)}

/* ---------- header ---------- */
.page-head{display:flex;align-items:center;gap:var(--sp-3);min-height:40px;flex-wrap:wrap}
.brand{display:flex;align-items:center;gap:var(--sp-2);min-width:0}
.brand .mark{color:var(--accent);flex:0 0 auto;display:block}
.brand-title{font-size:var(--fs-lg);font-weight:600;letter-spacing:.01em;white-space:nowrap}
.chip-version{font-family:var(--mono);font-size:var(--fs-xs);color:var(--fg-muted);background:var(--surface-2);border-radius:var(--r-sm);padding:1px 6px;flex:0 0 auto;line-height:1.5}
.head-tools{display:flex;align-items:center;gap:var(--sp-2);flex-wrap:wrap;justify-content:flex-end}
.updated{font-size:var(--fs-sm);color:var(--fg-muted);white-space:nowrap;margin-left:auto;margin-right:var(--sp-1)}
.updated.is-warn{color:var(--warn)}
.updated.is-crit{color:var(--crit)}
.select-wrap{position:relative;display:inline-flex}
.select-wrap::after{content:"";position:absolute;right:9px;top:50%;width:5px;height:5px;border-right:1px solid var(--fg-muted);border-bottom:1px solid var(--fg-muted);transform:translateY(-70%) rotate(45deg);pointer-events:none}
#autoRefresh{appearance:none;-webkit-appearance:none;background:var(--surface-2);color:var(--fg-muted);border:1px solid var(--line);border-radius:var(--r-sm);padding:5px 24px 5px 9px;font-size:var(--fs-sm);cursor:pointer;line-height:1.4}
#autoRefresh:hover{color:var(--fg);border-color:var(--line-strong)}

.btn{display:inline-flex;align-items:center;gap:6px;background:var(--surface-2);color:var(--fg-muted);border:1px solid var(--line);border-radius:var(--r-sm);padding:5px 10px;font-size:var(--fs-sm);font-weight:500;cursor:pointer;line-height:1.4;white-space:nowrap}
.btn:hover{color:var(--fg);border-color:var(--line-strong)}
.btn-primary{background:var(--accent);border-color:var(--accent);color:var(--bg);font-weight:600}
.btn-primary:hover{color:var(--bg);filter:brightness(1.06)}
.btn-primary:disabled{opacity:.72;cursor:default}
.btn-icon{display:inline-flex;align-items:center;justify-content:center;width:30px;height:30px;background:var(--surface-2);border:1px solid var(--line);border-radius:var(--r-sm);color:var(--fg-muted);cursor:pointer;padding:0;flex:0 0 auto}
.btn-icon:hover{color:var(--fg);border-color:var(--line-strong)}
.btn-link{background:none;border:0;padding:0;color:var(--crit);font-size:inherit;text-decoration:underline;cursor:pointer}
.w-full{width:100%;justify-content:center}
.spinner{width:12px;height:12px;border:2px solid currentColor;border-top-color:transparent;border-radius:50%;display:none;flex:0 0 auto}
.is-loading .spinner{display:inline-block;animation:spin .8s linear infinite}
@keyframes spin{to{transform:rotate(360deg)}}

/* ---------- banner ---------- */
.banner{display:flex;align-items:center;gap:var(--sp-2);margin-top:var(--sp-3);padding:var(--sp-2) var(--sp-3);border:1px solid var(--line-strong);border-radius:var(--r-sm);background:var(--surface-2);font-size:var(--fs-sm);color:var(--fg)}
.banner-text{flex:1 1 auto;min-width:0}

/* ---------- tabs ---------- */
.tabs{display:flex;gap:2px;background:var(--surface-2);border:1px solid var(--line);border-radius:var(--r-full);padding:3px;margin-top:var(--sp-3);height:34px;overflow-x:auto;scrollbar-width:none}
.tabs::-webkit-scrollbar{display:none}
.tab{flex:0 0 auto;border:0;background:none;color:var(--fg-muted);font-size:var(--fs-sm);font-weight:500;padding:0 var(--sp-3);border-radius:var(--r-full);height:100%;cursor:pointer;white-space:nowrap}
.tab:hover{color:var(--fg)}
.tab[aria-selected="true"]{background:var(--surface-3);color:var(--fg);font-weight:600}

/* ---------- body ---------- */
main{margin-top:var(--sp-4)}
.provider{margin-top:var(--sp-4)}
.provider:first-child{margin-top:0}
.prov-title{font-size:var(--fs-sm);font-weight:600;color:var(--fg-muted);letter-spacing:.04em;margin:0 0 var(--sp-2)}
.prov-error{margin:0 0 var(--sp-2);font-size:var(--fs-sm);color:var(--crit);display:flex;align-items:center;gap:var(--sp-2);flex-wrap:wrap}
.grid{display:grid;grid-template-columns:repeat(auto-fill,minmax(min(360px,100%),1fr));gap:var(--sp-3)}
.empty{margin:0;font-size:var(--fs-sm);color:var(--fg-dim);padding:var(--sp-3) 0}

/* ---------- card ---------- */
.card{background:var(--surface);border:1px solid var(--line);border-radius:var(--r-md);padding:var(--sp-3);display:flex;flex-direction:column;gap:var(--sp-2);min-width:0}
.card.is-dim{opacity:.55}
.card.is-down{align-self:start}
.card-head{display:flex;align-items:center;gap:var(--sp-2);min-height:22px;min-width:0}
.dot{width:8px;height:8px;border-radius:50%;flex:0 0 auto;background:currentColor}
.card-label{font-size:var(--fs-lg);font-weight:600;line-height:1.2;white-space:nowrap;overflow:hidden;text-overflow:ellipsis;min-width:0;flex:0 1 auto}
.chip-plan{font-family:var(--mono);font-size:var(--fs-xs);color:var(--fg-muted);background:var(--surface-2);border:1px solid var(--line);border-radius:var(--r-sm);padding:0 5px;line-height:16px;flex:0 0 auto}
.chip{display:inline-flex;align-items:center;gap:5px;font-size:var(--fs-xs);background:var(--surface-2);border:1px solid var(--line);border-radius:var(--r-full);padding:1px 8px;white-space:nowrap;flex:0 0 auto;line-height:1.5}
.chip .chip-dot{width:6px;height:6px;border-radius:50%;background:currentColor;flex:0 0 auto}
.chip-state{margin-left:auto}
.tone-ok{color:var(--ok)}
.tone-warn{color:var(--warn)}
.tone-crit{color:var(--crit)}
.tone-dim{color:var(--fg-dim)}
/* offline / 已停用 chip text needs --fg-muted contrast; the dot stays dim */
.chip.tone-dim{color:var(--fg-muted)}

.card-sub{display:flex;align-items:baseline;gap:6px;font-family:var(--mono);font-size:var(--fs-xs);color:var(--fg-dim);min-width:0}
.card-sub-key{overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.stale-suffix{color:var(--warn);white-space:nowrap}
.card-note{margin:0;font-size:var(--fs-sm);color:var(--fg-muted);overflow-wrap:anywhere}

/* ---------- meters ---------- */
.meters{display:flex;flex-direction:column;gap:var(--sp-2);margin-top:var(--sp-1)}
.meter{display:grid;grid-template-columns:56px minmax(0,1fr) 52px 112px;gap:10px;align-items:center;min-height:22px}
.meter-label{font-size:var(--fs-sm);color:var(--fg-muted);white-space:nowrap}
.meter-track{position:relative;height:6px;background:var(--surface-2);border-radius:var(--r-full);min-width:0}
.meter-fill{height:100%;border-radius:var(--r-full)}
.bfill-ok{background:var(--ok-bar)}
.bfill-warn{background:var(--warn-bar)}
.bfill-crit{background:var(--crit-bar)}
.meter-now{position:absolute;top:0;width:2px;height:100%;background:var(--fg-dim);opacity:.6;border-radius:1px;transform:translateX(-1px)}
.meter-pct{font-size:var(--fs-sm);font-weight:600;text-align:right;white-space:nowrap}
.meter-reset{font-family:var(--mono);font-size:var(--fs-sm);color:var(--fg-muted);text-align:right;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}

.card-foot{display:flex;justify-content:space-between;gap:var(--sp-2);border-top:1px solid var(--line);padding-top:var(--sp-2);margin-top:auto;font-size:var(--fs-sm);color:var(--fg-muted);white-space:nowrap}

/* ---------- openkodo guardrails ---------- */
.ok-guard{margin-top:var(--sp-1);padding-top:var(--sp-2);border-top:1px solid var(--line)}
.ok-guard-detail{font-family:var(--mono);font-size:var(--fs-xs);color:var(--fg-muted);overflow-wrap:anywhere;min-width:0}

/* ---------- deepseek ---------- */
.ds{display:flex;flex-direction:column;gap:6px;flex:1;margin-top:var(--sp-1);min-width:0}
.ds-hero{display:flex;align-items:baseline;justify-content:space-between;gap:var(--sp-2);flex-wrap:wrap}
.ds-balance{font-size:var(--fs-hero);font-weight:600;line-height:1.15;letter-spacing:-.01em}
.ds-runway{font-size:var(--fs-sm);color:var(--fg-muted);text-align:right}
.ds-cur-line,.ds-sub{font-size:var(--fs-sm);color:var(--fg-dim);overflow-wrap:anywhere}
.ds-spend{display:grid;grid-template-columns:repeat(3,minmax(0,1fr));border-top:1px solid var(--line);margin-top:var(--sp-1);padding-top:var(--sp-2)}
.spend-cell{display:flex;flex-direction:column;gap:2px;min-width:0;padding-right:var(--sp-3)}
.spend-cell + .spend-cell{border-left:1px solid var(--line);padding-left:var(--sp-3)}
.kv-k{font-size:var(--fs-xs);color:var(--fg-dim);white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.kv-v{font-size:var(--fs-lg);font-weight:600;white-space:nowrap}
/* v0.6.2: coverage line under an estimated (partly observed) spend window. */
.spend-hint{font-size:var(--fs-xs);color:var(--fg-muted);white-space:nowrap;overflow:hidden;text-overflow:ellipsis;min-width:0;line-height:1.4}
.ds-meta{font-size:var(--fs-sm);color:var(--fg-dim);margin-top:auto;overflow-wrap:anywhere}

/* ---------- footer ---------- */
.page-foot{display:flex;justify-content:space-between;gap:var(--sp-3);border-top:1px solid var(--line);margin-top:var(--sp-5);padding-top:var(--sp-3);font-size:var(--fs-xs);color:var(--fg-dim);flex-wrap:wrap}

/* ---------- settings ---------- */
.scrim{position:fixed;inset:0;background:rgba(3,6,11,.55);z-index:30}
.settings{position:fixed;top:0;right:0;bottom:0;width:420px;max-width:100%;background:var(--surface);border-left:1px solid var(--line);z-index:31;display:flex;flex-direction:column;transform:translateX(100%);visibility:hidden;transition:transform .18s ease}
.settings.is-open{transform:none;visibility:visible}
.settings-head{display:flex;align-items:center;justify-content:space-between;gap:var(--sp-2);padding:var(--sp-3) var(--sp-4);border-bottom:1px solid var(--line)}
.settings-head h2{font-size:var(--fs-lg);font-weight:600;margin:0}
.settings-body{padding:var(--sp-3) var(--sp-4) var(--sp-5);overflow-y:auto;display:flex;flex-direction:column;gap:var(--sp-4)}
.set-group{display:flex;flex-direction:column;gap:var(--sp-2)}
.set-group h3{font-size:var(--fs-sm);font-weight:600;color:var(--fg-muted);margin:0;letter-spacing:.04em}
.set-group label{font-size:var(--fs-sm);color:var(--fg-muted)}
input[type=password],input[type=text],textarea{background:var(--surface-2);border:1px solid var(--line-strong);border-radius:var(--r-sm);padding:6px 8px;color:var(--fg);font-size:var(--fs-sm);font-family:var(--mono);width:100%}
textarea{resize:vertical;min-height:44px;line-height:1.5}
.hint{margin:0;font-size:var(--fs-xs);color:var(--fg-dim)}
.key-row{display:flex;gap:var(--sp-2)}
.key-row input{flex:1 1 auto;min-width:0}
details summary{cursor:pointer;font-size:var(--fs-sm);color:var(--fg-muted);list-style:none}
details summary::-webkit-details-marker{display:none}
details summary::before{content:"\25B8  ";color:var(--fg-dim)}
details[open] summary::before{content:"\25BE  "}
details[open] summary{margin-bottom:var(--sp-2)}
details .set-group{display:flex;flex-direction:column;gap:var(--sp-2)}

/* ---------- responsive ---------- */
@media (min-width:640px) and (max-width:999px){
  .grid{grid-template-columns:minmax(0,1fr)}
}
@media (max-width:639px){
  .app{padding:var(--sp-3)}
  .page-head{row-gap:var(--sp-2)}
  .brand{order:1}
  .head-tools{order:3;margin-left:0;flex:1 1 100%;justify-content:flex-end}
  .updated{order:2;flex:1 1 100%;font-size:var(--fs-sm);margin:0;text-align:left}
  .tab{padding:0 var(--sp-2);font-size:var(--fs-xs)}
  main{margin-top:var(--sp-3)}
  .provider{margin-top:var(--sp-3)}
  .meter{grid-template-columns:minmax(0,1fr) 104px;grid-template-areas:"label pct" "track reset";row-gap:6px;column-gap:10px;min-height:0;padding-bottom:var(--sp-1);align-items:center}
  .meter-label{grid-area:label;white-space:nowrap}
  .meter-pct{grid-area:pct;min-width:44px;justify-self:end}
  .meter-track{grid-area:track;min-width:0}
  .meter-reset{grid-area:reset;justify-self:end;font-size:var(--fs-sm);white-space:nowrap;overflow:visible;text-overflow:clip}
  .meters{gap:var(--sp-2)}
  .kv-v{font-size:var(--fs-md)}
  .spend-cell{padding-right:var(--sp-2)}
  .spend-cell + .spend-cell{padding-left:var(--sp-3)}
  .settings{width:100%;border-left:0}
  .ds-balance{font-size:24px}
  .card-foot{font-size:var(--fs-xs)}
  .page-foot{margin-top:var(--sp-4)}
}
@media (max-width:379px){
  .chip-plan{display:none}
  .stale-suffix{display:none}
}
@media (prefers-reduced-motion: reduce){
  *{animation:none!important;transition:none!important}
  .spinner{display:none!important}
}

/* ---------- skeleton (first load, no cache) ---------- */
.skel{display:flex;flex-direction:column;gap:var(--sp-3);margin-top:var(--sp-4)}
.skel-card{background:var(--surface);border:1px solid var(--line);border-radius:var(--r-md);padding:var(--sp-3);display:flex;flex-direction:column;gap:var(--sp-2)}
.skel-line{height:8px;background:var(--surface-2);border-radius:var(--r-sm)}
.skel-line.is-short{width:42%}
.skel-line.is-mid{width:72%}

/* ---------- banner tones ---------- */
.banner.is-warn{border-color:var(--warn);color:var(--warn)}
.banner.is-crit{border-color:var(--crit);color:var(--crit)}

/* ---------- cold-failure empty state (first request failed, nothing cached) ---------- */
.empty-state{margin:var(--sp-4) 0 0;padding:var(--sp-5) var(--sp-4);background:var(--surface);border:1px solid var(--line);border-radius:var(--r-md);display:flex;flex-direction:column;align-items:center;gap:var(--sp-2);text-align:center}
.empty-title{margin:0;font-size:var(--fs-lg);font-weight:600;color:var(--fg)}
.empty-sub{margin:0;font-size:var(--fs-sm);color:var(--fg-muted)}
</style>
</head>

<body>
<div class="app">
  <header class="page-head">
    <div class="brand">
      <svg class="mark" width="24" height="24" viewBox="0 0 24 24" fill="none" aria-hidden="true">
        <path d="M12 2.6 21.4 12 12 21.4 2.6 12Z" stroke="currentColor" stroke-width="1.5" stroke-linejoin="round"></path>
        <path d="M12 8.4 15.6 12 12 15.6 8.4 12Z" stroke="currentColor" stroke-width="1.2" stroke-linejoin="round" opacity=".5"></path>
      </svg>
      <span class="brand-title">用量配额</span>
      <span class="chip-version">v0.7.0</span>
    </div>
    <span class="updated" id="lastUpdated" aria-live="polite"></span>
    <div class="head-tools">
      <label class="sr-only" for="autoRefresh">自动刷新间隔</label>
      <div class="select-wrap">
        <select id="autoRefresh" title="自动刷新间隔">
          <option value="off">关闭</option>
          <option value="30">30 秒</option>
          <option value="60">1 分钟</option>
          <option value="300" selected>5 分钟</option>
          <option value="900">15 分钟</option>
        </select>
      </div>
      <button type="button" class="btn btn-primary" id="btnRefresh">
        <span class="spinner" aria-hidden="true"></span><span id="btnRefreshLabel">刷新</span>
      </button>
      <button type="button" class="btn-icon" id="btnSettings" aria-label="设置" title="设置">
        <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" aria-hidden="true">
          <circle cx="12" cy="12" r="3"></circle>
          <path d="M19.4 15a1.7 1.7 0 0 0 .34 1.87l.06.06a2 2 0 1 1-2.83 2.83l-.06-.06a1.7 1.7 0 0 0-1.87-.34 1.7 1.7 0 0 0-1 1.56V21a2 2 0 1 1-4 0v-.07a1.7 1.7 0 0 0-1.1-1.56 1.7 1.7 0 0 0-1.87.34l-.06.06a2 2 0 1 1-2.83-2.83l.06-.06A1.7 1.7 0 0 0 4.6 15a1.7 1.7 0 0 0-1.56-1H3a2 2 0 1 1 0-4h.07A1.7 1.7 0 0 0 4.6 8.9a1.7 1.7 0 0 0-.34-1.87l-.06-.06a2 2 0 1 1 2.83-2.83l.06.06A1.7 1.7 0 0 0 9 4.6 1.7 1.7 0 0 0 10 3.04V3a2 2 0 1 1 4 0v.07a1.7 1.7 0 0 0 1 1.56 1.7 1.7 0 0 0 1.87-.34l.06-.06a2 2 0 1 1 2.83 2.83l-.06.06a1.7 1.7 0 0 0-.34 1.87V9a1.7 1.7 0 0 0 1.56 1H21a2 2 0 1 1 0 4h-.07a1.7 1.7 0 0 0-1.53 1z"></path>
        </svg>
      </button>
    </div>
  </header>

  <div class="banner" id="banner" role="alert" hidden>
    <span class="banner-text" id="bannerText"></span>
    <button type="button" class="btn" id="bannerAction">打开设置</button>
    <button type="button" class="btn-icon" id="bannerClose" aria-label="关闭提示">×</button>
  </div>

  <div class="tabs" role="tablist" aria-label="用量视图" id="tabBar">
    <button type="button" class="tab" role="tab" id="tab-all" aria-selected="true" aria-controls="panel-all" tabindex="0" data-tab="all">总览</button>
    <button type="button" class="tab" role="tab" id="tab-commandcode" aria-selected="false" aria-controls="panel-commandcode" tabindex="-1" data-tab="commandcode">Command Code</button>
    <button type="button" class="tab" role="tab" id="tab-opencode" aria-selected="false" aria-controls="panel-opencode" tabindex="-1" data-tab="opencode">OpenCode Go</button>
    <button type="button" class="tab" role="tab" id="tab-openkodo" aria-selected="false" aria-controls="panel-openkodo" tabindex="-1" data-tab="openkodo">OpenKodo</button>
    <button type="button" class="tab" role="tab" id="tab-deepseek" aria-selected="false" aria-controls="panel-deepseek" tabindex="-1" data-tab="deepseek">DeepSeek 官方</button>
  </div>

  <main>
    <div class="skel" id="skeleton" aria-busy="true" hidden>
      <div class="skel-card"><div class="skel-line is-short"></div><div class="skel-line"></div><div class="skel-line is-mid"></div></div>
      <div class="skel-card"><div class="skel-line is-short"></div><div class="skel-line"></div><div class="skel-line is-mid"></div></div>
    </div>
    <div class="empty-state" id="emptyState" hidden>
      <p class="empty-title">无法获取用量数据</p>
      <p class="empty-sub" id="emptySub"></p>
      <button type="button" class="btn btn-primary" id="emptyRetry">重试</button>
    </div>
    <section class="panel" id="panel-all" role="tabpanel" aria-labelledby="tab-all">
      <div class="provider" data-provider="commandcode">
        <h2 class="prov-title">Command Code</h2>
        <div class="grid" id="ccAccounts"></div>
      </div>
      <div class="provider" data-provider="opencode">
        <h2 class="prov-title">OpenCode Go</h2>
        <div class="grid" id="ocAccounts"></div>
      </div>
      <div class="provider" data-provider="openkodo">
        <h2 class="prov-title">OpenKodo</h2>
        <div class="grid" id="okAccounts"></div>
      </div>
      <div class="provider" data-provider="deepseek">
        <h2 class="prov-title">DeepSeek 官方</h2>
        <div class="grid" id="dsAccounts"></div>
      </div>
    </section>
    <section class="panel" id="panel-commandcode" role="tabpanel" aria-labelledby="tab-commandcode" hidden>
      <div class="provider" data-provider="commandcode">
        <div class="grid" id="tabCCAccounts"></div>
      </div>
    </section>
    <section class="panel" id="panel-opencode" role="tabpanel" aria-labelledby="tab-opencode" hidden>
      <div class="provider" data-provider="opencode">
        <div class="grid" id="tabOCAccounts"></div>
      </div>
    </section>
    <section class="panel" id="panel-openkodo" role="tabpanel" aria-labelledby="tab-openkodo" hidden>
      <div class="provider" data-provider="openkodo">
        <div class="grid" id="tabOKAccounts"></div>
      </div>
    </section>
    <section class="panel" id="panel-deepseek" role="tabpanel" aria-labelledby="tab-deepseek" hidden>
      <div class="provider" data-provider="deepseek">
        <div class="grid" id="tabDSAccounts"></div>
      </div>
    </section>
  </main>

  <footer class="page-foot">
    <span id="sourceLine">数据源：Command Code · OpenCode Go · OpenKodo · DeepSeek 官方 · DeepSeek 余额每 5 分钟采样</span>
    <span>管理密钥仅存于本机浏览器</span>
  </footer>
</div>

<div class="scrim" id="scrim" hidden></div>
<aside class="settings" id="settings" role="dialog" aria-modal="true" aria-labelledby="settingsTitle" aria-hidden="true">
  <div class="settings-head">
    <h2 id="settingsTitle">设置</h2>
    <button type="button" class="btn-icon" id="btnCloseSettings" aria-label="关闭设置">×</button>
  </div>
  <div class="settings-body">
    <section class="set-group">
      <h3>管理密钥</h3>
      <label for="mgmtKey">Management Key</label>
      <div class="key-row">
        <input id="mgmtKey" type="password" autocomplete="off" spellcheck="false" placeholder="粘贴 CLIProxyAPI 管理密钥">
        <button type="button" class="btn" id="btnToggleKey" aria-pressed="false">显示</button>
      </div>
      <p class="hint">用于调用 /all 接口；只保存在本机浏览器 localStorage，不写入插件配置。</p>
      <button type="button" class="btn btn-primary w-full" id="btnSaveKey">保存并刷新</button>
    </section>
    <section class="set-group">
      <h3>临时覆盖凭据</h3>
      <p class="hint">仅本次刷新生效，不写入插件配置。</p>
      <label for="ccKeys">Command Code API keys（每行一个）</label>
      <textarea id="ccKeys" rows="2" spellcheck="false"></textarea>
      <label for="ocKeys">OpenCode Go API keys（每行一个）</label>
      <textarea id="ocKeys" rows="2" spellcheck="false"></textarea>
      <label for="okKeys">OpenKodo API keys（每行一个）</label>
      <textarea id="okKeys" rows="2" spellcheck="false" placeholder="ok_live_..."></textarea>
      <label for="dsKeys">DeepSeek API keys（每行一个）</label>
      <textarea id="dsKeys" rows="2" spellcheck="false"></textarea>
    </section>
    <section class="set-group">
      <details>
        <summary>旧版会话令牌</summary>
        <div class="set-group">
          <p class="hint">兼容旧配置，会过期；优先使用管理密钥。</p>
          <label for="sessionToken">Session Token</label>
          <input id="sessionToken" type="password" autocomplete="off" spellcheck="false">
        </div>
      </details>
    </section>
  </div>
</aside>


<script>
(function () {
  "use strict";

  const ALL_ENDPOINT = "/v0/management/plugins/commandcode/all";
  const CACHE_KEY = "quota_last_all";
  const MGMT_KEYS = ["management_key", "managementKey", "cpa_management_key", "token"];
  const STALE_MS = 5 * 60 * 1000;
  const TABS = ["all", "commandcode", "opencode", "openkodo", "deepseek"];
  const PROVIDERS = [
    { id: "commandcode", name: "Command Code", gridId: "ccAccounts", tabGridId: "tabCCAccounts", keys: "commandcode_api_keys" },
    { id: "opencode", name: "OpenCode Go", gridId: "ocAccounts", tabGridId: "tabOCAccounts", keys: "opencode_api_keys" },
    { id: "openkodo", name: "OpenKodo", gridId: "okAccounts", tabGridId: "tabOKAccounts", keys: "openkodo_api_keys" },
    { id: "deepseek", name: "DeepSeek 官方", gridId: "dsAccounts", tabGridId: "tabDSAccounts", keys: "deepseek_api_keys" }
  ];
  const WINDOW_DEFS = [
    { key: "rolling_5h", label: "5 小时", dur: 5 * 3600 },
    { key: "weekly", label: "每周", dur: 7 * 86400 },
    { key: "monthly", label: "每月", dur: 0 }
  ];
  /* DeepSeek balance-delta windows (v0.6.2). Keys mirror spend.windows and the
     legacy flat spend fields, so one code path serves both payload shapes. */
  const SPEND_WINDOW_DEFS = [
    { key: "today", label: "今日", whole: "今日" },
    { key: "last_7d", label: "近 7 天", whole: "7 天" },
    { key: "last_30d", label: "近 30 天", whole: "30 天" }
  ];
  const STATE_META = {
    online: { text: "正常", tone: "ok" },
    warning: { text: "接近上限", tone: "warn" },
    exceeded: { text: "已达上限", tone: "crit" },
    exhausted: { text: "余额用尽", tone: "crit" },
    disabled: { text: "已停用", tone: "dim" },
    offline: { text: "离线", tone: "dim" },
    error: { text: "查询失败", tone: "crit" }
  };

  const EMPTY_CAUSE_AUTH = "请检查管理密钥后重试";
  const EMPTY_CAUSE_OTHER = "网络或响应解析失败";

  /* Countdown nodes are re-collected on every render; one 1s interval walks
     this map (textContent only, absolute time lives in title). */
  const timers = new Map();
  const app = {
    tab: "all",
    payload: null,
    updatedMs: 0,
    busy: false,
    failed: false,
    cached: false,
    coldFailed: false,
    coldCause: "",
    autoRefresh: 300
  };

  let autoTimer = null;
  let bannerMode = "settings";
  let btnRefresh = null;
  let btnRefreshLabel = null;
  let settingsEl = null;
  let scrimEl = null;
  let lastFocus = null;
  let btnSettingsEl = null;

  /* ---------- time ----------
     Every stamp the page prints is local wall clock time; countdowns and the
     header age are derived from Date.now() so the page stays truthful without
     any server-side clock. */
  function pad(n) { return n < 10 ? "0" + n : String(n); }
  function nowMs() { return Date.now(); }
  function parseTime(v) {
    if (v === null || v === undefined || v === "") return null;
    const t = Date.parse(String(v));
    return isNaN(t) ? null : t;
  }
  function fmtHM(ms) {
    const d = new Date(ms);
    return pad(d.getHours()) + ":" + pad(d.getMinutes());
  }
  function fmtHMS(ms) {
    const d = new Date(ms);
    return fmtHM(ms) + ":" + pad(d.getSeconds());
  }
  function fmtDay(ms) {
    const d = new Date(ms);
    return pad(d.getMonth() + 1) + "-" + pad(d.getDate());
  }
  function fmtShort(ms) { return fmtDay(ms) + " " + fmtHM(ms); }
  /* Absolute local wall clock for titles (DESIGN 4.3: 2026-12-10 23:28). */
  function fmtAbs(ms) {
    const d = new Date(ms);
    return d.getFullYear() + "-" + pad(d.getMonth() + 1) + "-" + pad(d.getDate()) + " " + pad(d.getHours()) + ":" + pad(d.getMinutes());
  }
  /* Local MM-DD HH:MM for the DeepSeek coverage copy (DESIGN 4.4: 12-10 20:25). */
  function fmtShortLocal(ms) {
    const d = new Date(ms);
    return pad(d.getMonth() + 1) + "-" + pad(d.getDate()) + " " + pad(d.getHours()) + ":" + pad(d.getMinutes());
  }
  function sameDay(a, b) {
    const x = new Date(a);
    const y = new Date(b);
    return x.getFullYear() === y.getFullYear() && x.getMonth() === y.getMonth() && x.getDate() === y.getDate();
  }
  function fmtNoteTime(ms) { return sameDay(ms, nowMs()) ? fmtHM(ms) : fmtShort(ms); }
  function agoText(ms) {
    const diff = nowMs() - ms;
    if (!isFinite(diff) || diff < 5000) return "刚刚";
    if (diff < 60000) return Math.floor(diff / 1000) + " 秒前";
    if (diff < 3600000) return Math.floor(diff / 60000) + " 分钟前";
    if (diff < 86400000) return Math.floor(diff / 3600000) + " 小时前";
    return Math.floor(diff / 86400000) + " 天前";
  }
  function countdownText(left) {
    if (!isFinite(left) || left <= 0) return "已可重置";
    const day = 86400000;
    const hour = 3600000;
    const min = 60000;
    const d = Math.floor(left / day);
    const h = Math.floor((left % day) / hour);
    const m = Math.floor((left % hour) / min);
    if (d > 0) return d + "天" + (h > 0 ? h + "小时" : "") + "后";
    if (h > 0) return h + "小时" + (m > 0 ? m + "分" : "") + "后";
    if (m > 0) return m + "分钟后";
    return Math.ceil(left / 1000) + "秒后";
  }
  function targetOf(win, asOf) {
    if (!win) return null;
    const at = parseTime(win.reset_at);
    if (at !== null) return at;
    const secs = Number(win.reset_in_seconds);
    if (isFinite(secs) && secs > 0) return (asOf !== null ? asOf : nowMs()) + secs * 1000;
    return null;
  }

  /* ---------- formatting ---------- */
  function round1(n) { return Math.round((n + Number.EPSILON) * 10) / 10; }
  /* Always one decimal below 100 (6.6% / 33.9% / 49.0%), 100.0% at the cap. */
  function fmtPercent(pct) {
    if (pct === null) return "—";
    return round1(pct).toFixed(1) + "%";
  }
  function numText(v) {
    if (v === null || v === undefined || v === "") return null;
    const n = Number(v);
    return isFinite(n) ? n.toFixed(2) : String(v);
  }
  function fmtUSD(v) {
    const s = numText(v);
    return s === null ? "-" : "$" + s;
  }
  function fmtMoney(sym, v) {
    const s = numText(v);
    return s === null ? "-" : (sym || "") + s;
  }
  function clampPct(v) {
    if (v === null || v === undefined || v === "") return null;
    const n = Number(v);
    if (!isFinite(n)) return null;
    return Math.min(100, Math.max(0, n));
  }
  function toneOfPct(pct, exceeded) {
    if (exceeded || (pct !== null && pct >= 100)) return "crit";
    if (pct !== null && pct >= 80) return "warn";
    return "ok";
  }

  /* ---------- DOM helpers ---------- */
  function h(tag, cls, text) {
    const n = document.createElement(tag);
    if (cls) n.className = cls;
    if (text !== undefined && text !== null) n.textContent = text;
    return n;
  }
  function chip(text, tone) {
    const c = h("span", "chip tone-" + tone);
    c.appendChild(h("span", "chip-dot"));
    c.appendChild(h("span", "chip-text", text));
    return c;
  }
  function kv(label, value, cls) {
    const row = h("div", "kv" + (cls ? " " + cls : ""));
    row.appendChild(h("span", "kv-k", label));
    row.appendChild(h("span", "kv-v", value));
    return row;
  }

  /* ---------- components ---------- */
  function meterRow(def, win, asOf) {
    const pct = clampPct(win.percent);
    const exceeded = win.exceeded === true || win.status === "exceeded" || win.status === "rate-limited";
    const tone = toneOfPct(pct, exceeded);
    const target = targetOf(win, asOf);
    /* Time-progress marker only: needs a known window duration and a sane
       reset_in_seconds inside (0, duration]. Out-of-range values are skipped. */
    const secs = Number(win.reset_in_seconds);
    let elapsed = null;
    if (def.dur && isFinite(secs) && secs > 0 && secs <= def.dur) {
      elapsed = Math.min(100, Math.max(0, (1 - secs / def.dur) * 100));
    }

    const row = h("div", "meter");
    row.appendChild(h("span", "meter-label", def.label));

    const track = h("div", "meter-track");
    const fill = h("div", "meter-fill bfill-" + tone);
    fill.style.width = (pct === null ? 0 : pct) + "%";
    track.appendChild(fill);
    if (elapsed !== null) {
      const mark = h("span", "meter-now");
      mark.style.left = elapsed.toFixed(2) + "%";
      track.appendChild(mark);
      const verdict = pct === null ? "" : (pct > elapsed + 2 ? "（消耗快于时间）" : "（消耗慢于时间）");
      track.title = "额度 " + fmtPercent(pct) + " · 时间已过 " + Math.round(elapsed) + "%" + verdict;
    }
    row.appendChild(track);

    row.appendChild(h("span", "meter-pct tone-" + tone, fmtPercent(pct)));

    const reset = h("span", "meter-reset");
    if (target !== null) {
      reset.textContent = countdownText(target - nowMs());
      reset.title = fmtAbs(target);
      reset.setAttribute("aria-hidden", "true");
      timers.set(reset, target);
    } else {
      reset.textContent = "—";
    }
    row.appendChild(reset);
    return row;
  }

  function windowMeters(account) {
    const wrap = h("div", "meters");
    const asOf = parseTime(account.as_of);
    for (let i = 0; i < WINDOW_DEFS.length; i++) {
      const def = WINDOW_DEFS[i];
      const win = account.windows ? account.windows[def.key] : null;
      if (win) wrap.appendChild(meterRow(def, win, asOf));
    }
    return wrap;
  }

  function fmtInt(v) {
    if (v === null || v === undefined || v === "") return "—";
    const n = Number(v);
    if (!isFinite(n)) return String(v);
    return Math.round(n).toLocaleString("en-US");
  }

  function countOrNull(v) {
    if (v === null || v === undefined || v === "") return null;
    const n = Number(v);
    return isFinite(n) ? n : null;
  }

  /* OpenKodo per-account request guardrails (v0.7.0): one row for the
     account-level 5h request budget and one for the single model_window the
     backend reports (never sums model_windows across models). Missing
     denominators render nothing, and a missing numerator shows — not 0. */
  function openkodoGuardrails(account) {
    const ok = account && account.openkodo ? account.openkodo : null;
    if (!ok) return null;
    const rolling = account.windows && account.windows.rolling_5h ? account.windows.rolling_5h : null;
    const asOf = parseTime(account.as_of);
    const wrap = h("div", "meters ok-guard");

    const reqLimit = countOrNull(ok.requests_limit_5h);
    if (reqLimit !== null && reqLimit > 0) {
      const reqUsed = countOrNull(ok.requests_5h);
      const reqPct = reqUsed === null ? null : (reqUsed / reqLimit) * 100;
      const reqWin = {
        percent: reqPct,
        exceeded: reqPct !== null && reqPct >= 100,
        reset_at: rolling ? rolling.reset_at : null,
        reset_in_seconds: rolling ? rolling.reset_in_seconds : null
      };
      wrap.appendChild(meterRow({ key: "rolling_5h", label: "请求", dur: 5 * 3600 }, reqWin, asOf));
      wrap.appendChild(h("div", "ok-guard-detail", "5 小时请求 " + fmtInt(reqUsed) + " / " + fmtInt(reqLimit)));
    }

    const mw = ok.model_window && typeof ok.model_window === "object" ? ok.model_window : null;
    const mwModel = mw && mw.model !== null && mw.model !== undefined ? String(mw.model).trim() : "";
    const mwLimit = mw ? countOrNull(mw.limit) : null;
    if (mw && mwModel && mwLimit !== null && mwLimit > 0) {
      const mwUsed = countOrNull(mw.used);
      const mwPct = mwUsed === null ? null : (mwUsed / mwLimit) * 100;
      const mwWin = {
        percent: mwPct,
        exceeded: mwPct !== null && mwPct >= 100,
        reset_at: rolling ? rolling.reset_at : null,
        reset_in_seconds: rolling ? rolling.reset_in_seconds : null
      };
      wrap.appendChild(meterRow({ key: "rolling_5h", label: "模型", dur: 5 * 3600 }, mwWin, asOf));
      wrap.appendChild(h("div", "ok-guard-detail", mwModel + " · " + fmtInt(mwUsed) + " / " + fmtInt(mwLimit)));
    }

    return wrap.firstChild ? wrap : null;
  }

  /* One source for the runway copy and its title; coverage is never repeated
     in the meta line unless the runway is not history-based. */
  function runwayInfo(spend, state) {
    const days = spend && typeof spend.runs_out_days === "number" ? spend.runs_out_days : null;
    if (days !== null && days > 0) {
      const at = spend ? parseTime(spend.runs_out_at) : null;
      const title = at === null ? "" : fmtAbs(at);
      if (days >= 365) return { text: "365天以上用尽", title: title };
      let d = Math.floor(days);
      let hh = Math.round((days - d) * 24);
      if (hh >= 24) { d = d + 1; hh = 0; }
      if (d > 0) return { text: "预计 " + d + "天" + (hh > 0 ? hh + "小时" : "") + "后用尽", title: title };
      if (hh > 0) return { text: "预计 " + hh + "小时后用尽", title: title };
      return { text: "预计 1 小时内用尽", title: title };
    }
    if (state === "exhausted") return { text: "余额已用尽", title: "" };
    if (state === "disabled") return { text: "—", title: "" };
    const covered = spend ? parseTime(spend.covered_since) : null;
    if (covered !== null) return { text: "历史不足", title: "采样点不足，覆盖自 " + fmtAbs(covered) };
    return { text: "历史不足", title: "" };
  }

  function spendMeta(spend) {
    if (!spend) return "";
    const parts = [];
    const sym = spend.symbol || "";
    if (spend.per_day !== undefined && spend.per_day !== null && spend.per_day !== "") {
      parts.push("日均 " + fmtMoney(sym, spend.per_day) + "/天");
    }
    if (typeof spend.points === "number") parts.push(spend.points + " 个采样点");
    const covered = parseTime(spend.covered_since);
    if (spend.complete === false && covered !== null) parts.push("覆盖自 " + fmtShortLocal(covered));
    if (spend.topup_seen === true) parts.push("期间有充值");
    return parts.join(" · ");
  }

  /* ---------- DeepSeek spend windows (v0.6.2 honest coverage) ---------- */

  /* Hours observed since a series-level timestamp (v0.6.1 fallback only). */
  function spanFromSince(since) {
    const at = parseTime(since);
    if (at === null) return null;
    return Math.max(0, (nowMs() - at) / 3600000);
  }

  /* One unit for the hint line: 覆盖 40 分钟 / 覆盖 12.0 小时 / 覆盖 12.0 天.
     Rounded values pick the unit, so 23.99h reads 覆盖 1.0 天, never 覆盖 24.0 小时. */
  function spanText(hours) {
    if (!isFinite(hours)) return "";
    const mins = Math.max(1, Math.round(hours * 60));
    if (hours < 1 && mins < 60) return "覆盖 " + mins + " 分钟";
    if (hours < 24) {
      const h = round1(hours);
      if (h < 24) return "覆盖 " + (h < 1 ? 1 : h).toFixed(1) + " 小时";
    }
    return "覆盖 " + round1(hours / 24).toFixed(1) + " 天";
  }

  /* Same span with two decimals for the title (仅 11.98 小时 / 仅 11.98 天). */
  function spanTitle(hours) {
    if (hours < 24) return "仅 " + hours.toFixed(2) + " 小时";
    return "仅 " + (hours / 24).toFixed(2) + " 天";
  }

  /* Resolve one window for rendering. v0.6.2 payloads carry the windows object;
     a v0.6.1 payload replayed from localStorage.quota_last_all (or an older
     backend) only has the flat sums plus complete/covered_since, and an
     incomplete series makes all three windows estimates. */
  function spendWindowOf(spend, key) {
    if (!spend) return null;
    const wins = spend.windows;
    const raw = wins && typeof wins === "object" ? wins[key] : null;
    if (raw && typeof raw === "object") {
      return {
        amount: raw.amount,
        covered: raw.covered === true,
        since: raw.since,
        span: typeof raw.span_hours === "number" ? raw.span_hours : null,
        startAt: raw.start_at
      };
    }
    const covered = spend.complete === true;
    const since = spend.covered_since;
    return {
      amount: spend[key],
      covered: covered,
      since: covered ? "" : since,
      span: covered ? null : spanFromSince(since),
      startAt: ""
    };
  }

  /* Hint text + title for a window that is only partly observed. whole names
     the window without the 近/日 prefix, so the title reads "不是完整 30 天". */
  function spendHint(win, whole) {
    if (!win || win.covered || win.span === null) return null;
    const at = parseTime(win.since);
    const lead = at === null ? "采样覆盖不足" : "采样覆盖不足：自 " + fmtAbs(at) + " 起";
    return {
      text: spanText(win.span),
      title: lead + "，" + spanTitle(win.span) + "，不是完整 " + whole + "（余额差分估算）"
    };
  }

  /* One spend cell: the sum, an ≈ prefix when only part of the window was
     observed, and the coverage hint underneath. spend === null keeps the
     plain "-" (no ≈, no hint). */
  function spendCell(label, whole, win, sym) {
    const value = fmtMoney(sym, win ? win.amount : null);
    const approx = win !== null && win.covered === false && value !== "-";
    const row = kv(label, approx ? "≈" + value : value, "spend-cell");
    const hint = approx ? spendHint(win, whole) : null;
    if (hint) {
      const note = h("span", "spend-hint", hint.text);
      note.title = hint.title;
      row.appendChild(note);
    }
    return row;
  }

  function deepseekBody(account) {
    const body = h("div", "ds");
    const bal = account.balance || {};
    const spend = account.spend || null;
    const entries = Array.isArray(bal.entries) ? bal.entries : [];
    let primary = null;
    for (let i = 0; i < entries.length; i++) {
      if (entries[i] && entries[i].currency === bal.primary_currency) { primary = entries[i]; break; }
    }
    if (!primary && entries.length > 0) primary = entries[0];
    const sym = (spend && spend.symbol) || (primary && primary.symbol) || "";

    const hero = h("div", "ds-hero");
    hero.appendChild(h("div", "ds-balance", primary ? fmtMoney(primary.symbol, primary.total) : "—"));
    const info = runwayInfo(spend, stateOf(account));
    const runway = h("div", "ds-runway", info.text);
    if (info.title) runway.title = info.title;
    hero.appendChild(runway);
    body.appendChild(hero);

    if (entries.length > 1) {
      const chunks = [];
      for (let i = 0; i < entries.length; i++) {
        chunks.push((entries[i].currency || "") + " " + fmtMoney(entries[i].symbol, entries[i].total));
      }
      body.appendChild(h("div", "ds-cur-line", chunks.join(" · ")));
    }
    if (primary) {
      body.appendChild(h("div", "ds-sub",
        "充值 " + fmtMoney(primary.symbol, primary.topped_up) +
        " · 赠送 " + fmtMoney(primary.symbol, primary.granted) +
        " · 主币种 " + (bal.primary_currency || primary.currency || "")));
    }

    const spendGrid = h("div", "ds-spend");
    for (let i = 0; i < SPEND_WINDOW_DEFS.length; i++) {
      const def = SPEND_WINDOW_DEFS[i];
      spendGrid.appendChild(spendCell(def.label, def.whole, spendWindowOf(spend, def.key), sym));
    }
    body.appendChild(spendGrid);

    const meta = spendMeta(spend);
    if (meta) body.appendChild(h("div", "ds-meta", meta));
    return body;
  }

  function chipFor(account, state) {
    if (state === "error" && Number(account.status_code) === 401) return { text: "凭据无效", tone: "crit" };
    return STATE_META[state] || STATE_META.error;
  }

  function noteFor(provider, account, state) {
    if (state === "offline") {
      const parts = [];
      if (account.status_code) parts.push("上游 " + account.status_code);
      const last = parseTime(account.last_success) !== null ? parseTime(account.last_success) : parseTime(account.as_of);
      if (last !== null) parts.push("最近成功 " + fmtNoteTime(last) + "（" + agoText(last) + "）");
      return parts.length > 0 ? parts.join(" · ") : "离线";
    }
    if (state === "error") {
      if (Number(account.status_code) === 401) return "检查 " + provider.keys + " 或移除该凭据";
      if (account.status_code) {
        const parts = ["上游 " + account.status_code];
        const last = parseTime(account.last_success) !== null ? parseTime(account.last_success) : parseTime(account.as_of);
        if (last !== null) parts.push("最近成功 " + fmtNoteTime(last) + "（" + agoText(last) + "）");
        return parts.join(" · ");
      }
      return "本地未配置凭据";
    }
    if (state === "disabled") return "上游标记不可用";
    if (state === "exhausted") {
      return account.balance && account.balance.available === false ? "账户已停用" : "";
    }
    /* exceeded speaks through the chip and the meters: the old
       "N 天后重置" note double-printed the monthly countdown. Notes stay for
       the states that render no meters at all. */
    return "";
  }

  function stateOf(account) {
    if (account.state) return String(account.state);
    return account.ok ? "online" : "error";
  }

  function creditsFooter(account) {
    const monthly = account.windows && account.windows.monthly ? account.windows.monthly : null;
    const credits = account.credits || null;
    if (!monthly && !credits) return null;
    const foot = h("div", "card-foot");
    foot.appendChild(h("span", "card-foot-left",
      "已用 " + fmtUSD(monthly ? monthly.used : null) +
      " · 总额 " + fmtUSD(monthly ? monthly.cap : null)));
    foot.appendChild(h("span", "card-foot-right", "可用 " + fmtUSD(credits ? credits.available : null)));
    return foot;
  }

  function cardForAccount(provider, account) {
    const acc = account || {};
    const state = stateOf(acc);
    const meta = chipFor(acc, state);
    const down = state === "offline" || state === "error";
    const card = h("article", "card");
    if (state === "disabled") card.classList.add("is-dim");
    if (down) card.classList.add("is-down");

    const head = h("div", "card-head");
    head.appendChild(h("span", "dot tone-" + meta.tone));
    const keyId = acc.key_id ? String(acc.key_id) : "";
    const labelText = acc.label ? String(acc.label) : (keyId || "-");
    const label = h("span", "card-label", labelText);
    label.title = labelText;
    head.appendChild(label);
    const plan = acc.plan;
    if ((provider.id === "commandcode" || provider.id === "openkodo") && plan && (plan.name || plan.code)) {
      head.appendChild(h("span", "chip-plan", plan.name || plan.code));
    }
    const stateChip = chip(meta.text, meta.tone);
    stateChip.classList.add("chip-state");
    head.appendChild(stateChip);
    card.appendChild(head);

    const asOf = parseTime(acc.as_of);
    const stale = !down && asOf !== null && nowMs() - asOf > STALE_MS;
    if ((keyId && keyId !== labelText) || stale) {
      const sub = h("div", "card-sub");
      if (keyId && keyId !== labelText) sub.appendChild(h("span", "card-sub-key", keyId));
      if (stale) sub.appendChild(h("span", "stale-suffix", "· 数据 " + agoText(asOf)));
      card.appendChild(sub);
    }

    if (!down) {
      if (provider.id === "deepseek") {
        card.appendChild(deepseekBody(acc));
      } else {
        const meters = windowMeters(acc);
        if (meters.firstChild) card.appendChild(meters);
        if (provider.id === "openkodo") {
          const guards = openkodoGuardrails(acc);
          if (guards) card.appendChild(guards);
        }
        if (provider.id === "commandcode") {
          const foot = creditsFooter(acc);
          if (foot) card.appendChild(foot);
        }
      }
    }

    const note = noteFor(provider, acc, state);
    if (note) card.appendChild(h("p", "card-note", note));
    return card;
  }

  /* ---------- rendering ---------- */
  function clearGrids() {
    const ids = ["ccAccounts", "ocAccounts", "okAccounts", "dsAccounts", "tabCCAccounts", "tabOCAccounts", "tabOKAccounts", "tabDSAccounts"];
    for (let i = 0; i < ids.length; i++) {
      const grid = document.getElementById(ids[i]);
      if (!grid) continue;
      while (grid.firstChild) grid.removeChild(grid.firstChild);
    }
    const errs = document.querySelectorAll(".prov-error[data-dynamic='1']");
    for (let j = 0; j < errs.length; j++) errs[j].parentNode.removeChild(errs[j]);
  }

  function renderProvider(provider, payload) {
    const grid = document.getElementById(app.tab === "all" ? provider.gridId : provider.tabGridId);
    if (!grid) return;
    const block = grid.parentNode;
    const data = payload.providers && payload.providers[provider.id] ? payload.providers[provider.id] : null;
    const accounts = data && Array.isArray(data.accounts) ? data.accounts : [];
    for (let i = 0; i < accounts.length; i++) {
      grid.appendChild(cardForAccount(provider, accounts[i]));
    }
    if (accounts.length === 0) grid.appendChild(h("p", "empty", "暂无账号数据"));

    const err = (payload.errors && payload.errors[provider.id]) || (data && data.error) || "";
    if (err) {
      let line = block.querySelector(".prov-error");
      if (!line) {
        line = h("p", "prov-error");
        line.setAttribute("data-dynamic", "1");
        block.insertBefore(line, grid);
      }
      line.textContent = String(err) + " ";
      const retry = h("button", "btn-link", "重试");
      retry.type = "button";
      retry.addEventListener("click", fetchUsage);
      line.appendChild(retry);
    }
  }

  function setPanels(visible, show) {
    const allPanel = document.getElementById("panel-all");
    if (allPanel) allPanel.hidden = !show || visible !== "all";
    for (let i = 0; i < PROVIDERS.length; i++) {
      const panelId = "panel-" + PROVIDERS[i].id;
      const panel = document.getElementById(panelId);
      if (panel) panel.hidden = !show || visible !== PROVIDERS[i].id;
    }
  }

  /* Only the visible section is in the DOM: switching tabs re-renders it and
     clears the previous one, so countdown nodes are never duplicated. */
  function render() {
    timers.clear();
    clearGrids();
    const visible = app.tab || "all";
    const payload = app.payload;
    if (!payload) {
      /* Nothing rendered yet: skeleton while the first request is in flight,
         one page-level empty state once that request failed. */
      setPanels(visible, false);
      if (app.coldFailed) {
        hideSkeleton();
        showEmptyState();
      } else {
        hideEmptyState();
        showSkeleton();
      }
      updateHeader();
      return;
    }
    hideSkeleton();
    hideEmptyState();
    setPanels(visible, true);
    for (let i = 0; i < PROVIDERS.length; i++) {
      if (visible !== "all" && visible !== PROVIDERS[i].id) continue;
      renderProvider(PROVIDERS[i], payload);
    }
    updateHeader();
  }

  function updateUrl() {
    const url = location.pathname + location.search + (app.tab === "all" ? "" : "#" + app.tab);
    try {
      history.replaceState(null, "", url);
    } catch (e) {
      if (app.tab === "all") location.hash = "";
      else location.hash = app.tab;
    }
  }

  function setTab(id, updateHash) {
    app.tab = validTab(id);
    const btns = document.querySelectorAll("[data-tab]");
    for (let i = 0; i < btns.length; i++) {
      const on = btns[i].getAttribute("data-tab") === app.tab;
      btns[i].setAttribute("aria-selected", on ? "true" : "false");
      btns[i].tabIndex = on ? 0 : -1;
    }
    render();
    if (updateHash) updateUrl();
  }

  function validTab(v) {
    for (let i = 0; i < TABS.length; i++) if (TABS[i] === v) return v;
    return "all";
  }

  function tick() {
    timers.forEach(function (target, node) {
      const text = countdownText(target - nowMs());
      if (node.textContent !== text) node.textContent = text;
    });
    updateHeader();
  }

  /* ---------- header ---------- */
  function updateHeader() {
    const el = document.getElementById("lastUpdated");
    if (!el) return;
    el.classList.remove("is-warn", "is-crit");
    let text = "正在获取…";
    if (!app.updatedMs && app.coldFailed) {
      el.classList.add("is-crit");
      text = "获取失败";
    } else if (app.updatedMs) {
      const age = nowMs() - app.updatedMs;
      text = "上次更新 " + fmtHMS(app.updatedMs) + " · " + agoText(app.updatedMs);
      if (app.cached) text += " · 缓存数据";
      if (app.failed || age > 30 * 60 * 1000) {
        el.classList.add("is-crit");
        text += " · 可能已过期";
      } else if (age > 5 * 60 * 1000) {
        el.classList.add("is-warn");
      }
    }
    if (el.textContent !== text) el.textContent = text;
  }

  /* ---------- skeleton / banner ---------- */
  function showSkeleton() {
    const skel = document.getElementById("skeleton");
    const mainEl = document.querySelector("main");
    if (skel) {
      skel.hidden = false;
      skel.setAttribute("aria-busy", "true");
    }
    if (mainEl) mainEl.setAttribute("aria-busy", "true");
  }

  function hideSkeleton() {
    const skel = document.getElementById("skeleton");
    const mainEl = document.querySelector("main");
    if (skel) {
      skel.hidden = true;
      skel.setAttribute("aria-busy", "false");
    }
    if (mainEl) mainEl.setAttribute("aria-busy", "false");
  }

  function showEmptyState() {
    const box = document.getElementById("emptyState");
    const sub = document.getElementById("emptySub");
    hideSkeleton();
    if (sub) sub.textContent = app.coldCause || EMPTY_CAUSE_OTHER;
    if (box) box.hidden = false;
  }

  function hideEmptyState() {
    const box = document.getElementById("emptyState");
    if (box) box.hidden = true;
  }

  function showBanner(message, tone, mode) {
    const box = document.getElementById("banner");
    const text = document.getElementById("bannerText");
    const action = document.getElementById("bannerAction");
    if (!box || !text || !action) return;
    bannerMode = mode;
    text.textContent = message;
    action.textContent = mode === "settings" ? "打开设置" : "重试";
    box.classList.remove("is-warn", "is-crit");
    box.classList.add(tone === "warn" ? "is-warn" : "is-crit");
    box.hidden = false;
  }

  function hideBanner() {
    const box = document.getElementById("banner");
    if (box) box.hidden = true;
  }

  function onBannerAction() {
    if (bannerMode === "settings") {
      openSettings();
      return;
    }
    fetchUsage();
  }

  /* ---------- data ---------- */
  function fieldValue(id) {
    const el = document.getElementById(id);
    return el ? String(el.value || "") : "";
  }

  function splitKeys(text) {
    const lines = String(text === null || text === undefined ? "" : text).split("\n");
    const out = [];
    for (let i = 0; i < lines.length; i++) {
      const v = lines[i].trim();
      if (v) out.push(v);
    }
    return out;
  }

  function getStoredManagementKey() {
    const typed = fieldValue("mgmtKey").trim();
    if (typed) return typed;
    for (let i = 0; i < MGMT_KEYS.length; i++) {
      let stored = null;
      try {
        stored = localStorage.getItem(MGMT_KEYS[i]);
      } catch (e) {
        stored = null;
      }
      if (stored && stored.trim()) return stored.trim();
    }
    return "";
  }

  function buildRequestBody() {
    const body = {};
    const token = fieldValue("sessionToken").trim();
    if (token) body.session_token = token;
    const cc = splitKeys(fieldValue("ccKeys"));
    const oc = splitKeys(fieldValue("ocKeys"));
    const okKeys = splitKeys(fieldValue("okKeys"));
    const ds = splitKeys(fieldValue("dsKeys"));
    if (cc.length > 0) body.commandcode_api_keys = cc;
    if (oc.length > 0) body.opencode_api_keys = oc;
    if (okKeys.length > 0) body.openkodo_api_keys = okKeys;
    if (ds.length > 0) body.deepseek_api_keys = ds;
    return body;
  }

  function setBusy(flag) {
    app.busy = flag;
    if (btnRefresh) {
      btnRefresh.disabled = flag;
      btnRefresh.setAttribute("aria-busy", flag ? "true" : "false");
      if (flag) btnRefresh.classList.add("is-loading");
      else btnRefresh.classList.remove("is-loading");
    }
    if (btnRefreshLabel) btnRefreshLabel.textContent = flag ? "刷新中" : "刷新";
  }

  function saveCache(rawText, atMs) {
    if (!rawText) return;
    try {
      localStorage.setItem(CACHE_KEY, JSON.stringify({ at: atMs, raw: rawText }));
    } catch (e) {
      /* storage full or disabled: caching is best-effort */
    }
  }

  function acceptPayload(json, rawText, atMs) {
    const fromCache = typeof atMs === "number";
    app.payload = json;
    app.updatedMs = fromCache ? atMs : (parseTime(json.updated_at) || nowMs());
    app.failed = json.ok === false;
    app.cached = fromCache;
    app.coldFailed = false;
    render();
    tick();
    if (fromCache) return;
    saveCache(rawText, app.updatedMs);
    if (json.ok === false) showBanner("所有数据源查询失败，请检查配置或凭据。", "crit", "retry");
    else hideBanner();
  }

  function loadCache() {
    let stored = null;
    try {
      stored = localStorage.getItem(CACHE_KEY);
    } catch (e) {
      stored = null;
    }
    if (!stored) return false;
    let wrap = null;
    try {
      wrap = JSON.parse(stored);
    } catch (e) {
      wrap = null;
    }
    if (!wrap || typeof wrap.raw !== "string" || typeof wrap.at !== "number") return false;
    let data = null;
    try {
      data = JSON.parse(wrap.raw);
    } catch (e) {
      data = null;
    }
    if (!data) return false;
    acceptPayload(data, "", wrap.at);
    return true;
  }

  function onAuthRequired() {
    app.failed = true;
    app.coldFailed = app.payload === null;
    app.coldCause = EMPTY_CAUSE_AUTH;
    if (app.coldFailed) render();
    updateHeader();
    showBanner("需要 CLIProxyAPI 管理密钥 (401/403)。请在设置中填入 Management Key 并保存。", "warn", "settings");
    openSettings();
  }

  function onFetchError(message) {
    app.failed = true;
    app.coldFailed = app.payload === null;
    app.coldCause = EMPTY_CAUSE_OTHER;
    if (app.coldFailed) render();
    updateHeader();
    showBanner(message, "crit", "retry");
  }

  async function fetchUsage() {
    if (app.busy) return;
    setBusy(true);
    const key = getStoredManagementKey();
    const headers = { "Accept": "application/json", "Content-Type": "application/json" };
    if (key) {
      headers["Authorization"] = "Bearer " + key;
      headers["X-Management-Key"] = key;
    }
    try {
      const res = await fetch(ALL_ENDPOINT, {
        method: "POST",
        headers: headers,
        credentials: "same-origin",
        body: JSON.stringify(buildRequestBody())
      });
      if (res.status === 401 || res.status === 403) {
        onAuthRequired();
        return;
      }
      const rawText = await res.text();
      let json = null;
      try {
        json = JSON.parse(rawText);
      } catch (e) {
        json = null;
      }
      if (!json) {
        onFetchError("获取配额失败 (HTTP " + res.status + ")");
        return;
      }
      acceptPayload(json, rawText, null);
    } catch (err) {
      onFetchError("网络或同源请求错误: " + (err && err.message ? err.message : String(err)));
    } finally {
      setBusy(false);
    }
  }

  /* ---------- auto refresh ---------- */
  function applyAutoRefresh() {
    if (autoTimer) {
      clearInterval(autoTimer);
      autoTimer = null;
    }
    if (!app.autoRefresh) return;
    autoTimer = setInterval(function () {
      if (document.hidden) return;
      fetchUsage();
    }, app.autoRefresh * 1000);
  }

  function focusables(root) {
    const sel = "a[href],button:not([disabled]),input:not([disabled]),textarea:not([disabled]),select:not([disabled]),summary,[tabindex]:not([tabindex='-1'])";
    const list = root.querySelectorAll(sel);
    const out = [];
    for (let i = 0; i < list.length; i++) {
      const node = list[i];
      if (node.offsetParent === null) continue;
      const box = node.getBoundingClientRect();
      if (box.width === 0 || box.height === 0) continue;
      const closed = node.closest("details:not([open])");
      if (closed && node.tagName !== "SUMMARY") continue;
      out.push(node);
    }
    return out;
  }

  function openSettings() {
    lastFocus = document.activeElement;
    settingsEl.classList.add("is-open");
    settingsEl.setAttribute("aria-hidden", "false");
    scrimEl.hidden = false;
    const list = focusables(settingsEl);
    if (list.length > 0) list[0].focus();
  }

  function closeSettings() {
    settingsEl.classList.remove("is-open");
    settingsEl.setAttribute("aria-hidden", "true");
    scrimEl.hidden = true;
    const target = lastFocus || btnSettingsEl;
    lastFocus = null;
    if (target && target.focus) target.focus();
  }

  function settingsOpen() {
    return settingsEl.classList.contains("is-open");
  }

  function bind() {
    btnRefresh = document.getElementById("btnRefresh");
    btnRefreshLabel = document.getElementById("btnRefreshLabel");
    settingsEl = document.getElementById("settings");
    scrimEl = document.getElementById("scrim");
    btnSettingsEl = document.getElementById("btnSettings");
    const mgmt = document.getElementById("mgmtKey");

    const storedKey = getStoredManagementKey();
    if (storedKey && mgmt) mgmt.value = storedKey;

    btnRefresh.addEventListener("click", fetchUsage);
    btnSettingsEl.addEventListener("click", openSettings);
    document.getElementById("btnCloseSettings").addEventListener("click", closeSettings);
    scrimEl.addEventListener("click", closeSettings);
    document.getElementById("bannerClose").addEventListener("click", hideBanner);
    document.getElementById("bannerAction").addEventListener("click", onBannerAction);
    document.getElementById("emptyRetry").addEventListener("click", fetchUsage);

    document.addEventListener("keydown", function (ev) {
      if (ev.key === "Escape" && settingsOpen()) {
        ev.preventDefault();
        closeSettings();
      }
    });

    settingsEl.addEventListener("keydown", function (ev) {
      if (ev.key !== "Tab") return;
      const list = focusables(settingsEl);
      if (list.length === 0) return;
      const first = list[0];
      const last = list[list.length - 1];
      if (ev.shiftKey && document.activeElement === first) {
        ev.preventDefault();
        last.focus();
      } else if (!ev.shiftKey && document.activeElement === last) {
        ev.preventDefault();
        first.focus();
      }
    });

    const toggle = document.getElementById("btnToggleKey");
    toggle.addEventListener("click", function () {
      const shown = mgmt.type === "text";
      mgmt.type = shown ? "password" : "text";
      toggle.setAttribute("aria-pressed", shown ? "false" : "true");
      toggle.textContent = shown ? "显示" : "隐藏";
    });

    document.getElementById("btnSaveKey").addEventListener("click", function () {
      const value = mgmt.value.trim();
      if (value) {
        try {
          localStorage.setItem("management_key", value);
        } catch (e) {
          /* storage disabled: the key stays in the input for this request */
        }
      }
      closeSettings();
      fetchUsage();
    });

    const tabBar = document.getElementById("tabBar");
    tabBar.addEventListener("click", function (ev) {
      const btn = ev.target.closest("[data-tab]");
      if (!btn) return;
      setTab(btn.getAttribute("data-tab"), true);
    });
    tabBar.addEventListener("keydown", function (ev) {
      const btns = tabBar.querySelectorAll("[data-tab]");
      let index = -1;
      for (let i = 0; i < btns.length; i++) if (btns[i] === document.activeElement) index = i;
      if (index < 0) return;
      let next = -1;
      if (ev.key === "ArrowRight") next = (index + 1) % btns.length;
      else if (ev.key === "ArrowLeft") next = (index - 1 + btns.length) % btns.length;
      else if (ev.key === "Home") next = 0;
      else if (ev.key === "End") next = btns.length - 1;
      if (next < 0) return;
      ev.preventDefault();
      btns[next].focus();
      setTab(btns[next].getAttribute("data-tab"), true);
    });
    window.addEventListener("hashchange", function () {
      setTab(validTab(String(location.hash || "").replace(/^#/, "")), false);
    });

    const select = document.getElementById("autoRefresh");
    let storedInterval = "300";
    try {
      const rawInterval = localStorage.getItem("quota_autorefresh");
      if (rawInterval !== null) storedInterval = rawInterval;
    } catch (e) {
      storedInterval = "300";
    }
    const choices = ["off", "30", "60", "300", "900"];
    select.value = choices.indexOf(storedInterval) >= 0 ? storedInterval : "300";
    app.autoRefresh = select.value === "off" ? 0 : Number(select.value);
    select.addEventListener("change", function () {
      app.autoRefresh = select.value === "off" ? 0 : Number(select.value);
      try {
        localStorage.setItem("quota_autorefresh", select.value);
      } catch (e) {
        /* storage disabled: keep the in-memory value */
      }
      applyAutoRefresh();
    });

    document.addEventListener("visibilitychange", function () {
      if (!document.hidden && app.autoRefresh && nowMs() - app.updatedMs > app.autoRefresh * 1000) fetchUsage();
    });
  }

  /* ---------- theme ----------
     Priority: localStorage ("cli-proxy-theme": zustand shape, plain object or
     raw string; a bare "theme" key is accepted for older host builds) > OS.
     auto removes data-theme so prefers-color-scheme applies. */
  const THEME_MODES = { auto: "auto", dark: "dark", light: "light", white: "light" };

  function themeFromValue(value) {
    if (value === null || value === undefined) return null;
    const s = String(value).trim().toLowerCase().replace(/^"|"$/g, "");
    return THEME_MODES[s] || null;
  }

  function themeFromStorage() {
    const keys = ["cli-proxy-theme", "theme"];
    for (let i = 0; i < keys.length; i++) {
      let raw = null;
      try {
        raw = localStorage.getItem(keys[i]);
      } catch (e) {
        raw = null;
      }
      if (!raw) continue;
      const txt = String(raw).trim();
      let mode = null;
      if (txt.charAt(0) === "{") {
        let obj = null;
        try {
          obj = JSON.parse(txt);
        } catch (e) {
          obj = null;
        }
        if (obj) {
          if (obj.state && typeof obj.state === "object") {
            mode = themeFromValue(obj.state.theme) || themeFromValue(obj.state.resolvedTheme);
          }
          if (!mode) mode = themeFromValue(obj.theme) || themeFromValue(obj.resolvedTheme);
        }
      } else {
        mode = themeFromValue(txt);
      }
      if (mode) return mode;
    }
    return null;
  }

  function themeMode() {
    const stored = themeFromStorage();
    if (stored) return stored;
    return "auto";
  }

  function applyTheme() {
    const mode = themeMode();
    const docEl = document.documentElement;
    if (mode === "auto") {
      docEl.removeAttribute("data-theme");
    } else {
      docEl.setAttribute("data-theme", mode);
    }
  }

  function initTheme() {
    applyTheme();
    window.addEventListener("storage", function (ev) {
      if (ev.key === null || ev.key === "cli-proxy-theme" || ev.key === "theme") applyTheme();
    });
    if (window.matchMedia) {
      const mq = window.matchMedia("(prefers-color-scheme: dark)");
      if (mq.addEventListener) mq.addEventListener("change", applyTheme);
    }
  }

  function init() {
    initTheme();
    bind();
    loadCache();
    setTab(validTab(String(location.hash || "").replace(/^#/, "")), false);
    applyAutoRefresh();
    tick();
    setInterval(tick, 1000);
    fetchUsage();
  }

  init();
})();
</script>
</body>
</html>
`

// GetQuotaPageHTML returns the raw HTML bytes.
func GetQuotaPageHTML() []byte {
	return []byte(QuotaPageHTML)
}
