<h1>
  <img src="./assets/gosk.svg" alt="Gosk icon" width="48" height="48" align="absmiddle" />
  Windows-Gosk-Manager(<code>gosk</code>)
</h1>

![Go](https://img.shields.io/badge/Go-%3E%3D1.26.0-00ADD8?style=flat-square&logo=go&logoColor=white)
![Platform](https://img.shields.io/badge/Platform-Windows%2010%2F11%20%28amd64%20%7C%20arm64%29-0078D6?style=flat-square)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow?style=flat-square&logo=opensourceinitiative&logoColor=white)](./LICENSE.MIT)
![Release](https://img.shields.io/github/v/release/DovahkiinYuzuko/Windows-Gosk-Manager?style=flat-square&color=1C222E)

[日本語](./README.md) | English

A TUI task manager for Windows (Go + Task = Gosk).  
Built because the default Windows Task Manager felt too heavy. Recommended if you do not need every feature and just want to check what is running right away.

![./screenshot.en.png](./assets/screenshot.en.png)

## Table of Contents

- [What It Does](#what-it-does)
- [Installation](#installation)
- [Controls](#controls)
- [Limitations](#limitations)
- [For Developers](#for-developers)
- [LICENSE](#license)

## What It Does

- **Focused 3-column default view**  
  Standard mode shows only 3 columns (App, CPU, Memory) plus a top CPU / Memory / GPU summary bar. Processes sharing the same name are folded into expandable groups so apps like browsers do not flood the list.
- **Stable selection without cursor jumping**  
  Press `/` to filter by name or PID, and `Space` to toggle selection on the current row in place. Row order freezes automatically for 3 seconds after cursor movement, while any row is selected, and during mouse-wheel scrolling—metrics keep updating while row positions stay still.
- **Termination safeguards and elevation**  
  Critical Windows processes (`System`, `csrss.exe`, `lsass.exe`, `svchost.exe`, etc.) are blocked by a protected list, and `GetProcessTimes` verifies process creation time right before termination to prevent PID-reuse accidents. Press `A` to reopen with administrator privileges (preferring Windows Terminal).
- **Progressive disclosure for details**  
  Press `i` to inspect the executable path, formatted launch options, and app icon. Per-core CPU bars, per-adapter GPU/VRAM stats, and PID/PPID/thread counts appear only when launched with `--debug`.
- **Automatic Japanese / English UI**  
  Detects the OS UI language automatically, or switch explicitly with `--lang ja` / `--lang en`.

## Installation

### Install as the `gosk` command

Run the following in PowerShell to place `gosk.exe` in `%USERPROFILE%\.gosk\gosk.exe` and add it to your User `Path` (no administrator privileges required):

```powershell
irm https://raw.githubusercontent.com/DovahkiinYuzuko/Windows-Gosk-Manager/banana/install.ps1 | iex
```

Once installed, run `gosk` from any terminal:

```powershell
gosk
gosk --lang en
gosk --debug
```

- Custom install directory: set `$env:GOSK_INSTALL_DIR = "C:\path\to\dir"` before running the installer.
- Uninstall: run `.\install.ps1 -Uninstall`.

### Portable execution (no installation)

You can also download `gosk_windows_amd64.exe` (or `gosk_windows_arm64.exe` on ARM) from [GitHub Releases](https://github.com/DovahkiinYuzuko/Windows-Gosk-Manager/releases) and run the `.exe` directly without adding anything to `Path`.

## Controls

| Action | Keyboard | Mouse |
| :--- | :--- | :--- |
| Toggle sort column (asc / desc) | `1`–`3` (`1`–`6` in `--debug`) | Left-click header |
| Add / flip secondary sort | `Shift+1`–`6` (US & JIS layouts) | `Shift+Left-click` header |
| Select / unselect row (in place) | `Space` | `Ctrl+Left-click` row |
| Range select | `Shift+Up` / `Shift+Down` | `Shift+Left-click` row |
| Clear selection / clear filter | `Esc` | — |
| Expand / collapse group | `Enter` | Double-click row |
| Toggle tree / flat list | `t` | — |
| Filter by name (auto-pauses refresh) | `/` (`Esc` to clear) | Click search field |
| Pause / resume refresh | `p` | — |
| End task / end task tree (with confirmation) | `x` / `X` | — |
| Show app details & icon | `i` | — |
| Reopen as Administrator (prefers Windows Terminal) | `A` | — |
| Help & troubleshooting | `?` | — |
| Quit | `q` | — |

## Limitations

- **Force termination (`TerminateProcess`) only**  
  Gosk does not send graceful close requests (`WM_CLOSE`) with unsaved-file prompts; it terminates processes directly after confirmation. This keeps the implementation small and reliably stops unresponsive apps. Use the app's own close button for normal exits with unsaved work, and use Gosk's `x` / `X` when an app is frozen.
- **No disk I/O, network, startup, or Windows service management**  
  Scope is intentionally limited to CPU, memory, GPU, and process management via direct Windows API calls (no `gopsutil` or WMI) to keep startup fast and overhead low. Use the built-in Windows Task Manager or Resource Monitor when you need network/disk diagnostics or service configuration.
- **Protected OS processes cannot be ended; elevated apps require admin rights**  
  Essential system processes are blocked to prevent crashes or BSODs. Apps running elevated cannot be ended from a standard session; press `A` to reopen Gosk as Administrator when needed.
- **Windows only (`amd64` / `arm64`); terminal capabilities affect rendering**  
  Because it calls native Windows APIs directly, macOS and Linux are not supported. Transparent backgrounds and pixel app icons expect a TrueColor terminal—Windows Terminal or the VS Code integrated terminal is recommended over legacy `conhost.exe` (reopening with `A` also prefers `wt.exe`).

## For Developers

<details>
<summary>Details</summary>

### Directory Layout

```text
Windows-Gosk-Manager/
├── go.mod / go.sum
├── run.ps1                       # Local dev build & run script
├── install.ps1                   # User install & PATH registration script
├── .github/workflows/release.yml # Automated test, cross-build, and GitHub Release on v* tags
├── assets/
│   ├── gosk.svg                  # App icon master (32x32 crisp pixel SVG)
│   └── gosk.ico                  # Multi-size Windows icon (16-256px)
├── cmd/
│   └── gosk/
│       ├── main.go               # Entry point & TUI assembly
│       └── rsrc_windows_*.syso   # Embedded icon resources picked up automatically by go build
└── internal/
    ├── i18n/                     # Localization (go:embed locales/*.json)
    ├── sys/                      # Direct Windows API layer (process, GPU, UAC, icons)
    └── ui/                       # ViewModel, table cell pool, scrollbar & text helpers
```

### Local Build & Run

```powershell
# Build & run via PowerShell script (outputs gosk.exe)
.\run.ps1

# Developer mode / English UI
.\run.ps1 -DebugMode
.\run.ps1 -Lang en

# Manual build
go build -ldflags="-s -w" -trimpath -buildvcs=false -o gosk.exe ./cmd/gosk

# Install locally to %USERPROFILE%\.gosk\gosk.exe
.\install.ps1
```

Note: UPX packing is not recommended because it can trigger Windows Defender false positives and increase runtime memory usage.

### Tests & Static Checks

```powershell
# Run all unit tests
go test -v ./...

# Static checks (local OS and Windows target)
go vet ./...
$env:GOOS="windows"; $env:GOARCH="amd64"; go vet ./...
```

Cross-building for Windows from Linux / macOS:

```bash
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -ldflags="-s -w" -trimpath -buildvcs=false -o gosk.exe ./cmd/gosk
```

### Releasing with GitHub Actions

Pushing a version tag triggers `.github/workflows/release.yml` to run tests, build `amd64` / `arm64` binaries, generate `checksums.txt`, and publish a GitHub Release:

```bash
git tag v0.1.0
git push origin v0.1.0
```

### Adding a Locale

**SSoT** -> [en.json](./internal/i18n/locales/en.json)

Add a `<lang>.json` file (e.g., `ko.json`, `fr.json`, `zh-tw.json`) under [`./internal/i18n/locales/`](./internal/i18n/locales/). Contributions for new languages are welcome.  

> [!NOTE]
> Just adding the file automatically enables build-time embedding, OS language auto-detection, `--lang` selection, and key-parity verification in `go test ./...`—no Go code changes required.

</details>

## LICENSE

[MIT](./LICENSE.MIT)

Third-Party NOTICE -> [NOTICE.md](./NOTICE.md)