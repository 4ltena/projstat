# アーキテクチャ

projstat は二層構造で動く。**走査層**（`config` → `scan` → `classify`）がプロジェクトの母集合と
段階を決め、**イベント層**（`hook` → `eventstore` → `session`）がそこにセッションの現在状態を
重ねる。イベントは段階判定に一切書き込まない。段階の供給源は走査層だけである。

状態の所有者は3つあり、それぞれ再計算の契機が違う。

| 状態 | 所有者 | 再計算の契機 |
|---|---|---|
| 設定（`projects.toml`） | サーバのメモリ | 起動時に1回だけ |
| プロジェクトの段階 | サーバのキャッシュ（`internal/server/cache.go`） | 1秒ごとの stat 指紋の変化と、30秒ごとの全件スイープ |
| セッションの状態 | イベントログ（追記専用 JSONL） | 1秒ごとにログを読み直して導出 |

サーバはイベントログを**読むだけ**で、書かない。書くのは `projstat hook` を名乗るフックプロセス
だけである。この分離により、ダッシュボードが起動していなくてもイベントは失われず、フックが
失敗してもダッシュボードは段階判定を続ける。

## 二層のデータフロー

```mermaid
flowchart TB
    subgraph SCAN["走査層 — 母集合と段階を決める"]
        cfg["config.Load — projects.toml"] --> sc["scan.Collect — git / progress.md / コード"]
        sc --> cl["classify.Classify — 段階・サブステージ・確信度"]
    end
    subgraph EVENT["イベント層 — セッション状態を注釈する"]
        cc["Claude Code"] -- フック実行 --> hk["projstat hook"]
        hk --> es["eventstore — 時刻で分割した追記専用 JSONL"]
        hk --> dn["desktopnotify — OS のバナー"]
        es --> se["session.Derive — 読み出し時に状態を導出"]
    end
    cl --> cache["server.cache — 指紋つきのプロジェクト表"]
    se --> cache
    cache --> api["/api/projects, /api/sessions, /api/stream"]
    api --> ui["web/app.js — セッションビュー / プロジェクトビュー"]
```

ブラウザとサーバの境界は `/api/projects` が返す `[]model.Project` と、`/api/sessions` が返す
セッション一覧の2つ。`/api/stream` は両方をまとめた1つの JSON を SSE で流す。

## 走査層

### ルートの解決 (`resolveRoot`)

スキャン対象のルートは次の優先順で決まる（`main.go`）。

1. `-root <dir>` フラグ（最優先）
2. 環境変数 `PROJSTAT_ROOT`
3. バイナリの親ディレクトリ名が `projstat` の場合のみ、その親の親ディレクトリ
4. カレントワーキングディレクトリ

> **注意**: 解決されたルートが `$HOME` と一致する場合（明示的な指定でない場合のみ）、
> projstat は意図しない大量スキャンを防ぐため**起動を拒否**し、`-root` または
> `PROJSTAT_ROOT` での明示を求める。

主要なフラグは `-root <dir>`、`-no-browser`、`-version` / `-v`。`projects.toml` はルート直下に置く。
イベントログはルートの外、`PROJSTAT_HOME` か `os.UserConfigDir()/projstat` に置く。フックは
任意の作業ディレクトリから起動され、スキャンルートを知らないためである。

### 設定 (`internal/config`)

- `Load(tomlPath, root)` — `projects.toml` があれば読み、無ければ `Generate(root)` で生成して
  書き出す。`port` 未指定時は既定 `7777` を補う。
- `Generate(root)` — ルートを1〜2階層スキャン。`hasMarker` がプロジェクトマーカー
  （`.git`, `go.mod`, `package.json`, `Cargo.toml`, `pyproject.toml`, `requirements.txt`,
  `README.md`, `docs/superpowers`, `.superpowers`, `CLAUDE.md` 等）の有無を判定する。
  マーカーを持つトップレベルディレクトリはプロジェクト、持たないものはカテゴリ扱いで
  直下の子をスキャンする。`skipDir` が `.git`/`.cache`/`node_modules`/隠しディレクトリを除外。
- `ResolveProject(cwd, root, projects)`（`resolve.go`） — フックが報告した作業ディレクトリを
  設定済みプロジェクトへ写像する純関数。最長一致で選び、`filepath.Rel` でセグメント境界を
  検査するため `foo` が `foobar` に一致することはない。どのプロジェクトにも属さない cwd は
  捨て、件数だけ `/api/meta` に出す。
- `LoadNotify(path)` — 通知設定。壊れた設定ファイルがフックの通知を止めてはならないので、
  どんな失敗でも既定値へ落ちてエラーを返さない。

### シグナル収集 (`internal/scan`)

`Collect(absDir)` が1プロジェクト分の生の証拠 `model.Signals` を組み立てる。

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

git の起動は1プロジェクトあたり5プロセスから、定常状態で2プロセスへ減らした。
`status --porcelain=v2 --branch` でブランチと dirty を、`log -1 --format=%H %ct` で HEAD の SHA と
最終コミット時刻を取る。コミット数の `rev-list --count` は HEAD の SHA をキーにプロセス内へ
キャッシュするため、HEAD が動かない限り再実行しない。したがって HEAD が動いた直後だけ3プロセス、
以降は2プロセスになる。

実装上の約束が3つある。

- **`GIT_OPTIONAL_LOCKS=0` をすべての実行に付ける。** これが無いと `status` が `.git/index` を
  書き戻す。サーバは `.git/index` の stat を指紋に含めているので、観測そのものが指紋を動かし、
  際限のない再スキャンのループに入る。Claude Code との `index.lock` の奪い合いも起きる。
- **3秒のタイムアウト**（`exec.CommandContext` と `cmd.WaitDelay`）。行き詰まったリポジトリは
  カード1枚を劣化させてよいが、盤全体を止めてはならない。
- **リポジトリ判定は `os.Lstat(dir/.git)`。** `.git` がそのディレクトリ直下に無ければ git を
  1回も起動しない。親リポジトリのサブディレクトリを自分のリポジトリと誤検出することもない。

### 分類 (`internal/classify`)

`Classify(signals, nowUnix)` は純関数で、`classifyBase` のルールを **完成 → コーディング →
企画** の優先順で評価し、最後に確信度のフロアを適用する。

```
① アイデア      ② 企画書ドラフト  ③ プラン確定
④ 実装中        ⑤ 最終レビュー・マージ前
⑥ 完成          ⑦ 運用・メンテ
```

主なルールは上から評価し、最初に一致したものを採る。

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

`classifyBase` が **低** を返しても、`HasCode` または `HasClaudeMd` が真なら **中** へ引き上げる。
これにより、既定で非表示になる「低」には、コードも `CLAUDE.md` も無い真に手掛かりのないものだけが
残る。`projects.toml` の `stage_override`（`planning`/`coding`/`done`）があれば分類結果を上書きし、
サブステージは各段階の既定ラベル（`DefaultSubStage`）に、確信度は **高** に固定する。設定パスが
実在しないプロジェクトは「不明（要確認）」と確信度低で返す。

## イベント層

### フック実行契約

`projstat hook` は Claude Code から同期的に呼ばれる。守る約束は3つで、いずれも破ると
Claude Code の動作そのものを壊す。

- **常に終了コード0で終わる。** `exit 2` は Stop / UserPromptSubmit / PreToolUse をブロックする
  制御信号として解釈される。Go の未捕捉 panic は終了コード2で終わるため、`runHook` は名前つき
  戻り値と `defer recover()` で panic を 0 に吸収し、すべての error 分岐も 0 を返す。
- **標準出力に1バイトも書かない。** 終了コード0の stdout は JSON の制御指示として解析され、
  SessionStart と UserPromptSubmit では Claude のコンテキストへ注入される。診断は stderr のみ。
- **会話由来のデータをディスクへ書かない。** `last_assistant_message`、プロンプト本文、
  `tool_input`、`tool_response`、`transcript_path` はイベントに載せない。通知の本文へ
  メモリ上から載せるのは可。

入力は stdin の JSON で、`io.LimitReader` により 1 MiB で打ち切る。イベント名はペイロードの
`hook_event_name` ではなく `--event` フラグから取る。サブエージェント（`agent_id` を持つ
ペイロード）は記録しない。`settings.json` へ登録するエントリは `async: true`、`timeout: 5`。

### イベントストア (`internal/eventstore`)

`event.Event` は載せてよいものだけを列挙したホワイトリストである。`v` / `ev` / `ts` / `sid` /
`pid`（プロンプトID）/ `cwd` / `br`（ブランチ名）/ `src` / `reason` / `tool` / `mtype`。
スキーマ版は `event.SchemaVersion = 1` で、全レコードに書き込む。

不変条件は4つ。

- **時刻でセグメントに分割する。** セグメント名は `20060102-15.jsonl`（UTC の1時間単位）。
  書き手はイベントの時刻からセグメント名を決め、`O_APPEND` で開き、1レコードを**1回の
  `Write`** で書いて閉じる。ロックは取らない。
- **rename しない。書き換えない。** 活きているログを rename で置き換えるとデータが黙って消える。
  rename より前にファイルを開いた書き手は、unlink されたままの inode へ書き続ける。書き込みは
  成功し、プロセスは 0 で終わり、イベントだけが消える。時刻で分割すればこの競合は同期ではなく
  消滅させられる。保持期間の適用は過去のセグメントを**丸ごと削除**するだけで、現役のセグメントに
  触れることはない。
- **1レコードは 4096 バイト以下**（`event.MaxLineBytes`）。小さなバッファに対する `O_APPEND`
  付きの `write(2)` は、ローカルファイルシステム上で他の書き手と交錯しない。この上限がロック無しの
  安全性を支えている。上限を超えるレコードは捨てず、フィールド単位で切り詰める。長いブランチ名を
  失うのは許容できるが、イベントを失うのは許容できない。
- **読み手は最後の改行までしか消費しない。** `ParseSegment` は `bytes.LastIndexByte` で最後の
  `\n` を探し、そこまでを解析して `consumed` を返す。書きかけの末尾行を半端に読むことがない。

ディレクトリは 0700、ファイルは 0600。一時ファイルにも `os.Chmod(0o600)` を明示し、umask に
依存しない。

### 状態の導出 (`internal/session`)

`Derive(events, now)` は純関数で、I/O を持たない。イベントを時刻で安定ソートし、セッションID
ごとに畳み込んで現在状態を出す。状態を保存する場所はどこにも無く、読むたびに作り直す。

| 状態 | 意味 |
|---|---|
| `blocked` | 人間待ち。権限プロンプト、入力要求 |
| `failed` | API エラーでターンが死んだ |
| `waiting` | Claude が止まった。人間の手番 |
| `running` | Claude が作業中 |
| `idle` | 開いているが何も走っていない |
| `unknown` | ターンが開いたまま終端しなかった |

`StaleSeconds = 900` は、沈黙したまま `running` でいられる上限。開いたツール呼び出しはこの判定から
除外する。30分のテスト実行は行き詰まったセッションではない。`GCSeconds = 12時間` を過ぎて触られ
なかったセッションは盤から消える。並び順は緊急度で、`blocked` < `failed` < `waiting` < `running` <
`idle` < `unknown`。

### 通知 (`internal/desktopnotify`)

OS ごとにコマンドを組み立てて発火する。macOS は `osascript` の `display notification`、Linux は
`notify-send`、Windows は PowerShell のトースト。macOS 経路は AppleScript のリテラルを組み立てる
ため、バックスラッシュを先に、引用符を後にエスケープする。順序を逆にすると、自分がエスケープした
バックスラッシュを二重に壊す。

`notify_cmd` を設定すると OS 判定より前にそちらを採る。コマンドは `goos` を見ずに `sh -c` へ
渡すため、この経路は `sh` のある環境専用である（Windows には `cmd /C` の分岐が無い）。

通知のタイトルと本文はコマンド文字列に置換しない。`desktopnotify.Env` が `PROJSTAT_TITLE` /
`PROJSTAT_BODY` / `PROJSTAT_SOUND` として環境変数に載せ、利用者のコマンドがそれを読む。本文には
Claude の応答が載るため、文字列置換にすると応答に含まれる引用符が利用者のクオートを抜け出し、
応答テキストを踏み台にした任意コマンド実行になる。環境変数で渡せばシェルがこちらのデータを
再解釈しないので、注入の経路そのものが存在しない。

何を通知するかは `config.NotifyConfig.ShouldNotify` が決める。`Stop` は `min_turn_seconds`
（既定30秒）より短いターンでは黙る。確認の問い返しもプランの提案も `Stop` で終わるため、実際に
待たされたターンだけを知らせる。`SessionEnd` は `reason` が `clear` か `resume` なら黙る。
`/clear` と `/resume` でセッションは終わるが、作業は続いている。

### フック登録 (`internal/hooksetup`)

`~/.claude/settings.json` を `map[string]json.RawMessage` として読み、自分の所有しないエントリは
**バイト単位でそのまま書き戻す**。型付き struct へ往復させる実装のほうが単純だが、それは誤りである。
実在する settings.json は公開スキーマに書かれていないキーを持ち（git のガードに付く条件の `if` が
その一例）、それらは marshal で消える。利用者の安全装置を黙って解除することになる。所有判定は
コマンド文字列が `projstat hook` を含むかどうかで行う。書き込み前に必ずバックアップを取る。

## サーバ (`internal/server`)

サーバはリクエストの中でスキャンしない。再計算を所有するのは `Start` である。

| 契機 | 何をするか |
|---|---|
| 起動時 | 全プロジェクトを計算してキャッシュを温める（8ワーカー） |
| 1秒ごと | stat 指紋を取り、動いたプロジェクトだけ再計算（4ワーカー） |
| 1秒ごと | イベントログを読み直してセッションを導出 |
| 30秒ごと | 指紋を無視して全件を再計算（8ワーカー） |
| 1時間ごと | 保持期間を過ぎたセグメントを削除 |

指紋は stat だけで作る（`server.Fingerprint`）。見るのはプロジェクトのディレクトリ自身と、
`.superpowers/sdd/progress.md`、`.superpowers/sdd/finalfix-report.md`、`docs/superpowers/specs`、
`docs/superpowers/plans`、`.git/HEAD`、`.git/index`、`README.md`。分類を変えうるのはこれだけで、
stat の費用は fork+exec の隣では無視できる。

git をホットパスから追い出した理由はここにある。1プロジェクトの再計算には git プロセスが2つ、
約25ms かかる。これを1秒ティックで全件に対して行うとティックを食い潰す。29リポジトリの実測で
約0.7秒だった。だから**ティックは stat し、指紋が動いたものだけが再計算を得る**。

再計算が1件でも起きれば `publish()` がスナップショットを SSE へ流す。`broadcast.Hub` の送信は
完全に非ブロッキングで、購読者ごとのバッファは1。詰まっている購読者に対しては古いフレームを捨てて
最新を入れ直す。遅い購読者がサーバを止めることはない。

エンドポイントは `/api/projects`、`/api/sessions`、`/api/stream`（SSE）、`/api/meta`。待ち受けは
`127.0.0.1` のみで、さらに Host ヘッダが loopback かを検証する。これが無いと、任意の Web ページが
DNS 名を `127.0.0.1` へ向けるだけで利用者のプロジェクト一覧を読み出せてしまう。`/api/stream` は
長寿命の接続なので `WriteTimeout` は設定しない。設定すれば接続が切れる。

## UI (`web/`)

`web/embed.go` が `//go:embed` で `index.html`・`style.css`・`app.js` をバイナリに同梱する。
ビューは2つあり、タブで切り替える。

- **セッションビュー** — いま動いているセッションを緊急度順に並べる。静かなグループ
  （`idle` と `waiting` だけで2件以上）は1行に畳む。`blocked` や `running` を含むグループは畳まない。
- **プロジェクトビュー** — 従来の3レーンのカンバン。フィルタ文字列と「低を表示」で絞り込み、
  最終アクティビティの降順で並べる。イベントはレーンにも並び順にも影響せず、生きたセッションを
  持つカードに LIVE バッジが付くだけである。

すべての挿入値は `esc()` で HTML エスケープしてから描画する。

## テスト

各パッケージに `_test.go` がある。`classify` と `session` は純関数なのでテーブル駆動で網羅し、
`scan` と `eventstore` は一時ディレクトリに本物の git リポジトリやファイルを作って検証する。
イベントストアの並行追記は 16 個の goroutine を実際に走らせ、行が裂けないことを確かめている。

```bash
go test ./...
```
