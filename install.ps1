param(
    [string]$Repo = "",
    [string]$Version = "latest",
    [string]$InstallDir = "",
    [switch]$Local,
    [switch]$Uninstall
)

$ErrorActionPreference = "Stop"

# GitHub Releases 配布時のデフォルトリポジトリ（公開先に合わせて書き換えてください）
if ([string]::IsNullOrWhiteSpace($Repo)) {
    if ($env:GOSK_REPO) {
        $Repo = $env:GOSK_REPO
    } else {
        $Repo = "<OWNER>/Windows-Gosk-Manager"
    }
}

if ([string]::IsNullOrWhiteSpace($InstallDir)) {
    if ($env:GOSK_INSTALL_DIR) {
        $InstallDir = $env:GOSK_INSTALL_DIR
    } else {
        $InstallDir = Join-Path $env:USERPROFILE ".gosk"
    }
}

$exePath = Join-Path $InstallDir "gosk.exe"

function Normalize-PathEntry([string]$p) {
    return $p.Trim().TrimEnd('\')
}

function Add-UserPath([string]$dir) {
    $normDir = Normalize-PathEntry $dir
    $current = [Environment]::GetEnvironmentVariable("Path", "User")
    $entries = @()
    if (-not [string]::IsNullOrWhiteSpace($current)) {
        $entries = $current -split ';' | Where-Object { -not [string]::IsNullOrWhiteSpace($_) }
    }
    $exists = $false
    foreach ($e in $entries) {
        if ((Normalize-PathEntry $e).Equals($normDir, [System.StringComparison]::OrdinalIgnoreCase)) {
            $exists = $true
            break
        }
    }
    if (-not $exists) {
        $newPath = ($entries + $dir) -join ';'
        [Environment]::SetEnvironmentVariable("Path", $newPath, "User")
        Write-Host "Added to User PATH: $dir"
    }

    $sessionEntries = $env:Path -split ';' | Where-Object { -not [string]::IsNullOrWhiteSpace($_) }
    $inSession = $false
    foreach ($e in $sessionEntries) {
        if ((Normalize-PathEntry $e).Equals($normDir, [System.StringComparison]::OrdinalIgnoreCase)) {
            $inSession = $true
            break
        }
    }
    if (-not $inSession) {
        $env:Path = "$dir;$env:Path"
    }
}

function Remove-UserPath([string]$dir) {
    $normDir = Normalize-PathEntry $dir
    $current = [Environment]::GetEnvironmentVariable("Path", "User")
    if ([string]::IsNullOrWhiteSpace($current)) { return }
    $kept = $current -split ';' | Where-Object {
        (-not [string]::IsNullOrWhiteSpace($_)) -and
        (-not (Normalize-PathEntry $_).Equals($normDir, [System.StringComparison]::OrdinalIgnoreCase))
    }
    [Environment]::SetEnvironmentVariable("Path", ($kept -join ';'), "User")
    Write-Host "Removed from User PATH: $dir"
}

if ($Uninstall) {
    if (Test-Path $exePath) {
        Remove-Item -Force $exePath
        Write-Host "Removed: $exePath"
    }
    Remove-UserPath $InstallDir
    if ((Test-Path $InstallDir) -and -not (Get-ChildItem -Force $InstallDir)) {
        Remove-Item -Force $InstallDir
    }
    Write-Host "Uninstalled gosk."
    exit 0
}

New-Item -ItemType Directory -Force -Path $InstallDir | Out-Null

# リポジトリ内で直接実行された場合（または -Local 指定時）はローカルビルドで配置
$scriptDir = $PSScriptRoot
$hasLocalRepo = $scriptDir -and (Test-Path (Join-Path $scriptDir "go.mod")) -and (Test-Path (Join-Path $scriptDir "cmd\gosk"))

if ($Local -or $hasLocalRepo) {
    if (-not $hasLocalRepo) {
        throw "Local repository not found (go.mod / cmd\gosk missing)."
    }
    Push-Location $scriptDir
    try {
        Write-Host "Building gosk locally..."
        go build -ldflags="-s -w" -trimpath -buildvcs=false -o $exePath ./cmd/gosk
        if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
    } finally {
        Pop-Location
    }
} else {
    if ($Repo -like "*<OWNER>*") {
        throw "Please set -Repo '<owner>/Windows-Gosk-Manager' (or update the default Repo in install.ps1)."
    }

    $arch = switch ($env:PROCESSOR_ARCHITECTURE) {
        "ARM64" { "arm64" }
        default { "amd64" }
    }
    $assetName = "gosk_windows_${arch}.exe"
    if ($Version -eq "latest") {
        $baseUrl = "https://github.com/$Repo/releases/latest/download"
    } else {
        $baseUrl = "https://github.com/$Repo/releases/download/$Version"
    }

    $tmpExe = Join-Path ([System.IO.Path]::GetTempPath()) "gosk_download_$PID.exe"
    $tmpSum = Join-Path ([System.IO.Path]::GetTempPath()) "gosk_checksums_$PID.txt"

    try {
        Write-Host "Downloading $assetName ($Version)..."
        Invoke-WebRequest -UseBasicParsing -Uri "$baseUrl/$assetName" -OutFile $tmpExe

        # checksums.txt が公開されている場合は SHA256 を検証
        try {
            Invoke-WebRequest -UseBasicParsing -Uri "$baseUrl/checksums.txt" -OutFile $tmpSum
            $expected = (Get-Content $tmpSum | Where-Object { $_ -match "\s+\*?$([regex]::Escape($assetName))$" } | Select-Object -First 1)
            if ($expected) {
                $expectedHash = ($expected -split '\s+')[0].ToLowerInvariant()
                $actualHash = (Get-FileHash -Algorithm SHA256 -Path $tmpExe).Hash.ToLowerInvariant()
                if ($actualHash -ne $expectedHash) {
                    throw "SHA256 mismatch for ${assetName}: expected $expectedHash, got $actualHash"
                }
                Write-Host "SHA256 verified."
            }
        } catch {
            if ($_.Exception.Message -like "SHA256 mismatch*") { throw }
        }

        Move-Item -Force $tmpExe $exePath
    } finally {
        if (Test-Path $tmpExe) { Remove-Item -Force $tmpExe -ErrorAction SilentlyContinue }
        if (Test-Path $tmpSum) { Remove-Item -Force $tmpSum -ErrorAction SilentlyContinue }
    }
}

Add-UserPath $InstallDir
Write-Host ""
Write-Host "Installed: $exePath"
Write-Host "Run 'gosk' from any terminal to start."
