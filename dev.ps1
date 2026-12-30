<#
  Blood on the Clocktower Auto-DM — Windows Dev Script
  Usage: .\dev.ps1
#>

$ErrorActionPreference = "Stop"
$ROOT = $PSScriptRoot

Write-Host "========================================" -ForegroundColor Cyan
Write-Host "  BotC Auto-DM Dev Environment" -ForegroundColor Cyan
Write-Host "========================================" -ForegroundColor Cyan

# ---------- 1. Optional Docker dependencies ----------
Write-Host "`n[1/3] Starting Docker services..." -ForegroundColor Yellow
Push-Location "$ROOT\backend"
docker compose up -d
Pop-Location

# ---------- 2. Backend ----------
Write-Host "`n[2/3] Starting backend..." -ForegroundColor Yellow
$backendProc = Start-Process -FilePath "go" -ArgumentList "run ./cmd/server" -WorkingDirectory "$ROOT\backend" -PassThru -NoNewWindow

$backendReady = $false
for ($i = 0; $i -lt 20; $i++) {
    try {
        $resp = Invoke-WebRequest -Uri "http://localhost:8080/health" -UseBasicParsing -TimeoutSec 2 -ErrorAction SilentlyContinue
        if ($resp.StatusCode -eq 200) { $backendReady = $true; break }
    } catch {}
    Start-Sleep -Seconds 2
}
if ($backendReady) {
    Write-Host "  Backend healthy at http://localhost:8080" -ForegroundColor Green
} else {
    Write-Host "  WARNING: Backend health check timed out" -ForegroundColor Red
}

# ---------- 3. Frontend (Vue HMR) ----------
Write-Host "`n[3/3] Starting frontend with HMR..." -ForegroundColor Yellow
$env:NODE_OPTIONS = "--openssl-legacy-provider"
$env:VUE_APP_API_PORT = "8080"
$frontendProc = Start-Process -FilePath "npm.cmd" -ArgumentList "run serve" -WorkingDirectory "$ROOT\frontend" -PassThru -NoNewWindow

Write-Host "`n========================================" -ForegroundColor Cyan
Write-Host "  Frontend : http://localhost:18081" -ForegroundColor White
Write-Host "  Backend  : http://localhost:8080" -ForegroundColor White
Write-Host "  Grafana  : http://localhost:3100" -ForegroundColor White
Write-Host "  Press Ctrl+C to stop dev servers" -ForegroundColor Yellow
Write-Host "========================================" -ForegroundColor Cyan

try {
    Wait-Process -Id $backendProc.Id, $frontendProc.Id
} finally {
    Write-Host "`nShutting down spawned dev processes..." -ForegroundColor Yellow
    if ($backendProc -and -not $backendProc.HasExited) {
        Stop-Process -Id $backendProc.Id -Force -ErrorAction SilentlyContinue
    }
    if ($frontendProc -and -not $frontendProc.HasExited) {
        Stop-Process -Id $frontendProc.Id -Force -ErrorAction SilentlyContinue
    }
    Write-Host "Done." -ForegroundColor Green
}
