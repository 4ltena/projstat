# 変更履歴

このプロジェクトの変更点を記録する。書式は [Keep a Changelog](https://keepachangelog.com/ja/1.1.0/) に従い、バージョン番号は [セマンティックバージョニング](https://semver.org/lang/ja/) を採用する。

## [Unreleased]

Claude Code のフックからイベントを受け取り、セッションの現在状態を盤に映すようにした。人間の介入が
必要になった瞬間にはデスクトップ通知を出す。あわせて、リクエストのたびに git を起動していた設計を
やめ、stat の指紋が動いたプロジェクトだけを再計算するようにした。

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

### 変更

- サーバはリクエストの中でスキャンしなくなった。起動時にキャッシュを温め、1秒ごとに stat の指紋を
  取り、動いたプロジェクトだけを再計算する。git の起動は1プロジェクトあたり5プロセスから、定常状態で
  2プロセスへ減らし、`GIT_OPTIONAL_LOCKS=0` と3秒のタイムアウトを付けた。
- `docs/ARCHITECTURE.md` を二層構造（走査層とイベント層）の記述へ全面改訂した。

### 削除

- **破壊的変更**: `projects.toml` の `summary_cmd` を廃止した。設定に残っていても黙って無視される。
- **破壊的変更**: `internal/enrich`（LLM 要約とそのキャッシュ）を削除した。Claude で触っていない
  プロジェクトには要約が構造的に生成されず、キャッシュ `projstat/.cache/summaries.json` も
  使われなくなる。残っていても害はないので、不要なら手で削除してよい。

### セキュリティ

- Host ヘッダを検証するようにした。待ち受けは元から `127.0.0.1` のみだが、これが無いと任意の Web
  ページが DNS 名を `127.0.0.1` へ向けてプロジェクト一覧を読み出せた。
- イベントログに会話由来のデータを書かない。載せるのはイベント名・時刻・セッションID・プロンプトID・
  作業ディレクトリ・ブランチ名だけで、ディレクトリは 0700、ファイルは 0600 で作る。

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

[0.1.1]: https://github.com/4ltena/projstat/compare/v0.1.0...v0.1.1
[0.1.0]: https://github.com/4ltena/projstat/releases/tag/v0.1.0
