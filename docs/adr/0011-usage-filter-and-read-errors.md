# 0011 — Usage surfaces its failures: unknown filters hard-error, read errors stay best-effort

Status: Accepted

Refines [0004](0004-plan-quota-best-effort.md).

## Context

`usage [provider]` printed an empty table for a provider that is not
configured: a typo was indistinguishable from a provider with no usage. And a
session log that could not be read rendered as zeros, indistinguishable from
real zero usage.

## Decision

In the shared account-table path, a filter that is not a configured provider
is refused with an error naming the typo and the known providers. `list` —
which takes no filter today, so this guards future callers — exits non-zero
with it. The legacy hidden `usage [provider]` alias keeps exit 0 (scripts may
depend on it) and prints the same message to stderr instead.

A session-log read error is one `warning:` line on stderr naming the account
dir, and that row's four usage cells are `?` — visibly not zero. The command
still exits 0: usage stays best-effort and never fatal (0004).

## Consequences

- A typo'd `usage` filter explains itself instead of printing an empty table.
- Scripts keying on `usage [provider]`'s exit code keep working; ones parsing
  stdout see the same header-only table as before.
- Unreadable session logs are visible and can no longer fake "no usage".
