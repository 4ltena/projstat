# アーキテクチャ

projstat は四層構造で動く。**走査層**（`config` → `scan` → `classify`）がプロジェクトの母集合と
段階を決め、**イベント層**（`hook` → `eventstore` → `session`）が現在のセッション状態を重ねる。
**索引層**（`transcript`）は Claude/Codex の過去の対話をメモリ上でプロジェクトへ対応づけ、
**端末層**（`term`）は生きている PTY とスクロールバックを所有する。イベント・索引・端末の各層は
段階判定に書き込まない。段階の供給源は走査層だけである。

状態の所有者は5つあり、それぞれ再計算の契機が違う。

| 状態 | 所有者 | 再計算の契機 |
|---|---|---|
| 有効プロジェクト一覧（明示設定 ∪ 指示ファイル） | サーバのメモリ | 起動時に1回だけ |
| プロジェクトの段階 | サーバのキャッシュ（`internal/server/cache.go`） | 1秒ごとの stat 指紋の変化と、30秒ごとの全件スイープ |
| セッションの状態 | イベントログ（追記専用 JSONL） | 1秒ごとにログを読み直して導出 |
| 過去の対話の索引 | サーバのメモリ | 起動時と5秒ごと。`(path, mtime, size)` が変わったファイルだけ再読込 |
| 生きている端末 | `term.Manager` のメモリと子プロセス | API 操作、子の終了、5秒ごとの無操作回収、サーバ停止 |

サーバはイベントログを**読むだけ**で、書かない。書くのは `projstat hook` を名乗るフックプロセス
だけである。この分離により、ダッシュボードが起動していなくてもイベントは失われず、フックが
失敗してもダッシュボードは段階判定を続ける。

## 四層のデータフロー

```mermaid
flowchart TB
    subgraph SCAN["走査層 — 母集合と段階を決める"]
        cfg["config — projects.toml ∪ CLAUDE.md / AGENTS.md"] --> sc["scan.Collect — git / progress.md / コード"]
        sc --> cl["classify.Classify — 段階・サブステージ"]
    end
    subgraph EVENT["イベント層 — セッション状態を注釈する"]
        cc["Claude Code"] -- フック実行 --> hk["projstat hook"]
        hk --> es["eventstore — 時刻で分割した追記専用 JSONL"]
        hk --> dn["desktopnotify — OS のバナー"]
        es --> se["session.Derive — 読み出し時に状態を導出"]
    end
    subgraph INDEX["索引層 — 過去の対話を読み取り専用で対応づける"]
        ct["~/.claude/projects / ~/.codex/sessions"] --> ti["transcript.Index — cwd / 移動 / ファイル言及"]
    end
    subgraph TERM["端末層 — PTY の寿命を所有する"]
        tm["term.Manager — 上限 / scrollback / 回収"] --> pty["Claude / Codex / login shell"]
    end
    cl --> cache["server.cache — 指紋つきのプロジェクト表"]
    se --> cache
    cache --> api["読み取り API / SSE"]
    ti --> api
    api --> ui["web/app.js — 盤 / 詳細ペイン"]
    ui -->|"Bearer token + Origin"| tm
    tm -->|"base64 JSON over WebSocket"| ui
```

読み取り境界は `/api/projects`、`/api/sessions`、`/api/transcripts`、`/api/handoff` である。
`/api/stream` はプロジェクトと現在セッションをまとめた JSON を SSE で流す。プロセスを起こす
`/api/term` と端末 WebSocket だけは、読み取り API より強いトークンと Origin の境界を持つ。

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

- `projects.toml` は任意である。あれば読み、無ければ既定設定を使う。起動と監査は
  設定ファイルの作成・更新を行わない。`port` 未指定時は既定 `7777` を補う。
- マーカー検出はルート配下を再帰的に走査し、直下に `CLAUDE.md` または `AGENTS.md` が
  あるフォルダをプロジェクトにする。ファイル名のASCII大文字小文字は区別せず、親で
  見つけても子孫の走査を続ける。ルート自身は候補にしない。
- ディレクトリのシンボリックリンクは追跡しない。マーカーファイル自体がシンボリック
  リンクの場合は、参照先が通常ファイルなら認識し、壊れたリンクなどは警告にする。
- 固定の除外対象は `.git`、`.claude`、`.codex`、`.worktrees`、`node_modules`、
  `vendor`、`dist`、`build`、`target`、`.cache`、`.venv`、`venv` である。それ以外の
  隠しフォルダや、`projstat` という名前は除外しない。
- 有効一覧は `projects.toml` の明示プロジェクトと検出結果の和集合である。同じパスは
  1件に統合し、設定側の `name`、`category`、`stage_override` を優先する。
- 検出だけの項目は、フォルダ名を `name`、相対パスの先頭セグメントを `category` に
  使う。ルート直下なら `category` は空になる。`path` はルートからの正規化した
  相対パスである。
- 明示パスは空文字、`.`、絶対パス、生の `..` セグメント、シンボリックリンクを
  解決するとルート外へ出るパスを拒否する。正規化後のパスが重複する設定もエラーにする。
- `ResolveProject(cwd, root, projects)`（`resolve.go`） — フックが報告した作業ディレクトリを
  有効プロジェクトへ写像する純関数。最長一致で選び、`filepath.Rel` でセグメント境界を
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
| `README.md` | 存在と、ステータス行・見出し等に書かれた明示的な完成マーカー |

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

`Classify(signals, nowUnix)` は純関数で、分類ルールを **完成 → コーディング →
企画** の優先順で評価する。

```
① アイデア      ② 企画書ドラフト  ③ プラン確定
④ 実装中        ⑤ 最終レビュー・マージ前
⑥ 完成          ⑦ 運用・メンテ
```

主なルールは上から評価し、最初に一致したものを採る。

1. **⑥/⑦ 完成** — progress があり全タスク完了、かつ feature ブランチでなく dirty でない。
   最近コミットがあれば ⑦（運用・メンテ）、なければ ⑥。
2. **⑥ 完成（推測）** — superpowers 成果物は無いがコード持ちで、README の明示的な完成マーカー、
   または「main 等で安定 (≠feature, ≠dirty) かつコミット5件以上」のとき。
3. **⑤ レビュー前** — progress で全完了だが feature ブランチ／dirty。
4. **④ 実装中** — progress があり未完了。
5. **④ 実装中** — spec または plan があり、コードもある。
6. **④ 実装中（推測）** — 成果物は無いがコード持ち。設計上「①アイデア」は
   コード無しに限るため、コード持ちはここへ落とす。
7. **③ プラン確定** — plan がある。
8. **② 企画書ドラフト** — spec がある。
9. **① アイデア** — コード・spec・plan のいずれも無い。

`idleSeconds = 21日`。最終コミットがこれより新しければ「最近アクティブ」とみなし ⑦ に振る。

`projects.toml` の `stage_override`（`planning`/`coding`/`done`）があれば分類結果を上書きし、
サブステージは各段階の既定ラベル（`DefaultSubStage`）にする。設定パスが実在しない
プロジェクトは「不明（要確認）」として返す。

### 監査 (`projstat audit`)

監査は設定とマーカー検出を同じロジックで実行するが、起動用の有効一覧を返すだけでなく、
各パスを `both`、`discovered_only`、`configured_only` に分ける。`nested`、
`duplicate_markers`、パスの存在、走査中の警告も保持する。通常出力とJSON出力のどちらも
マーカーの本文、絶対パス、シンボリックリンクの参照先を出さず、ファイルを書き換えない。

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
ペイロード）は記録しない。`settings.json` へ登録するエントリは常に `matcher`（`Notification`
以外は `""`）を持ち、実行ファイルと `--event`/`--mtype` を1本の `command` 文字列（シェル形式）
にまとめ、`timeout: 5` で同期実行する。`args`/`async` フィールドは使わない — 同じファイル内で
実際に動いている他のフックと同じ形にすることが、何ヶ月も一度も発火しなかった不具合の修正
そのものである。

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

## 索引層 (`internal/transcript`)

索引層は Claude Code と Codex が既に保存しているトランスクリプトを読み、過去の対話を
起動時に確定した有効プロジェクトへ対応づける。索引はメモリにだけ存在し、ファイルの作成・更新・
削除を行わない。

### 入力形式と除外

- Claude Code は `~/.claude/projects/<slug>/<session-id>.jsonl` に書く。`slug` は cwd の `/` を
  `-` に置換した非可逆な値なので、ディレクトリ名からプロジェクトを復元しない。各レコード内の
  cwd を読む。`subagents/` 配下と、`entrypoint` が `sdk-py` / `sdk-cli` の対話を除外する。
- Codex は `~/.codex/sessions/YYYY/MM/DD/rollout-*.jsonl` に書く。先頭の `session_meta` から
  `id`、cwd、`thread_source`、`originator` を読む。`thread_source = subagent` と、`originator` が
  `Claude Code` / `codex_exec` の対話を除外する。resume に渡すのは親の `session_id` ではなく `id`。

タイトルは最初の人間の発話を空白で畳み、120文字で切る。ハーネスが挿入する
`<system-reminder>` 等のブロックは除く。`[settings.transcripts] titles = false` なら API は
タイトルを空にする。トランスクリプトの絶対パスは JSON に出さない。

### 対応づけとキャッシュ

対応づけは確からしさの順に3段で行う。

1. トランスクリプト内の cwd を `config.ResolveProject` へ渡す。
2. cwd がスキャンルート下の消滅済みディレクトリなら、一意な basename を持つ移動先を追う。
3. どちらでも決まらない場合だけ、本文に現れる有効プロジェクトのパスから最大3件を推定する。

`Index.Refresh` は `(path, mtime, size)` が変わったファイルだけを読み直す。有効プロジェクトのパス一覧が
変わった場合は、ファイルを再読込せず全セッションの対応づけだけをやり直す。サーバは起動前に1回
同期 refresh し、その後は5秒ごとに更新する。

## 端末層 (`internal/term`, `internal/server/term_api.go`, `internal/server/term_batch_api.go`)

端末層は projstat で唯一、子プロセスを起動する層である。読み取り専用 API と同じ境界では守れない。

### 脅威モデル

| 攻撃経路 | 防御 |
|---|---|
| 外部ホストからの直接接続 | `127.0.0.1` だけで待ち受ける |
| DNS リバインディング | Host ヘッダを loopback に限定する |
| 別オリジンからの端末 API 操作 | 32バイトのトークンと Origin 検証 |
| 別オリジンからの WebSocket | guard と `websocket.Accept` の両方で Origin を検証する。WebSocket は CORS とブラウザの同一オリジンポリシーだけでは拒否されない |
| 同一マシンの別プロセス | 状態ディレクトリの `token` を 0600 で保存し、端末 API の全経路で要求する |
| cwd を使った任意ディレクトリでの実行 | リクエストはプロジェクトキーだけを受け、サーバが有効一覧からパスを解決する |
| 一括操作での対象逸脱 | サーバがバッチ ID と端末 ID の所属を検証し、別バッチや個別端末への入力・停止を拒否する |

トークンは起動時に読み込むか生成し、ブラウザを開く URL に一度だけ載せる。UI はすぐに
`sessionStorage` へ移し、`history.replaceState` で URL から消す。REST は
`Authorization: Bearer`、ブラウザが任意ヘッダを付けられない WebSocket は `?t=` を使う。
端末を使わない場合は `-no-terminal` または `[settings.terminal] enabled = false` で端末 API 自体を
404にできる。

### コマンドと ID

セッション ID をシェル文字列へ連結しない。`sh -c script name arg` の位置パラメータ `$1` として渡す。

```text
claude: <shell> -lc 'exec claude --resume "$1"' projstat <session-id>
codex:  <shell> -lc 'exec codex resume "$1"' projstat <session-id>
shell:  <shell> -l
```

さらに ID を `^[A-Za-z0-9._][A-Za-z0-9._-]{0,127}$` で検証する。先頭の `-` を拒否するため、
エージェント側で別のコマンドラインオプションとして解釈されない。

### API と寿命

| API | 役割 |
|---|---|
| `POST /api/term` | プロジェクト・エンジン・任意のセッション ID から PTY を作る。同じ指定の生存 PTY があれば再利用する |
| `GET /api/term` | 生きている端末を列挙する |
| `GET /api/term/{id}/ws` | 64 KiB の末尾を再送し、入出力と resize を双方向に流す |
| `DELETE /api/term/{id}` | 指定した端末を終了する。`?lease=` 付きは未使用の新規端末だけを条件付きで回収する |
| `POST /api/term/batches` | プロジェクトキーの集合からバッチ専用ログインシェルを全件作成する |
| `GET /api/term/batches` | プロセス内で生存しているバッチと所属端末を列挙する |
| `POST /api/term/batches/{id}/input` | 指定した所属端末へ同じ入力を送り、端末ごとの結果を返す |
| `DELETE /api/term/batches/{id}` | 指定したバッチ専用端末だけを終了し、端末ごとの結果を返す |

入出力は任意のバイト列なので、WebSocket では base64 を載せた JSON フレームとして運ぶ。端末は
ペインやブラウザを閉じても生かし、再接続時にスクロールバックを再送する。
まだ一度も接続されていない端末では、`POST` ごとに独立した cleanup lease を発行し、集合で保持する。
古いブラウザ操作の条件付き `DELETE` は自分の lease だけを解放し、集合が空になった場合だけ端末を
終了する。WebSocket が先に接続すると集合全体を原子的かつ恒久的に無効化する。このため、別タブに
未応答の操作が残る場合や、いずれかのタブが接続済みの場合は、その端末を終了しない。条件付き
`DELETE` は、lease の解放だけなら 202、最後の lease とともに終了すれば 204、無効なら 409 を返す。

バッチ端末は詳細ペインの端末と別に作り、同じ `max` を共有する。要求全件を起動できる空きが無ければ
429 を返し、一部だけを起動したり既存端末を終了したりしない。起動途中で失敗した場合は、その要求で
作った端末をすべて回収してから失敗を返す。バッチ入力は最大16 KiBの任意バイト列で、改行を自動追加
しない。同じ入力を所属端末へ1回ずつ送り、成功と失敗を端末ごとに返す。HTTP の結果が不明でも再送は
しない。バッチの台帳はメモリだけに保持し、子プロセスの自然終了時に所属から外す。

| 事象 | 挙動 |
|---|---|
| 同時端末が既定8件に到達 | 既存端末を殺さず 429 を返す |
| バッチ全件分の空きが無い | 端末を1件も作らず、必要数と空き数を含む 429 を返す |
| バッチの起動途中で失敗 | その要求で起動した端末をすべて終了し、子の終了を待つ |
| 一括入力の一部が失敗 | 自動再送せず、端末ごとの結果を返す |
| 同じ指定の作成要求が並行 | `OpenOrGet` が作成と登録を直列化し、同じ PTY ID を返す |
| 作成中にブラウザが別のカードへ移動 | 自分の cleanup lease を解放し、全操作が stale になった未接続 PTY だけを終了する |
| 未接続かつ無出力が既定60分継続 | SIGHUP、5秒後に残っていれば SIGKILL |
| 子プロセスが終了 | 終了コードを通知して台帳から外す |
| SIGINT / SIGTERM、HTTP サーバの異常終了 | 全 PTY を終了し、子の終了を待ってからプロセスを止める |

Windows 版はビルドタグでスタブへ切り替わり、PTY を起動しない。盤と読み取り API は動作し、詳細
ペインにはスキャンルートから実行するための PowerShell 用手動再開コマンドとコピーボタンを表示する。
外部依存は `github.com/creack/pty`、`github.com/coder/websocket`、バイナリへ同梱する xterm.js と
addon-fit の3系統である。

## サーバ (`internal/server`)

サーバはリクエストの中でスキャンしない。再計算を所有するのは `Start` である。

| 契機 | 何をするか |
|---|---|
| 起動時 | 全プロジェクトを計算してキャッシュを温める（8ワーカー） |
| 1秒ごと | stat 指紋を取り、動いたプロジェクトだけ再計算（4ワーカー） |
| 1秒ごと | イベントログを読み直してセッションを導出 |
| 5秒ごと | トランスクリプト索引を更新し、無操作端末を回収 |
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

読み取りエンドポイントは `/api/projects`、`/api/sessions`、`/api/transcripts`、`/api/handoff`、
`/api/stream`（SSE）、`/api/meta`。待ち受けは `127.0.0.1` のみで、さらに Host ヘッダが loopback かを
検証する。これが無いと、任意の Web ページが DNS 名を `127.0.0.1` へ向けるだけで利用者の
プロジェクト一覧を読み出せてしまう。`/api/stream` は長寿命の接続なので `WriteTimeout` は設定しない。
端末 API のトークンと Origin 検証は、読み取り API へは課さない。

## UI (`web/`)

`web/embed.go` が `//go:embed` で `index.html`・`style.css`・`batch.js`・`app.js`・xterm.js の固定版資産を
バイナリに同梱する。
ビューは2つあり、タブで切り替える。

- **セッションビュー** — いま動いているセッションを緊急度順に並べる。静かなグループ
  （`idle` と `waiting` だけで2件以上）は1行に畳む。`blocked` や `running` を含むグループは畳まない。
- **プロジェクトビュー** — 従来の3レーンのカンバン。名前とカテゴリの文字列で絞り込み、
  最終アクティビティの降順で並べる。イベントはレーンにも並び順にも影響せず、生きたセッションを
  持つカードに LIVE バッジが付くだけである。
- **一括端末コントローラー** — カードのチェックボックスで対象を明示し、フィルターに一致するカードの
  追加、一括シェル起動、入力対象の再選択、端末ごとの結果確認、バッチ専用端末の停止を行う。Enter の
  追加は既定で無効で、起動・入力・停止の各操作前に確認する。
- **詳細ペイン** — カードを押すと HANDOFF、過去の対話、xterm.js 端末を右側へ出す。HANDOFF は
  Markdown として解釈せず、HTML エスケープしたプレーンテキストとして表示する。幅はドラッグで変え、
  `localStorage` へ保存する。900 px 未満では全画面になる。

すべての挿入値は `esc()` で HTML エスケープしてから描画する。

## テスト

各パッケージに `_test.go` がある。`classify` と `session` は純関数なのでテーブル駆動で網羅し、
`scan` と `eventstore` は一時ディレクトリに本物の git リポジトリやファイルを作って検証する。
イベントストアの並行追記は 16 個の goroutine を実際に走らせ、行が裂けないことを確かめている。
トランスクリプトのテストは実際の JSONL 形式を一時ディレクトリに作り、cwd の写像、移動追従、
サブエージェント除外、キャッシュを確認する。端末のテストは実 PTY を起動し、上限、再接続、任意
バイトの往復、Origin とトークンの拒否、`CloseAll` 後に子プロセスが残らないことを検証する。一括端末は
全件起動または全件失敗、起動失敗時の回収、入力のバイト一致、所属外端末の拒否、自然終了、個別端末を
残した停止を実 PTY と HTTP の両方で確認する。`web/batch.test.js` は選択集合、要求生成、UTF-8 の
base64 化、16 KiB 上限、対象別結果の集計を検証する。Windows 向けビルドでは PTY スタブがコンパイル
できることを確認する。

```bash
go test ./...
node --test web/batch.test.js
```
