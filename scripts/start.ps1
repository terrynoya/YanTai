$ErrorActionPreference = "Stop"
$Root = Split-Path -Parent $PSScriptRoot
if (-not $Root) { $Root = (Resolve-Path "$PSScriptRoot\..").Path }
$RunDir = Join-Path $Root ".run"
New-Item -ItemType Directory -Force -Path $RunDir | Out-Null

function Test-Listen([int]$Port) {
    return [bool](Get-NetTCPConnection -State Listen -LocalPort $Port -ErrorAction SilentlyContinue)
}

function Stop-Port([int]$Port) {
    Get-NetTCPConnection -State Listen -LocalPort $Port -ErrorAction SilentlyContinue |
        Select-Object -ExpandProperty OwningProcess -Unique |
        ForEach-Object { Stop-Process -Id $_ -Force -ErrorAction SilentlyContinue }
}

if (Test-Listen 18080) {
    Write-Host "后端已在 18080 监听，跳过启动。"
} else {
    $env:GOPROXY = "https://goproxy.cn,direct"
    $env:GOSUMDB = "off"
    $server = Start-Process -FilePath "go" -ArgumentList @("run", "./cmd/server") `
        -WorkingDirectory (Join-Path $Root "server") `
        -RedirectStandardOutput (Join-Path $RunDir "server.log") `
        -RedirectStandardError (Join-Path $RunDir "server.err") `
        -WindowStyle Hidden -PassThru
    $server.Id | Set-Content (Join-Path $RunDir "server.pid")
    Write-Host "后端已启动 PID $($server.Id)"
}

if (Test-Listen 5173) {
    Write-Host "前端已在 5173 监听，跳过启动。"
} else {
    $npmCmd = Get-Command npm.cmd -ErrorAction SilentlyContinue
    $npm = "npm"
    if ($npmCmd) { $npm = $npmCmd.Source }
    $client = Start-Process -FilePath $npm -ArgumentList @("run", "dev") `
        -WorkingDirectory (Join-Path $Root "client") `
        -RedirectStandardOutput (Join-Path $RunDir "client.log") `
        -RedirectStandardError (Join-Path $RunDir "client.err") `
        -WindowStyle Hidden -PassThru
    $client.Id | Set-Content (Join-Path $RunDir "client.pid")
    Write-Host "前端已启动 PID $($client.Id)"
}

$okApi = $false
$okWeb = $false
for ($i = 0; $i -lt 30; $i++) {
    Start-Sleep -Milliseconds 400
    if (-not $okApi) { $okApi = Test-Listen 18080 }
    if (-not $okWeb) { $okWeb = Test-Listen 5173 }
    if ($okApi -and $okWeb) { break }
}

if ($okApi) { Write-Host "API  http://127.0.0.1:18080/healthz" } else { Write-Host "后端尚未就绪，看 .run/server.err" }
if ($okWeb) { Write-Host "页面 http://localhost:5173/" } else { Write-Host "前端尚未就绪，看 .run/client.err" }
