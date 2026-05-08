# Changelog

## 2026-05-08

### 项目整理

- 清理运行时产物（`.exe`、`.pid`、历史日志文件）。
- 删除开发期间的测试脚本 `test-*.ps1`。
- 补全 `.gitignore`：增加 Go vendor、`.dll`/`.so`/`.dylib`、编辑器临时文件等规则。
- 重构目录结构：Go 源码移入 `internal/proxy/` 包，脚本移入 `scripts/`，入口 `main.go` 仅做 embed 和启动。
- 更新 `README.md` 目录结构和启动命令说明。

### 功能

- 初始化 Go 版本 Anthropic Messages 到 OpenAI 兼容代理。
- 支持 `/v1/chat/completions` 与 `/v1/responses` 的非流式和 SSE 流式调用。
- 支持 OpenAI/Responses 工具定义转换到 Anthropic `tools`。
- 支持 Anthropic `tool_use` 转 OpenAI `tool_calls` / Responses `function_call`。
- 支持工具执行结果回传：`function_call_output` 转 Anthropic `tool_result`。
- 增加 Web 配置页、健康检查、模型列表接口。
- 增加本机任意非空 API Key 兼容模式，用于兼容 Codex Desktop 发送 `sk-*` key 的场景。
- 增加结构化请求日志、上游调用日志和 10MB 自动轮转，最多保留 10 个历史日志文件。
