# アーキテクチャ

projstat は「ディレクトリ群をスキャン → シグナル収集 → 分類 →（任意で）要約 → JSON 配信 →
ブラウザで描画」という一方向のパイプラインで動く。状態を持たず、リクエストごとに
ファイルシステムを読み直す。

## 全体のデータフロー

```
                         main.go
                            │ resolveRoot() / config.Load() ← 起動時に1回だけ実行
                            ▼
   ┌────────────────────────────────────────────────────────┐
   │ internal/server  (HTTP, 127.0.0.1)                      │
   │   GET /api/projects                                     │
   │     for each project:  ← config は保持済み、再読み込みなし │
   │        scan.Collect(dir) ──► model.Signals  (生の証拠)   │
   │        classify.Classify  ──► model.Result  (段階+確信度) │
   │        enrich.Summarize   ──► 一言サマリ（任意）          │
   │     => []model.Project を JSON で返す                     │
   │   GET /api/meta        ─ バージョン / コミット / 日付      │
   │   GET /            ─ web/ の埋め込み UI を配信            │
   └────────────────────────────────────────────────────────┘
                            │ fetch("/api/projects")
                            ▼
                   web/app.js → 3レーンのカンバンを描画
```

設定（`config.Config`）は起動時に1回だけ `config.Load` で読み込まれ、サーバが保持する。
リクエストごとに `projects.toml` の再読み込みや再生成は行わない。
ブラウザ描画とサーバ処理の唯一の境界は `/api/projects` が返す `[]model.Project` の JSON。

## ルートの解決 (`resolveRoot`)

スキャン対象のルートは次の優先順で決まる（`main.go`）:

1. `-root <dir>` フラグ（最優先）
2. 環境変数 `PROJSTAT_ROOT`
3. バイナリの親ディレクトリ名が `projstat` の場合のみ、その親の親ディレクトリ
4. カレントワーキングディレクトリ

> **注意**: 解決されたルートが `$HOME` と一致する場合（明示的な指定でない場合のみ）、
> projstat は意図しない大量スキャンを防ぐため**起動を拒否**し、`-root` または
> `PROJSTAT_ROOT` での明示を求める。

主要なフラグ: `-root <dir>`（スキャンルート）、`-no-browser`（ブラウザ自動起動を抑制）、
`-version` / `-v`（バージョン表示して終了）。

`projects.toml` はルート直下に、要約キャッシュは `<root>/projstat/.cache/summaries.json` に置く。

## 設定 (`internal/config`)

- `Load(tomlPath, root)` — `projects.toml` があれば読み、無ければ `Generate(root)` で生成して
  書き出す。`port` 未指定時は既定 `7777` を補う。
- `Generate(root)` — ルートを1〜2階層スキャン。`hasMarker` がプロジェクトマーカー
  （`.git`, `go.mod`, `package.json`, `Cargo.toml`, `pyproject.toml`, `requirements.txt`,
  `README.md`, `docs/superpowers`, `.superpowers`, `CLAUDE.md` 等）の有無を判定する。
  マーカーを持つトップレベルディレクトリはプロジェクト、持たないものはカテゴリ扱いで
  直下の子をスキャンする。`skipDir` が `.git`/`.cache`/`node_modules`/隠しディレクトリを除外。

## シグナル収集 (`internal/scan`)

`Collect(absDir)` が1プロジェクト分の生の証拠 `model.Signals` を組み立てる。内訳:

| ソース | 収集内容 |
|---|---|
| `docs/superpowers/specs`, `.../plans` | `*.md` の本数と、ファイル名に埋め込まれた最大日付 (`countDatedMarkdown`) |
| `.superpowers/sdd/progress.md` | タスク総数・完了数・全完了/マージ可フラグ (`ParseProgress`) |
| `.superpowers/sdd/finalfix-report.md` | 存在の有無 |
| git (`scan/git.go`) | リポジトリか・コミット数・最終コミット時刻・ブランチ・dirty |
| マニフェスト / 拡張子 | 言語ラベルと「コード持ち」判定 |
| `README.md` | 存在と「完成」系キーワード（done/complete/released）の有無 |
| `CLAUDE.md` | 存在（実プロジェクトの強いシグナル） |

### git シグナル (`GitSignals`)

`git rev-parse --show-toplevel` が**対象ディレクトリ自身**を指すときだけ、そのプロジェクトの
リポジトリとみなす（親リポジトリのサブディレクトリを誤検出しないよう、シンボリックリンクを
解決して比較）。コミット数・最終コミット時刻・ブランチ・`status --porcelain` の dirty を取る。
リポジトリでなければ全フィールド0で返し、呼び出し側は「失敗」ではなく「無し」として扱う。

### 進捗のパース (`ParseProgress`)

`Task 3: complete`／`- Task 3 (decompose): in-progress` のような行を正規表現で拾い、
タスク番号→最新状態（同じ番号が複数回出たら最後が勝ち）に集約して総数・完了数を数える。
本文に `ALL TASKS COMPLETE` があれば `AllComplete`、`ready to merge = yes` があれば
`ReadyToMerge` を立てる。

### マニフェスト非依存のコード検出 (`detectLooseCode`)

`go.mod` 等のマニフェストが無くても、トップレベルのソースファイル（`.go`/`.js`/`.py`/…、
`extLang` で定義）やブラウザ拡張の `manifest.json` を見つければコード持ちとみなす。
トップレベルに無ければ `src/`・`core/` 等の直下まで1階層だけ降りて探す（`docs`/`build`/
`node_modules`/`vendor` などは除外）。これが無いと、既製の小ツールが「①アイデア」へ
誤分類されるのを防ぐ。

## 分類 (`internal/classify`)

`Classify(signals, nowUnix)` は純関数で、`classifyBase` のルールを **完成 → コーディング →
企画** の優先順で評価し、最後に確信度のフロアを適用する。

### サブステージ

```
① アイデア      ② 企画書ドラフト  ③ プラン確定
④ 実装中        ⑤ 最終レビュー・マージ前
⑥ 完成          ⑦ 運用・メンテ
```

### 主なルール（上から評価し最初に一致したもの）

1. **⑥/⑦ 完成** — progress があり全タスク完了、かつ feature ブランチでなく dirty でない。
   最近コミットがあれば ⑦（運用・メンテ）、なければ ⑥。確信度 **高**。
2. **⑥ 完成（推測）** — superpowers 成果物は無いがコード持ちで、README の完成キーワード、
   または「main 等で安定 (≠feature, ≠dirty) かつコミット5件以上」のとき。確信度 **低**。
3. **⑤ レビュー前** — progress で全完了だが feature ブランチ／dirty。確信度 **高**。
4. **④ 実装中** — progress があり未完了。確信度 **高**。
5. **④ 実装中** — plan があってコード持ち。確信度 **中**。
6. **④ 実装中（推測）** — 成果物は無いがコード持ち。確信度 **低**
   （設計上「①アイデア」はコード無しに限るため、コード持ちはここへ落とす）。
7. **③ プラン確定** — plan がある。確信度 **高**。
8. **② 企画書ドラフト** — spec がある。確信度 **高**。
9. **① アイデア** — コード・spec・plan のいずれも無い。確信度 **低**。

`idleSeconds = 21日`。最終コミットがこれより新しければ「最近アクティブ」とみなし ⑦ に振る。

### 確信度フロア

`classifyBase` が **低** を返しても、`HasCode` または `HasClaudeMd` が真なら **中** へ
引き上げる。これにより、既定で非表示になる「低」には、コードも `CLAUDE.md` も無い真に
手掛かりのないものだけが残る。

### 手動上書き

`projects.toml` の `stage_override`（`planning`/`coding`/`done`）が指定されていれば、
分類結果を上書きしてサブステージは各段階の既定ラベル（`DefaultSubStage`）に、確信度は
**高** に固定する。設定パスが実在しないプロジェクトは「不明（要確認）」＋確信度低で返す。

## 要約 (`internal/enrich`)

`Summarize(key, excerpt)` は、`summary_cmd` が空、または抜粋が空なら何もしない。
抜粋の SHA-256 先頭8バイトをハッシュ化し、`key`（プロジェクトパス）でキャッシュ済みかつ
ハッシュ一致なら再実行を省く。未ヒット時は抜粋を一時ファイルに書き、`summary_cmd` の
`{file}` をそのパスに置換して `sh -c` で実行、標準出力を要約として保存する。コマンド失敗時は
空文字（＝サマリ無し）。キャッシュは `summaries.json` に JSON で永続化。

## UI (`web/`)

`web/embed.go` が `//go:embed` で `index.html`・`style.css`・`app.js` をバイナリに同梱。
`app.js` は `/api/projects` を fetch し、stage ごとの3レーンへカード化する。`render` は
フィルタ文字列・「低を表示」チェックで絞り込み、最終アクティビティ降順で並べる。
すべての挿入値は `esc()` で HTML エスケープしてから描画する。

## テスト

各パッケージに `_test.go` がある。`classify` は純関数なのでテーブル駆動で網羅し、`scan` は
一時ディレクトリに本物の git リポジトリやファイルを作って検証する。

```bash
go test ./...
```
