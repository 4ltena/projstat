# projstat

[日本語](README.md) | **English**

[![release](https://img.shields.io/github/v/release/4ltena/projstat?sort=semver)](https://github.com/4ltena/projstat/releases)
[![license](https://img.shields.io/github/license/4ltena/projstat)](LICENSE)
![platforms](https://img.shields.io/badge/platform-windows%20%7C%20macOS%20%7C%20linux-blue)
[![Go](https://img.shields.io/github/go-mod/go-version/4ltena/projstat?logo=go&logoColor=white)](go.mod)
[![CI](https://github.com/4ltena/projstat/actions/workflows/ci.yml/badge.svg)](https://github.com/4ltena/projstat/actions/workflows/ci.yml)
[![downloads](https://img.shields.io/github/downloads/4ltena/projstat/total)](https://github.com/4ltena/projstat/releases)

A single-binary, local web dashboard that automatically sorts your local projects into three
lanes — **Planning / Coding / Done** — using superpowers specs/plans, SDD progress, git history,
and the presence of source code. It estimates a detailed stage (①–⑦).

Install the Claude Code hooks and your live sessions show up on the same board. projstat raises a
desktop notification the moment a session needs you — a permission prompt, or a turn that finished.

Local only: no data ever leaves your machine; it listens on `127.0.0.1` only.

```mermaid
flowchart LR
    subgraph P["Planning"]
        direction TB
        P1["① Idea"] --> P2["② Draft spec"] --> P3["③ Plan locked"]
    end
    subgraph C["Coding"]
        direction TB
        C1["④ Implementing"] --> C2["⑤ Pre-review"]
    end
    subgraph D["Done"]
        direction TB
        D1["⑥ Complete"] --> D2["⑦ Ops/Maintain"]
    end
    P --> C --> D
```

## Features

- **Instruction-file discovery** — At startup, projstat finds every folder containing `CLAUDE.md`
  or `AGENTS.md`, regardless of depth.
- **Multi-signal stage detection** — Combines superpowers specs/plans, `.superpowers/sdd/progress.md` task progress, git branch/commit freshness, and the presence of source code to estimate stages ①–⑦.
- **Explicit configuration remains available** — Projects from `projects.toml` are merged with
  discovered projects while keeping the configured name, category, and stage override.
- **Manifest-free code detection** — Even without `go.mod` or similar manifests, projstat detects raw `.js`/`.html` files, browser extension `manifest.json`, and sources under `src/` to flag a project as code-bearing.
- **Claude Code session view** — Hook events are folded into a live status per session — blocked on you, your turn, or running — and sorted by urgency. Updates stream over SSE.
- **Embedded console** — Open a project card to see its HANDOFF and past conversations, then run the latest Claude session, another Claude/Codex session, or a shell in the browser.
- **Desktop notifications** — A banner fires the moment a session needs a human. Conversation text is never written to disk; it only ever reaches the notification.
- **Single binary** — The UI (HTML/CSS/JS) is embedded in the binary. No runtime or extra dependencies beyond Go itself.

## Quick Start (pre-built binary)

Download the archive for your OS/architecture from [Releases](https://github.com/4ltena/projstat/releases).

| OS | Architecture | File |
|---|---|---|
| Windows | x64 | `projstat_<ver>_windows_amd64.zip` |
| Windows | ARM64 | `projstat_<ver>_windows_arm64.zip` |
| macOS | Apple Silicon | `projstat_<ver>_macos_arm64.tar.gz` |
| Linux | x64 | `projstat_<ver>_linux_amd64.tar.gz` |
| Linux | ARM64 | `projstat_<ver>_linux_arm64.tar.gz` |

Extract the archive, then launch with the **root of your projects directory**:

```bash
tar -xzf projstat_*_linux_amd64.tar.gz      # On Windows, extract the zip instead
./projstat -root ~/projects                  # or: PROJSTAT_ROOT=~/projects ./projstat
```

If `-root` is omitted, automatic resolution only works when the binary lives at `<root>/projstat/projstat`
(see [Placement and root resolution](#placement-and-root-resolution)).
Scanning the home directory directly is refused as a safety measure.

### Verifying the download

```bash
shasum -a 256 -c checksums.txt                      # macOS (Linux: sha256sum -c)
gh attestation verify <file> --repo 4ltena/projstat # Optional: verify build provenance
```

### Unsigned-binary notice

- **macOS**: Binaries downloaded via a browser are quarantined by Gatekeeper. Run
  `xattr -d com.apple.quarantine projstat`, or right-click → Open once.
- **Windows**: If SmartScreen warns you, click "More info" → "Run anyway".

## Placement and root resolution

projstat resolves the **scan-root directory** at startup using the following priority order:

1. `-root <dir>` flag (highest priority)
2. Environment variable `PROJSTAT_ROOT`
3. If the binary's parent directory is named `projstat`, use its grandparent directory
4. Current working directory

> **Note**: If the resolved root equals the home directory (`$HOME`), projstat **refuses** to scan it to prevent accidentally traversing a huge tree. Specify the root explicitly via `-root` or `PROJSTAT_ROOT`.

Typical layout when using rule 3:

```mermaid
flowchart TD
    root["~/projects/ — scan root"]
    root --> ps["projstat/ — this repository (directory name must be &quot;projstat&quot;)"]
    ps --> bin["projstat — built binary"]
    root --> cli["my-cli-tool/"]
    root --> exp["experiments/"]
    exp --> scratch["scratch-app/"]
    root --> etc["..."]
```

### Building from source

Requires Go 1.25 or later.

```bash
go install github.com/4ltena/projstat@latest   # installs to GOPATH/bin
# or
git clone https://github.com/4ltena/projstat
cd projstat
go build -o projstat .
./projstat -root ~/projects
```

On startup, projstat builds the project list from instruction files and an optional `projects.toml`,
then opens the dashboard (default <http://127.0.0.1:7777>) in your browser. It starts without a
`projects.toml` and never creates one automatically.

### Flags

| Flag | Description |
|---|---|
| `-root <dir>` | Set the scan root (highest priority) |
| `-no-browser` | Do not open the browser automatically on startup |
| `-no-terminal` | Disable the embedded terminal |
| `-version` / `-v` | Print version and exit |

### Subcommands

| Command | Description |
|---|---|
| `projstat hooks install` | Register the hooks in Claude Code's `settings.json` |
| `projstat hooks uninstall` | Remove the hooks projstat registered |
| `projstat hooks status` | Show how many projstat hook entries are installed |
| `projstat purge --yes` | Delete the entire event log |
| `projstat sessions [-json]` | Inspect the Claude/Codex transcript index |
| `projstat classify [-json]` | Inspect each classification and its raw signals |
| `projstat audit [-json]` | Inspect configuration and instruction-file differences without modifying them |

## Configuration (`projects.toml`)

`projects.toml` in the scan root optionally defines runtime behaviour and explicit projects.
projstat neither creates nor updates this file at startup. See
[`projects.example.toml`](projects.example.toml) for a full template.

```toml
[settings]
port = 7777          # listening port (default 7777, 127.0.0.1 only)

[settings.terminal]
enabled = true       # set false to disable the embedded terminal
max = 8              # maximum concurrent terminals
idle_minutes = 60    # reclaim an unattached, silent terminal after this many minutes

[settings.transcripts]
titles = true        # set false to hide conversation titles from the board

[[project]]
path = "my-cli-tool"   # path relative to root (required)
name = "My CLI Tool"   # display name on the card (defaults to the last path segment)
category = ""          # optional grouping heading
stage_override = ""    # override auto-detection: "planning" / "coding" / "done"
```

### Project discovery

The effective project list is the union of `[[project]]` entries in `projects.toml` and folders
under the scan root that directly contain `CLAUDE.md` or `AGENTS.md`. Marker names are matched
case-insensitively, and traversal continues to any depth. When both a parent and its child contain
an instruction file, both are independent projects.

If configuration and discovery produce the same path, projstat keeps a single project and uses the
configured `name`, `category`, and `stage_override`. A discovered-only project uses its folder name
as `name` and the first segment of its relative path as `category`; a direct child of the scan root
has an empty category. The scan root itself, dependency/build directories, and descendants reached
through directory symlinks are excluded.

Discovery runs once at startup. Restart projstat after adding or removing an instruction file.

### Auditing instruction-file placement

`projstat audit -root <path>` reports configuration and discovery entries as `both`,
`discovered_only`, or `configured_only`. Nested projects and duplicate marker names are reported
independently. Add `-json` for machine-readable output. The audit never creates, updates, or deletes
instruction files or `projects.toml`.

## Embedded console

Select a card in the project view to open a right-hand pane containing the start of its HANDOFF and
its previous sessions. By default, projstat runs `claude --resume` for the most recent Claude session
from that project's root. The selector can switch to another Claude/Codex session, start a new one,
or open a login shell. Closing the pane leaves the PTY alive on the server so the browser can attach
to the same terminal again.

To run the same shell operation across projects, select the project-card checkboxes and choose
"Open selected terminals" to start dedicated login shells for a batch. "Select visible" adds only
cards that match the current name and category filters. Selecting a card does not start a process.
The batch input sends the same UTF-8 bytes to each checked terminal. Adding Enter is off by default,
and the UI confirms both the input and its targets before sending. Results are shown per terminal,
and projstat does not retry automatically when the transport result is uncertain. Stopping a batch
terminates only its dedicated terminals, without touching terminals in the detail pane. The initial
implementation starts login shells only; it does not resume Claude or Codex sessions in bulk.

The session list is built by reading `~/.claude/projects` and `~/.codex/sessions`, then mapping the cwd
stored inside each transcript to the effective project list fixed at startup. The index and
conversation titles exist in memory only; projstat neither saves nor modifies transcripts. Disable
titles on the board when their contents should remain out of the UI:

```toml
[settings.transcripts]
titles = false
```

### Terminal security

The embedded terminal is not read-only. It starts shells and agents in a project directory. projstat
protects the terminal API with the following boundaries:

- The server listens on `127.0.0.1` only and validates the Host header.
- Terminal creation and WebSocket connections require a 32-byte token stored in the state
  directory's `token` file with mode 0600.
- Browser requests that operate terminals must pass an Origin check. WebSockets are not protected by
  the browser's same-origin policy or CORS alone; without this check, another page open in the browser
  could drive the shell.
- The browser never supplies a cwd. It sends a project key, and the server resolves the configured path.
- Batch operations pass the same token, Host, and Origin checks, and the server verifies that each
  terminal belongs to the requested batch.

Pass `-no-terminal` or disable the feature in `projects.toml` when it is not needed. Windows does not
start a PTY; the session and project views continue to work. When the embedded terminal is
unavailable, the detail pane shows a copyable `claude --resume` or `codex resume` command to run from
the scan root. It uses PowerShell syntax on Windows and POSIX shell syntax on macOS and Linux.

```toml
[settings.terminal]
enabled = false
```

Defaults are eight concurrent terminals, 64 KiB of scrollback per terminal, and reclamation after
60 minutes with no subscriber and no output. Individual and batch terminals share the same `max`.
If there is not enough capacity for every requested project, the whole batch fails without starting
a subset or evicting an existing terminal. Reduce the selection or raise `max` before trying again.
Batch input is limited to 16 KiB. projstat does not persist batch input, terminal output, or the
in-memory batch registry. Configure `max` and `idle_minutes` under `[settings.terminal]`. On SIGINT or
SIGTERM, projstat terminates every child process before exiting. It performs the same cleanup if the
HTTP server stops unexpectedly.

## Claude Code hooks

Install the hooks and the board shows what your Claude Code sessions are doing right now.

### Setup

```bash
projstat hooks install     # appends the hooks to ~/.claude/settings.json
```

Then **restart Claude Code**. A running session holds the old settings, so no events arrive until it
restarts. Verify with `projstat hooks status`, and remove them again with `projstat hooks uninstall`.
Pass `--dry-run` to see what would change without writing anything.

**Claude Code v2.1.196 or later is required** — that release introduced `prompt_id`, which projstat
uses to delimit turns.

`settings.json` is read as a map, and every entry projstat does not own is written back byte for
byte. Your existing hooks, and keys the published schema does not describe, survive untouched.
A backup is written before every change.

### What you see

The session view sorts sessions by urgency.

| Status | Meaning |
|---|---|
| Blocked | Stopped on a permission prompt or an input request. It needs you |
| Failed | The turn died on an API error |
| Your turn | Claude answered and is waiting |
| Running | Claude is working |
| Idle | Open, but nothing in flight |

The project view (the familiar three lanes) is untouched by events. Lanes and ordering do not move;
a card with a live session simply gains a LIVE badge.

### Notification settings

Settings live in `~/.config/projstat/config.toml` (on macOS,
`~/Library/Application Support/projstat/config.toml`). Without the file, the defaults below apply.

```toml
[notify]
enabled = true                                                  # master switch
events = ["Notification", "Stop", "StopFailure", "SessionEnd"]  # which events raise a banner
min_turn_seconds = 30                                           # a shorter Stop stays silent
mute = ["my-cli-tool"]                                          # projects that never notify
sound = "Glass"                                                 # macOS notification sound
notify_cmd = ""                                                 # custom notifier (see below)
retention_days = 30                                             # how long the event log is kept
```

`min_turn_seconds` exists to silence short turns: a confirmation question and a plan proposal both
end in the same `Stop`, so by default only turns you actually waited on are announced. `/clear` and
`/resume` emit `SessionEnd` while the work continues, so those stay silent too.

Setting `notify_cmd` replaces the OS banner with your own command. The command is passed to `sh -c`,
so this option is **macOS/Linux only**. On Windows `sh` is not found and no notification appears; use
the default toast instead.

The notification text is not substituted into the command string. It arrives in the environment:
read `$PROJSTAT_TITLE`, `$PROJSTAT_BODY`, and `$PROJSTAT_SOUND`. The body carries Claude's response
text, and interpolating it would let a quote in that response escape the shell's parsing and run as
a command. Passing it through the environment means the shell never re-parses our data, so that path
does not exist.

```toml
notify_cmd = 'ntfy publish mytopic "$PROJSTAT_TITLE: $PROJSTAT_BODY"'
```

### What is stored, and what is not

The event log lives in `~/.config/projstat/events/*.jsonl` (on macOS,
`~/Library/Application Support/projstat/events/`), with directories at 0700 and files at 0600.
Set `PROJSTAT_HOME` to move it.

**Stored**: event name, timestamp, session ID, prompt ID, working directory, branch name.
That is the whole list.

**Not stored**: conversation text, prompt contents, tool input/output, the transcript path.
Claude Code already keeps those at 0600, and projstat will not make a weaker copy of them. They
reach the desktop notification from memory and go no further.

Nothing is ever sent anywhere. To erase the log:

```bash
projstat purge --yes       # delete the entire event log
```

Segments past the retention window are dropped at startup, and hourly while projstat runs
(default: 30 days).

## Stage detection

| Broad lane | Detailed sub-stage | Primary signals |
|---|---|---|
| Planning | ① Idea / ② Draft spec / ③ Plan locked | Presence of specs/plans |
| Coding | ④ Implementing / ⑤ Pre-final-review | progress.md task progress, branch state |
| Done | ⑥ Complete / ⑦ Ops/Maintain | All tasks done + merged, or mature code + idle |

For the full detection rules, see [`docs/ARCHITECTURE.md`](docs/ARCHITECTURE.md) (Japanese; English translation planned).

## Security and privacy

- **Local only**: listens on `127.0.0.1` exclusively; no outbound requests, no telemetry. The Host
  header is validated too, so no website can point a DNS name at `127.0.0.1` and read your board.
- **No conversation content is recorded**: the event log holds only the event name, timestamp,
  session ID, prompt ID, working directory, and branch name
  (see [What is stored, and what is not](#what-is-stored-and-what-is-not)).
- **The transcript index stays in memory**: projstat reads existing Claude/Codex files and can display
  titles, but never writes a copy. Set `titles = false` to hide titles.
- **Token and Origin checks protect terminal APIs**: the embedded terminal starts a shell, so it has a
  stronger authentication boundary than read-only APIs. See [Terminal security](#terminal-security).
- **`notify_cmd` never has the notification text spliced into it**: the configured command runs under
  `sh -c`, but the title and body reach it through `$PROJSTAT_TITLE` and `$PROJSTAT_BODY` rather than
  string substitution. The body carries Claude's response text, and interpolating it would turn a
  quote in that response into arbitrary command execution.
- To report a vulnerability, please open a [GitHub issue](https://github.com/4ltena/projstat/issues).

## Troubleshooting

- **`cannot listen on 127.0.0.1:7777`**: another projstat instance is running, or the port is in use. Change `port` in `projects.toml`.
- **Browser does not open**: projstat skips auto-open in CI/non-interactive environments. Open the printed URL manually, or pass `-no-browser` explicitly.
- **OS blocks the binary**: see the unsigned-binary notice above.
- **Unexpected directory scanned / `$HOME` scan refused**: specify the root via `-root` or `PROJSTAT_ROOT`.
- **Hooks installed but no sessions appear**: restart Claude Code. Check the entry count with
  `projstat hooks status`, and make sure `projstat` is on your `PATH`. A session whose working
  directory maps to no project in the startup project list never reaches the board.
- **Check the version**: `projstat -version`.

## Architecture

projstat runs in four layers. The scan layer decides which projects exist and what stage each one is
in; the event layer adds live session state. The index layer maps past Claude/Codex conversations in
read-only memory, and the terminal layer owns live PTYs and their scrollback. The event, index, and
terminal layers never write into the stage decision. The server does not scan inside a request: it
recomputes only the projects whose stat fingerprint moved.
For design details, see [`docs/ARCHITECTURE.md`](docs/ARCHITECTURE.md) (Japanese; English translation planned).

## Development

```bash
go test ./...        # run tests for all packages
go build ./...       # verify build
go vet ./...         # static analysis
```

Key packages:

| Package | Role |
|---|---|
| `internal/config` | Load `projects.toml`; discover and audit instruction files; map a cwd to a project |
| `internal/scan` | Collect signals: git, progress.md, source code, etc. |
| `internal/classify` | Signals → stage and sub-stage (pure functions) |
| `internal/paths` | Resolve the state home (`PROJSTAT_HOME` / `os.UserConfigDir()`) |
| `internal/event` | The on-disk event type and its serialization (leaf package, no I/O) |
| `internal/eventstore` | Append-only, time-segmented JSONL: write, read, retention |
| `internal/hookcmd` | Accept the Claude Code payload and convert it to an `event.Event` |
| `internal/desktopnotify` | Per-OS desktop notifications |
| `internal/session` | Events → session state (pure functions) |
| `internal/hooksetup` | Non-destructive merge into `~/.claude/settings.json` |
| `internal/transcript` | Index Claude/Codex transcripts and attribute them to projects |
| `internal/handoff` | Read a bounded HANDOFF excerpt safely |
| `internal/term` | Create and reattach PTYs; manage scrollback and lifetime |
| `internal/broadcast` | SSE fan-out with non-blocking sends |
| `internal/server` | HTTP server, project cache, fingerprint ticks, the API endpoints |
| `internal/model` | Shared types across packages |
| `web` | Embedded UI (HTML/CSS/JS) |

## Contributing

Bug reports and pull requests are welcome. Please open an [issue](https://github.com/4ltena/projstat/issues) first to discuss major changes.

## License

[MIT](LICENSE)

## Acknowledgements

Built following the [superpowers](https://github.com/obra/superpowers) conventions. Uses [BurntSushi/toml](https://github.com/BurntSushi/toml) for config parsing.
