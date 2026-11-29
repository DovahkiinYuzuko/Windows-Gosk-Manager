<h1>
  <img src="./assets/gosk.svg" alt="Gosk icon" width="48" height="48" align="absmiddle" />
  Windows-Gosk-Manager(<code>gosk</code>)
</h1>

![Go](https://img.shields.io/badge/Go-%3E%3D1.26.0-00ADD8?style=flat-square&logo=go&logoColor=white)
![Platform](https://img.shields.io/badge/Platform-Windows%2010%2F11%20%28amd64%20%7C%20arm64%29-0078D6?style=flat-square)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow?style=flat-square&logo=opensourceinitiative&logoColor=white)](./LICENSE.MIT)
![Release](https://img.shields.io/github/v/release/DovahkiinYuzuko/Windows-Gosk-Manager?style=flat-square&color=1C222E)

日本語 | [English](./README.en.md)

Windows 向けの TUI タスクマネージャーです（Go + Task = Gosk）。  
Windows 標準のタスクマネージャーが重かったので作りました。そこまで機能要らないしさくっと状況が見たい、と言う人にオススメです。

![./screenshot.ja.png](./assets/screenshot.ja.png)

## 目次

- [何ができるのか](#何ができるのか)
- [インストール](#インストール)
- [操作一覧](#操作一覧)
- [制約](#制約)
- [開発者向け](#開発者向け)
- [LICENSE](#license)

## 何ができるのか

- **普段の一覧を 3 列に絞って表示**  
  通常起動では「アプリ・CPU・メモリ」の 3 列と、上部の CPU / メモリ / GPU サマリーのみを表示します。同名プロセスはグループに折りたたまれるため、ブラウザのように多数プロセスを開くアプリでも一覧が縦に伸びすぎません。
- **操作中の並び替えジャンプを防ぎつつ、狙った処理をまとめて終了**  
  `/` で名前・PID を絞り込み、`Space` で現在行の選択／解除をその場で切り替えられます。カーソル操作から 3 秒間、複数選択中、およびホイールスクロール中は数値だけ更新して並び順を固定するため、負荷変動でリストが動いて別プロセスを誤選択するのを防ぎます。
- **誤終了ガードと管理者としての開き直し**  
  `System`・`csrss.exe`・`lsass.exe`・`svchost.exe` などの Windows 必須プロセスは終了対象から除外し、終了直前に `GetProcessTimes` でプロセス生成時刻を照合して PID 再利用による誤終了を防ぎます。権限が足りないアプリを終了したい場合は、`A` キーで管理者権限（Windows Terminal 優先）として開き直せます。
- **必要なときだけ詳細を開く段階的表示**  
  `i` キーを押すと、実行ファイルパス・整形済みの起動オプション・アプリアイコンを確認できます。コア別 CPU 使用率、アダプタ別 GPU / VRAM、PID / PPID / スレッド数などの詳細な数値は `--debug` 起動時のみ表示します。
- **日本語 / 英語の自動切替**  
  OS の UI 言語を自動判定して表示言語を切り替えます。`--lang ja` / `--lang en` で明示指定も可能です。

## インストール

### コマンドで導入（`gosk` としてどこからでも起動）

PowerShell で以下を実行すると、`%USERPROFILE%\.gosk\gosk.exe` へ配置し、ユーザー環境変数 `Path` へ自動登録します（管理者権限不要）。

```powershell
irm https://raw.githubusercontent.com/DovahkiinYuzuko/Windows-Gosk-Manager/banana/install.ps1 | iex
```

導入後は任意のターミナルから `gosk` で起動できます。

```powershell
gosk
gosk --lang en
gosk --debug
```

- インストール先を変更する場合：実行前に `$env:GOSK_INSTALL_DIR = "C:\path\to\dir"` を設定してください。
- アンインストール：`.\install.ps1 -Uninstall`

### インストールせずに単体実行（ポータブル利用）

`gosk` コマンドとして登録しなくても、[GitHub Releases](https://github.com/DovahkiinYuzuko/Windows-Gosk-Manager/releases) から `gosk_windows_amd64.exe`（ARM 環境は `gosk_windows_arm64.exe`）をダウンロードし、そのまま `.exe` を実行して使えます。

## 操作一覧

| 操作 | キーボード | マウス |
| :--- | :--- | :--- |
| ソート切替（昇降反転） | `1`〜`3`（`--debug` 時は `1`〜`6`） | ヘッダ左クリック |
| 第 2 ソート追加 / 反転 | `Shift+1`〜`6`（US / JIS 両対応） | ヘッダ `Shift+左クリック` |
| 選択 / 選択解除（その場でトグル） | `Space` | 行 `Ctrl+左クリック` |
| 範囲選択 | `Shift+↑` / `Shift+↓` | 行 `Shift+左クリック` |
| 選択解除 / 検索解除 | `Esc` | — |
| グループ展開 / 折りたたみ | `Enter` | 行ダブルクリック |
| ツリー / 一覧切替 | `t` | — |
| 名前検索（入力中は自動一時停止） | `/`（`Esc` で解除） | 検索欄クリック |
| 一時停止 / 再開 | `p` | — |
| 終了 / 関連処理ごと終了（確認付） | `x` / `X` | — |
| 選択アプリの詳細・アイコン表示 | `i` | — |
| 管理者として開き直す（Windows Terminal 優先） | `A` | — |
| ヘルプ・トラブルシューティング | `?` | — |
| 閉じる | `q` | — |

## 制約

- **プロセス終了は強制終了（`TerminateProcess`）のみ**  
  保存確認ダイアログを出す通常終了（`WM_CLOSE`）は行わず、確認モーダル後に強制終了します。応答しないアプリを確実に落とすことと実装の軽量さを優先しているためです。編集中のデータがある通常時の終了はアプリ側の `×` ボタンを使い、固まったときだけ Gosk の `x` / `X` を使う運用をおすすめします。
- **ディスク I/O・ネットワーク・スタートアップ・サービス管理は非対応**  
  計測対象を CPU・メモリ・GPU とプロセス一覧に絞り、`gopsutil` や WMI を使わず Windows API を直接呼ぶことで起動の速さと低負荷を維持しています。通信量やディスク負荷の詳細調査、スタートアップやサービス設定が必要なときだけ Windows 標準のタスクマネージャーやリソースモニターと併用してください。
- **OS 必須プロセスは終了不可、一部アプリには管理者権限が必要**  
  誤終了によるブルースクリーンやシステム不安定化を防ぐため、保護対象リストに該当するプロセスは終了できません。また、管理者権限で起動しているアプリは通常起動の Gosk からは終了できないため、必要な場合のみ `A` キーで管理者として開き直してください。
- **Windows（amd64 / arm64）専用、端末によって表示品質が変わる**  
  Windows ネイティブ API に依存するため macOS / Linux では動作しません。また、透過背景や詳細モーダルのドットアイコンは TrueColor 対応端末を前提としているため、レガシーな `conhost.exe` ではなく Windows Terminal または VS Code 統合ターミナル等での利用を推奨します（`A` キーの管理者再起動も `wt.exe` を優先します）。

## 開発者向け

<details>
<summary>長いので折りたたみ</summary>

### ディレクトリ構成

```text
Windows-Gosk-Manager/
├── go.mod / go.sum
├── run.ps1                       # ローカル開発用ビルド＆起動スクリプト
├── install.ps1                   # ユーザー環境への配置＆PATH登録スクリプト
├── .github/workflows/release.yml # タグpush時の自動テスト・クロスビルド・Release公開
├── assets/
│   ├── gosk.svg                  # アプリアイコン原本（32×32 純ドット SVG）
│   └── gosk.ico                  # マルチサイズ Windows アイコン（16〜256px）
├── cmd/
│   └── gosk/
│       ├── main.go               # エントリーポイント・画面組み立て
│       └── rsrc_windows_*.syso   # go build 時に gosk.exe へ自動埋め込みされるアイコンリソース
└── internal/
    ├── i18n/                     # 多言語化（locales/*.json の go:embed）
    ├── sys/                      # Windows API直叩き（プロセス・GPU・UAC・アイコン）
    └── ui/                       # ViewModel・テーブルセルプール・スクロールバー/整形ヘルパー
```

### ローカルビルド＆起動

```powershell
# PowerShell スクリプトでビルド＆起動（gosk.exe を生成）
.\run.ps1

# 開発者モード / 英語表示
.\run.ps1 -DebugMode
.\run.ps1 -Lang en

# 手動ビルド
go build -ldflags="-s -w" -trimpath -buildvcs=false -o gosk.exe ./cmd/gosk

# ローカルソースから %USERPROFILE%\.gosk\gosk.exe へインストール
.\install.ps1
```

※ Windows Defender の誤検知や展開後の常駐メモリ増加を避けるため、UPX 圧縮は非推奨です。

### テスト・静的解析

```powershell
# 全パッケージのユニットテスト
go test -v ./...

# 静的解析（ローカルOS・Windows両対応）
go vet ./...
$env:GOOS="windows"; $env:GOARCH="amd64"; go vet ./...
```

Linux / macOS 環境から Windows 向けクロスビルドを確認する場合：

```bash
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -ldflags="-s -w" -trimpath -buildvcs=false -o gosk.exe ./cmd/gosk
```

### GitHub Actions でのリリース手順

バージョンタグを切って push すると、`.github/workflows/release.yml` が自動でテスト・`amd64` / `arm64` ビルド・`checksums.txt` 生成・GitHub Releases 公開まで実行します。

```bash
git tag v0.1.0
git push origin v0.1.0
```

### ロケール追加

**SSoT** -> [en.json](./internal/i18n/locales/en.json)

[`./internal/i18n/locales/`](./internal/i18n/locales/) に `<言語コード>.json`（例: `ko.json`, `fr.json`, `zh-tw.json`）を追加してください。言語追加歓迎してます。   

> [!NOTE]
> ファイルを置くだけでビルド時の埋め込み・OS 言語の自動判定・`--lang` 指定・`go test ./...` でのキー一致チェックまで自動で有効になります（Go コードの編集は不要です）。

</details>

## LICENSE

[MIT](./LICENSE.MIT)

Third-Party NOTICE -> [NOTICE.md](./NOTICE.md)