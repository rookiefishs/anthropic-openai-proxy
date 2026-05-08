@echo off
setlocal

set "ROOT=%~dp0.."
set "START_SCRIPT=%ROOT%\scripts\run-background.ps1"
set "URL=http://127.0.0.1:4000/"

start "Anthropic OpenAI Proxy" powershell.exe -NoExit -NoProfile -ExecutionPolicy Bypass -File "%START_SCRIPT%"

timeout /t 3 /nobreak >nul
start "" "%URL%"
