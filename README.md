# CLIProxyAPI Command Code Plugin (`commandcode`)

[![Go Version](https://img.shields.io/badge/Go-1.22%2B-blue.svg)](https://golang.org)
[![CLIProxyAPI Plugin ABI](https://img.shields.io/badge/C%20ABI-v1-emerald.svg)](https://help.router-for.me/plugin/development.html)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](LICENSE)

[CLIProxyAPI](https://github.com/router-for-me/CLIProxyAPI) 动态 C ABI 插件，提供 **Command Code**、**OpenCode Go**、**OpenKodo** 与 **DeepSeek 官方** 四个上游的配额 / 余额查询，以及嵌入式配额监控仪表盘（QuotaCard，Tab: `All` / `Command Code` / `OpenCode Go` / `OpenKodo` / `DeepSeek 官方`）。

v0.6.0 起**每个配置凭据渲染一张独立卡片**（per-credential accounts），并且**任何层级都不做跨凭据聚合**：没有总额、平均值、worst-of 徽标，也没有把同一 provider 的多个账号包在一个框里的分组卡片。v0.7.0 新增 OpenKodo 上游支持。

---

## 目录

- [功能特性](#功能特性)
- [系统架构](#系统架构)
- [快速开始](#快速开始)
  - [构建插件](#构建插件)
  - [安装与目录结构](#安装与目录结构)
  - [宿主配置 (`config.yaml`)](#宿主配置-configyaml)
- [配置字段](#配置字段)
- [管理端点与资源页](#管理端点与资源页)
  - [1. 浏览器资源页 (`QuotaCard`)](#1-浏览器资源页-quotacard)
  - [2. 统一 Account 数据结构](#2-统一-account-数据结构)
  - [3. 查询端点（`usage` / `opencode/usage` / `openkodo/usage` / `deepseek/usage`）](#3-查询端点usage-opencodeusage-openkodousage-deepseekusage)
  - [4. 聚合端点 (`all`)](#4-聚合端点-all)
- [OpenKodo 支持（v0.7.0）](#openkodo-支持v070)
- [DeepSeek 官方：余额与派生消费](#deepseek-官方余额与派生消费)
- [三态渲染与错误语义](#三态渲染与错误语义)
- [破坏性变更：v0.5.0 → v0.6.0](#破坏性变更v050--v060)
- [开发与测试](#开发与测试)
- [许可证](#许可证)

---

## 功能特性

1. **标准 C ABI 兼容**：
   - 导出 `cliproxy_plugin_init`、`cliproxyPluginCall`、`cliproxyPluginFree`、`cliproxyPluginShutdown`。
   - 遵照 CLIProxyAPI 官方 JSON Envelope 规范（`ok`, `result`, `error`）。
2. **纯粹的管理监控能力 (`management_api`)**：
   - 注册插件自有的用量管理端点与浏览器嵌入式仪表盘资源页面。
   - 无 OAuth 提供商注册，不污染 CLIProxyAPI 后台的 OAuth 授权列表。
3. **每个凭据一张卡（v0.6.0）**：
   - `commandcode_api_keys` / `opencode_api_keys` / `openkodo_api_keys` / `deepseek_api_keys` 每个条目对应响应 `accounts[]` 里的一项、页面上一张独立卡片。
   - 单 key 失败只影响它自己那张卡；不得在任何字段或 UI 里把多个账号的额度/余额相加。
4. **Command Code（Provider API key，v0.5.0+）**：
   - 配置凭据时走 `GET https://api.commandcode.ai/alpha/billing/credits` 与 `/alpha/usage/summary`（Bearer 认证）。
   - 未配置任何 key、只配置 `session_token` 时，回退旧 cookie 路径 `/internal/billing/credits`（一张卡，`key_id` 为脱敏 token）。
   - 解析 `credits`（月度基础额度、开源奖励额度、可用额度）与 `windowLimits`（rolling 5h / weekly）。
   - 请求优先走宿主 `host.http.do` 回调，未注入宿主时降级到 Go 标准 `net/http`。
5. **OpenCode Go（v0.3.0+）**：
   - `GET https://opencode.ai/zen/go/v1/usage`，`Authorization: Bearer`。
   - 解析 rolling（5h）/ weekly / monthly 三个窗口的 `status` / `percent` / `resetsAt`，容忍未知 status。
6. **OpenKodo（v0.7.0 新增）**：
   - `GET https://api.openkodo.ai/api/plugin/usage`，`Authorization: Bearer` + `Accept: application/json`。
   - 解析 `plan` / `plan_code`、三个用量窗口（5 小时 / 7 天 / 计划周期）、请求数护栏与模型窗口护栏；每个 key 一张独立卡。
   - 只解析明确的契约字段，**不解析/不暴露** `email`、`credits_*`、`usage` 等无关上游字段（见 [OpenKodo 章节](#openkodo-支持v070)）。
7. **DeepSeek 官方（v0.6.0 新增）**：
   - 只使用 `GET https://api.deepseek.com/user/balance`，展示 `is_available` 与逐币种余额。
   - 余额是**账号级**的；消费由本地采样的余额差分派生（不是账单，见 [DeepSeek 章节](#deepseek-官方余额与派生消费)）。
8. **嵌入式纯单文件 QuotaCard 资源页（v0.7.0 UI）**：
   - 挂载于 `/v0/resource/plugins/commandcode/quota`，零外部 CDN、纯内置 HTML + CSS + JS，深色/浅色/自动（跟随宿主主题）三态。
   - 五个 Tab：`All`（无 hash）/ `Command Code`（`#commandcode`）/ `OpenCode Go`（`#opencode`）/ `OpenKodo`（`#openkodo`）/ `DeepSeek 官方`（`#deepseek`）。
   - 每张卡 = 状态点 + `label` +（Command Code / OpenKodo）Plan chip + 状态 chip，下面是窗口行：标签 / 进度条 / 百分比 / 距离重置；Command Code 额外一行 `已用 / 总额 / 可用`；OpenKodo 额外显示请求护栏与模型窗口护栏（仅当数据存在）。
   - 5 小时与每周窗口的轨道上有一根**时间进度**刻度（已过时长占比），用来判断“额度消耗快于/慢于时间”；百分比恒定 1 位小数，倒计时 `2小时49分后` 在移动端也可见。
   - 自动刷新（默认 5 分钟，可关/30s/1m/5m/15m，页面隐藏时暂停）、上次成功载荷缓存（带 `缓存数据` 标记）、骨架屏、冷启动失败的空状态、401/网络错误可关闭 banner。
   - Settings 对话框（`role=dialog`）可临时覆盖 Management Key、Command Code Session Token 以及四家 key（每行一个，仅当次请求生效，不持久化）。

---

## 系统架构

```
┌────────────────────────────────────────────────────────┐
│                      CLIProxyAPI                       │
│                                                        │
│                       ┌─────────────────────┐          │
│                       │  Management Center  │          │
│                       │   (/v0/management)  │          │
│                       └──────────┬──────────┘          │
│                                  │ C ABI               │
│                                  ▼                     │
│  ┌──────────────────────────────────────────────────┐  │
│  │       cliproxy-plugin-commandcode.dylib/.so      │  │
│  │                                                  │  │
│  │  • management.register / management.handle       │  │
│  │  • Account 查询（CC / OpenCode / OpenKodo / DS） │  │
│  │  • DeepSeek 余额采样器 + 本地历史（派生消费）    │  │
│  │  • Embedded Single-file HTML/CSS/JS QuotaCard    │  │
│  └───────────────────────────┬──────────────────────┘  │
│                              │                         │
│                              │ host.http.do / net/http │
│                              ▼                         │
│  ┌──────────────────────────────────────────────────┐  │
│  │          Host Transport / Proxy Pipeline         │  │
│  └───────────────────────────┬──────────────────────┘  │
└──────────────────────────────┼─────────────────────────┘
                               │ Upstream HTTPS
                               ▼
  https://api.commandcode.ai/alpha/...        (Command Code)
  https://opencode.ai/zen/go/v1/usage         (OpenCode Go)
  https://api.openkodo.ai/api/plugin/usage    (OpenKodo)
  https://api.deepseek.com/user/balance       (DeepSeek 官方)
```

---

## 快速开始

### 构建插件

```bash
# 自动编译出 commandcode.dylib (macOS) 或 commandcode.so (Linux)
make build

# 运行完整单元测试与竞态检测（含页面静态检查）
make test

# 清理构建产物
make clean
```

### 安装与目录结构

```bash
# macOS
mkdir -p plugins/darwin/arm64
cp commandcode.dylib plugins/darwin/arm64/commandcode.dylib

# Linux
mkdir -p plugins/linux/amd64
cp commandcode.so plugins/linux/amd64/commandcode.so
```

### 宿主配置 (`config.yaml`)

```yaml
plugins:
  enabled: true
  dir: "plugins"
  configs:
    commandcode:
      enabled: true
      priority: 1

      # 凭据：每个条目 = 一张独立卡片。元素可以是字符串，
      # 也可以是 {api_key, label} 对象（label 只用于展示）。
      commandcode_api_keys:
        - { api_key: "user_YOUR_COMMANDCODE_PROVIDER_KEY", label: "主号" }
      opencode_api_keys:
        - { api_key: "sk-YOUR_OPENCODE_GO_API_KEY_1", label: "key-A" }
        - { api_key: "sk-YOUR_OPENCODE_GO_API_KEY_2", label: "key-B" }
      openkodo_api_keys:
        - { api_key: "ok-YOUR_OPENKODO_API_KEY", label: "OpenKodo 主号" }
      deepseek_api_keys:
        - { api_key: "sk-YOUR_DEEPSEEK_API_KEY", label: "官方主号" }

      # 兼容旧字段（优先级：list > scalar > session_token）
      commandcode_api_key: "user_LEGACY_SINGLE_KEY"
      opencode_api_key: "sk-LEGACY_SINGLE_KEY"
      openkodo_api_key: "ok-LEGACY_SINGLE_KEY"
      session_token: "LEGACY_COMMANDCODE_COOKIE"   # 仅 Command Code cookie 回退

      api_base: "https://api.commandcode.ai"
      opencode_api_base: "https://opencode.ai/zen/go/v1"
      openkodo_api_base: "https://api.openkodo.ai"
      deepseek_api_base: "https://api.deepseek.com"

      # DeepSeek 采样 / 历史（见下文）
      state_dir: "/CLIProxyAPI/plugins/.state"
      deepseek_sample_interval: "5m"
      deepseek_point_granularity: "15m"
      deepseek_history_days: 45
```

凭据列表的三种 YAML 写法都接受（自定义 `UnmarshalYAML`）：

```yaml
deepseek_api_keys: "sk-x"                                  # 单字符串
deepseek_api_keys: ["sk-x", "sk-y"]                        # 字符串数组
deepseek_api_keys: [{api_key: "sk-x", label: "主号"}]      # 对象数组（key 可作 api_key 的别名）
```

解析规则：逐项 trim、丢弃空项、按首次出现去重（first wins）、**保持顺序**；对象缺少 key 的条目被忽略。`label` 为空时回退为脱敏 `key_id`。

---

## 配置字段

| 字段 | 类型 | 默认 | 说明 |
| :--- | :--- | :--- | :--- |
| `commandcode_api_keys` | list | - | Command Code Provider API key 列表；每个条目一张卡。**优先于** scalar |
| `commandcode_api_key` | string | - | 单 key 兼容字段（等价于一个元素的 list） |
| `session_token` | string | - | 仅 Command Code：无 key 时的 cookie 回退，产生一张卡 |
| `api_base` | string | `https://api.commandcode.ai` | Command Code 上游地址 |
| `opencode_api_keys` | list | - | OpenCode Go key 列表；每个条目一张卡。**优先于** scalar |
| `opencode_api_key` | string | - | 单 key 兼容字段 |
| `opencode_api_base` | string | `https://opencode.ai/zen/go/v1` | OpenCode Go 上游地址 |
| `openkodo_api_keys` | list | - | OpenKodo key 列表；每个条目一张卡。**优先于** scalar |
| `openkodo_api_key` | string | - | 单 key 兼容字段 |
| `openkodo_api_base` | string | `https://api.openkodo.ai` | OpenKodo 上游地址 |
| `deepseek_api_keys` | list | - | DeepSeek 官方 key 列表；每个条目一张卡。**优先于** scalar |
| `deepseek_api_key` | string | - | 单 key 兼容字段 |
| `deepseek_api_base` | string | `https://api.deepseek.com` | DeepSeek 上游地址 |
| `state_dir` | string | `/CLIProxyAPI/plugins/.state` | DeepSeek 余额历史文件目录 |
| `deepseek_sample_interval` | duration | `5m` | 后台采样间隔；`0` 关闭后台采样（页面刷新仍会采样）；小于 `1m` 会被钳到 `1m` |
| `deepseek_point_granularity` | duration | `15m` | 状态文件落点粒度（同一币种每格最多 1 点）；`0`/过小按 `1m` 处理 |
| `deepseek_history_days` | int | `45` | 历史保留天数（钳制 1–365） |

通则：**list > scalar > session_token**。列表非空时 scalar 被忽略；列表为空且 scalar 非空时 scalar 作为单元素列表；Command Code 只有两者都没有时才使用 `session_token`。

---

## 管理端点与资源页

### 1. 浏览器资源页 (`QuotaCard`)

- **访问路径**：`GET http://<cpa-host>:8317/v0/resource/plugins/commandcode/quota`
- **菜单名**：`用量配额`
- 页面 JS 从 `localStorage` 读取管理密钥，向 `/v0/management/plugins/commandcode/all` 拉数据（POST，可带临时凭据覆盖），自动刷新默认 5 分钟。
- 布局规则（v0.6.1）：
  - 卡片网格 `repeat(auto-fill, minmax(360px,1fr))`，容器 1080px：4 张凭据首屏全见；卡片顺序 = 配置顺序。
  - `All` tab 中每个 provider 只有一行**纯文字标题**（无边框/背景/徽标），下面每张账号卡自己成框；没有 `.all-provider-card` 包裹层。
  - 页面不存在跨账号求和元素，也不存在 provider 级状态徽标（无 `#allBadge*`）；状态 chip 由每张卡自己的 `state` 决定。
  - 窗口行：`5 小时 / 每周 / 每月` + 6px 轨道 + 百分比（1 位小数）+ `2小时49分后`；缺失窗口整行不渲染（不再画 0% 空条）。
  - 轨道上唯一标记是**时间进度**（仅 5 小时/每周可推导时长时绘制），`title` 给出 `额度 x% · 时间已过 y%（消耗快于/慢于时间）`。
  - OpenKodo 卡：在三个窗口下方额外渲染 5 小时请求护栏与当前 `model_window` 护栏（仅当分母 > 0 时渲染，缺少分子显示 `—`，绝不跨模型/跨账号求和）；`model_windows` 只在响应中保留，不聚合显示。
  - DeepSeek 卡是余额形态：余额 hero + 预计用尽 + 今日/7天/30天 + `日均 / 采样点 / 覆盖自`；**不画假的百分比进度条**。
  - v0.6.2 诚实窗口：某个窗口的采样没覆盖到窗口起点时，金额前加 `≈`（`≈¥0.28`），下方小字
    `.spend-hint` 写明实际覆盖（`覆盖 11.98 小时`），`title` 给出 `采样覆盖不足：自 2026-12-10 20:25 起，
    仅 11.98 小时，不是完整 30 天（余额差分估算）`；覆盖完整后 `≈` 与提示自动消失。
  - 失败卡只显示状态与 `last_success`：`offline / error` 不渲染进度条，也不显示任何金额（绝不显示 0）。
  - Settings 临时覆盖凭据包含 `openkodo_api_keys`（OpenKodo 每行一个 key，仅当次请求生效）。
  - 资源页只依赖本插件响应，不读取 CPA 的 usage 统计。

### 2. 统一 Account 数据结构

四个 provider 的每个凭据都返回同一种 `Account`（金额一律是**字符串**，百分比/计数是数字；未成功的卡省略数据字段）：

```jsonc
{
  "key_id": "sk-9…fb19",            // MaskAPIKey(前4 + … + 后4)，原始 key 永不出响应
  "label": "官方主号",               // 配置的 label，未配则回退 key_id
  "ok": true,
  "state": "online",                // online | warning | exceeded | disabled | exhausted | offline | error
  "status_code": 200,               // 上游 HTTP 状态（失败时必填）
  "error": "…",                     // 仅失败卡；401 不回显上游 body
  "as_of": "2026-01-01T12:03:00Z",  // 本次查询时间
  "last_success": "…",              // 仅 DeepSeek：上次成功采样时间（离线时仍显示）

  // Command Code / OpenKodo
  "plan": {"name": "Pro", "code": "pro"},
  "credits": {"monthly": "100.00", "opensource": "0.00", "available": "100.00"},   // 仅 Command Code

  // Command Code / OpenCode Go / OpenKodo 共用窗口（键固定为 rolling_5h | weekly | monthly）
  "windows": {
    "rolling_5h": {"used": "12.50", "cap": "100.00", "remaining": "87.50",
                   "percent": 12.5, "exceeded": false,
                   "reset_at": "2026-01-01T14:00:00Z", "reset_in_seconds": 7200},
    "weekly":  {"used": "150.00", "cap": "1000.00", "remaining": "850.00",
                "percent": 15, "exceeded": false,
                "reset_at": "2026-01-05T00:00:00Z", "reset_in_seconds": 259200},
    "monthly": {"percent": 23, "status": "ok", "exceeded": false,
                "reset_at": "2026-01-14T09:13:49Z", "reset_in_seconds": 1728000}
  },

  // OpenKodo 专属（账户级；不包含 email / credits / usage）
  "openkodo": {
    "requests_5h": 10, "requests_7d": 50, "requests_limit_5h": 1000,
    "model_window": {"model": "kodo-pro", "used": 5, "limit": 100},
    "model_windows": [
      {"model": "kodo-pro", "used": 5, "limit": 100},
      {"model": "kodo-mini", "used": 2, "limit": 200}
    ]
  },

  // DeepSeek 官方
  "balance": {
    "available": true,                       // 上游 is_available
    "entries": [                             // 多币种；正余额优先，其次按币种码
      {"currency": "CNY", "symbol": "¥",
       "total": "53.57", "granted": "0.00", "topped_up": "53.57"}
    ],
    "primary_currency": "CNY"
  },
  "spend": {                                 // 仅 primary_currency；派生指标
    "currency": "CNY", "symbol": "¥",
    "today": "1.20", "last_7d": "8.40", "last_30d": "31.20",
    "per_day": "1.18", "runs_out_at": "2026-02-14T09:00:00Z", "runs_out_days": 45,
    "points": 412, "covered_since": "2025-12-18T00:00:00Z",
    "complete": true,                        // 窗口是否被采样完整覆盖
    "topup_seen": false,                     // 期间检测到余额上升（充值）
    "basis": "balance-delta",                // 消费的计算口径
    // v0.6.2：三个窗口各自的覆盖事实（amount 与上面扁平字段逐字相等）
    "windows": {
      "today":     {"amount": "1.20",  "covered": true,  "span_hours": 20.42, "start_at": "2025-12-17T16:00:00Z"},
      "last_7d":   {"amount": "8.40",  "covered": false, "since": "2026-01-08T02:11:00Z",
                     "span_hours": 12.0, "start_at": "2025-12-11T01:00:00Z"},
      "last_30d":  {"amount": "31.20", "covered": false, "since": "2026-01-08T02:11:00Z",
                     "span_hours": 12.0, "start_at": "2025-12-18T00:00:00Z"}
    }
  }
}
```

Account 字段说明：

| 字段 | 类型 | 说明 |
| :--- | :--- | :--- |
| `key_id` | string | 脱敏 key 标识（前 4 + `…` + 后 4；过短则 `***`），原始 key 不出响应 |
| `label` | string | 配置的展示名；缺省回退 `key_id` |
| `ok` | bool | 该凭据本次查询是否拿到可解析的上游成功响应 |
| `state` | string | 单卡状态（三态扩展，见下文）；卡片的 chip / 置灰只取决于它 |
| `status_code` | int | 上游 HTTP 状态（本地缺凭据为 400，传输失败为 502） |
| `error` | string | 失败原因；401 只提示检查对应配置字段，不回显上游 body |
| `as_of` | string | 本次数据时间（RFC3339） |
| `last_success` | string | 仅 DeepSeek：最近一次成功采样时间，离线卡用它表示“最后已知” |
| `plan` | object | Command Code / OpenKodo：`name` / `code` |
| `credits` | object | 仅 Command Code：`monthly` / `opensource` / `available`，金额字符串 |
| `windows` | object | Command Code / OpenCode Go / OpenKodo：`rolling_5h` / `weekly` / `monthly`；OC / OpenKodo 只有 `percent`/`reset_*`（OC 可带 `status`） |
| `openkodo` | object | 仅 OpenKodo：`requests_5h` / `requests_7d` / `requests_limit_5h` + 可选 `model_window` / `model_windows`（每项 `model`/`used`/`limit`）；不包含 email/credits/usage |
| `balance` | object | 仅 DeepSeek：`available` + `entries[]`（`currency`/`symbol`/`total`/`granted`/`topped_up`）+ `primary_currency` |
| `spend` | object | 仅 DeepSeek：余额差分派生的消费与趋势，`basis` 固定 `balance-delta`；v0.6.2 新增 `windows.{today,last_7d,last_30d}`（各带 `amount`/`covered`/`since`/`span_hours`/`start_at`）供页面判断是否标注 `≈` |

**设计规则**：`Account` 里不允许出现 `total` / `subtotal` / `overall` / `worst` / `sum` 这类跨凭据字段。多账号是**并列展示**，不是求和；同一 OpenKodo / DeepSeek 账号下的多个 key 也各自一张卡（账户级数据会重复展示，属预期）。

### 3. 查询端点（`usage` / `opencode/usage` / `openkodo/usage` / `deepseek/usage`）

| 方法 | 路径 | 说明 |
| :--- | :--- | :--- |
| GET / POST | `/v0/management/plugins/commandcode/usage` | Command Code 账号列表 |
| GET / POST | `/v0/management/plugins/commandcode/opencode/usage` | OpenCode Go 账号列表 |
| GET / POST | `/v0/management/plugins/commandcode/openkodo/usage` | OpenKodo 账号列表（窗口 + 请求/模型护栏） |
| GET / POST | `/v0/management/plugins/commandcode/deepseek/usage` | DeepSeek 官方的余额 / 派生消费 |

- GET 只读插件配置；凭据临时覆盖用 POST body（仅当次请求生效，不持久化）。
- POST body 支持 `commandcode_api_keys` / `opencode_api_keys` / `openkodo_api_keys` / `deepseek_api_keys` 数组（覆盖对应列表，数组优先于对应 scalar），也接受对应的 `*_api_key` scalar；Command Code 另支持 `session_token`（cookie 回退）：
  ```json
  { "deepseek_api_keys": ["sk-GOOD", "sk-BAD"], "openkodo_api_keys": ["ok-GOOD"] }
  ```
- 响应为单个 provider 的账号列表：
  ```json
  {
    "ok": true,
    "provider": "deepseek_official",
    "accounts": [ /* Account, ... */ ],
    "updated_at": "2026-01-01T12:00:00Z",
    "error": "仅未配置任何凭据时出现"
  }
  ```
  `provider` 取值：`commandcode` / `opencode_go` / `openkodo` / `deepseek_official`（`accounts[]` 顺序 = 配置顺序）。
- **HTTP 状态**：≥1 个 account 成功 → `200`；凭据已配置但全部失败 → `502`；一个凭据都没配置 → `400`（响应体带本地缺凭据的 `error`，`accounts: []`）。
- 单卡失败只影响该卡；页面不会因此把整组标红或替换成 0。

### 4. 聚合端点 (`all`)

- **端点**：`GET|POST /v0/management/plugins/commandcode/all`
- **POST body**：与上面的数组覆盖相同，可只带其中一家。
- **响应（v0.7.0：四家 provider）**：

```jsonc
{
  "ok": true,
  "providers": {
    "commandcode": { "ok": true, "provider": "commandcode", "accounts": [/* ... */], "updated_at": "…" },
    "opencode":    { "ok": true, "provider": "opencode_go",  "accounts": [/* ... */], "updated_at": "…" },
    "openkodo":    { "ok": true, "provider": "openkodo",     "accounts": [/* ... */], "updated_at": "…" },
    "deepseek":    { "ok": false, "provider": "deepseek_official", "accounts": [], "updated_at": "…",
                     "error": "no deepseek api keys configured. Configure deepseek_api_keys …" }
  },
  "errors": { "deepseek": "no deepseek api keys configured. Configure deepseek_api_keys …" },
  "updated_at": "2026-01-01T12:00:00Z"
}
```

- `providers` 的键固定为 `commandcode` / `opencode` / `openkodo` / `deepseek`；`errors` 只收录“整家失败”（未配置凭据或该家所有账号都查询失败）的 provider。
- **部分失败语义**：HTTP `200` 只要至少一家成功；全部失败且全部是本地缺凭据 → `400`；否则（含上游全失败）→ `502`。
- 每一家的 `accounts[]` 都独立渲染；`errors` 只显示在该 provider 区块，不影响其他 provider 的卡片。

---

## OpenKodo 支持（v0.7.0）

### 上游与配置

- 上游：`GET https://api.openkodo.ai/api/plugin/usage`（可通过 `openkodo_api_base` 覆盖，尾部 `/` 自动去除）。
- 请求头：`Authorization: Bearer <openkodo_api_key>`、`Accept: application/json`、`User-Agent: cliproxy-plugin-commandcode/<version>`；优先走 `host.http.do`，未注入宿主时回退 `net/http`（15s 超时）。
- 凭据解析：`openkodo_api_keys`（list，每个条目一张卡）> `openkodo_api_key`（scalar，降级为单元素列表）；POST body 中 `openkodo_api_keys` > `openkodo_api_key`，仅当次请求生效。
- 每个 key 独立查询、失败隔离：401/403 返回 `error` 提示检查 `openkodo_api_key`（状态保留原 HTTP 状态），429/其它非 200 为 `state=error`（429 不会被标成 `exceeded` 或 `online`），传输/解析失败为 `offline` + `status_code=502`；任何错误串和响应都不回显原始 key 或上游 body。
- 只解析明确字段并忽略未知字段；**不解析也不暴露** `email`、`credits_*`、`usage` 等上游字段（没有对应的 credits / usage UI）。

### 窗口、详情与状态

- 三个统一窗口：`rolling_5h`（`window_5h_used_pct` + `resets_5h_at`）、`weekly`（`window_7d_used_pct` + `resets_7d_at`）、`monthly`（`plan_used_pct` + `period_end`）。
- 百分比夹到 `[0, 100]`（保留 2 位小数），`exceeded = raw >= 100`；重置时间输出 UTC RFC3339，`reset_in_seconds = max(0, reset_at - now)`，缺失时间则留空/0。
- `openkodo` 详情包含 `requests_5h` / `requests_7d` / `requests_limit_5h` / `model_window` / `model_windows`；上游 `model_window: {}` 归一化为 `nil` 不序列化，空 `model_windows` 数组省略。
- 状态：任一主窗口 `exceeded` 或 `percent >= 100`，或 `requests_limit_5h > 0 && requests_5h >= requests_limit_5h`，或任一 `model_window`/`model_windows` 的 `limit > 0 && used >= limit` → `exceeded`；否则任一主窗口 `percent >= 80` → `warning`（请求/模型护栏处于 80–99% 仍保持 `online`）；否则 `online`。
- 同账户多 key 会查询到相同的账户级数据，但**每个 key 仍各自一张独立卡**（重复展示，不合并、不聚合）。

---

## DeepSeek 官方：余额与派生消费

### 只用余额接口

- 唯一使用的上游接口：`GET https://api.deepseek.com/user/balance`，`Authorization: Bearer sk-...` + `Accept: application/json`。
- 解析 `balance_infos[]` 的 `currency` / `total_balance` / `granted_balance` / `topped_up_balance`；金额字段兼容 JSON 字符串与数字，但响应里一律输出**字符串**。
- 币种码大写；符号映射 `CNY|RMB → ¥`、`USD → $`、未知币种 → `CODE `；展示顺序为正余额优先、再按币种码；`primary_currency` 取第一个正余额币种，否则 `CNY`，否则第一个币种。
- `is_available=false` 或主币种余额 `<= 0` 会分别映射为 `disabled` / `exhausted`（仍显示余额，不显示 0 假正常）。
- `balance_infos` 为空或全部条目不可解析 → 该卡 `offline` 并报解析错误，而不是显示 0。

### 余额是账号级的

- DeepSeek 的余额属于**账号**，不属于单个 key。同一账号下的多个 key 查同一个 `/user/balance` 会得到相同的数字。
- 插件因此**不合并、也不相加**同账号的多张卡：每张卡独立显示同一份余额，消费/趋势也各算各的（如果多个 key 同属一个账号，这些指标会重复展示，属预期）。上层的跨卡求和同样被禁止。

### 消费是本地派生的，不是账单

- 上游没有面向 API key 的 usage / billing 接口，所以插件在本地采样余额并做**区间差分**：
  - 后台 goroutine 每 `deepseek_sample_interval`（默认 5m）对每个 DeepSeek key 查一次余额，同源 key 间隔 50ms；
  - 页面刷新触发的实时查询也会记录采样点；落点受 `deepseek_point_granularity`（默认 15m，同一币种每格最多 1 点）去抖；
  - `spend(window) = Σ max(0, prev.total − cur.total)`，只累加余额**下降**的区间；
  - 余额上升（充值 / 赠送到账）计 0，并置 `topup_seen=true`；窗口起点之前若有更早样本则用作基线，否则 `complete=false` 并给出 `covered_since`（页面标注“自 … 起”）；
  - `today` 按容器本地时区（部署里 `TZ=Asia/Shanghai`）的当天 0 点起算，另有滚动 7 天 / 30 天窗口。
- 趋势（magpie 口径）：对**最近 7 天**做 OLS 线性拟合（x 单位为天），要求 **≥3 个点且跨度 ≥24h**；`per_day = -slope`；与 0 的交点即 `runs_out_at`（`runs_out_days` 上限 365 天；早于现在则钳到现在）；最后一个点 `<=0` 时不给预测，状态记 `exhausted`（页面显示“已用尽”）；**任何余额上升都会重置拟合起点**（避免充值把斜率拉平）。
- 429 处理：优先 `Retry-After`，否则 `5s` 起指数退避到 `15min`，±25% 抖动；429 body 命中 `insufficient balance|余额不足|欠费` 视为额度耗尽而非限流（不进退避）。

### 状态文件与容量上限

- 文件：`{state_dir}/deepseek-balance.json`（默认 `/CLIProxyAPI/plugins/.state/deepseek-balance.json`），键为 `<key_id>|<currency>`，每序列记录 `{t, total, granted, topped_up}` 与 `last_success`。
- 硬上限（防止再次写满插件卷）：
  - 每序列最多 **5000 点**；
  - 整个文件最多 **2 MiB**（超限从所有序列里先删最老的点）；
  - 保留 `deepseek_history_days`（默认 **45 天**）；
  - 写入方式为 tmp + rename 原子替换，并保留 `.bak`；主文件损坏时自动从 `.bak` 恢复；
  - surge rollout 期间两个 pod 可能同时写同一 RWO 卷：并发写按 last-writer-wins 容忍，不做跨实例协调。
- 该文件位于 `persistence.plugins` 的 4Gi 卷上；容量增长由上述上限约束，不需要额外 PVC。

### 刻意不使用平台 web-console API

- `platform.deepseek.com` 的网页接口（`users/get_user_summary`、`usage/by_api_key/cost`、`usage/cost` 等）**没有被使用**，也不提供配置开关。
- 原因：它是**未文档化的私有接口**，调用需要浏览器会话 token（会过期、等同密码），并且 WAF 只按 UA 前缀放行——必须伪装 `Mozilla/5.0` 才能拿到 `40002 Missing Token` 而不是 429；没有任何稳定性承诺。用长期 API key 的工作负载不应依赖它。
- 同理**不做 token × 单价估算**：DeepSeek 有峰谷计价（peak = UTC 周一至周五 01:00–04:00、06:00–10:00，价格翻倍），静态价目表无法表达，估算误差可达 3–4 倍。消费统一标注为 `basis: balance-delta` 的派生估计，不是账单。

---

## 三态渲染与错误语义

每张卡独立映射为三种视觉状态（`state` 还会细分数值告警）：

| `state` | 触发条件 | 页面表现 |
| :--- | :--- | :--- |
| `online` | 查询成功，无窗口超限 / 低于 80% | 正常数字 + “正常” chip |
| `warning` | Command Code / OpenCode Go / OpenKodo 任一主窗口 ≥80% | 正常数字 + “接近上限” chip |
| `exceeded` | 任一主窗口 `exceeded` / `percent >= 100`，或 OpenKodo 请求/模型护栏达到上限 | 数字 + “已达上限” chip（不写 0） |
| `disabled` | DeepSeek `is_available=false` | 余额数字 + “已停用” chip，卡片 `opacity .55` |
| `exhausted` | DeepSeek 主币种余额 `<=0` | 真实 0 余额 + “余额用尽” chip；`is_available=false` 时补 `账户已停用` |
| `offline` | 传输错误 / 超时 / 响应解析失败 | 卡片置灰 + “离线 · 最后成功 <时间>”（不回填旧余额，也不显示 0） |
| `error` | 401/403 或其它非 200 | 头部 + 错误说明；401 显示“凭据无效”，**不回显上游 body** |

三态归组：**正常**（`online`/`warning`/`exceeded`）、**不可用**（`disabled`/`exhausted`）、**查询失败**（`offline`/`error`）。失败时**绝不显示 0**：`offline` 只显示离线状态与 `last_success` 时间戳；`401` 提示检查或从配置移除该 key。

---

## 资源页 v0.6.1（UI 重写，无契约变更）

- **纯前端 patch**：JSON 契约、端点、凭据、状态枚举全部不变；只重写 `plugin/quota_page.go` 的 `QuotaPageHTML`（单文件，无构建、无外部资源，文件内不含反引号以便放进 Go 原始字符串）。
- **布局**：1080px + 两列卡片；窗口行统一为“标签 / 轨道 / 百分比 / 距重置”；Command Code 金额只在卡片底部出现一次；DeepSeek 用余额 hero + 三格消费 + 预计用尽。
- **时间语义**：百分比恒定 1 位小数；倒计时 `2小时49分后`（移动端不隐藏）；5 小时/每周轨道上画一条时间进度刻度，`title` 解释消耗快于还是慢于时间；取消 80% 刻度线。
- **交互**：自动刷新（默认 5 分钟，可关/30 秒/1 分钟/5 分钟/15 分钟，`localStorage.quota_autorefresh`，页面隐藏时暂停）；手动刷新保留旧数据只在页头显示进度；上次成功载荷存 `localStorage.quota_last_all` 并在冷启动时带 `缓存数据` 标记先行渲染。
- **错误**：401/403 → 带「打开设置」的 `role=alert` banner；网络/解析失败 → 带「重试」的 banner；有旧数据时不清空卡片，页头时间戳变红并加 `可能已过期`；**冷启动失败**（无缓存）显示 `无法获取用量数据` 空状态 + 原因 + 重试，页头 `获取失败`。
- **主题**：读 `localStorage.cli-proxy-theme`（zustand 或 `{theme}` 或裸字符串，`white` 视为 light）；`auto` 时删除 `data-theme` 让 `prefers-color-scheme` 生效；监听 `storage` 与 `matchMedia`，不再轮询。
- **可访问性**：`role=tablist/tab` + 方向键/Home/End、设置对话框 `aria-modal` + Esc + 焦点归还、`:focus-visible`、`role=alert`、`aria-live=polite` 的更新时间、倒计时 `aria-hidden`（绝对时间在 `title`）、`prefers-reduced-motion`。
- **对比度**：所有文字与背景 ≥4.5:1（dark 深色面板 5.21:1 起，light 4.58:1 起）；状态色只用于文字/chip/轨道填充。
- **验收**：仓库内 `make test` 覆盖页面版本一致性、结构 id、冷启动失败文案与 `pagecheck.js`（JS 语法、DOM id、未声明标识符、聚合产物黑名单）；另有本地 `docs/ui-redesign/`（gitignored）的 Playwright 套件 56 项（含契约保真、三视口、键盘、对比度、XSS 稳健性、缓存/自动刷新/401 路径）。

---

## 破坏性变更：v0.5.0 → v0.6.0

- 旧的 provider 级顶层结构（`commandcode` 的 `credits` / `window_limits`，`opencode` 的 `keys[]`）**全部移除**；`/usage`、`/opencode/usage` 与 `/all` 统一为 **`accounts[]`**（每凭据一项），Account 字段见上表。
- `credits` / `windows` / `balance` / `spend` 里的金额从数字变为**字符串**（避免浮点累加抖动）；`percent`、`reset_in_seconds`、`points` 等比例/计数仍是数字。
- 窗口键统一为 `rolling_5h` / `weekly` / `monthly`（旧 `five_hour`、`rolling` 不复存在）。
- `/all` 顶层的 `commandcode` / `opencode` 字段被 `providers.{commandcode,opencode,openkodo,deepseek}` 取代（OpenKodo 自 v0.7.0 加入）。
- **设计规则（长期）**：不允许任何跨凭据聚合。响应里不得出现 `total*` / `subtotal` / `overall` / `worst` / `sum` 之类的键；页面不得有 provider 级徽标或把多张卡包在一个框里的分组容器。唯一消费方是同仓 QuotaCard，已同版本更新。
- 回滚提示：v0.5.0 读不懂新的 list 凭据字段，只把版本号改回去会导致用量查询无凭据；回滚必须同时恢复旧版 values（scalar `commandcode_api_key` / `opencode_api_key`）并把插件版本一起降级。

---

## 开发与测试

```bash
# 单元测试 + 竞态 + 资源页静态检查（pagecheck.js）
make test

# 代码规范
go vet ./...

# 仅竞态
go test -race -v ./...
```

页面静态检查会校验：五个 Tab（含 OpenKodo）与 hash、所有 `getElementById` 的 id 在 HTML 中存在、无未声明标识符，并断言 v0.5.0 的聚合产物（如 `allBadgeCommandcode`、`all-provider-card`、`valTotalCredits`）已消失；Go 侧另有 `quota_page_test.go` 断言页面版本号与 `PluginVersion` 一致、必备 id 与空状态文案存在。

---

## 许可证

本项目基于 [MIT License](LICENSE) 开源。
