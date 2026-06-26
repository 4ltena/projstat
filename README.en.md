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
and the presence of source code. It estimates a detailed stage (①–⑦) and a confidence level.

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

- **Zero-config startup** — On first run, projstat scans the parent directory and auto-generates `projects.toml`.
- **Multi-signal stage detection** — Combines superpowers specs/plans, `.superpowers/sdd/progress.md` task progress, git branch/commit freshness, and the presence of source code to estimate stages ①–⑦.
- **Confidence levels** — Each card carries a confidence rating (High / Medium / Low). By default, Low-confidence entries are hidden; a header toggle reveals them.
- **Manifest-free code detection** — Even without `go.mod` or similar manifests, projstat detects raw `.js`/`.html` files, browser extension `manifest.json`, and sources under `src/` to flag a project as code-bearing.
- **Optional LLM summaries** — Configure an external command to generate and cache a one-line summary per project.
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

On startup, projstat creates `projects.toml` in the root (or reuses an existing one) and opens the
dashboard (default <http://127.0.0.1:7777>) in your browser.

### Flags

| Flag | Description |
|---|---|
| `-root <dir>` | Set the scan root (highest priority) |
| `-no-browser` | Do not open the browser automatically on startup |
| `-version` / `-v` | Print version and exit |

## Configuration (`projects.toml`)

`projects.toml` in the scan root controls the project list and runtime behaviour. It is
auto-generated on first run; you can freely edit it afterwards (projstat never overwrites an
existing file). See [`projects.example.toml`](projects.example.toml) for a full template.

```toml
[settings]
port = 7777          # listening port (default 7777, 127.0.0.1 only)
summary_cmd = ""     # optional LLM summary command (see below). Empty = disabled.

[[project]]
path = "my-cli-tool"   # path relative to root (required)
name = "My CLI Tool"   # display name on the card (defaults to the last path segment)
category = ""          # optional grouping heading
stage_override = ""    # override auto-detection: "planning" / "coding" / "done"
```

### Auto-generation logic

`Generate` scans one or two levels below the root. A top-level directory is registered as a
**project** when it contains a **project marker** (`.git`, `go.mod`, `package.json`, `Cargo.toml`,
`pyproject.toml`, `requirements.txt`, `README.md`, `docs/superpowers`, `.superpowers`,
`CLAUDE.md`, etc.). Without a marker it is treated as a **category**, and its immediate children
are scanned instead. Hidden directories (`.git`, etc.) and `node_modules` are skipped.

### LLM summaries (optional)

Set `summary_cmd` to a command containing `{file}`. projstat writes an excerpt of each project's
specs/plans/progress to a temp file, substitutes its path for `{file}`, and runs the command.
The first line of stdout is stored as the project's summary and cached in
`projstat/.cache/summaries.json` keyed by the excerpt hash (the command is not re-run unless the
content changes). An empty string disables the feature.

```toml
summary_cmd = "llm -m gpt-4o-mini < {file}"
```

The command is executed via the platform shell (Unix: `sh -c` / Windows: `cmd /C`).
On Unix, use POSIX-shell-compatible syntax. On Windows, be mindful of `cmd /C` limitations.
**Keep `projects.toml` to trusted content only** (see [Security and privacy](#security-and-privacy)).

## Stage detection

| Broad lane | Detailed sub-stage | Primary signals |
|---|---|---|
| Planning | ① Idea / ② Draft spec / ③ Plan locked | Presence of specs/plans |
| Coding | ④ Implementing / ⑤ Pre-final-review | progress.md task progress, branch state |
| Done | ⑥ Complete / ⑦ Ops/Maintain | All tasks done + merged, or mature code + idle |

For the full detection rules, see [`docs/ARCHITECTURE.md`](docs/ARCHITECTURE.md) (Japanese; English translation planned).

## Confidence

Each card displays a confidence level that reflects how certain the stage estimate is
(High / Medium / Low). The dashboard hides Low-confidence cards by default; use the
"Show low-confidence" toggle in the header to reveal them.

- **High** — superpowers artefacts (specs/plans/`progress.md`) clearly support the stage.
- **Medium** — The project has real source code or a dedicated `CLAUDE.md`, making it a genuine
  project even if the exact stage is inferred.
- **Low** — No code and no `CLAUDE.md`; signals are sparse (idea stage), or the configured path
  does not exist ("unknown — please check").

> **Note**: A directory that contains only a `CLAUDE.md` is automatically detected as a project, and its confidence is floored at Medium.

## Security and privacy

- **Local only**: listens on `127.0.0.1` exclusively; no outbound requests, no telemetry.
- **`summary_cmd` is trusted**: the configured command is executed via the platform shell
  (Unix: `sh -c` / Windows: `cmd /C`). Keep `projects.toml` to trusted content only.
- To report a vulnerability, please open a [GitHub issue](https://github.com/4ltena/projstat/issues).

## Troubleshooting

- **`cannot listen on 127.0.0.1:7777`**: another projstat instance is running, or the port is in use. Change `port` in `projects.toml`.
- **Browser does not open**: projstat skips auto-open in CI/non-interactive environments. Open the printed URL manually, or pass `-no-browser` explicitly.
- **OS blocks the binary**: see the unsigned-binary notice above.
- **Unexpected directory scanned / `$HOME` scan refused**: specify the root via `-root` or `PROJSTAT_ROOT`.
- **Check the version**: `projstat -version`.

## Architecture

projstat operates as a one-way pipeline (scan → classify → enrich → serve → render). It is stateless and re-reads the filesystem on every request.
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
| `internal/config` | Load and auto-generate `projects.toml` |
| `internal/scan` | Collect signals: git, progress.md, source code, etc. |
| `internal/classify` | Signals → stage, sub-stage, confidence (pure functions) |
| `internal/enrich` | Optional LLM summaries and caching |
| `internal/server` | HTTP server and `/api/projects` endpoint |
| `internal/model` | Shared types across packages |
| `web` | Embedded UI (HTML/CSS/JS) |

## Contributing

Bug reports and pull requests are welcome. Please open an [issue](https://github.com/4ltena/projstat/issues) first to discuss major changes.

## License

[MIT](LICENSE)

## Acknowledgements

Built following the [superpowers](https://github.com/obra/superpowers) conventions. Uses [BurntSushi/toml](https://github.com/BurntSushi/toml) for config parsing.
