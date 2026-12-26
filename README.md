<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/logo-dark.svg">
  <img alt="consigne" src="docs/logo-light.svg" height="64">
</picture>

consigne manages your global agent instructions: the user-level files that
coding agents such as Claude Code and Codex load in every session.

It is at an early stage: so far it backs those files up, by hand or at the start
of every agent session, and restores them. Next comes an audit of what is in the
files, then rendering each agent's file from small fragments. The
[design](docs/design.md) describes the plan.

## Install

Needs Go 1.26 or later, on macOS or Linux:

```bash
go install github.com/chocs-cat/consigne/cmd/consigne@latest
```

### The agent plugin

The plugin backs up the files that changed at the start of every session. It
runs the command installed above, so it needs both. Install it in each agent you
use; any one of them backs up the files of all three.

**Claude Code:**

```bash
claude plugin marketplace add chocs-cat/consigne
claude plugin install consigne@consigne
```

**Codex:**

```bash
codex plugin marketplace add chocs-cat/consigne
codex plugin add consigne@consigne
```

Codex doesn't run a plugin's hook until you trust it. Start `codex`, choose to
review the hooks when it asks (or enter `/hooks`), open the `SessionStart` hook
from `consigne@consigne`, and press `t`. Codex asks again whenever the hook
changes and after each plugin update; until you trust it, no copies are saved.

**Antigravity**, from a clone of this repository (not yet tested in Antigravity
itself):

```bash
git clone https://github.com/chocs-cat/consigne
agy plugin install ./consigne/plugins/consigne
```

**Check that it works.** Change one of the files, start a new session and send a
message, then run `consigne restore`: the file has a new copy. The plugin never
shows anything, even when it can't save, so if there is no copy, run
`consigne backup` to see why. If that works, the plugin may not be finding the
command. It looks on `PATH`, then in `$GOBIN`, `$GOPATH/bin`, `~/go/bin`,
`~/.local/bin`, `/opt/homebrew/bin`, `/usr/local/bin` and
`/home/linuxbrew/.linuxbrew/bin`.

**Remove it** with the lines for your agent; the copies stay:

```bash
claude plugin uninstall consigne@consigne
claude plugin marketplace remove consigne

codex plugin remove consigne@consigne
codex plugin marketplace remove consigne

agy plugin uninstall consigne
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

`consigne backup --hook` is what the plugin runs: it does the same work, but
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
