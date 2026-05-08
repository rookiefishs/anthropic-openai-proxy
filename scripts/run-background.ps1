[Console]::OutputEncoding = [System.Text.Encoding]::UTF8
$ErrorActionPreference = "Stop"
$Root = Split-Path -Parent (Split-Path -Parent $MyInvocation.MyCommand.Path)
Set-Location $Root

if (-not (Test-Path -LiteralPath ".\anthropic-openai-proxy.exe")) {
  go build -o anthropic-openai-proxy.exe .
}

$logsDir = Join-Path $Root "logs"
if (-not (Test-Path $logsDir)) { New-Item -ItemType Directory -Path $logsDir -Force | Out-Null }
$out = Join-Path $logsDir "proxy.out.log"
$err = Join-Path $logsDir "proxy.err.log"
if (Test-Path $out) { Remove-Item -LiteralPath $out -Force }
if (Test-Path $err) { Remove-Item -LiteralPath $err -Force }

$p = Start-Process -FilePath (Join-Path $Root "anthropic-openai-proxy.exe") `
  -WorkingDirectory $Root `
  -RedirectStandardOutput $out `
  -RedirectStandardError $err `
  -WindowStyle Hidden `
  -PassThru

$p.Id | Set-Content -LiteralPath (Join-Path $Root "proxy.pid") -Encoding ASCII
Start-Sleep -Seconds 2
Write-Host "Started Go OpenAI proxy: http://127.0.0.1:4000/v1"
Write-Host "Config page: http://127.0.0.1:4000/"
Write-Host "PID: $($p.Id)"
curl.exe -sS "http://127.0.0.1:4000/health"
