package main

import (
	"bufio"
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/rogpeppe/go-internal/diff"

	"github.com/chocs-cat/consigne/internal/backup"
)

// runRestore is `consigne restore`, returning its exit status.
func runRestore(args []string, std streams) int {
	flags := flag.NewFlagSet("consigne restore", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	yes := flags.Bool("yes", false, "")
	args, err := parseMixed(flags, args)
	switch {
	case errors.Is(err, flag.ErrHelp):
		return write(std.out, std.err, usage)
	case err != nil:
		_, _ = fmt.Fprintf(std.err, "consigne restore: %v\n", err)
		return 2
	case len(args) > 2:
		_, _ = fmt.Fprintf(std.err, "consigne restore: unexpected argument %q\n", strings.Join(args[2:], " "))
		return 2
	case *yes && len(args) < 2:
		_, _ = fmt.Fprintln(std.err, "consigne restore: --yes needs a file and the time of the copy to restore")
		return 2
	}

	dir, err := backup.StateDir()
	if err != nil {
		return fail(std.err, err)
	}
	store := backup.New(dir)
	if len(args) == 0 {
		return listAll(store, std.out, std.err)
	}
	// Symlinks stay unresolved: copies are kept under the path the agent reads.
	path, err := filepath.Abs(args[0])
	if err != nil {
		return fail(std.err, err)
	}
	times, err := store.Times(path)
	if err != nil {
		return fail(std.err, err)
	}
	if len(times) == 0 {
		return fail(std.err, fmt.Errorf("no copies of %s; `consigne restore` lists the files that have some", path))
	}
	if len(args) == 1 {
		return write(std.out, std.err, listing(backup.File{Path: path, Times: times}))
	}
	return restore(store, path, args[1], *yes, std)
}

// parseMixed parses flags wherever they stand among the arguments, and returns
// the others. Arguments after "--" are never flags.
func parseMixed(flags *flag.FlagSet, args []string) ([]string, error) {
	var others []string
	for {
		if err := flags.Parse(args); err != nil {
			return nil, err
		}
		rest := flags.Args()
		if parsed := len(args) - len(rest); len(rest) == 0 || (parsed > 0 && args[parsed-1] == "--") {
			return append(others, rest...), nil
		}
		others = append(others, rest[0])
		args = rest[1:]
	}
}

// restore puts the copy named by at back at path, once the user has seen the
// diff and agreed (DEC-18).
func restore(store *backup.Store, path, at string, yes bool, std streams) int {
	content, err := store.Copy(path, at)
	if errors.Is(err, backup.ErrNoCopy) {
		err = fmt.Errorf("no copy of %s is named %q; `consigne restore <file>` lists its copies", path, at)
	}
	if err != nil {
		return fail(std.err, err)
	}
	current, err := backup.Current(path)
	if err != nil {
		return fail(std.err, err)
	}
	if current.Exists && bytes.Equal(current.Content, content) {
		return write(std.out, std.err, fmt.Sprintf("Nothing to do: %s already matches that copy\n", path))
	}

	text := changes(path, at, current, content)
	if !current.Exists {
		text += path + " doesn't exist; restoring creates it\n"
	}
	// Nobody agreed to a diff that couldn't be shown.
	if code := write(std.out, std.err, text); code != 0 {
		return code
	}
	if !yes {
		if !std.terminal {
			return fail(std.err, errors.New("nothing restored: there is no terminal to ask on; pass --yes to restore without asking"))
		}
		if code := write(std.out, std.err, "Restore this copy? [y/N] "); code != 0 {
			return code
		}
		yes, err := agreed(std.in)
		if err != nil {
			// No line was entered, so the cursor is still after the question.
			_, _ = fmt.Fprintln(std.out)
		}
		if !yes {
			return write(std.out, std.err, "Nothing restored\n")
		}
	}

	previous, err := store.Replace(path, current, content)
	if err != nil {
		return fail(std.err, fmt.Errorf("nothing restored to %s: %w", path, err))
	}
	text = fmt.Sprintf("Restored %s\n", path)
	if previous != "" {
		text += fmt.Sprintf("The version it replaced is saved as %s\n", previous)
	}
	return write(std.out, std.err, text)
}

// agreed reads one line and reports whether it says yes. Input that ends
// before the line does is a no, returned with the error.
func agreed(in io.Reader) (bool, error) {
	line, err := bufio.NewReader(in).ReadString('\n')
	if err != nil {
		return false, err
	}
	answer := strings.ToLower(strings.TrimSpace(line))
	return answer == "y" || answer == "yes", nil
}

// changes is the diff from the current file to the copy.
func changes(path, at string, current backup.Version, content []byte) string {
	text := string(diff.Diff(path+" (current)", current.Content, path+" ("+at+")", content))
	// The first line only repeats the two names.
	_, text, _ = strings.Cut(text, "\n")
	return visible(text)
}

// visible replaces the control characters that could hide part of a diff from
// whoever approves it, or drive their terminal. A change of line endings shows
// as a ^M.
func visible(text string) string {
	var b strings.Builder
	for _, r := range text {
		switch {
		case r == '\n' || r == '\t' || !unicode.IsControl(r):
			b.WriteRune(r)
		case r < 0x80:
			b.WriteByte('^')
			b.WriteRune(r ^ 0x40)
		default:
			fmt.Fprintf(&b, "<%U>", r)
		}
	}
	return b.String()
}

// listAll lists the copies of every file in the store.
func listAll(store *backup.Store, stdout, stderr io.Writer) int {
	files, err := store.Files()
	code := 0
	if err != nil {
		code = fail(stderr, err)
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

// fail reports err and returns the exit status for it.
func fail(stderr io.Writer, err error) int {
	_, _ = fmt.Fprintln(stderr, "consigne:", err)
	return 1
}
