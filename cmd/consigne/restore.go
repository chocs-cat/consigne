package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/chocs-cat/consigne/internal/backup"
)

// runRestore is `consigne restore`, returning its exit status.
func runRestore(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("consigne restore", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	err := flags.Parse(args)
	switch {
	case errors.Is(err, flag.ErrHelp):
		return write(stdout, stderr, usage)
	case err != nil:
		_, _ = fmt.Fprintf(stderr, "consigne restore: %v\n", err)
		return 2
	case flags.NArg() > 1:
		_, _ = fmt.Fprintf(stderr, "consigne restore: unexpected argument %q\n", strings.Join(flags.Args()[1:], " "))
		return 2
	}

	fail := func(err error) int {
		_, _ = fmt.Fprintln(stderr, "consigne:", err)
		return 1
	}
	dir, err := backup.StateDir()
	if err != nil {
		return fail(err)
	}
	store := backup.New(dir)
	if flags.NArg() == 0 {
		return listAll(store, stdout, stderr)
	}
	// Symlinks stay unresolved: copies are kept under the path the agent reads.
	path, err := filepath.Abs(flags.Arg(0))
	if err != nil {
		return fail(err)
	}
	times, err := store.Times(path)
	if err != nil {
		return fail(err)
	}
	if len(times) == 0 {
		return fail(noCopies(path))
	}
	return write(stdout, stderr, listing(backup.File{Path: path, Times: times}))
}

// listAll lists the copies of every file in the store.
func listAll(store *backup.Store, stdout, stderr io.Writer) int {
	files, err := store.Files()
	code := 0
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "consigne:", err)
		code = 1
	}
	var text string
	switch {
	case len(files) > 0:
		text = listing(files...)
	case err == nil:
		text = "No copies saved yet; `consigne backup` saves them\n"
	}
	return max(code, write(stdout, stderr, text))
}

// listing shows each file's path with its copies' times below it, newest
// first.
func listing(files ...backup.File) string {
	var b strings.Builder
	for i, f := range files {
		if i > 0 {
			b.WriteString("\n")
		}
		fmt.Fprintf(&b, "%s\n", f.Path)
		for _, t := range f.Times {
			fmt.Fprintf(&b, "  %s\n", t)
		}
	}
	return b.String()
}

func noCopies(path string) error {
	return fmt.Errorf("no copies of %s; `consigne restore` lists the files that have some", path)
}
