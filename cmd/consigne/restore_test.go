package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// backUpFiles writes the files under dir and runs `consigne backup`.
func backUpFiles(t *testing.T, dir string, names ...string) {
	t.Helper()
	writeFiles(t, dir, names...)
	if code, _, stderr := runConsigne("backup"); code != 0 {
		t.Fatalf("backup: exit %d, stderr %q", code, stderr)
	}
}

// copyTimes returns the times of a file's copies, oldest first, from the names
// in the store.
func copyTimes(t *testing.T, state, path string) []string {
	t.Helper()
	var times []string
	for _, name := range tree(t, filepath.Join(state, "consigne", "backups", path)) {
		times = append(times, strings.TrimSuffix(name, ".md"))
	}
	return times
}

func TestRestoreListsCopies(t *testing.T) {
	home, state := testHome(t)
	old := t.TempDir()
	t.Setenv("CODEX_HOME", old)
	backUpFiles(t, old, "AGENTS.md")
	t.Setenv("CODEX_HOME", "")
	backUpFiles(t, home, ".claude/CLAUDE.md", ".gemini/GEMINI.md")
	claude := filepath.Join(home, ".claude", "CLAUDE.md")
	if err := os.WriteFile(claude, []byte("changed"), 0o644); err != nil {
		t.Fatal(err)
	}
	backUpFiles(t, home)
	if err := os.Remove(filepath.Join(home, ".gemini", "GEMINI.md")); err != nil {
		t.Fatal(err)
	}
	// None of these is a copy.
	folder := filepath.Join(state, "consigne", "backups", claude)
	times := copyTimes(t, state, claude)
	writeFiles(t, folder, ".tmp-123", "notes.md", "2026-12-26.md", "2026-12-26T12-00-00.482Z.md/stray.md")
	writeFiles(t, filepath.Join(state, "consigne", "backups"), "stray/2026-12-26T12-00-00.482Z.txt")

	code, stdout, stderr := runConsigne("restore")
	if code != 0 || stderr != "" {
		t.Errorf("exit %d, stderr %q", code, stderr)
	}
	claudeList := claude + "\n  " + times[1] + "\n  " + times[0] + "\n"
	blocks := []string{claudeList}
	for _, path := range []string{filepath.Join(home, ".gemini", "GEMINI.md"), filepath.Join(old, "AGENTS.md")} {
		blocks = append(blocks, path+"\n  "+copyTimes(t, state, path)[0]+"\n")
	}
	slices.Sort(blocks)
	if want := strings.Join(blocks, "\n"); stdout != want {
		t.Errorf("stdout:\n%s\nwant:\n%s", stdout, want)
	}

	t.Chdir(home)
	for _, name := range []string{claude, ".claude/CLAUDE.md", "./.claude/../.claude/CLAUDE.md"} {
		code, stdout, stderr := runConsigne("restore", name)
		if code != 0 || stderr != "" || stdout != claudeList {
			t.Errorf("restore %s: exit %d, stderr %q, stdout:\n%s", name, code, stderr, stdout)
		}
	}
}

func TestRestoreListsNothing(t *testing.T) {
	home, _ := testHome(t)
	if code, stdout, stderr := runConsigne("restore"); code != 0 || stdout == "" || stderr != "" {
		t.Errorf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	path := filepath.Join(home, ".claude", "CLAUDE.md")
	writeFiles(t, home, ".claude/CLAUDE.md")
	if code, stdout, stderr := runConsigne("restore", path); code != 1 || stdout != "" || !strings.Contains(stderr, path) {
		t.Errorf("exit %d, stdout %q, stderr %q; want 1 and the file's name", code, stdout, stderr)
	}
}

func TestRestoreKeepsSymlinksInPaths(t *testing.T) {
	home, _ := testHome(t)
	dotfiles := t.TempDir()
	writeFiles(t, dotfiles, "CLAUDE.md")
	if err := os.Symlink(dotfiles, filepath.Join(home, ".claude")); err != nil {
		t.Fatal(err)
	}
	backUpFiles(t, home)
	t.Chdir(home)
	code, stdout, stderr := runConsigne("restore", ".claude/CLAUDE.md")
	if want := filepath.Join(home, ".claude", "CLAUDE.md") + "\n"; code != 0 || !strings.HasPrefix(stdout, want) {
		t.Errorf("exit %d, stdout %q, stderr %q; want the copies of %s", code, stdout, stderr, want)
	}
}
