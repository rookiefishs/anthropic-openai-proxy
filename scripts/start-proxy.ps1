[Console]::OutputEncoding = [System.Text.Encoding]::UTF8
$ErrorActionPreference = "Stop"
$Root = Split-Path -Parent (Split-Path -Parent $MyInvocation.MyCommand.Path)
Set-Location $Root

if (-not (Test-Path -LiteralPath ".\anthropic-openai-proxy.exe")) {
  go build -o anthropic-openai-proxy.exe .
}

& ".\anthropic-openai-proxy.exe"
