# consigne: design notes

Status: design settled in outline, 2026-12-26. Of the features below, only
the backups are built: `consigne backup`, `consigne restore`, and the agent
plugin with the session-start hook.

consigne manages a user's global agent instructions: the user-level files that
coding agents such as Claude Code and Codex load in every session.

The name is French. A *consigne* is a standing instruction or order, and also
a left-luggage office, which covers both halves of the tool: the rules, and
the stored copies of them.

## The problem

Global instructions tend to grow into one hand-kept file that mixes personal
preferences, machine notes, tool conventions and blocks written by other
programs' installers. That causes several problems:

- All of it loads in every session, relevant or not.
- Each agent reads a different file (`~/.claude/CLAUDE.md`,
  `~/.codex/AGENTS.md`), and they can drift apart.
- Nothing shows which rules are stale, duplicated or contradictory.
- Unless the user versions the files, an unwanted change has no history to
  recover from.

Joining files together is easy. The harder and more valuable part is knowing
which rules are stale, conflicting or never relevant.

## Scope

**In scope:** global (user-level) instruction files only.

**Out of scope:**

- Project-level instructions.
- Deploying skills or plugins.
- Elaborate version control. Backups are plain timestamped copies.

**Not in the first version:** targeting fragments by directory. Global files
load everywhere, so it needs a mechanism beyond rendering.

## Decisions

The settled questions are in [decisions.md](decisions.md).

## Features

### Backups

When an instruction file changes, consigne saves a copy with a timestamp in
its filename. Copies are exact and complete, so one can be read or put back by
hand without consigne.

**Files covered** (DEC-16): the files below, when they exist. Files elsewhere
that one of them pulls in with an `@` import are not covered.

| Agent | Main files | Rules folder |
|---|---|---|
| Claude Code | `CLAUDE.md` in `~/.claude` | `rules/`, with its subfolders |
| Codex | `AGENTS.md` and `AGENTS.override.md` in `~/.codex` | none |
| Antigravity | `AGENTS.md` and `GEMINI.md`, each in `~/.gemini` and `~/.gemini/config` | `~/.gemini/config/rules/`, without subfolders |

`CLAUDE_CONFIG_DIR` and `CODEX_HOME` move the first two agents' folders, as
they do for the agents. In a rules folder, only `.md` files count. A file is
identified by the path the agent reads, even when that path is a symlink; the
copy holds the content the link leads to.

**Catching changes.** consigne takes a copy before each of its own writes, and
doesn't write if that copy fails. Hand edits and other installers bypass it, so
a session-start hook catches those. Several edits between sessions are saved
as one copy.

**The hook.** consigne's agent plugin carries it, for all three agents; the
command never edits an agent's settings (DEC-15). The hook runs
`consigne backup --hook`, which prints nothing and always exits 0, so it adds
nothing to the agent's context and never blocks a session (DEC-17). The same
holds when the command isn't installed. `consigne backup` run by hand does the
same work, says what it saved, and exits with an error if a file couldn't be
backed up; that is how to see why the hook isn't saving copies.

The hook runs the `consigne` on `PATH`. When there is none, it tries the
folders installs usually go to: Go's (`$GOBIN`, `$GOPATH/bin`, `~/go/bin`),
`~/.local/bin`, then Homebrew's (`/opt/homebrew/bin`, `/usr/local/bin`,
`/home/linuxbrew/.linuxbrew/bin`) (DEC-21).

**Skipping duplicates.** A copy is saved only when the content differs from
the last copy of that file. A deleted file adds no copy, and its earlier
copies stay.

**Where copies live.** Under `$XDG_STATE_HOME/consigne/backups/`
(`~/.local/state/consigne/backups/` by default, on macOS too), so agents don't
load them. Each file has a folder there that repeats its absolute path, and
its copies are named by UTC time to the millisecond, so that sorting by name
sorts by age (DEC-19):

```
~/.local/state/consigne/backups/home/ana/.codex/AGENTS.md/2026-12-26T14-03-07.482Z.md
```

This layout is the only record: there is no index to lose or repair. Later
versions must keep reading it. Only the user can read the copies. Saving never
overwrites an existing copy or leaves a partial one, even when several
sessions start at once.

**Retention.** Copies are kept forever (DEC-12).

**Restoring** (DEC-13, DEC-18, DEC-20). A copy is named by its file and its
time, as the listing shows them:

```
consigne restore                 list every file's copies
consigne restore <file>          list that file's copies
consigne restore <file> <time>   restore one, e.g. 2026-12-26T14-03-07.482Z
```

Restoring shows the diff and asks before replacing the file. `--yes` skips the
question; without a terminal or `--yes` it changes nothing and exits with an
error. A file that was deleted, or that backups no longer cover, still has its
copies listed and can be restored.

- It backs up the current file first, so a restore can be undone.
- If the file changes after the diff was shown, it stops.
- It puts a copy back only at the path it came from, recreating the file if it
  was deleted.
- It writes through a symlink rather than replacing it, and keeps the file's
  permissions. A recreated file is readable by the user only, as the copies
  are.

### Audit

Reports, without changing anything:

- size, since everything in these files loads in every session;
- duplicate rules;
- references to paths or commands that no longer exist;
- contradictory rules, through the agent skill rather than the command.

### Fragments

Instructions are kept as small named fragments and assembled into each
agent's file.

- **Sources:** the user's own fragments, plus ones that tools or teams
  publish. Each has a recorded origin.
- **Targeting:** by agent or machine, so a rule loads only where it applies.

### Rendering

consigne writes each agent's native file, in full, from the fragments.

- It shows a preview before it writes.
- Each rendered file starts with a marker line (see *The marker*).
- When the file was edited by hand, it stops, shows the diff, and offers to
  move the edit into a fragment.
- It recognizes the markers of known tools and preserves their blocks.
- It offers to import any other text it doesn't recognize as a fragment. It
  never drops that text silently.

### The marker

Every file consigne renders starts with this line:

```
<!-- Managed by consigne. Edit the fragments, not this file. -->
```

It tells people and agents not to edit the file directly, and lets other tools
see that consigne manages it without consigne installed or any knowledge of
its config or state. The wording is a contract with those tools, so settle it
before rendering ships and don't change it casually afterwards.

The marker says who manages the file, not that its content is current.
Reporting hand edits and out-of-date files is consigne's job.

## Build order

1. **Backups**, with the restore command and a first agent plugin that carries
   only the session-start hook.
2. **Audit:** the mechanical checks, then the skill for contradictions.
3. **Fragments and rendering.**
4. **Targeting by agent and machine, and published fragments.**

## To work out while building

None of these blocks the backups.

1. Which of Antigravity's global files consigne renders.
2. Which tools' markers to recognize first, and whether users can add more.
3. What happens when an installer writes its block again after the user
   imported it as a fragment.
4. Where fragments and the config live, and their format.
5. Which stage the TUI arrives in.
