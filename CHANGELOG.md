# 変更履歴

このプロジェクトの変更点を記録する。書式は [Keep a Changelog](https://keepachangelog.com/ja/1.1.0/) に従い、バージョン番号は [セマンティックバージョニング](https://semver.org/lang/ja/) を採用する。

## [0.2.0] — 2026-07-16

Claude Code のフックから現在のセッション状態を盤へ映し、過去の Claude/Codex セッションを
プロジェクトへ対応づけ、カードから安全に再開できる埋め込みコンソールを追加した。あわせて、
リクエストのたびに git を起動していた設計をやめ、stat の指紋が動いたプロジェクトだけを再計算する。
`CLAUDE.md` と `AGENTS.md` をプロジェクト境界として再帰検出し、明示設定と統合する。

### 追加

- Claude Code のフック連携。`projstat hooks install` で `~/.claude/settings.json` へ登録する。
  既存のエントリはバイト単位でそのまま書き戻すため、他のフックや公開スキーマ外のキーは消えない。
  Claude Code は v2.1.196 以上が必要。
- セッションビュー。各セッションが許可待ち・こちらの番・応答中のどれなのかをイベント列から導出し、
  緊急度順に並べる。プロジェクトビューはイベントの影響を受けず、LIVE バッジが付くだけである。
- デスクトップ通知。macOS・Linux・Windows の各経路に加え、`notify_cmd` で独自のコマンドも使える
  （`sh -c` に渡すため macOS / Linux 限定）。短いターンを黙らせる `min_turn_seconds`、
  プロジェクト単位の `mute` を設定できる。
- SSE (`/api/stream`) とセッション一覧 (`/api/sessions`)。ブラウザは再読み込みなしで更新される。
- `projstat hooks install/uninstall/status` と `projstat purge` サブコマンド。
- 通知とイベントログの設定ファイル `~/.config/projstat/config.toml`（macOS では
  `~/Library/Application Support/projstat/config.toml`）。
- Claude Code と Codex のトランスクリプト索引。cwd、移動済みディレクトリ、ファイル言及から
  過去の対話をプロジェクトへ対応づける。サブエージェント由来の対話を除外し、索引はメモリだけに置く。
- カードから開く詳細ペイン。HANDOFF の冒頭、過去のセッション一覧、xterm.js の端末を表示する。
- 埋め込みコンソール。最新の Claude セッションを自動 resume し、別の Claude/Codex セッションや
  ログインシェルへ切り替えられる。ペインを閉じても PTY を維持して再接続できる。
- `projstat sessions [-json]` と `projstat classify [-json]`。トランスクリプト索引と分類根拠を、
  サーバを起動せず確認できる。
- `projstat audit [-json]`。`projects.toml` と指示ファイルの差分を `both`、
  `discovered_only`、`configured_only` に分け、親子プロジェクトや重複マーカーも
  ファイルを書き換えずに確認できる。
- スキャンルート配下の `CLAUDE.md` と `AGENTS.md` を、深さと大文字小文字にかかわらず
  検出するプロジェクト探索。親子の両方にマーカーがあれば、両方を別プロジェクトにする。
- `[settings.terminal]` と `[settings.transcripts]`。端末の無効化・上限・無操作回収時間と、
  会話タイトルの表示可否を設定できる。

### 変更

- サーバはリクエストの中でスキャンしなくなった。起動時にキャッシュを温め、1秒ごとに stat の指紋を
  取り、動いたプロジェクトだけを再計算する。git の起動は1プロジェクトあたり5プロセスから、定常状態で
  2プロセスへ減らし、`GIT_OPTIONAL_LOCKS=0` と3秒のタイムアウトを付けた。
- SIGINT/SIGTERM または HTTP サーバの異常終了時は、全 PTY の子プロセスを回収してから終了する。
- 同じセッションの並行した端末作成を1件へ集約し、カードの切り替え中に新規作成された不要な端末を
  操作ごとの cleanup lease 集合で条件付き回収する。他タブの操作や接続済みの端末は終了しない。埋め込み端末を
  利用できない環境では、コピー可能な手動再開コマンドを表示する。
- 除外済みのサブエージェント用トランスクリプトも更新時刻でキャッシュし、定期更新で読み直さない。
- 有効なプロジェクト一覧を、`projects.toml` の明示登録と指示ファイルによる検出の和集合にした。
  パスが重なる場合は設定側の名前、カテゴリ、ステージ上書きを保持する。
- 指示ファイルの検出は起動時に1回行い、追加・削除は projstat の再起動後に反映する。
- `docs/ARCHITECTURE.md` を走査・イベント・索引・端末の四層構造へ改訂した。
- `progress.md` のチェックボックス形式と説明後の完了状態を認識し、README の完成判定を明示的な
  ステータス行・見出しへ限定した。spec とコードが共存するプロジェクトは実装中として扱う。

### 削除

- **破壊的変更** — ステージ判定の確信度を廃止した。`/api/projects`、SSE、
  `projstat classify -json` から `confidence` フィールドが消え、CLIと画面からも表示・フィルターが無くなる。
- **破壊的変更** — 初回起動時の `projects.toml` 自動生成を廃止した。設定ファイルが無い場合は、
  既定設定と指示ファイルの検出結果だけで起動する。
- **破壊的変更** — `projects.toml` の `summary_cmd` を廃止した。設定に残っていても黙って無視される。
- **破壊的変更** — `internal/enrich`（LLM 要約とそのキャッシュ）を削除した。Claude で触っていない
  プロジェクトには要約が構造的に生成されず、キャッシュ `projstat/.cache/summaries.json` も
  使われなくなる。残っていても害はないので、不要なら手で削除してよい。

### セキュリティ

- Host ヘッダを検証するようにした。待ち受けは元から `127.0.0.1` のみだが、これが無いと任意の Web
  ページが DNS 名を `127.0.0.1` へ向けてプロジェクト一覧を読み出せた。
- イベントログに会話由来のデータを書かない。載せるのはイベント名・時刻・セッションID・プロンプトID・
  作業ディレクトリ・ブランチ名だけで、ディレクトリは 0700、ファイルは 0600 で作る。
- 端末 API と WebSocket に 32 バイトのトークンと Origin 検証を追加した。トークンは状態ディレクトリへ
  0600 で保存し、ブラウザでは URL から `sessionStorage` へ移す。
- ブラウザから cwd を受け取らず、プロジェクトキーから設定済みパスを解決する。セッション ID は
  シェル文字列へ連結せず位置パラメータで渡し、オプションとして解釈される先頭 `-` も拒否する。
- 明示プロジェクトの空パス、絶対パス、`..` セグメント、正規化後の重複、
  シンボリックリンク経由のルート外脱出を拒否する。マーカー検出ではディレクトリリンクを
  追跡せず、端末を含むすべての機能が同じ有効プロジェクト一覧を使う。

### 依存

- PTY 管理に `github.com/creack/pty`、WebSocket に `github.com/coder/websocket` を追加した。
- xterm.js 5.5.0 と addon-fit 0.10.0 を MIT ライセンスとともにバイナリへ同梱した。

## [0.1.1] — 2026-06-26

リリースアーカイブの命名を分かりやすく直し、ドキュメントを共通規約にそろえた版。

### 追加

- `CHANGELOG.md` を新設した。

### 変更

- リリースアーカイブ名の OS 表記を `darwin` から `macos` へ変更した。macOS 版は `projstat_0.1.1_macos_arm64.tar.gz` になる。
- README のバッジを version / license / platform / languages の順に並べ替え、Go バッジにロゴを付けた。
- README の図を ASCII アートから mermaid 記法へ置き換えた。

### 削除

- `CONTRIBUTING.md` と `SECURITY.md` を削除し、貢献とぜい弱性報告の導線を GitHub Issues に集約した。

## [0.1.0] — 2026-06-25

最初の公開リリース。複数のローカルプロジェクトを企画中・コーディング中・完成済の3レーンへ自動分類する単一バイナリの Web ダッシュボード。superpowers の specs/plans、SDD 進捗、git 履歴、ソースコードの有無からステージと確信度を推定する。待ち受けは `127.0.0.1` のみで、外部への送信はしない。

### 追加

- ステージ判定とサブステージ、確信度つきのダッシュボード。
- `projects.toml` の自動生成と手編集サポート。
- 任意の LLM 要約コマンドと抜粋ハッシュによるキャッシュ。
- macOS arm64、Windows と Linux の amd64/arm64 向けリリースバイナリ。

[0.2.0]: https://github.com/4ltena/projstat/compare/v0.1.1...v0.2.0
[0.1.1]: https://github.com/4ltena/projstat/compare/v0.1.0...v0.1.1
[0.1.0]: https://github.com/4ltena/projstat/releases/tag/v0.1.0
