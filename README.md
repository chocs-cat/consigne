<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/logo-dark.svg">
  <img alt="consigne" src="docs/logo-light.svg" height="64">
</picture>

consigne manages your global agent instructions: the user-level files that
coding agents such as Claude Code and Codex load in every session.

It is at an early stage: so far it backs those files up and restores them. Next
comes a plugin that takes backups at the start of every session, then an audit
of what is in the files, then rendering each agent's file from small fragments. The [design](docs/design.md) describes the plan.

## Install

Needs Go 1.26 or later, on macOS or Linux:

```bash
go install github.com/chocs-cat/consigne/cmd/consigne@latest
```

## Usage

### Back up

```bash
consigne backup
```

This saves an exact copy of each global instruction file that changed since its
last copy, and says which ones it saved. If a file can't be backed up, it says
why, still backs up the others, and exits with an error.

| Agent | Files covered |
|---|---|
| Claude Code | `~/.claude/CLAUDE.md`, and the `.md` files in `~/.claude/rules/` and its subfolders |
| Codex | `~/.codex/AGENTS.md` and `~/.codex/AGENTS.override.md` |
| Antigravity | `AGENTS.md` and `GEMINI.md` in `~/.gemini` and `~/.gemini/config`, and the `.md` files in `~/.gemini/config/rules/` |

`CLAUDE_CONFIG_DIR` and `CODEX_HOME` are honored. Files that these pull in with
an `@` import are not covered.

Copies go under `$XDG_STATE_HOME/consigne/backups/`, by default
`~/.local/state/consigne/backups/`, in a folder that repeats the file's path.
Each is named by the UTC time it was saved:

```
~/.local/state/consigne/backups/home/ana/.codex/AGENTS.md/2026-12-26T14-03-07.482Z.md
```

They are plain files that only you can read, and consigne never deletes them.

`consigne backup --hook` does the same work for an agent's session-start hook:
it prints nothing and always exits 0, even when a backup fails. Run
`consigne backup` by hand to see why.

### Restore

```bash
consigne restore                 # list every file's copies, newest first
consigne restore <file>          # list one file's copies
consigne restore <file> <time>   # put one back
```

A copy is named by its time, as the lists show it:

```bash
consigne restore ~/.codex/AGENTS.md 2026-12-26T14-03-07.482Z
```

This shows what would change and asks before it replaces the file. `--yes`
skips the question; without a terminal to ask on, `--yes` is required. The
current version is backed up first, so a restore can be undone, and if the file
changes while the question waits, nothing is restored. A file that was deleted
can be restored too.

## Development

`make check` runs golangci-lint (with gofumpt and goimports), the tests, and
`go vet` for macOS, as CI does; `make fmt` formats the code.

## License

MIT; see [LICENSE](LICENSE).
