# 0012 — Resuming outside the launcher: a probing shim, not a session map

Status: Accepted

Refines [0008](0008-launchers-replace-eval-hook.md).

## Context

A launcher runs `exec env CLAUDE_CONFIG_DIR=<dir> claude …`, and that env var
is scoped to the process. Claude Code's printed resume line —
`claude --resume <id>` — carries no config dir and no launcher name, so
resuming it in a plain shell looks in `~/.claude` and fails with "No
conversation found" while the transcript lives in the profile's dir. After a
machine restart, a session orchestrator reopening saved resume records failed
on every launcher-based account.

Two designs were on the table:

- **(a)** make the resume path find the right dir with no caller cooperation:
  a `session id → config dir` map, or an optional `claude` shim that probes
  for the id;
- **(b)** make the wrapper surface the exact resume command for its account
  and document it for orchestrators.

The owner decided **(a)**: (b) still requires every caller to change what it
runs, and the failure mode is exactly the kind of silent drift `aiacc doctor`
exists to surface.

## Decision

`aiacc setup` installs a `claude` **resume shim** when the config has claude
profiles with their own config dirs. The shim, not a map: a
`session id → config dir` map goes stale the moment a session file is moved,
renamed or copied by hand (or by `aiacc handoff`), and nothing repairs it. The
shim instead probes `<dir>/projects/*/<id>.jsonl` at call time, so the answer
can never drift from the filesystem. Same generation discipline as launchers
(ADR-0007, ADR-0008): marked header, everything recorded at write time,
idempotent re-run via `setup`, and `doctor` gains a read-only **Resume**
section reporting missing, stale, shadowed or leftover shims.

Probe semantics, all chosen so users who never resume outside a launcher see
no change:

- Probes run only when the invocation carries a resume id
  (`--resume <id>`, `--resume=<id>`, `-r <id>`) **and** `CLAUDE_CONFIG_DIR` is
  not already set. Every other invocation passes through unchanged.
- Claude's default dir is not probed: a hit there is the passthrough case.
- The probe is an exact transcript filename match. A prefix is the picker's
  convenience (`aiacc resume`), not a shell idiom; when the shim passes
  through on a prefix, plain claude fails exactly as it did before — a
  regression to the status quo, never a wrong session.
- The shim execs the real claude's **absolute path recorded at write time**
  and never resolves `claude` by name, so it cannot recurse into itself.
- Each probed dir carries its account's launch args, so a resumed session
  keeps the endpoint its launcher would have given it.

`aiacc resume-dir <id>` prints the owning config dir for scripts that prefer
to stay explicit.

## Consequences

- The printed resume line just works outside the launcher; no caller changes.
- A shim that shadows claude is one more thing that can go stale — the
  doctor's Resume section and setup's idempotent rewrite are the answer, the
  same way they are for launchers. A shim whose recorded claude is gone fails
  every claude run until `aiacc setup` rewrites it; doctor flags that as
  broken, not as drift.
- A session id that exists under two profiles (after a hand-off) resolves to
  the first probed dir — config order. `aiacc handoff` remains the explicit
  way to move a session.
- `duplicate` accounts, fresh sessions and non-claude providers are
  unaffected: providers not driven by `CLAUDE_CONFIG_DIR` contribute no probe
  dirs, and an account named `claude` keeps the name for its launcher.
