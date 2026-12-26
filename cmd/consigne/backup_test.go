package main

import (
	"bytes"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

// testHome points everything the command reads or writes at temporary folders.
func testHome(t *testing.T) (home, state string) {
	t.Helper()
	home, state = t.TempDir(), filepath.Join(t.TempDir(), "state")
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", state)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("CODEX_HOME", "")
	return home, state
}

// writeFiles creates files under dir, each holding its own relative path.
func writeFiles(t *testing.T, dir string, names ...string) {
	t.Helper()
	for _, name := range names {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(name), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// tree returns the files below dir, as sorted relative paths.
func tree(t *testing.T, dir string) []string {
	t.Helper()
	var files []string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			rel, _ := filepath.Rel(dir, path)
			files = append(files, rel)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

// backedUp returns the files below dir that have copies, as sorted relative
// paths.
func backedUp(t *testing.T, state, dir string) []string {
	t.Helper()
	var files []string
	for _, copied := range tree(t, filepath.Join(state, "consigne", "backups", dir)) {
		files = append(files, filepath.Dir(copied))
	}
	return files
}

func runConsigne(args ...string) (code int, stdout, stderr string) {
	return runWith(strings.NewReader(""), false, args...)
}

// runWith is runConsigne with input to read, from a terminal or not.
func runWith(in io.Reader, terminal bool, args ...string) (code int, stdout, stderr string) {
	var out, errOut bytes.Buffer
	code = run(args, streams{in: in, out: &out, err: &errOut, terminal: terminal})
	return code, out.String(), errOut.String()
}

func TestBackupCoversTheAgentsFiles(t *testing.T) {
	home, state := testHome(t)
	covered := []string{
		".claude/CLAUDE.md",
		".claude/rules/go.md",
		".claude/rules/web/css/colors.md",
		".codex/AGENTS.md",
		".codex/AGENTS.override.md",
		".gemini/AGENTS.md",
		".gemini/GEMINI.md",
		".gemini/config/AGENTS.md",
		".gemini/config/GEMINI.md",
		".gemini/config/rules/go.md",
	}
	writeFiles(t, home, covered...)
	writeFiles(t, home,
		".claude/imported.md",
		".claude/rules/notes.txt",
		".codex/rules/go.md",
		".gemini/config/rules/notes.txt",
		".gemini/config/rules/web/css.md",
	)
	before := tree(t, home)

	code, stdout, stderr := runConsigne("backup")
	if code != 0 || stderr != "" {
		t.Errorf("exit %d, stderr %q", code, stderr)
	}
	for _, name := range covered {
		if !strings.Contains(stdout, filepath.Join(home, name)+"\n") {
			t.Errorf("stdout doesn't name %s:\n%s", name, stdout)
		}
	}
	if got := backedUp(t, state, home); !slices.Equal(got, covered) {
		t.Errorf("backed up %q, want %q", got, covered)
	}
	if got := tree(t, home); !slices.Equal(got, before) {
		t.Errorf("the home folder now holds %q, want %q", got, before)
	}

	code, stdout, stderr = runConsigne("backup")
	if code != 0 || stderr != "" || strings.Contains(stdout, home) {
		t.Errorf("second run: exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	if got := backedUp(t, state, home); !slices.Equal(got, covered) {
		t.Errorf("second run: backed up %q, want %q", got, covered)
	}
}

func TestBackupHonorsMovedFolders(t *testing.T) {
	home, state := testHome(t)
	moved := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(moved, "claude"))
	t.Setenv("CODEX_HOME", filepath.Join(moved, "codex"))
	writeFiles(t, home, ".claude/CLAUDE.md", ".codex/AGENTS.md")
	want := []string{"claude/CLAUDE.md", "claude/rules/go.md", "codex/AGENTS.md"}
	writeFiles(t, moved, want...)

	if code, _, stderr := runConsigne("backup"); code != 0 || stderr != "" {
		t.Errorf("exit %d, stderr %q", code, stderr)
	}
	if got := backedUp(t, state, moved); !slices.Equal(got, want) {
		t.Errorf("backed up %q, want %q", got, want)
	}
	if _, err := os.Stat(filepath.Join(state, "consigne", "backups", home)); err == nil {
		t.Error("the default folders were backed up too")
	}
}

func TestBackupWithNoFiles(t *testing.T) {
	testHome(t)
	if code, stdout, stderr := runConsigne("backup"); code != 0 || stdout == "" || stderr != "" {
		t.Errorf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}

func TestBackupFollowsLinkedRules(t *testing.T) {
	home, state := testHome(t)
	shared := t.TempDir()
	writeFiles(t, shared, "team.md")
	writeFiles(t, home, ".claude/rules/go.md")
	rules := filepath.Join(home, ".claude", "rules")
	for link, target := range map[string]string{
		"shared":  shared,
		"loop":    rules,
		"gone.md": filepath.Join(shared, "gone.md"),
	} {
		if err := os.Symlink(target, filepath.Join(rules, link)); err != nil {
			t.Fatal(err)
		}
	}

	if code, _, stderr := runConsigne("backup"); code != 0 || stderr != "" {
		t.Errorf("exit %d, stderr %q", code, stderr)
	}
	want := []string{"go.md", "shared/team.md"}
	if got := backedUp(t, state, rules); !slices.Equal(got, want) {
		t.Errorf("backed up %q, want %q", got, want)
	}
}

func TestBackupFailures(t *testing.T) {
	// A named pipe can't be backed up, whoever runs the tests.
	setUp := func(t *testing.T) (home, state, pipe string) {
		home, state = testHome(t)
		writeFiles(t, home, ".claude/rules/go.md", ".codex/AGENTS.md")
		pipe = filepath.Join(home, ".claude", "CLAUDE.md")
		if err := syscall.Mkfifo(pipe, 0o600); err != nil {
			t.Fatal(err)
		}
		return home, state, pipe
	}
	want := []string{".claude/rules/go.md", ".codex/AGENTS.md"}

	t.Run("by hand", func(t *testing.T) {
		home, state, pipe := setUp(t)
		code, _, stderr := runConsigne("backup")
		if code != 1 || !strings.Contains(stderr, pipe) {
			t.Errorf("exit %d, stderr %q; want 1 and the file's name", code, stderr)
		}
		if got := backedUp(t, state, home); !slices.Equal(got, want) {
			t.Errorf("backed up %q, want %q", got, want)
		}
	})
	t.Run("hook", func(t *testing.T) {
		home, state, _ := setUp(t)
		wantSilence(t, "backup", "--hook")
		if got := backedUp(t, state, home); !slices.Equal(got, want) {
			t.Errorf("backed up %q, want %q", got, want)
		}
	})
	t.Run("hook without a usable state folder", func(t *testing.T) {
		_, state, _ := setUp(t)
		if err := os.WriteFile(state, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		wantSilence(t, "backup", "--hook")
	})
	t.Run("hook with an unknown argument", func(t *testing.T) {
		setUp(t)
		wantSilence(t, "backup", "--hook", "--from-a-later-version")
	})
}

func wantSilence(t *testing.T, args ...string) {
	t.Helper()
	if code, stdout, stderr := runConsigne(args...); code != 0 || stdout != "" || stderr != "" {
		t.Errorf("%q: exit %d, stdout %q, stderr %q; want 0 and silence", args, code, stdout, stderr)
	}
}

func TestHookGivesUp(_ *testing.T) {
	stuck := make(chan struct{})
	defer close(stuck)
	runHook(func() { <-stuck }, time.Millisecond)
	runHook(func() { panic("a bug") }, time.Minute)
}
