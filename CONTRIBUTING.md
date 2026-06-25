# Contributing to projstat

Thanks for your interest! / ご協力ありがとうございます。

## Development

```bash
go test ./...     # all package tests
go vet ./...      # static analysis
go build ./...    # build check
go run . -root ~/projects   # run locally
```

- Go **1.25+** required (see `go.mod`).
- Keep the dependency surface minimal (currently only `github.com/BurntSushi/toml`).
- The dashboard UI lives in `web/` and is embedded via `//go:embed`.

## Pull requests / プルリクエスト

- Run `go test ./...` and `go vet ./...` before submitting; both must pass.
- If you change user-facing docs, **update both `README.md` (JA) and `README.en.md` (EN) in the same PR.**
- Do not include real personal paths or private project names in code, tests, or fixtures.
- Commit message subject lines in English; body may be Japanese or English.

## Release / リリース（メンテナ向け）

Releases are automated by GoReleaser on a `v*` tag push. See `.goreleaser.yaml` and
`.github/workflows/release.yml`. To cut a release:

```bash
git tag -a v0.1.0 -m v0.1.0
git push origin v0.1.0
```
