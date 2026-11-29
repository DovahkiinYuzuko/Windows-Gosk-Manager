param(
    [switch]$DebugMode,
    [string]$Lang = "",
    [switch]$Tidy
)

$ErrorActionPreference = "Stop"
Set-Location $PSScriptRoot

$exe = ".\gosk.exe"

if ($Tidy -or -not (Test-Path ".\go.sum")) {
    go mod tidy
    if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
}

go build -ldflags="-s -w" -trimpath -buildvcs=false -o $exe ./cmd/gosk
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }

$runArgs = @()
if ($DebugMode) { $runArgs += "--debug" }
if ($Lang -ne "") { $runArgs += "--lang"; $runArgs += $Lang }

& $exe @runArgs
