$ErrorActionPreference = "SilentlyContinue"
$Root = Split-Path -Parent $PSScriptRoot
if (-not $Root) { $Root = (Resolve-Path "$PSScriptRoot\..").Path }
$RunDir = Join-Path $Root ".run"

function Stop-Port([int]$Port) {
    Get-NetTCPConnection -State Listen -LocalPort $Port -ErrorAction SilentlyContinue |
        Select-Object -ExpandProperty OwningProcess -Unique |
        ForEach-Object {
            Write-Host "结束端口 $Port 进程 $_"
            Stop-Process -Id $_ -Force -ErrorAction SilentlyContinue
        }
}

foreach ($name in @("server.pid", "client.pid")) {
    $pidFile = Join-Path $RunDir $name
    if (Test-Path $pidFile) {
        $procId = (Get-Content $pidFile | Select-Object -First 1).Trim()
        if ($procId) {
            Write-Host "结束 PID $procId ($name)"
            Stop-Process -Id ([int]$procId) -Force -ErrorAction SilentlyContinue
        }
        Remove-Item $pidFile -Force
    }
}

Stop-Port 18080
Stop-Port 5173
Write-Host "已停止 NovelEditor 前后端。"
