// Command consigne manages a user's global agent instructions: the user-level
// files coding agents such as Claude Code and Codex load in every session.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"runtime/debug"
	"strings"

	"golang.org/x/term"
)

const usage = `consigne manages the global instructions your coding agents load in every session.

Usage:
  consigne backup                 save a copy of each instruction file that
                                  changed
  consigne backup --hook          the same, for a session-start hook: prints
                                  nothing and always succeeds
  consigne restore                list the saved copies of every file
  consigne restore <file>         list the saved copies of one file
  consigne restore <file> <time>  show what putting that copy back would
                                  change, ask, and restore it; --yes skips the
                                  question
  consigne --version              print the version and exit
  consigne --help                 print this help and exit

Backups cover the global instruction files of Claude Code, Codex and
Antigravity. Copies are kept in $XDG_STATE_HOME/consigne/backups, by default
~/.local/state/consigne/backups, and are never deleted. Restoring backs up the
current file first, so it can be undone.
`

// version is set at release build time with -ldflags "-X main.version=…".
// Builds without it (go install, go build) take it from the module's build
// info instead.
var version = ""

// versionString returns the version to report, without a leading "v".
func versionString() string {
	v := version
	if v == "" {
		if info, ok := debug.ReadBuildInfo(); ok {
			v = info.Main.Version
		}
	}
	if v == "" || v == "(devel)" {
		return "devel"
	}
	return strings.TrimPrefix(v, "v")
}

func main() {
	os.Exit(run(os.Args[1:], streams{
		in:  os.Stdin,
		out: os.Stdout,
		err: os.Stderr,
		// A question needs someone to read it as well as to answer it.
		terminal: term.IsTerminal(int(os.Stdin.Fd())) && term.IsTerminal(int(os.Stdout.Fd())),
	}))
}

// streams are what the command reads and writes.
type streams struct {
	in       io.Reader
	out, err io.Writer
	// terminal is whether a user is there to answer a question.
	terminal bool
}

// run is the command's body, returning its exit status.
func run(args []string, std streams) int {
	stdout, stderr := std.out, std.err
	flags := flag.NewFlagSet("consigne", flag.ContinueOnError)
	// Usage is printed below, to stdout when it was asked for.
	flags.SetOutput(io.Discard)
	showVersion := flags.Bool("version", false, "")
	err := flags.Parse(args)
	switch {
	case errors.Is(err, flag.ErrHelp):
		return write(stdout, stderr, usage)
	case err != nil:
		_, _ = fmt.Fprintf(stderr, "consigne: %v\n", err)
		return 2
	case *showVersion:
		return write(stdout, stderr, "consigne "+versionString()+"\n")
	case flags.Arg(0) == "backup":
		return runBackup(flags.Args()[1:], stdout, stderr)
	case flags.Arg(0) == "restore":
		return runRestore(flags.Args()[1:], std)
	case flags.NArg() > 0:
		_, _ = fmt.Fprintf(stderr, "consigne: unknown command %q\n", strings.Join(flags.Args(), " "))
		return 2
	default:
		return write(stdout, stderr, usage)
	}
}

// write prints text to stdout and returns the exit status.
func write(stdout, stderr io.Writer, text string) int {
	if _, err := io.WriteString(stdout, text); err != nil {
		_, _ = fmt.Fprintln(stderr, "consigne:", err)
		return 1
	}
	return 0
}
