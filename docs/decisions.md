# Decisions

Settled questions, so they aren't reopened by accident. Each entry says what
was decided and why, and is cited from the docs and the code as `(DEC-n)`.

- An entry is a choice that had real alternatives and that the maintainer
  ruled on. Implementation details (wording, layout, internal structure) are
  not entries: the code and its tests record them.
- Add new entries at the end, numbered one past the greatest existing ID,
  with the month they were settled.
- To change one, discuss it first, then edit the entry in place (don't delete
  it) and add one line: "Changed YYYY-MM: … because …". Update every doc and
  code site that cites it. Never give a changed decision a new ID, and never
  append "clarified" paragraphs: if the wording was unclear, fix the wording.

Each entry has this shape:

```markdown
## DEC-1: <short title> (YYYY-MM)

What was decided and why, in a paragraph or two: the alternatives it rules
out and the reason they lost.

*Where:* the docs that carry the rule, if any.
```

## DEC-1: Its own project, not part of tack (2026-12)

consigne is a separate tool rather than a part of tack. It edits text the
user also edits by hand, while tack deploys whole items by symlink, and tack's
design lists managing global instructions as a non-goal.

## DEC-2: Go (2026-12)

consigne is written in Go.

## DEC-3: A CLI, a TUI and an agent plugin in the first version (2026-12)

The first version has three interfaces: a command, a TUI, and an agent plugin
with a skill.

## DEC-4: Claude Code, Codex and Antigravity first (2026-12)

The first version supports these three agents.

## DEC-5: consigne owns each whole file it renders (2026-12)

consigne owns the whole of a file it renders, not a section of it.

*Where:* `docs/design.md` (Rendering).

## DEC-6: Other tools' blocks are preserved, unknown text is imported (2026-12)

consigne recognizes known tools' markers and preserves those blocks. It offers
to import any other text it doesn't know as a fragment, and never drops it
silently.

*Where:* `docs/design.md` (Rendering).

## DEC-7: Rendered files start with a fixed marker line (2026-12)

Each rendered file starts with a fixed line that other tools can detect without
consigne installed.

*Where:* `docs/design.md` (The marker).

## DEC-8: Hand edits stop a render (2026-12)

When a rendered file was edited by hand, consigne stops, shows the diff, and
offers to move the edit into a fragment.

*Where:* `docs/design.md` (Rendering).

## DEC-9: Each agent's file is rendered in full (2026-12)

No agent's file imports or depends on another's.

*Where:* `docs/design.md` (Rendering).

## DEC-10: No special handling for dotfile managers (2026-12)

consigne writes to the files and does nothing special for dotfile managers.

## DEC-11: The command calls no model (2026-12)

The agent skill looks for contradictory rules. The command's own checks stay
mechanical.

*Where:* `docs/design.md` (Audit).

## DEC-12: Backups are kept forever (2026-12)

consigne never deletes a backup.

*Where:* `docs/design.md` (Backups).

## DEC-13: A small restore command (2026-12)

consigne has a small command for restoring a backup.

*Where:* `docs/design.md` (Backups).

## DEC-14: Backups, then the audit, then the rest (2026-12)

Backups are built first, then the audit, then fragments and rendering, then
targeting and published fragments.

*Where:* `docs/design.md` (Build order).

## DEC-15: The agent plugin carries the session-start hook (2026-12)

Installing consigne's plugin in an agent turns the hook on, and removing it
turns it off. A command that installs the hook was ruled out because it would
edit settings files that users and dotfile managers also edit. Leaving users
to paste a snippet was ruled out because it is easy to skip. The cost is that
users install both the command and the plugin.

*Where:* `docs/design.md` (Backups).

## DEC-16: Backups cover the main files and the rules folders (2026-12)

Backups cover each agent's main global files and the Markdown files in its
global rules folder. Main files alone would leave edits to a rules folder
unrecoverable. Following `@` imports would copy files from arbitrary places.

*Where:* `docs/design.md` (Backups).

## DEC-17: The session-start hook is silent (2026-12)

The hook shows nothing and adds nothing to the agent's context, whether it
saves a copy or fails. A notice would also appear after the user's own edits,
and agents differ in whether they can show one.

*Where:* `docs/design.md` (Backups).

## DEC-18: A restore asks first (2026-12)

Restoring a copy shows the diff and asks before it replaces the file, with
`--yes` for scripts and agents. Replacing it straight away was ruled out: a
restore can be undone, but a wrong pick would be live until noticed.

*Where:* `docs/design.md` (Backups).

## DEC-19: Copies are named by a readable UTC time (2026-12)

A copy is named like `2026-12-26T14-03-07.482Z.md`: always UTC, always three
decimals. The compact ISO form (`20261226T140307.482Z`) was ruled out because
it is harder to read when browsing the folder, and times to the second because
two copies in the same second would need a suffix. Dashes stand in for the
colons, which Finder shows as slashes.

*Where:* `docs/design.md` (Backups).

## DEC-20: A copy to restore is named by its file and time (2026-12)

`consigne restore <file> <time>` restores a copy, with the time written as in
the copy's name. Numbers counting back from the newest copy were ruled out
because they shift whenever a session saves another one, so an old listing
could point to the wrong copy. The copy's own path was ruled out because it
makes for long lines, in the command and in the listing.

*Where:* `docs/design.md` (Backups).

## DEC-21: The hook also looks for consigne outside PATH (2026-12)

When `consigne` isn't on `PATH`, the session-start hook tries the folders that
Go, Homebrew and user installs put commands in. Relying on `PATH` alone was
ruled out: `go install` uses a folder that is often not on it, agents started
from the desktop may see a shorter one, and the hook is silent (DEC-17), so
nobody would learn that no copies are being saved. The cost is a short list of
folders to maintain; an install anywhere else is still missed silently.

*Where:* `docs/design.md` (Backups).
