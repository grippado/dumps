# Review agents

A small suite of read-only [Claude Code](https://claude.com/claude-code) subagents that review a change to dumps the way a maintainer would. They are checklists written as agents: each one knows the invariants of one part of the repo and reports findings with a severity and a `file:symbol` anchor.

They do not replace `make check` or CI. They look for what those cannot see: bash 3.2 and busybox portability, the install and rollback flow, the server trust boundary, and docs that promise more than the code does.

## The agents

| Agent | Audits |
|-------|--------|
| `dumps-repo-owner` | Entry point. Loads the repo context, finds the checkout that holds the change, classifies the diff by area, dispatches the specialists below in parallel and merges their findings into one report. |
| `dumps-cli-portability-auditor` | `cli/dumps`: bash 3.2 (macOS), Linux and Termux/busybox compatibility, shellcheck, quoting and validation of values that reach a shell, `set -e` and `pipefail` traps, exit codes, ssh and rsync behavior, and how a new verb is wired into usage, dispatch and docs. |
| `dumps-promotion-flow-auditor` | `install-dumpsd`, service installation (launchd, systemd-user, termux-runit), `serve_args`, version stamping, named destinations (`--to`), the build of the injected bar, and the rollback and verify verbs when that code is in the checkout. |
| `dumps-server-boundary-auditor` | `server/` (Go, standard library only, no cgo) and `web/`: loopback bind, auth modes, Cloudflare Access JWT checks, admin Origin check, path containment, atomic writes under a lock, HTML injection into untrusted dumps, response headers, size limits, and golden files. |
| `dumps-docs-evidence-auditor` | Docs and evidence: English and pt-BR parity, docs that promise flags or behavior the code does not have, tests that would fail without the guard they claim to prove, and an honest PR description (what was run, what was not). Runs on every diff. |

## How to use

Open the repository with Claude Code and ask for a review of a pull request or branch. The `description` of `dumps-repo-owner` is written so it should be picked for review requests, or you can name it:

```text
Use the dumps-repo-owner agent to review PR 123
```

```text
Use the dumps-repo-owner agent to review the current branch against origin/main
```

You can also call one specialist directly when you only care about one area, for example `dumps-cli-portability-auditor` after editing `cli/dumps`. The owner decides which specialists run from the files in the diff, and says in its report which ones it skipped and why.

The report has the sections Scope, Critical Issues, Important Issues, Notes, Agents run and Verdict.

## What they do and do not do

- They are read-only by instruction: Bash is available for `git`, `gh pr view`, `grep`, `shellcheck` and `bash -n`, and your Claude Code permission settings still apply to every command. They do not write or edit files, commit, push or comment on the PR.
- They never start a dumps instance, never install anything, never run `make`, `go build` or `go test`, and never run a `dumps` verb. Run `make check` yourself.
- They do not touch a real instance: no `ssh`, `curl` or CLI verb against anybody's host.
- They do not test on macOS or Termux. Anything that needs a real macOS, Termux, launchd, systemd-user, runit, Cloudflare Access or ssh destination is reported as not executed, never as verified.
- A finding is a lead for a human reviewer, not a verdict. The owner re-reads the cited code before reporting it, but a clean report does not mean the change is correct.
- Security findings can describe how to abuse the server. Follow [SECURITY.md](../../SECURITY.md) before posting one publicly.

## Source of truth

The agents follow [CONTRIBUTING.md](../../CONTRIBUTING.md), [SECURITY.md](../../SECURITY.md), `docs/architecture.md`, `docs/security.md`, the `Makefile` and `.github/workflows/ci.yml`. When the code and these files disagree, the repo files win and the agents should be updated.

Invariants that depend on code which is not in every checkout (the rollback of the previous `dumpsd` binary and the `verify` verb) are conditional: they apply only when `rollback_dumpsd` or `verify_instance` exist in `cli/dumps`.

## Maintaining the suite

- Cite symbols and functions, not line numbers.
- Keep the agents read-only: tools are `Read`, `Glob`, `Grep` and `Bash`, plus `Agent` for the owner.
- A new specialist needs a row in the table above and a dispatch rule in `dumps-repo-owner`.
- The agent names carry the `dumps-` prefix so they do not collide with agents from other repos.
