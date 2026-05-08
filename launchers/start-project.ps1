[Console]::OutputEncoding = [System.Text.Encoding]::UTF8
$ErrorActionPreference = "Stop"
$Root = Split-Path -Parent (Split-Path -Parent $MyInvocation.MyCommand.Path)
$StartScript = Join-Path $Root "scripts\run-background.ps1"
$Url = "http://127.0.0.1:4000/"

Start-Process powershell.exe -ArgumentList @(
  '-NoExit',
  '-NoProfile',
  '-ExecutionPolicy', 'Bypass',
  '-File', $StartScript
) -WorkingDirectory $Root

Start-Sleep -Seconds 3
Start-Process $Url
