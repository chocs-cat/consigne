package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/chocs-cat/consigne/internal/agents"
	"github.com/chocs-cat/consigne/internal/backup"
)

// hookWait is how long the hook may hold up a session's start.
const hookWait = 5 * time.Second

// runBackup is `consigne backup`, returning its exit status.
func runBackup(args []string, stdout, stderr io.Writer) int {
	// Checked before parsing: a hook stays silent and successful even with
	// arguments this version doesn't know (DEC-17).
	if slices.Contains(args, "--hook") || slices.Contains(args, "-hook") {
		runHook(func() { backUp(io.Discard, io.Discard) }, hookWait)
		return 0
	}

	flags := flag.NewFlagSet("consigne backup", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	err := flags.Parse(args)
	switch {
	case errors.Is(err, flag.ErrHelp):
		return write(stdout, stderr, usage)
	case err != nil:
		_, _ = fmt.Fprintf(stderr, "consigne backup: %v\n", err)
		return 2
	case flags.NArg() > 0:
		_, _ = fmt.Fprintf(stderr, "consigne backup: unexpected argument %q\n", strings.Join(flags.Args(), " "))
		return 2
	}
	return backUp(stdout, stderr)
}

// runHook runs work for at most wait. Work cut off when the process then exits
// is an interrupted save, which loses nothing: the next session saves again.
func runHook(work func(), wait time.Duration) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		// A panic would print a trace and fail the hook.
		defer func() { _ = recover() }()
		work()
	}()
	select {
	case <-done:
	case <-time.After(wait):
	}
}

// backUp saves a copy of each covered file that changed, reports what it did,
// and returns the exit status. One failure doesn't stop the other files.
func backUp(stdout, stderr io.Writer) int {
	code := 0
	fail := func(err error) {
		_, _ = fmt.Fprintln(stderr, "consigne:", err)
		code = 1
	}

	dir, err := backup.StateDir()
	if err != nil {
		fail(err)
		return code
	}
	files, err := agents.Files()
	if err != nil {
		fail(err)
	}
	store := backup.New(dir)
	var report strings.Builder
	saved, unchanged := 0, 0
	for _, path := range files {
		outcome, err := store.Save(path)
		switch {
		case err != nil:
			fail(err)
		case outcome == backup.Saved:
			saved++
			fmt.Fprintf(&report, "Saved a copy of %s\n", path)
		case outcome == backup.Unchanged:
			unchanged++
		}
	}
	switch {
	case saved > 0:
	case unchanged > 0:
		fmt.Fprintf(&report, "Nothing new to save (unchanged files: %d)\n", unchanged)
	case code == 0:
		report.WriteString("No global instruction files found\n")
	}
	return max(code, write(stdout, stderr, report.String()))
}
