# Security Policy

## Reporting a vulnerability / 脆弱性の報告

Please report security issues privately via GitHub Security Advisories
("Report a vulnerability" on the Security tab) rather than public issues.

GitHub の Security タブ →「Report a vulnerability」から非公開で報告してください。

## Threat model / 脅威モデル

projstat is a **local-only** tool:

- It binds to `127.0.0.1` only and makes **no external network calls** (no telemetry).
- It reads files under the configured projects root to classify project stages.
- `summary_cmd`, if configured in `projects.toml`, is executed through the platform shell
  (`sh -c` on Unix, `cmd /C` on Windows). **Treat `projects.toml` as trusted input** —
  only put commands you trust in it.

Because it serves only on loopback and never transmits data, the main risk surface is the
optional `summary_cmd`. Keep `projects.toml` under your control.
