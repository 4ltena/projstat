# projstat

**日本語** | [English](README.en.md)

[![release](https://img.shields.io/github/v/release/4ltena/projstat?sort=semver)](https://github.com/4ltena/projstat/releases)
[![license](https://img.shields.io/github/license/4ltena/projstat)](LICENSE)
![platforms](https://img.shields.io/badge/platform-windows%20%7C%20macOS%20%7C%20linux-blue)
[![Go](https://img.shields.io/github/go-mod/go-version/4ltena/projstat?logo=go&logoColor=white)](go.mod)
[![CI](https://github.com/4ltena/projstat/actions/workflows/ci.yml/badge.svg)](https://github.com/4ltena/projstat/actions/workflows/ci.yml)
[![downloads](https://img.shields.io/github/downloads/4ltena/projstat/total)](https://github.com/4ltena/projstat/releases)

複数のローカルプロジェクトを **企画中 / コーディング中 / 完成済** の3レーンに自動分類する、
単一バイナリのローカル Web ダッシュボード。各プロジェクトの
[superpowers](https://github.com/obra/superpowers) 成果物（specs / plans）・SDD 進捗・
git 履歴・ソースコードの有無を手がかりに、詳細ステージ（①〜⑦）と判定の**確信度**まで推定する。

外部サービスへの送信は一切なく、`127.0.0.1` でのみ待ち受けるローカル専用ツール。

```mermaid
flowchart LR
    subgraph P["企画中"]
        direction TB
        P1["① アイデア"] --> P2["② 企画書ドラフト"] --> P3["③ プラン確定"]
    end
    subgraph C["コーディング中"]
        direction TB
        C1["④ 実装中"] --> C2["⑤ レビュー前"]
    end
    subgraph D["完成済"]
        direction TB
        D1["⑥ 完成"] --> D2["⑦ 運用・メンテ"]
    end
    P --> C --> D
```

## 特徴

- **ゼロ設定で起動** — 初回実行時に親ディレクトリをスキャンして `projects.toml` を自動生成。
- **多段のステージ判定** — superpowers の specs/plans、`.superpowers/sdd/progress.md` のタスク
  進捗、git のブランチ・コミット鮮度、ソースコードの有無を総合して①〜⑦を推定。
- **確信度つき** — 各判定に 高 / 中 / 低 が付き、既定では「低」を隠して確かなものだけ表示。
- **マニフェスト非依存のコード検出** — `go.mod` 等が無くても生の `.js`/`.html`、ブラウザ拡張の
  `manifest.json`、`src/` 配下のソースを見つけてコード持ちと判定。
- **任意の LLM 要約** — 外部コマンドを設定すれば各プロジェクトの一言サマリを生成・キャッシュ。
- **単一バイナリ** — UI（HTML/CSS/JS）はバイナリに埋め込み済み。Go 以外の依存・ランタイム不要。

## クイックスタート（ビルド済みバイナリ）

[Releases](https://github.com/4ltena/projstat/releases) から自分の OS/アーキの書庫を入手する。

| OS | アーキ | ファイル |
|---|---|---|
| Windows | x64 | `projstat_<ver>_windows_amd64.zip` |
| Windows | ARM64 | `projstat_<ver>_windows_arm64.zip` |
| macOS | Apple Silicon | `projstat_<ver>_macos_arm64.tar.gz` |
| Linux | x64 | `projstat_<ver>_linux_amd64.tar.gz` |
| Linux | ARM64 | `projstat_<ver>_linux_arm64.tar.gz` |

展開して、**プロジェクト群のルート**を指定して起動する:

```bash
tar -xzf projstat_*_linux_amd64.tar.gz      # Windows は zip を展開
./projstat -root ~/projects                  # または PROJSTAT_ROOT=~/projects ./projstat
```

`-root` を省くと、バイナリが `<ルート>/projstat/` 配下にあるレイアウトのみ自動解決する
（[配置とルート解決](#配置とルート解決)参照）。ホームディレクトリ直下では安全のため自動スキャンを拒否する。

### 配布物の検証

```bash
shasum -a 256 -c checksums.txt                      # macOS（Linux は sha256sum -c）
gh attestation verify <file> --repo 4ltena/projstat # ビルド由来の検証（任意）
```

### 未署名バイナリの注意

- **macOS**: ブラウザでダウンロードすると Gatekeeper に隔離される。`xattr -d com.apple.quarantine projstat`
  を実行するか、右クリック →「開く」を一度行う。
- **Windows**: SmartScreen の警告が出たら「詳細情報」→「実行」。

## 配置とルート解決

projstat は起動時に**スキャン対象のルートディレクトリ**を次の優先順位で解決する:

1. `-root <dir>` フラグ（最優先）
2. 環境変数 `PROJSTAT_ROOT`
3. バイナリの親ディレクトリ名が `projstat` の場合のみ、その親の親ディレクトリ
4. カレントワーキングディレクトリ

> **注意**: 解決されたルートがホームディレクトリ（`$HOME`）と一致する場合、意図しない大量スキャンを防ぐため自動スキャンを**拒否**する。この場合は `-root` か `PROJSTAT_ROOT` でルートを明示すること。

典型的なレイアウト（ルール 3 を使う場合）:

```mermaid
flowchart TD
    root["~/projects/ — スキャン対象のルート"]
    root --> ps["projstat/ — このリポジトリ（ディレクトリ名が &quot;projstat&quot; であることが条件）"]
    ps --> bin["projstat — ビルドしたバイナリ"]
    root --> cli["my-cli-tool/"]
    root --> exp["experiments/"]
    exp --> scratch["scratch-app/"]
    root --> etc["..."]
```

### ソースからのビルド

Go 1.25 以上が必要。

```bash
go install github.com/4ltena/projstat@latest   # GOPATH/bin にインストール
# または
git clone https://github.com/4ltena/projstat
cd projstat
go build -o projstat .
./projstat -root ~/projects
```

起動すると、ルート直下に `projects.toml` を生成（既にあれば再利用）し、ブラウザで
ダッシュボード（既定 <http://127.0.0.1:7777>）を開く。

### フラグ一覧

| フラグ | 説明 |
|---|---|
| `-root <dir>` | スキャンルートを指定（最優先） |
| `-no-browser` | 起動時にブラウザを自動オープンしない |
| `-version` / `-v` | バージョンを表示して終了 |

## 設定 (`projects.toml`)

ルート直下の `projects.toml` でプロジェクト一覧と動作を制御する。初回は自動生成され、
以降は手編集してよい（projstat は既存ファイルを上書きしない）。雛形は
[`projects.example.toml`](projects.example.toml) を参照。

```toml
[settings]
port = 7777          # 配信ポート（既定 7777, 127.0.0.1 のみ）
summary_cmd = ""     # 任意の LLM 要約コマンド（後述）。空なら無効。

[[project]]
path = "my-cli-tool"   # ルートからの相対パス（必須）
name = "My CLI Tool"   # カード表示名（省略時は path 末尾）
category = ""          # 任意のグルーピング見出し
stage_override = ""    # 自動判定の上書き: "planning"/"coding"/"done"
```

### 自動生成のロジック

`Generate` はルートを1〜2階層スキャンする。トップレベルのディレクトリが
**プロジェクトマーカー**（`.git`, `go.mod`, `package.json`, `Cargo.toml`,
`pyproject.toml`, `requirements.txt`, `README.md`, `docs/superpowers`,
`.superpowers`, `CLAUDE.md` など）を持てばプロジェクトとして登録。持たなければ
**カテゴリ**とみなし、その直下の子をスキャンする。`.git` 等の隠しディレクトリや
`node_modules` はスキップ。

### LLM 要約（任意）

`summary_cmd` に `{file}` を含むコマンドを設定すると、各プロジェクトの specs/plans/progress
の抜粋を一時ファイルに書き出し、`{file}` をそのパスに置換して実行する。標準出力の1行目付近を
サマリとして表示し、`projstat/.cache/summaries.json` に抜粋ハッシュをキーにキャッシュする
（内容が変わらない限り再実行しない）。空文字なら機能は無効。

```toml
summary_cmd = "llm -m gpt-4o-mini < {file}"
```

コマンドはプラットフォームのシェル（Unix: `sh -c` / Windows: `cmd /C`）経由で実行される。
Unix では POSIX シェル互換の書き方にすること。Windows では `cmd /C` の制約に注意。
**`projects.toml` は信頼できる内容のみ**に保つこと（[セキュリティとプライバシー](#セキュリティとプライバシー)参照）。

## ステージ判定

| 粗い段階 | 詳細サブステージ | 主な根拠 |
|---|---|---|
| 企画中 | ① アイデア / ② 企画書ドラフト / ③ プラン確定 | specs/plans の有無 |
| コーディング中 | ④ 実装中 / ⑤ 最終レビュー・マージ前 | progress.md のタスク進捗・ブランチ状態 |
| 完成済 | ⑥ 完成 / ⑦ 運用・メンテ | 全タスク完了＋マージ済、または成熟コード＋idle |

判定ルールの詳細は [`docs/ARCHITECTURE.md`](docs/ARCHITECTURE.md) を参照。

## 確信度 (confidence)

各カードには判定の確かさを示す確信度（高 / 中 / 低）が付く。ダッシュボードは既定で
**低を非表示**にする（ヘッダの「確信度『低』も表示」で表示可）。

- **高** — superpowers 成果物（specs/plans/`progress.md`）が段階を明確に裏付ける。
- **中** — 実体のあるコードを持つ、または専用の `CLAUDE.md` が整備された「実在する本物」の
  プロジェクト（段階は推測だが、存在は確か）。
- **低** — コードも `CLAUDE.md` も無く手掛かりが乏しい（アイデア段階）か、設定パスが実在せず
  「不明（要確認）」のもの。

> **注**: `CLAUDE.md` のみを含むディレクトリはプロジェクトとして自動検出され、確信度は最低でも「中」に引き上げられます。

## セキュリティとプライバシー

- **ローカル専用**: `127.0.0.1` のみで待ち受け、外部送信・テレメトリは一切ない。
- **`summary_cmd` は信頼前提**: 設定したコマンドはシェル（Unix: `sh -c` / Windows: `cmd /C`）で実行される。
  `projects.toml` は信頼できる内容のみにすること。
- 脆弱性を見つけた場合は [GitHub Issues](https://github.com/4ltena/projstat/issues) で報告してください。

## トラブルシューティング

- **`cannot listen on 127.0.0.1:7777`**: 既に projstat が起動中か、ポートが使用中。`projects.toml` の `port` を変更。
- **ブラウザが開かない**: CI/非対話環境では自動で開かない。表示された URL を手動で開くか、`-no-browser` を明示。
- **OS にブロックされる**: 上記「未署名バイナリの注意」を参照。
- **意図しないディレクトリがスキャンされる/`$HOME` 走査を拒否された**: `-root` か `PROJSTAT_ROOT` でルートを明示。
- **版の確認**: `projstat -version`。

## アーキテクチャ

projstat は一方向パイプライン（scan → classify → enrich → serve → render）で動作します。ステートレスで、リクエストのたびにファイルシステムを再読みします。設計の詳細は [`docs/ARCHITECTURE.md`](docs/ARCHITECTURE.md) を参照。

## 開発

```bash
go test ./...        # 全パッケージのテスト
go build ./...       # ビルド確認
go vet ./...         # 静的解析
```

主要パッケージ:

| パッケージ | 役割 |
|---|---|
| `internal/config` | `projects.toml` のロード／自動生成 |
| `internal/scan` | git・progress.md・ソースコード等のシグナル収集 |
| `internal/classify` | シグナル → ステージ・サブステージ・確信度（純関数） |
| `internal/enrich` | 任意の LLM 要約とキャッシュ |
| `internal/server` | HTTP サーバと `/api/projects` |
| `internal/model` | パッケージ間で共有する型 |
| `web` | 埋め込み UI（HTML/CSS/JS） |

## コントリビュート

バグ報告・プルリクエストは歓迎します。大きな変更については、まず [Issue](https://github.com/4ltena/projstat/issues) で議論してください。

## ライセンス

[MIT](LICENSE)

## 謝辞

superpowers の規約に沿って開発しました。設定パースに [BurntSushi/toml](https://github.com/BurntSushi/toml) を使用しています。
