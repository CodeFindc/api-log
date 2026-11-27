# `api-log` 与 `new-api` 接口调用使用文档

本文档涵盖两部分内容：
1. **`api-log` 管理与只读 HTTP API 全量参考**（严格对齐 `internal/api/` 源码实现）。
2. **`new-api` 日志查询相关 HTTP API 参考**，以及当 `api-log` 部署在 `new-api` 前面时，如何联动两边接口实现单轮对账与多轮会话回溯。

---

## 目录

- [1. `api-log` 基础约定与鉴权](#1-api-log-基础约定与鉴权)
- [2. `api-log` 查询、回放与导出接口](#2-api-log-查询回放与导出接口)
  - [2.1 `GET /` 服务根信息](#21-get--服务根信息)
  - [2.2 `GET /healthz` 健康检查与运行指标](#22-get-healthz-健康检查与运行指标)
  - [2.3 `GET /api/traces` 查询 Trace 列表（分页）](#23-get-apitraces-查询-trace-列表分页)
  - [2.4 `GET /api/traces/{id}` 获取单条 Trace 详情](#24-get-apitracesid-获取单条-trace-详情)
  - [2.5 `GET /api/traces/{id}/replay` 流式 SSE 回放](#25-get-apitracesidreplay-流式-sse-回放)
  - [2.6 `GET /api/sessions` 查询会话聚合列表](#26-get-apisessions-查询会话聚合列表)
  - [2.7 `GET /api/export` 流式导出 ZIP](#27-get-apiexport-流式导出-zip)
  - [2.8 `GET /api/media/{trace_id}/{idx}` 读取媒体附件](#28-get-apimediatrace_ididx-读取媒体附件)
- [3. `api-log` 运行时配置与插件管理接口](#3-api-log-运行时配置与插件管理接口)
  - [3.1 `GET / PUT /api/config/media` 媒体提取开关](#31-get--put-apiconfigmedia-媒体提取开关)
  - [3.2 `GET / PUT /api/config/retention` 存储保留策略](#32-get--put-apiconfigretention-存储保留策略)
  - [3.3 `GET /api/plugins/types` 查询内置插件类型](#33-get-apipluginstypes-查询内置插件类型)
  - [3.4 `GET / PUT / DELETE /api/config/plugins` 插件全量配置](#34-get--put--delete-apiconfigplugins-插件全量配置)
  - [3.5 `PUT /api/config/plugins/{id}` 单插件实例热更新](#35-put-apiconfigpluginsid-单插件实例热更新)
- [4. `new-api` 日志查询接口文档](#4-new-api-日志查询接口文档)
  - [4.1 鉴权与通用约定](#41-鉴权与通用约定)
  - [4.2 `GET /api/log/` 管理员查询全站日志](#42-get-apilog-管理员查询全站日志)
  - [4.3 `GET /api/log/self` 用户查询个人日志](#43-get-apilogself-用户查询个人日志)
  - [4.4 `GET /api/log/stat` 与 `GET /api/log/self/stat` 日志汇总统计](#44-get-apilogstat-与-get-apilogselfstat-日志汇总统计)
  - [4.5 `GET /api/log/search` 与 `GET /api/log/self/search` 关键词搜索](#45-get-apilogsearch-与-get-apilogselfsearch-关键词搜索)
  - [4.6 `GET /api/log/token` 按 API Key 查询日志](#46-get-apilogtoken-按-api-key-查询日志)
  - [4.7 `new-api` 日志条目核心字段说明](#47-new-api-日志条目核心字段说明)
- [5. 实战：`new-api` 日志关联 `api-log` 会话联动示例](#5-实战new-api-日志关联-api-log-会话联动示例)

---

## 1. `api-log` 基础约定与鉴权

### 监听地址
* **代理端口**（默认 `:7861`）：透明转发 LLM 请求（如 `/v1/chat/completions`、`/v1/messages`、`/v1/responses`）到上游 `new-api`。
* **API 端口**（默认 `:7862`）：提供本文档所述的所有只读查询与管理接口，与代理端口分离以隔离慢查询影响。

### 鉴权方式
所有 `/api/*` 接口均需携带管理员 Bearer Token（首次启动时自动生成并保存在 `<data_dir>/admin_token`）：

```http
Authorization: Bearer <admin_token>
```

* 免鉴权接口：`GET /`、`GET /healthz`、内置离线 Swagger 文档 `GET /docs/`（及 `/docs/openapi.json`，通过 `APILOG_API_SWAGGER_ENABLED=true|false` 开关，默认开启）以及可选托管前端 `GET /viewer/`（前端静态资源免鉴权，但其内部调用 `/api/*` 仍需 Bearer Token）。
* 鉴权失败返回 `401 Unauthorized`：
  ```json
  {"error": "unauthorized"}
  ```

### 通用响应头与错误格式
* JSON 接口默认返回 `Content-Type: application/json` 与 `Cache-Control: no-store`。
* 错误响应统一结构：
  ```json
  {
    "error": "<error_code>",
    "param": "<optional_param_name>",
    "detail": "<optional_detail_message>"
  }
  ```
* 常见 HTTP 状态码：`400`（参数或请求体非法）、`401`（未鉴权）、`404`（资源不存在）、`413`（导出超限）、`500`（服务端或重载错误）、`503`（可选组件未启用，如 `storage_disabled`）。

---

## 2. `api-log` 查询、回放与导出接口

### 2.1 `GET /` 服务根信息
* **鉴权**：不需要
* **说明**：轻量级存活探针，返回后端 API 根路径及配套 Viewer 项目地址。
* **响应示例（200 OK）**：
  ```json
  {
    "viewer": "https://github.com/2nd1st/api-log-viewer",
    "api": "/api",
    "healthz": "/healthz",
    "docs": "see ARCHITECTURE.md in this repo"
  }
  ```

---

### 2.2 `GET /healthz` 健康检查与运行指标
* **鉴权**：不需要
* **说明**：返回进程版本、运行时长、采集/写入/丢弃计数器、耗时直方图，以及可选的 `viewer` 与 `storage` 状态（不访问磁盘或 SQLite）。
* **调用示例**：
  ```bash
  curl -s http://localhost:7862/healthz | jq .
  ```
* **响应示例（200 OK）**：
  ```json
  {
    "status": "ok",
    "ts": "2026-11-26T03:00:00.123456Z",
    "version": "0.1.3",
    "uptime_seconds": 3600,
    "counters": {
      "drop_writer_full": 0,
      "drop_jsonl_fail": 0,
      "drop_sqlite_fail": 0,
      "truncated_req_total": 0,
      "truncated_resp_total": 0,
      "writer_chan_high_water": 12,
      "appended": 1520,
      "indexed": 1520,
      "appended_2xx": 1500,
      "appended_4xx": 18,
      "appended_5xx": 2,
      "upstream_dial_err": 0,
      "slow_traces": 3,
      "total_bytes": 48234496,
      "total_media_files": 14,
      "total_prompt_tokens": 1250000,
      "total_completion_tokens": 320000,
      "total_cached_tokens": 600000,
      "total_cache_creation_tokens": 80000,
      "total_reasoning_tokens": 45000,
      "evicted_traces": 0,
      "evicted_bytes": 0,
      "traces_dropped_capture_filter": 240,
      "timings": {
        "drain_ms":  { "count": 1520, "buckets": {} },
        "parse_ms":  { "count": 1520, "buckets": {} },
        "sqlite_ms": { "count": 1520, "buckets": {} }
      }
    },
    "storage": {
      "data_dir_bytes": 52428800,
      "max_bytes": 5368709120,
      "max_age_days": 30,
      "usage_pct": 1,
      "state": "ok",
      "engine_running": true,
      "eviction_cap_hit": false
    }
  }
  ```

---

### 2.3 `GET /api/traces` 查询 Trace 列表（分页）
* **鉴权**：需要 Bearer Token
* **排序**：固定按 `(ts_start DESC, id DESC)` 倒序返回，使用 Keyset 游标分页。

#### Query 参数

| 参数 | 类型 | 必填 | 说明 |
| :--- | :--- | :--- | :--- |
| `since` | string (RFC3339) | 否 | 起始时间（含），匹配 `ts_start >= since`，如 `2026-11-26T00:00:00Z` |
| `until` | string (RFC3339) | 否 | 结束时间（不含），匹配 `ts_start < until` |
| `status` | string | 否 | HTTP 状态码精确匹配（如 `200`、`429`）或区间通配 `2xx` / `4xx` / `5xx`（大小写不敏感） |
| `model` | string | 否 | 模型名称精确匹配（如 `claude-sonnet-4-5`、`gpt-4o-mini`） |
| `path` | string | 否 | 请求路径匹配；末尾带 `*` 时为前缀匹配（如 `/v1/*`），否则精确匹配（如 `/v1/chat/completions`） |
| `key_hash` | string | 否 | API Key 哈希前缀，**必须为 8 位或 16 位十六进制字符**；计算规则为 `sha256(Authorization 或 x-api-key 原值)[:16]` |
| `session_root_id` | string | 否 | 会话根 Trace ID 精确匹配，用于拉取同一多轮会话的全部轮次 |
| `project` | string | 否 | 从系统提示词提取的项目名精确匹配（对应 `client_project` 列） |
| `upstream_request_id` | string | 否 | 上游请求 ID 精确匹配（带 SQLite 索引），自动提取自响应头 `X-Oneapi-Request-Id` → `X-Request-Id` → `Request-Id`，可直接传入 `new-api` 日志的 `request_id` 反查 |
| `client` | string | 否 | 客户端 IP 筛选（带 SQLite 索引）：传纯 IP（如 `192.168.110.50`）自动同时匹配纯 IP 与 `IP:port`；末尾带 `*` 时为网段前缀匹配（如 `192.168.110.*`） |
| `limit` | int | 否 | 每页条数，默认 `100`，合法范围 `1..500` |
| `cursor` | string | 否 | 上一页返回的 `next_cursor`（URL-safe Base64 编码的 `<ts_start_ms>:<id>`） |

#### 调用示例
```bash
curl -s -H "Authorization: Bearer $ADMIN_TOKEN" \
  "http://localhost:7862/api/traces?since=2026-11-26T00:00:00Z&model=gpt-4o&status=2xx&limit=20" | jq .
```

#### 响应示例（200 OK）
```json
{
  "traces": [
    {
      "id": "01JDM8Z2K9X1ABCD1234567890",
      "ts_start": "2026-11-26T02:10:05.123Z",
      "ts_end": "2026-11-26T02:10:08.456Z",
      "client": "172.18.0.5:54321",
      "method": "POST",
      "path": "/v1/chat/completions",
      "upstream": "http://new-api:3000",
      "status": 200,
      "model": "gpt-4o",
      "stream": true,
      "prompt_tokens": 1200,
      "completion_tokens": 350,
      "total_tokens": 1550,
      "cached_tokens": 800,
      "cache_creation_tokens": null,
      "reasoning_tokens": null,
      "finish_reason": "stop",
      "client_kind": "claude-cli",
      "client_version": "1.0.12",
      "client_project": "my-repo",
      "upstream_request_id": "20261126101005123456789",
      "key_hash": "a1b2c3d4e5f60718",
      "parent_id": "01JDM8Y0A1B2C3D4E5F6G7H8J9",
      "session_root_id": "01JDM8X0000000000000000001",
      "disconnected": false,
      "truncated_req": false,
      "truncated_resp": false,
      "media_count": 0,
      "jsonl_path": "data/2026-11-26/a1b2c3d4.jsonl",
      "jsonl_offset": 1048576
    }
  ],
  "next_cursor": "MTc5NTY4NzgwNTEyMzowMUpETThaMks5WDFBQkNEMTIzNDU2Nzg5MA"
}
```
> 若无下一页，`next_cursor` 为 `null`。

---

### 2.4 `GET /api/traces/{id}` 获取单条 Trace 详情
* **鉴权**：需要 Bearer Token
* **路径参数**：`id` — Trace ULID。
* **说明**：从 SQLite 读取元数据行 `row`，并按 `jsonl_offset` 从 `.jsonl`（或已轮转的 `.jsonl.gz`）读取完整请求/响应体 `trace`（包含 `req.headers`、`req.body`、`resp.headers`、`resp.body` 或流式 `resp.events`）。
* **调用示例**：
  ```bash
  curl -s -H "Authorization: Bearer $ADMIN_TOKEN" \
    "http://localhost:7862/api/traces/01JDM8Z2K9X1ABCD1234567890" | jq .
  ```
* **响应结构（200 OK）**：
  ```json
  {
    "row": { /* 与 /api/traces 中单条元素结构相同 */ },
    "trace": {
      "id": "01JDM8Z2K9X1ABCD1234567890",
      "ts_start": "2026-11-26T02:10:05.123Z",
      "ts_end": "2026-11-26T02:10:08.456Z",
      "client": "172.18.0.5:54321",
      "method": "POST",
      "path": "/v1/chat/completions",
      "upstream": "http://new-api:3000",
      "status": 200,
      "req": {
        "headers": { "Content-Type": "application/json", "Authorization": "Bearer sk-..." },
        "body": { "model": "gpt-4o", "messages": [/* ... */], "stream": true }
      },
      "resp": {
        "headers": {
          "Content-Type": "text/event-stream",
          "X-Oneapi-Request-Id": "20261126101005123456789"
        },
        "events": [
          { "event": "", "data": { /* ... */ }, "t_delta_ms": 215 }
        ],
        "stream_done": true
      },
      "disconnected": false,
      "truncated_req": false,
      "truncated_resp": false
    }
  }
  ```
* **错误码**：`404 not_found`、`500 jsonl_read_failed`。

---

### 2.5 `GET /api/traces/{id}/replay` 流式 SSE 回放
* **鉴权**：需要 Bearer Token
* **说明**：对流式响应（`resp.events` 非空）按录制时的 `t_delta_ms` 节奏重放 `text/event-stream`。

#### Query 参数

| 参数 | 类型 | 必填 | 说明 |
| :--- | :--- | :--- | :--- |
| `speed` | float | 否 | 播放倍速，默认 `1.0`，合法范围 `(0, 100]`。`speed=2` 表示 2 倍速（间隔减半）；`speed=0.5` 表示半速 |
| `nodelay` | string | 否 | 传 `1` 或 `true` 时跳过全部等待，立即连续吐出所有事件 |

#### 调用示例
```bash
curl -N -H "Authorization: Bearer $ADMIN_TOKEN" \
  "http://localhost:7862/api/traces/01JDM8Z2K9X1ABCD1234567890/replay?speed=2"
```
* **错误码**：非流式请求返回 `400 {"error":"not_streaming"}`；参数非法返回 `400 {"error":"invalid_param","param":"speed"}`；不存在返回 `404`。

---

### 2.6 `GET /api/sessions` 查询会话聚合列表
* **鉴权**：需要 Bearer Token
* **说明**：按 `session_root_id` 聚合统计，按最近活跃时间 `last_ts DESC` 排序。

#### Query 参数

| 参数 | 类型 | 必填 | 说明 |
| :--- | :--- | :--- | :--- |
| `limit` | int | 否 | 返回会话数，默认 `100`（服务端上限 `500`，必须 `> 0`） |
| `since` | string (RFC3339) | 否 | 过滤最近活跃时间 `MAX(ts_start) >= since` |

#### 调用示例
```bash
curl -s -H "Authorization: Bearer $ADMIN_TOKEN" \
  "http://localhost:7862/api/sessions?since=2026-11-26T00:00:00Z&limit=50" | jq .
```

#### 响应示例（200 OK）
```json
{
  "sessions": [
    {
      "session_root_id": "01JDM8X0000000000000000001",
      "n_turns": 12,
      "first_ts": "2026-11-26T02:00:01.000Z",
      "last_ts": "2026-11-26T02:10:05.123Z",
      "last_path": "/v1/chat/completions",
      "last_status": 200,
      "last_model": "gpt-4o",
      "distinct_key_count": 1,
      "ok_count": 11,
      "err_count": 1
    }
  ]
}
```

---

### 2.7 `GET /api/export` 流式导出 ZIP
* **鉴权**：需要 Bearer Token
* **说明**：流式打包匹配条件的 JSONL 原始行及分析辅助文档（`agent/CLAUDE.md`、`agent/jq-cheatsheet.md`、`README.md`），返回 `Content-Type: application/zip`。
* **Query 参数**：
  * 支持过滤参数与 `/api/traces` 相同：`since`、`until`、`status`、`model`、`path`、`key_hash`、`session_root_id`、`project`、`upstream_request_id`、`client`（不支持 `limit` 与 `cursor`）。
  * `all=1`：绕过默认 **50,000 行**上限。
  * `bytes_all=1`：绕过默认 **2 GiB** 源 JSONL 总字节数上限（与 `all=1` 相互独立）。
* **调用示例**：
  ```bash
  curl -H "Authorization: Bearer $ADMIN_TOKEN" \
    "http://localhost:7862/api/export?session_root_id=01JDM8X0000000000000000001" \
    -o session-export.zip
  ```
* **超限响应（413 Payload Too Large）**：
  * 超行数上限：`{"error":"export_too_large","matched":">50000","cap":"50000","hint":"narrow filters or pass ?all=1"}`
  * 超字节上限：`{"error":"export_too_large","limit":"bytes","matched_bytes":"...","cap_bytes":"2147483648","hint":"..."}`

---

### 2.8 `GET /api/media/{trace_id}/{idx}` 读取媒体附件
* **鉴权**：需要 Bearer Token
* **路径参数**：
  * `trace_id`：Trace ULID
  * `idx`：非负整数索引（从 `0` 开始），对应提取出的第 `idx` 个媒体文件
* **响应**：按文件扩展名自动设置 `Content-Type`、`Content-Length` 及 `Cache-Control: private, no-store`，流式输出原始二进制文件。
* **调用示例**：
  ```bash
  curl -H "Authorization: Bearer $ADMIN_TOKEN" \
    "http://localhost:7862/api/media/01JDM8Z2K9X1ABCD1234567890/0" -o attachment.png
  ```

---

## 3. `api-log` 运行时配置与插件管理接口

所有运行时配置修改均会持久化到 `<data_dir>/runtime_overrides.json` 并立即生效，重启后保留。

### 3.1 `GET / PUT /api/config/media` 媒体提取开关
* **鉴权**：需要 Bearer Token
* **`GET /api/config/media` 响应**：
  ```json
  { "save_attachments": true, "source": "yaml" }
  ```
* **`PUT /api/config/media` 请求体**（严格校验，不允许未知字段）：
  ```json
  { "save_attachments": false }
  ```
* **调用示例**：
  ```bash
  curl -X PUT -H "Authorization: Bearer $ADMIN_TOKEN" -H "Content-Type: application/json" \
    -d '{"save_attachments":false}' http://localhost:7862/api/config/media
  ```

---

### 3.2 `GET / PUT /api/config/retention` 存储保留策略
* **鉴权**：需要 Bearer Token
* **`GET /api/config/retention` 响应**：
  ```json
  {
    "max_bytes": 5368709120,
    "max_age_days": 30,
    "warn_at_percent": 80,
    "source": "yaml"
  }
  ```
* **`PUT /api/config/retention` 请求体**：
  * `max_bytes`（int64，可选）：容量上限（字节），`0` 表示关闭按容量淘汰
  * `max_age_days`（int，可选）：保留天数，`0` 表示关闭按天数淘汰（两者均设为 `0` 即关闭自动清理）
  * `warn_at_percent`（int，可选）：告警百分比阈值（如 `80`）
  ```bash
  curl -X PUT -H "Authorization: Bearer $ADMIN_TOKEN" -H "Content-Type: application/json" \
    -d '{"max_bytes":10737418240,"max_age_days":14,"warn_at_percent":85}' \
    http://localhost:7862/api/config/retention
  ```

---

### 3.3 `GET /api/plugins/types` 查询内置插件类型
* **鉴权**：需要 Bearer Token
* **说明**：返回所有已注册的 v2 Hook 插件类型及其配置表单 Schema。
* **响应示例（200 OK）**：
  ```json
  {
    "types": [
      {
        "type": "text_replace",
        "description": "...",
        "config_schema": {
          "fields": [
            { "name": "pattern", "label": "Pattern", "type": "string", "required": true }
          ]
        }
      }
    ]
  }
  ```

---

### 3.4 `GET / PUT / DELETE /api/config/plugins` 插件全量配置
* **鉴权**：需要 Bearer Token（请求体上限 `64 KB`）
* **`GET /api/config/plugins`**：返回当前生效的 v2 插件实例列表与来源（`yaml` 或 `override`）。
* **`PUT /api/config/plugins`**：全量替换运行时插件覆盖列表并原子热重载（若重载失败自动回滚文件并返回 `500 reload_failed`）。传 `{"instances":[]}` 表示显式禁用所有插件。
  ```bash
  curl -X PUT -H "Authorization: Bearer $ADMIN_TOKEN" -H "Content-Type: application/json" \
    -d '{
      "instances": [
        {
          "type": "text_append",
          "id": "append-1",
          "enabled": true,
          "config": { "text": "..." }
        }
      ]
    }' http://localhost:7862/api/config/plugins
  ```
* **`DELETE /api/config/plugins`**：幂等清除运行时覆盖，回退到 YAML 默认配置，返回 `{"ok":true,"source":"yaml"}`。

---

### 3.5 `PUT /api/config/plugins/{id}` 单插件实例热更新
* **鉴权**：需要 Bearer Token
* **说明**：局部修改已存在的单个插件实例（缺失字段保持原值）；需先通过 `PUT /api/config/plugins` 初始化覆盖列表，否则返回 `404`。
* **请求体字段**（均可选）：`type`（string）、`enabled`（bool）、`config`（object）。
* **调用示例**（仅禁用某实例而不改其配置）：
  ```bash
  curl -X PUT -H "Authorization: Bearer $ADMIN_TOKEN" -H "Content-Type: application/json" \
    -d '{"enabled":false}' http://localhost:7862/api/config/plugins/append-1
  ```

---

## 4. `new-api` 日志查询接口文档

> 本节基于 `QuantumNous/new-api` 开源实现的标准路由与参数整理。不同小版本可能在个别可选筛选参数（如 `request_id`、`group`）或分页参数名（`p` / `page`）上略有差异，建议结合实际部署版本验证。

### 4.1 鉴权与通用约定

调用 `new-api` 管理/用户后台接口（非 `/v1/*` 模型转发接口）通常需要携带**系统访问令牌（System Access Token）**及用户 ID 头：

```http
Authorization: Bearer <system_access_token>
New-Api-User: <user_id>
```

* `system_access_token`：在 `new-api` 控制台「个人设置 → 安全设置 / 系统访问令牌」中生成（**注意**：不是用于调用大模型的 `sk-` API Key）。
* `New-Api-User`：对应操作账号的整数 `user_id`（管理员通常为 `1`）。
* 通用响应封装：
  ```json
  {
    "success": true,
    "message": "",
    "data": { /* 列表/分页对象或统计对象 */ }
  }
  ```

---

### 4.2 `GET /api/log/` 管理员查询全站日志
* **权限**：管理员（Admin / Root）
* **Query 参数**：

| 参数 | 类型 | 必填 | 说明 |
| :--- | :--- | :--- | :--- |
| `p` | int | 否 | 页码（从 `1` 或 `0` 开始，视版本而定，常用从 `1` 开始） |
| `page_size` | int | 否 | 每页条数（常见默认 `20`） |
| `type` | int | 否 | 日志类型：`0` 全部、`1` 充值、`2` 消费、`3` 管理、`4` 系统、`5` 错误（以实际版本枚举为准，消费日志通常为 `2`） |
| `start_timestamp` | int64 | 否 | 起始 Unix 时间戳（秒），匹配 `created_at >= start_timestamp` |
| `end_timestamp` | int64 | 否 | 结束 Unix 时间戳（秒），匹配 `created_at <= end_timestamp` |
| `model_name` | string | 否 | 按模型名称筛选（如 `gpt-4o`） |
| `username` | string | 否 | 按用户名筛选 |
| `token_name` | string | 否 | 按令牌名称筛选 |
| `channel` | int | 否 | 按渠道 ID 筛选 |
| `group` | string | 否 | 按用户分组筛选 |
| `request_id` | string | 否 | 按单次请求 ID 精确筛选（支持此参数的版本可直接反查） |

* **调用示例**：
  ```bash
  curl -s "http://new-api:3000/api/log/?p=1&page_size=20&type=2&start_timestamp=1795651200&model_name=gpt-4o" \
    -H "Authorization: Bearer $NEWAPI_ACCESS_TOKEN" \
    -H "New-Api-User: 1" | jq .
  ```

---

### 4.3 `GET /api/log/self` 用户查询个人日志
* **权限**：普通登录用户（仅返回当前 `New-Api-User` 自身记录）
* **Query 参数**：支持 `p`、`page_size`、`type`、`start_timestamp`、`end_timestamp`、`model_name`、`token_name`、`group`（不含 `username`、`channel`）。
* **调用示例**：
  ```bash
  curl -s "http://new-api:3000/api/log/self?p=1&page_size=20&type=2&model_name=gpt-4o" \
    -H "Authorization: Bearer $USER_ACCESS_TOKEN" \
    -H "New-Api-User: 42" | jq .
  ```

---

### 4.4 `GET /api/log/stat` 与 `GET /api/log/self/stat` 日志汇总统计
* **权限**：`/api/log/stat` 为管理员全站统计；`/api/log/self/stat` 为当前用户个人统计。
* **Query 参数**：与对应列表接口一致（`type`、`start_timestamp`、`end_timestamp`、`model_name`、`username`、`token_name`、`channel`、`group`）。
* **调用示例**：
  ```bash
  curl -s "http://new-api:3000/api/log/self/stat?type=2&start_timestamp=1795651200&end_timestamp=1795737600" \
    -H "Authorization: Bearer $USER_ACCESS_TOKEN" \
    -H "New-Api-User: 42" | jq .
  ```
* **典型响应**：
  ```json
  {
    "success": true,
    "message": "",
    "data": {
      "quota": 152400,
      "rpm": 12,
      "tpm": 18500
    }
  }
  ```

---

### 4.5 `GET /api/log/search` 与 `GET /api/log/self/search` 关键词搜索
* **权限**：`/api/log/search` 为管理员；`/api/log/self/search` 为当前用户。
* **Query 参数**：`keyword`（搜索关键词，如 `request_id`、模型名、令牌名或错误片段）+ 可选分页参数。
* **调用示例**：
  ```bash
  curl -s "http://new-api:3000/api/log/search?keyword=20261126101005123456789" \
    -H "Authorization: Bearer $NEWAPI_ACCESS_TOKEN" \
    -H "New-Api-User: 1" | jq .
  ```

---

### 4.6 `GET /api/log/token` 按 API Key 查询日志
* **说明**：允许持某个 `sk-...` API Key 的调用方直接查询该 Key 对应的消费日志（需在 `new-api` 系统中开启令牌日志查询功能）。
* **Query 参数**：`key=sk-xxxxxxxx`（或视版本放于 `Authorization: Bearer sk-xxxxxxxx`）。
* **调用示例**：
  ```bash
  curl -s "http://new-api:3000/api/log/token?key=sk-xxxxxxxx" | jq .
  ```

---

### 4.7 `new-api` 日志条目核心字段说明

| 字段 | 类型 | 说明 |
| :--- | :--- | :--- |
| `id` | int | 日志自增主键 |
| `created_at` | int64 | 日志写入的 Unix 时间戳（**秒**，通常为请求**结束**时间） |
| `type` | int | 日志类型（如 `2` = 消费） |
| `content` | string | 日志详情文本（含费率说明或报错信息） |
| `username` | string | 用户名 |
| `token_id` | int | 令牌 ID |
| `token_name` | string | 令牌名称 |
| `model_name` | string | 调用的模型名 |
| `quota` | int | 消耗配额 |
| `prompt_tokens` | int | 输入 Token 数 |
| `completion_tokens` | int | 输出 Token 数 |
| `use_time` | int | 请求总耗时（秒） |
| `is_stream` | bool | 是否为流式请求 |
| `channel` | int | 命中的上游渠道 ID |
| `group` | string | 使用的分组 |
| `request_id` | string | **`new-api` 为本次请求生成的唯一 ID，与响应头 `X-Oneapi-Request-Id` 完全一致** |
| `other` | string (JSON) | 扩展信息 JSON 字符串（如首字时间 `frt`、缓存 Token、计费倍率、`upstream_request_id` 等） |

---

## 5. 实战：`new-api` 日志关联 `api-log` 会话联动示例

当部署架构为 `Client → api-log (:7861) → new-api (:3000) → Provider` 时，`new-api` 日志是**单轮粒度**（`request_id`），而 `api-log` 通过消息前缀哈希将多轮请求串联为同一个 **`session_root_id`**。

### 方式一：通过 `upstream_request_id` O(1) 精确反查（推荐，纯 HTTP API）

`api-log` 在写盘时会自动从响应头按优先级提取 `X-Oneapi-Request-Id` → `X-Request-Id` → `Request-Id` 写入 SQLite 索引列 `upstream_request_id`。拿到 `new-api` 日志的 `request_id` 后，直接两次 HTTP 调用即可拉取完整会话：

```bash
#!/usr/bin/env bash
set -euo pipefail

NEWAPI_URL="http://new-api:3000"
NEWAPI_TOKEN="<system_access_token>"
NEWAPI_USER="1"

APILOG_API="http://localhost:7862"
APILOG_TOKEN="<admin_token>"

# 1. 从 new-api 拉取目标日志（以最新 1 条消费日志为例）
REQ_ID=$(curl -s "$NEWAPI_URL/api/log/?p=1&page_size=1&type=2" \
  -H "Authorization: Bearer $NEWAPI_TOKEN" \
  -H "New-Api-User: $NEWAPI_USER" | jq -r '(.data.items[0] // .data[0]).request_id')

echo "new-api request_id=$REQ_ID"

# 2. 通过 upstream_request_id O(1) 精确反查 trace 与 session_root_id
SESSION_ROOT=$(curl -s -H "Authorization: Bearer $APILOG_TOKEN" \
  "$APILOG_API/api/traces?upstream_request_id=$REQ_ID" | jq -r '.traces[0].session_root_id')

echo "session_root_id=$SESSION_ROOT"

# 3. 拉取整个多轮会话的所有 Trace 列表
curl -s -H "Authorization: Bearer $APILOG_TOKEN" \
  "$APILOG_API/api/traces?session_root_id=$SESSION_ROOT&limit=500" \
  | jq '.traces[] | {id, ts_start, model, status, upstream_request_id, prompt_tokens, completion_tokens}'
```

### 方式二：历史旧数据兜底（升级前已落盘、SQLite 中 `upstream_request_id` 为 `null` 的记录）

对于升级前已经落盘的历史数据，可通过 JSONL 检索 `X-Oneapi-Request-Id` 定位 `trace.id`：

```bash
UTC_DATE=$(date -u -d "@$CREATED_AT" +"%Y-%m-%d")
TRACE_ID=$(rg -z --no-filename "\"X-Oneapi-Request-Id\":\"$REQ_ID\"" "$APILOG_DATA/$UTC_DATE/" \
  | head -n 1 | jq -r '.id')
SESSION_ROOT=$(curl -s -H "Authorization: Bearer $APILOG_TOKEN" \
  "$APILOG_API/api/traces/$TRACE_ID" | jq -r '.row.session_root_id')
```

### 方式三：无响应头 / 无法访问磁盘时的纯 API 时间窗兜底

如果调用方只有 `api-log` 的 `:7862` HTTP API 权限，可通过时间窗 + 模型名 +（可选）`key_hash` 先筛选候选 Trace，再核对 `resp.headers["X-Oneapi-Request-Id"]`：

```bash
# 假设已知 new-api 日志的 created_at、use_time、model_name、request_id
# api-log 的 ts_start ≈ created_at - use_time，取前后各 5 秒窗口
START_SEC=$((CREATED_AT - USE_TIME - 5))
END_SEC=$((CREATED_AT - USE_TIME + 5))
SINCE=$(date -u -d "@$START_SEC" +"%Y-%m-%dT%H:%M:%SZ")
UNTIL=$(date -u -d "@$END_SEC" +"%Y-%m-%dT%H:%M:%SZ")

# 1. 拉取时间窗内的候选 Trace ID（若已知明文 sk-...，可附加 &key_hash=<sha256[:16]>）
CANDIDATES=$(curl -s -H "Authorization: Bearer $APILOG_TOKEN" \
  "$APILOG_API/api/traces?since=$SINCE&until=$UNTIL&model=$MODEL_NAME&limit=50" \
  | jq -r '.traces[].id')

# 2. 逐个核对 resp.headers["X-Oneapi-Request-Id"]，命中后取出 session_root_id
for ID in $CANDIDATES; do
  DETAIL=$(curl -s -H "Authorization: Bearer $APILOG_TOKEN" "$APILOG_API/api/traces/$ID")
  GOT_REQ_ID=$(echo "$DETAIL" | jq -r '.trace.resp.headers["X-Oneapi-Request-Id"] // empty')
  if [ "$GOT_REQ_ID" = "$REQ_ID" ]; then
    SESSION_ROOT=$(echo "$DETAIL" | jq -r '.row.session_root_id')
    echo "MATCH! trace_id=$ID  session_root_id=$SESSION_ROOT"
    break
  fi
done
```

> **提示**：计算 `key_hash` 时需注意客户端传参格式差异：
> * OpenAI 协议（`Authorization: Bearer sk-xxx`）：`printf '%s' "Bearer sk-xxx" | sha256sum | cut -c1-16`
> * Anthropic 协议（`x-api-key: sk-xxx`）：`printf '%s' "sk-xxx" | sha256sum | cut -c1-16`
