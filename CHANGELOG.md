# 変更履歴

このプロジェクトの変更点を記録する。書式は [Keep a Changelog](https://keepachangelog.com/ja/1.1.0/) に従い、バージョン番号は [セマンティックバージョニング](https://semver.org/lang/ja/) を採用する。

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
