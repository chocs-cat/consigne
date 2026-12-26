package main

import (
	"io"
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

// restorable is a home whose CLAUDE.md has a copy holding "one\n" and now
// holds "two\n", not backed up.
func restorable(t *testing.T) (state, path, at string) {
	t.Helper()
	home, state := testHome(t)
	path = filepath.Join(home, ".claude", "CLAUDE.md")
	backUpFiles(t, home, ".claude/CLAUDE.md")
	setContent(t, path, "one\n")
	backUpFiles(t, home)
	setContent(t, path, "two\n")
	return state, path, copyTimes(t, state, path)[1]
}

func setContent(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func wantContent(t *testing.T, path, want string) {
	t.Helper()
	if got, err := os.ReadFile(path); err != nil || string(got) != want {
		t.Errorf("%s holds %q (%v), want %q", path, got, err, want)
	}
}

func TestRestoreAndUndo(t *testing.T) {
	state, path, at := restorable(t)
	code, stdout, stderr := runWith(strings.NewReader("y\n"), true, "restore", path, at)
	if code != 0 || stderr != "" {
		t.Errorf("exit %d, stderr %q", code, stderr)
	}
	for _, want := range []string{"-two\n", "+one\n", "Restored " + path} {
		if !strings.Contains(stdout, want) {
			t.Errorf("stdout doesn't have %q:\n%s", want, stdout)
		}
	}
	wantContent(t, path, "one\n")

	times := copyTimes(t, state, path)
	previous := times[len(times)-1]
	if !strings.Contains(stdout, previous) {
		t.Errorf("stdout doesn't name the copy that undoes it, %s:\n%s", previous, stdout)
	}
	if code, _, stderr := runConsigne("restore", path, previous, "--yes"); code != 0 {
		t.Errorf("undo: exit %d, stderr %q", code, stderr)
	}
	wantContent(t, path, "two\n")
}

func TestRestoreNotAgreed(t *testing.T) {
	for _, tt := range []struct {
		name, input string
		terminal    bool
		code        int
	}{
		{"no", "n\n", true, 0},
		{"just enter", "\n", true, 0},
		{"end of input", "", true, 0},
		{"end of input in the answer", "y", true, 0},
		{"no terminal", "y\n", false, 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			state, path, at := restorable(t)
			before := tree(t, state)
			code, stdout, stderr := runWith(strings.NewReader(tt.input), tt.terminal, "restore", path, at)
			if code != tt.code || (stderr != "") != (tt.code != 0) {
				t.Errorf("exit %d, stderr %q; want %d", code, stderr, tt.code)
			}
			if !strings.Contains(stdout, "+one\n") {
				t.Errorf("the diff wasn't shown:\n%s", stdout)
			}
			wantContent(t, path, "two\n")
			if got := tree(t, state); !slices.Equal(got, before) {
				t.Errorf("the state folder now holds %q, want %q", got, before)
			}
		})
	}
}

// answer runs a function when the command reads the answer, then says yes.
type answer struct {
	meanwhile func()
	io.Reader
}

func (a *answer) Read(p []byte) (int, error) {
	if a.meanwhile != nil {
		a.meanwhile()
		a.meanwhile = nil
	}
	return a.Reader.Read(p)
}

func TestRestoreStopsWhenTheFileChanges(t *testing.T) {
	_, path, at := restorable(t)
	ask := func(meanwhile func()) {
		t.Helper()
		in := &answer{meanwhile, strings.NewReader("y\n")}
		if code, _, stderr := runWith(in, true, "restore", path, at); code != 1 || !strings.Contains(stderr, path) {
			t.Errorf("exit %d, stderr %q; want 1 and the file's name", code, stderr)
		}
	}
	remove := func() {
		if err := os.Remove(path); err != nil {
			t.Error(err)
		}
	}
	ask(func() { setContent(t, path, "edited") })
	wantContent(t, path, "edited")
	ask(remove)
	if _, err := os.Lstat(path); err == nil {
		t.Error("the deleted file came back")
	}
	ask(func() { setContent(t, path, "") })
	wantContent(t, path, "")
}

func TestRestoreDeletedFile(t *testing.T) {
	_, path, at := restorable(t)
	if err := os.RemoveAll(filepath.Dir(path)); err != nil {
		t.Fatal(err)
	}
	if code, _, stderr := runConsigne("restore", "--yes", path, at); code != 0 || stderr != "" {
		t.Errorf("exit %d, stderr %q", code, stderr)
	}
	wantContent(t, path, "one\n")
}

func TestRestoreNothingToDo(t *testing.T) {
	state, path, at := restorable(t)
	setContent(t, path, "one\n")
	before := tree(t, state)
	if code, stdout, stderr := runConsigne("restore", path, at); code != 0 || stdout == "" || stderr != "" {
		t.Errorf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	if got := tree(t, state); !slices.Equal(got, before) {
		t.Errorf("the state folder now holds %q, want %q", got, before)
	}
}

func TestRestoreUnknownTime(t *testing.T) {
	state, path, at := restorable(t)
	// A real copy, but of another file.
	other := filepath.Join(state, "consigne", "backups", "other", at+".md")
	writeFiles(t, filepath.Dir(other), at+".md")
	up := strings.Repeat("../", strings.Count(path, "/"))
	for _, bad := range []string{"2020-01-01T00-00-00.000Z", "latest", "", at + ".md", up + "other/" + at} {
		code, _, stderr := runConsigne("restore", "--yes", path, bad)
		if code != 1 || !strings.Contains(stderr, path) {
			t.Errorf("time %q: exit %d, stderr %q; want 1 and the file's name", bad, code, stderr)
		}
		wantContent(t, path, "two\n")
	}
}

func TestRestoreDiffShowsControlCharacters(t *testing.T) {
	_, path, at := restorable(t)
	setContent(t, path, "one\r\n\x1b[2Khidden\u009b\n")
	_, stdout, _ := runConsigne("restore", path, at)
	if !strings.Contains(stdout, "-one^M\n-^[[2Khidden<U+009B>\n+one\n") {
		t.Errorf("stdout:\n%q", stdout)
	}
}

func TestRestoreUsageErrors(t *testing.T) {
	_, path, at := restorable(t)
	for _, args := range [][]string{{"--yes"}, {path, "--yes"}, {path, at, "extra", "--yes"}, {"--nope"}} {
		if code, stdout, stderr := runConsigne(append([]string{"restore"}, args...)...); code != 2 || stdout != "" || stderr == "" {
			t.Errorf("%q: exit %d, stdout %q, stderr %q; want 2", args, code, stdout, stderr)
		}
	}
	wantContent(t, path, "two\n")
}
