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
git 履歴・ソースコードの有無を手がかりに、詳細ステージ（①〜⑦）を推定する。

Claude Code のフックを登録すれば、いま動いているセッションの状態も同じ盤に映る。権限の確認で
止まったセッションや、応答が返ってきたセッションはデスクトップ通知で知らせる。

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

- **指示ファイルから自動検出** — `CLAUDE.md` または `AGENTS.md` のあるフォルダを、
  深さにかかわらず起動時に検出。
- **多段のステージ判定** — superpowers の specs/plans、`.superpowers/sdd/progress.md` のタスク
  進捗、git のブランチ・コミット鮮度、ソースコードの有無を総合して①〜⑦を推定。
- **明示設定との併用** — `projects.toml` の登録と指示ファイルによる検出を統合し、
  設定側の名前・カテゴリ・ステージ上書きを保持。
- **マニフェスト非依存のコード検出** — `go.mod` 等が無くても生の `.js`/`.html`、ブラウザ拡張の
  `manifest.json`、`src/` 配下のソースを見つけてコード持ちと判定。
- **Claude Code のセッションビュー** — フックが送るイベントから、各セッションが「許可待ち」
  「こちらの番」「応答中」のどれなのかを導出し、緊急度順に並べる。SSE でリアルタイムに更新。
- **埋め込みコンソール** — プロジェクトのカードから HANDOFF と過去の対話を確認し、最新の
  Claude セッション、別の Claude/Codex セッション、またはシェルをブラウザ内で開く。
- **デスクトップ通知** — 人間の介入が必要になった瞬間に OS のバナーを出す。会話の本文は
  ディスクへ書かず、通知にだけ載せる。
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

起動すると、指示ファイルと任意の `projects.toml` からプロジェクト一覧を作り、
ダッシュボード（既定 <http://127.0.0.1:7777>）をブラウザで開く。`projects.toml` が
なくても起動でき、projstat が自動で作成することはない。

### フラグ一覧

| フラグ | 説明 |
|---|---|
| `-root <dir>` | スキャンルートを指定（最優先） |
| `-no-browser` | 起動時にブラウザを自動オープンしない |
| `-no-terminal` | 埋め込み端末を無効にする |
| `-version` / `-v` | バージョンを表示して終了 |

### サブコマンド

| コマンド | 説明 |
|---|---|
| `projstat hooks install` | Claude Code の `settings.json` にフックを登録する |
| `projstat hooks uninstall` | 登録したフックを取り除く |
| `projstat hooks status` | 登録済みのフック数を表示する |
| `projstat purge --yes` | 記録したイベントログをすべて削除する |
| `projstat sessions [-json]` | Claude/Codex のトランスクリプト索引を確認する |
| `projstat classify [-json]` | 各プロジェクトの分類結果と根拠シグナルを確認する |
| `projstat audit [-json]` | 設定と指示ファイルの差分を、書き換えずに監査する |

## 設定 (`projects.toml`)

ルート直下の `projects.toml` で動作と明示プロジェクトを設定できる。このファイルは任意で、
projstat は起動時に作成も更新もしない。雛形は
[`projects.example.toml`](projects.example.toml) を参照。

```toml
[settings]
port = 7777          # 配信ポート（既定 7777, 127.0.0.1 のみ）

[settings.terminal]
enabled = true       # false で埋め込み端末を無効化
max = 8              # 同時端末数
idle_minutes = 60    # 未接続かつ無出力の端末を回収するまでの分数

[settings.transcripts]
titles = true        # false なら会話タイトルを盤へ出さない

[[project]]
path = "my-cli-tool"   # ルートからの相対パス（必須）
name = "My CLI Tool"   # カード表示名（省略時は path 末尾）
category = ""          # 任意のグルーピング見出し
stage_override = ""    # 自動判定の上書き: "planning"/"coding"/"done"
```

### プロジェクトの検出

有効なプロジェクト一覧は、`projects.toml` の `[[project]]` と、スキャンルート配下で
直下に `CLAUDE.md` または `AGENTS.md` があるフォルダの和集合である。大文字小文字は
区別せず、任意の深さまで再帰的に走査する。親子の両方に指示ファイルがあれば、
どちらも別のプロジェクトになる。

同じパスが設定と検出の両方にある場合は1件に統合し、`name`、`category`、
`stage_override` は設定値を使う。検出だけで追加した項目はフォルダ名を `name` に、
相対パスの先頭セグメントを `category` に使う。ルート直下の場合、`category` は空になる。
スキャンルート自身、依存物・生成物、
ディレクトリのシンボリックリンク配下は対象外である。

検出は起動時に1回行う。指示ファイルを追加または削除した場合は、projstat を
再起動すると反映される。

### 配置の監査

`projstat audit -root <path>` は、設定と検出結果を `both`、`discovered_only`、
`configured_only` に分けて表示する。`nested` と重複マーカーも独立して確認できる。
`-json` を付けると機械読み取り可能な形式になる。監査は指示ファイルと `projects.toml` を
作成・更新・削除しない。

## 埋め込みコンソール

プロジェクトビューでカードを押すと、右ペインに HANDOFF の冒頭と過去のセッション一覧が出る。
既定では、そのプロジェクトで最後に使った Claude セッションをプロジェクトのルートで
`claude --resume` する。セレクタから別の Claude/Codex セッションや新規セッション、ログインシェルへ
切り替えられる。ペインを閉じても PTY はサーバ側で生き続け、同じ端末へ再接続できる。

複数プロジェクトで同じシェル操作を行う場合は、カードのチェックボックスで対象を選び、
「選択した端末を開く」からバッチ専用のログインシェルを起動する。「表示中を選択」は、
現在の名前・カテゴリフィルターに一致するカードだけを追加する。選択しただけではプロセスを起動しない。
バッチの入力欄は、チェックした端末へ同じ UTF-8 入力を送る。Enter の追加は既定で無効で、
送信前に入力内容と対象を確認する。送信結果は端末ごとに表示し、通信結果が不明な場合も自動再送しない。
バッチ停止はそのバッチ専用端末だけを終了し、詳細ペインの個別端末には触れない。最初の実装では
ログインシェルだけを一括起動し、Claude/Codex セッションの一括再開は行わない。

セッション一覧は `~/.claude/projects` と `~/.codex/sessions` を読み、各トランスクリプト内の cwd を
起動時に確定したプロジェクト一覧へ対応づけて作る。索引と会話タイトルはメモリにだけ保持し、projstat
自身はトランスクリプトを保存・変更しない。タイトルを盤へ出したくない場合は、次のように設定する。

```toml
[settings.transcripts]
titles = false
```

### 端末のセキュリティ

埋め込み端末は読み取り専用機能ではない。プロジェクトのルートでシェルとエージェントを起動する。
projstat は次の境界で端末 API を守る。

- `127.0.0.1` だけで待ち受け、Host ヘッダを検証する。
- 端末の作成と WebSocket 接続に、状態ディレクトリの `token` に保存した 32 バイトのトークンを
  要求する。ファイルの権限は 0600。
- ブラウザからの端末操作では Origin を検証する。WebSocket はブラウザの同一オリジンポリシーや
  CORS だけでは防御されないため、この検証が無ければ閲覧中の別ページからシェルを操作されうる。
- ブラウザから cwd を受け取らない。プロジェクトキーから、サーバが設定済みのパスを引く。
- 一括操作も同じトークン・Host・Origin 検証を通し、サーバがバッチと端末の所属を検証する。

端末を使わない場合は `-no-terminal` を付けるか、設定で無効にする。Windows では PTY を起動せず、
セッションビューとプロジェクトビューだけが動く。埋め込み端末を利用できないときは、詳細ペインに
スキャンルートから実行できる `claude --resume` / `codex resume` コマンドとコピーボタンを表示する。
Windows では PowerShell 用、macOS / Linux では POSIX シェル用のコマンドになる。

```toml
[settings.terminal]
enabled = false
```

既定の上限は同時8端末、スクロールバックは各64 KiB、未接続かつ無出力の端末は60分で回収する。
個別端末とバッチ専用端末は同じ `max` を共有する。一括起動に必要な空きが無ければ全件を失敗させ、
一部だけを起動したり既存端末を終了したりしない。対象を減らすか `max` を変更してから再実行する。
一括入力は16 KiBまでで、バッチの入力内容や端末出力を永続化しない。バッチの台帳もメモリ内だけに
保持する。`max` と `idle_minutes` は `[settings.terminal]` で変更できる。SIGINT/SIGTERM を受けると、
projstat はすべての子プロセスを終了してから停止する。HTTP サーバが予期せず終了した場合も同じ順序で
回収する。

## Claude Code のフック連携

フックを登録すると、Claude Code のセッションがいまどうなっているかが盤に映る。

### 導入

```bash
projstat hooks install     # ~/.claude/settings.json にフックを追記する
```

追記したら **Claude Code を再起動する**。起動中のセッションは古い設定を握ったままなので、
再起動しないとイベントは飛んでこない。登録内容は `projstat hooks status` で確認でき、
`projstat hooks uninstall` で取り除ける。`--dry-run` を付ければ書き込まずに差分だけを見られる。

**Claude Code は v2.1.196 以上が必要。** ターンの区切りに使う `prompt_id` がこの版で入った。

`settings.json` は `map` として読み、projstat が所有しないエントリはバイト単位でそのまま書き戻す。
既存のフックや、公開スキーマに載っていないキーが消えることはない。書き込み前にバックアップも取る。

### 見えるもの

セッションビューは各セッションを緊急度順に並べる。

| 状態 | 意味 |
|---|---|
| 許可待ち | 権限プロンプトや入力要求で止まっている。人間の手が要る |
| 失敗 | API エラーでターンが落ちた |
| こちらの番 | Claude が応答を返して待っている |
| 応答中 | Claude が作業している |
| 待機 | 開いているが何も走っていない |

プロジェクトビュー（従来の3レーン）はイベントの影響を受けない。レーンも並び順も変わらず、
生きたセッションを持つカードに LIVE バッジが付くだけである。

### 通知の設定

設定は `~/.config/projstat/config.toml`（macOS では
`~/Library/Application Support/projstat/config.toml`）に置く。ファイルが無ければ既定値で動く。

```toml
[notify]
enabled = true                                             # 通知そのものの ON/OFF
events = ["Notification", "Stop", "StopFailure", "SessionEnd"]  # 通知するイベント
min_turn_seconds = 30                                      # これより短い Stop は黙る
mute = ["my-cli-tool"]                                     # 通知しないプロジェクト名
sound = "Glass"                                            # macOS の通知音
notify_cmd = ""                                            # 独自の通知コマンド（後述）
retention_days = 30                                        # イベントログの保持日数
```

`min_turn_seconds` は短いターンを黙らせるためにある。確認の問い返しもプランの提案も同じ `Stop`
で終わるので、既定では30秒以上待たされたターンだけを知らせる。`/clear` と `/resume` は
`SessionEnd` を出すが作業は続いているため、これも通知しない。

`notify_cmd` を設定すると OS 標準のバナーの代わりにそのコマンドを実行する。コマンドは `sh -c` に
渡すため、**`sh` のある環境（macOS / Linux）専用**である。Windows で設定すると `sh` が見つからず
通知が出ない。既定のトースト通知を使うこと。

通知の本文はコマンド文字列には埋め込まず、環境変数で渡す。`$PROJSTAT_TITLE`、`$PROJSTAT_BODY`、
`$PROJSTAT_SOUND` を読むこと。本文には Claude の応答が載るため、文字列として埋め込むと応答に含まれる
引用符がシェルの解釈を抜け出し、任意のコマンドが走りうる。環境変数ならシェルがこちらのデータを
再解釈しないので、その経路が存在しない。

```toml
notify_cmd = 'ntfy publish mytopic "$PROJSTAT_TITLE: $PROJSTAT_BODY"'
```

### 保存するもの、保存しないもの

イベントログは `~/.config/projstat/events/*.jsonl`（macOS では
`~/Library/Application Support/projstat/events/`）に、ディレクトリ 0700・ファイル 0600 で置く。
`PROJSTAT_HOME` で場所を変えられる。

**保存するもの** — イベント名、時刻、セッションID、プロンプトID、作業ディレクトリ、ブランチ名。
これで全部である。

**保存しないもの** — 会話の本文、プロンプトの内容、ツールの入出力、トランスクリプトへのパス。
Claude Code がこれらを 0600 で保持しているところへ、より弱い複製をわざわざ作らない。デスクトップ
通知の本文にだけメモリ上から載せる。

外部への送信は一切ない。消したいときは次を実行する。

```bash
projstat purge --yes       # イベントログをすべて削除
```

保持期間を過ぎたセグメントは projstat の起動時と、起動中は1時間ごとに自動で消える（既定30日）。

## ステージ判定

| 粗い段階 | 詳細サブステージ | 主な根拠 |
|---|---|---|
| 企画中 | ① アイデア / ② 企画書ドラフト / ③ プラン確定 | specs/plans の有無 |
| コーディング中 | ④ 実装中 / ⑤ 最終レビュー・マージ前 | progress.md のタスク進捗・ブランチ状態 |
| 完成済 | ⑥ 完成 / ⑦ 運用・メンテ | 全タスク完了＋マージ済、または成熟コード＋idle |

判定ルールの詳細は [`docs/ARCHITECTURE.md`](docs/ARCHITECTURE.md) を参照。

## セキュリティとプライバシー

- **ローカル専用**: `127.0.0.1` のみで待ち受け、外部送信・テレメトリは一切ない。Host ヘッダも
  検証するので、外部の Web ページが DNS 名を `127.0.0.1` へ向けて盤を読み出すこともできない。
- **会話の内容は記録しない**: イベントログに載るのはイベント名・時刻・セッションID・
  プロンプトID・作業ディレクトリ・ブランチ名だけ（[保存するもの、保存しないもの](#保存するもの保存しないもの)参照）。
- **トランスクリプト索引はメモリだけに置く**: Claude/Codex の既存ファイルを読み、タイトルを表示するが、
  projstat 自身はコピーを保存しない。`titles = false` でタイトル表示を止められる。
- **端末 API をトークンと Origin で守る**: 埋め込み端末はシェルを起動するため、読み取り API より
  強い認証境界を持つ。詳細は[端末のセキュリティ](#端末のセキュリティ)を参照。
- **`notify_cmd` に通知本文を埋め込まない**: 設定したコマンドは `sh -c` で実行するが、通知の
  タイトルと本文はコマンド文字列に置換せず、環境変数 `$PROJSTAT_TITLE` / `$PROJSTAT_BODY` で渡す。
  本文には Claude の応答が載るため、置換方式だと応答に含まれる引用符がシェルの解釈を抜け出し、
  応答テキストを踏み台にした任意コマンド実行になる。
- 脆弱性を見つけた場合は [GitHub Issues](https://github.com/4ltena/projstat/issues) で報告してください。

## トラブルシューティング

- **`cannot listen on 127.0.0.1:7777`**: 既に projstat が起動中か、ポートが使用中。`projects.toml` の `port` を変更。
- **ブラウザが開かない**: CI/非対話環境では自動で開かない。表示された URL を手動で開くか、`-no-browser` を明示。
- **OS にブロックされる**: 上記「未署名バイナリの注意」を参照。
- **意図しないディレクトリがスキャンされる/`$HOME` 走査を拒否された**: `-root` か `PROJSTAT_ROOT` でルートを明示。
- **フックを入れたのにセッションが出ない**: Claude Code を再起動したか確認する。`projstat hooks status`
  でフック数を確認し、`projstat` が PATH に通っていることも確かめる。セッションの作業ディレクトリが
  起動時のプロジェクト一覧のどのパスにも属さない場合、そのセッションは盤に出ない。
- **版の確認**: `projstat -version`。

## アーキテクチャ

projstat は四層構造で動く。走査層がプロジェクトの母集合と段階を決め、イベント層が現在のセッション
状態を重ねる。索引層は Claude/Codex の過去の対話を読み取り専用で対応づけ、端末層は生きている
PTY とスクロールバックを所有する。イベント・索引・端末の各層は段階判定へ書き込まない。サーバは
リクエストの中でスキャンせず、stat の指紋が動いたプロジェクトだけを再計算する。設計の詳細は
[`docs/ARCHITECTURE.md`](docs/ARCHITECTURE.md) を参照。

## 開発

```bash
go test ./...        # 全パッケージのテスト
go build ./...       # ビルド確認
go vet ./...         # 静的解析
```

主要パッケージ:

| パッケージ | 役割 |
|---|---|
| `internal/config` | `projects.toml` の読み込み、指示ファイルの検出・監査、cwd → プロジェクトの解決 |
| `internal/scan` | git・progress.md・ソースコード等のシグナル収集 |
| `internal/classify` | シグナル → ステージ・サブステージ（純関数） |
| `internal/paths` | 状態の置き場所（`PROJSTAT_HOME` / `os.UserConfigDir()`）の解決 |
| `internal/event` | ディスクへ書くイベント型とシリアライズ（I/O を持たない葉パッケージ） |
| `internal/eventstore` | 時刻で分割した追記専用 JSONL の書き込み・読み出し・保持期間 |
| `internal/hookcmd` | Claude Code のペイロード受理と `event.Event` への変換 |
| `internal/desktopnotify` | OS ごとのデスクトップ通知 |
| `internal/session` | イベント列 → セッション状態（純関数） |
| `internal/hooksetup` | `~/.claude/settings.json` の非破壊マージ |
| `internal/transcript` | Claude/Codex のトランスクリプト索引とプロジェクトへの対応づけ |
| `internal/handoff` | HANDOFF 冒頭の安全な読み出し |
| `internal/term` | PTY の生成・再接続・スクロールバック・寿命管理 |
| `internal/broadcast` | SSE のファンアウト（非ブロッキング送信） |
| `internal/server` | HTTP サーバ、キャッシュ、指紋ティック、各 API |
| `internal/model` | パッケージ間で共有する型 |
| `web` | 埋め込み UI（HTML/CSS/JS） |

## コントリビュート

バグ報告・プルリクエストは歓迎します。大きな変更については、まず [Issue](https://github.com/4ltena/projstat/issues) で議論してください。

## ライセンス

[MIT](LICENSE)

## 謝辞

superpowers の規約に沿って開発しました。設定パースに [BurntSushi/toml](https://github.com/BurntSushi/toml) を使用しています。
