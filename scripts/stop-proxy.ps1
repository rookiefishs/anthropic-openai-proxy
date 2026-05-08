[Console]::OutputEncoding = [System.Text.Encoding]::UTF8
$Root = Split-Path -Parent (Split-Path -Parent $MyInvocation.MyCommand.Path)
$exe = Join-Path $Root "anthropic-openai-proxy.exe"
$procs = Get-CimInstance Win32_Process | Where-Object {
  $_.ExecutablePath -eq $exe -or $_.CommandLine -like "*$exe*"
}
if (-not $procs) {
  Write-Host "No Go proxy process found."
  exit 0
}
foreach ($proc in $procs) {
  try {
    Stop-Process -Id $proc.ProcessId -Force -ErrorAction Stop
    Write-Host "Stopped PID $($proc.ProcessId) $($proc.Name)"
  } catch {
    Write-Warning "Failed to stop PID $($proc.ProcessId): $($_.Exception.Message)"
  }
}
