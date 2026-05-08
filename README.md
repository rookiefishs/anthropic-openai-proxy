# Anthropic OpenAI Proxy

本项目是一个本地 Go 代理服务，用于把 OpenAI 兼容接口转换为 Anthropic Messages 接口。

主要用途：当上游只提供 Anthropic `/v1/messages` 形式接口时，让 OpenAI 兼容客户端可以通过本地 `/v1` 访问。

## 功能

- OpenAI 兼容接口：
  - `GET /v1/models`
  - `POST /v1/chat/completions`
  - `POST /v1/responses`
- 支持非流式和 SSE 流式输出。
- 支持工具调用：
  - OpenAI `tools` / `tool_choice` 转 Anthropic `tools` / `tool_choice`
  - Responses API `function_call` / `function_call_output` 转 Anthropic `tool_use` / `tool_result`
  - Anthropic `tool_use` 转 OpenAI `tool_calls` 或 Responses `function_call`
- 支持 `Authorization: Bearer ...` 和 `x-api-key: ...`。
- 本机模式可允许任意非空 API Key，方便兼容 Codex Desktop 等客户端。
- Web 配置页。
- 日志自动轮转：单文件 10MB，最多保留 10 个历史文件。

## 目录结构

```text
anthropic-openai-proxy/
├─ internal/
│  └─ proxy/
│     ├─ server.go            # 服务启动、日志中间件
│     ├─ config.go            # 配置加载、保存、校验
│     ├─ handlers.go          # HTTP handler
│     ├─ convert.go           # OpenAI/Responses/Anthropic 协议转换
│     ├─ stream.go            # SSE 流式转换
│     ├─ upstream.go          # Anthropic 上游调用
│     ├─ auth.go              # 鉴权和上游认证头处理
│     └─ logger.go            # 日志和轮转
├─ launchers/
│  └─ start-project.bat       # 双击启动：打开终端并拉起浏览器
├─ logs/                      # 运行日志目录
├─ scripts/
│  ├─ run-background.ps1      # 后台启动
│  ├─ start-proxy.ps1         # 前台启动
│  └─ stop-proxy.ps1          # 停止服务
├─ web/
│  └─ index.html              # Web 配置页
├─ main.go                    # 入口，嵌入 Web 页面并启动代理
├─ go.mod
├─ config.example.json        # 配置模板，可复制为 config.json
├─ config.json                # 本地真实配置，默认不提交
├─ CHANGELOG.md
└─ README.md
```

运行时会产生：

```text
anthropic-openai-proxy.exe
logs/proxy.log
logs/proxy.log.1 ... logs/proxy.log.10
logs/proxy.out.log
logs/proxy.err.log
proxy.pid
```

这些运行时文件默认不提交到 Git。

## 快速启动

### 双击启动

直接双击：

```text
launchers/start-project.bat
```

这个脚本会：
- 打开一个新的 PowerShell 终端
- 在后台启动代理服务
- 自动打开浏览器进入配置页

### 命令行启动

```powershell
cd E:\project\anthropic-openai-proxy
powershell -NoProfile -ExecutionPolicy Bypass -File .\scripts\run-background.ps1
```

打开配置页：

```text
http://127.0.0.1:4000/
```

健康检查：

```powershell
curl.exe http://127.0.0.1:4000/health
```

停止服务：

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File .\scripts\stop-proxy.ps1
```

## 客户端配置

OpenAI 兼容客户端填写：

```text
Base URL: http://127.0.0.1:4000/v1
API Key: 任意非空 key，或 config.json 中的 local_api_key
Model: gpt-5.5
```

如果服务只监听 `127.0.0.1` 且 `allow_any_local_key=true`，本地客户端发送任意非空 API Key 都可以通过本地代理鉴权。上游调用仍使用 `config.json` 中的 `upstream_key`。

## 配置文件

先复制模板：

```powershell
Copy-Item .\config.example.json .\config.json
```

再按需修改 `config.json`。

`config.example.json` 示例：

```json
{
  "listen_addr": "127.0.0.1:4000",
  "upstream_messages_url": "http://example.com/v1/messages",
  "upstream_key": "your-upstream-key",
  "local_api_key": "your-local-key",
  "default_model": "gpt-5.5",
  "default_max_tokens": 4096,
  "request_timeout_sec": 120,
  "allow_any_local_key": true
}
```

字段说明：

- `listen_addr`：监听地址。默认建议保持 `127.0.0.1:4000`。
- `upstream_messages_url`：上游 Anthropic Messages 地址，必须指向 `/v1/messages`。
- `upstream_key`：上游密钥。
- `local_api_key`：本地代理严格鉴权时使用的 key。
- `default_model`：请求未传 model 时使用的模型。
- `default_max_tokens`：默认最大输出 token。
- `request_timeout_sec`：上游请求超时时间。
- `allow_any_local_key`：仅本机监听时建议开启，用于兼容客户端自动发送 `sk-*` key 的情况。

## 日志

主日志文件：

```text
logs/proxy.log
```

轮转规则：

```text
logs/proxy.log       当前日志
logs/proxy.log.1     最近一次轮转
logs/proxy.log.2
...
logs/proxy.log.10    最旧保留日志
```

规则：

- 单个日志文件最大 10MB。
- 最多保留 10 个历史日志文件。
- 超过后自动删除最旧文件。

查看最近日志：

```powershell
Get-Content .\logs\proxy.log -Tail 100
```

常见日志字段：

- `request_start` / `request_end`：请求入口和结束。
- `auth_success` / `auth_failed`：本地鉴权结果。
- `upstream_request_start` / `upstream_response_success`：非流式上游调用。
- `upstream_stream_start` / `upstream_stream_connected`：流式上游调用。
- `responses_stream_done`：Responses 流式转换完成。

## 构建

```powershell
go build -o anthropic-openai-proxy.exe .
```

## 安全建议

- 默认只监听 `127.0.0.1`，不要直接暴露到公网。
- 如果要监听局域网或公网，请关闭 `allow_any_local_key`，并设置强 `local_api_key`。
- `config.json` 包含密钥，已加入 `.gitignore`，不要提交。
