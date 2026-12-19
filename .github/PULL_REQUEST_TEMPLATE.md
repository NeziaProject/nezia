## Summary

Describe what changed and why.

## Type of Change

- [ ] Bug fix
- [ ] Feature
- [ ] Refactor / Architecture
- [ ] Documentation

## Verification Checklist

- [ ] `task lint` passes with 0 issues
- [ ] `task test` passes (including `internal/meta` AST guards)
- [ ] `task web:check && task web:test` passes (if `web/` changed)
- [ ] Every new `.go` file begins with `// SPDX-License-Identifier: AGPL-3.0-only` and stays ≤ 250 lines
- [ ] No private IPs, domains, keys, or credentials in code, tests, or docs
