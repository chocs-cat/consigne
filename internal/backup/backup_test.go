package backup

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

var noon = time.Date(2026, 12, 26, 12, 0, 0, 482_900_000, time.UTC)

// fixture is a store with a settable clock, and a file to back up.
type fixture struct {
	*Store
	t     *testing.T
	clock time.Time
	path  string
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	dir := t.TempDir()
	f := &fixture{t: t, clock: noon, path: filepath.Join(dir, "home", "AGENTS.md")}
	f.Store = New(filepath.Join(dir, "state", "consigne"))
	f.now = func() time.Time { return f.clock }
	if err := os.Mkdir(filepath.Dir(f.path), 0o755); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *fixture) write(content string) {
	f.t.Helper()
	if err := os.WriteFile(f.path, []byte(content), 0o644); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) save(want Outcome) {
	f.t.Helper()
	if got, err := f.Save(f.path); err != nil || got != want {
		f.t.Fatalf("Save = %v, %v; want %v", got, err, want)
	}
}

func (f *fixture) folder() string { return filepath.Join(f.dir, "backups", f.path) }

// copies returns every entry in the file's folder as "name=content", sorted by
// name.
func (f *fixture) copies() []string {
	f.t.Helper()
	entries, err := os.ReadDir(f.folder())
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		f.t.Fatal(err)
	}
	var got []string
	for _, e := range entries {
		content, err := os.ReadFile(filepath.Join(f.folder(), e.Name()))
		if err != nil {
			f.t.Fatal(err)
		}
		got = append(got, e.Name()+"="+string(content))
	}
	return got
}

func (f *fixture) wantCopies(want ...string) {
	f.t.Helper()
	if got := f.copies(); !slices.Equal(got, want) {
		f.t.Errorf("copies = %q, want %q", got, want)
	}
}

func TestSaveOnlyChanges(t *testing.T) {
	f := newFixture(t)
	f.save(Missing)
	if _, err := os.Stat(f.dir); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a missing file created the state folder (%v)", err)
	}

	f.write("one\r\n\x00")
	f.save(Saved)
	f.clock = noon.Add(time.Second)
	f.save(Unchanged)
	f.write("two")
	f.save(Saved)
	f.clock = noon.Add(time.Minute)
	f.write("one\r\n\x00")
	f.save(Saved)

	if err := os.Remove(f.path); err != nil {
		t.Fatal(err)
	}
	f.save(Missing)
	f.wantCopies(
		"2026-12-26T12-00-00.482Z.md=one\r\n\x00",
		"2026-12-26T12-00-01.482Z.md=two",
		"2026-12-26T12-01-00.482Z.md=one\r\n\x00",
	)
}

func TestSaveKeepsAgeOrder(t *testing.T) {
	f := newFixture(t)
	f.write("one")
	f.save(Saved)
	f.write("two") // in the same millisecond
	f.save(Saved)
	f.clock = noon.Add(-time.Hour) // the clock went back
	f.write("three")
	f.save(Saved)
	f.save(Unchanged)
	f.wantCopies(
		"2026-12-26T12-00-00.482Z.md=one",
		"2026-12-26T12-00-00.483Z.md=two",
		"2026-12-26T12-00-00.484Z.md=three",
	)
}

func TestSaveFollowsSymlinks(t *testing.T) {
	f := newFixture(t)
	target := filepath.Join(t.TempDir(), "dotfiles")
	if err := os.Mkdir(target, 0o755); err != nil {
		t.Fatal(err)
	}
	// Both the folder and the file are links.
	if err := os.WriteFile(filepath.Join(target, "shared.md"), []byte("shared"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("shared.md", filepath.Join(target, "AGENTS.md")); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(filepath.Dir(f.path), ".codex")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	f.path = filepath.Join(link, "AGENTS.md")
	f.save(Saved)
	f.wantCopies("2026-12-26T12-00-00.482Z.md=shared")
}

func TestCopiesArePrivate(t *testing.T) {
	f := newFixture(t)
	f.write("secret")
	f.save(Saved)
	err := filepath.WalkDir(filepath.Dir(f.dir), func(path string, _ fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := os.Lstat(path)
		if err == nil && info.Mode().Perm()&0o077 != 0 {
			t.Errorf("%s has mode %v", path, info.Mode())
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestConcurrentSaves(t *testing.T) {
	f := newFixture(t)
	// Each round replaces the file, then saves it from several stores at once,
	// as sessions starting together do.
	var want []string
	for _, content := range []string{"one", "two", "three"} {
		f.write(content)
		want = append(want, content)
		var wg sync.WaitGroup
		for range 8 {
			wg.Go(func() {
				s := New(f.dir)
				s.now = func() time.Time { return noon }
				s.lockWait = time.Minute
				if _, err := s.Save(f.path); err != nil {
					t.Error(err)
				}
			})
		}
		wg.Wait()
	}
	var got []string
	for _, c := range f.copies() {
		_, content, _ := strings.Cut(c, "=")
		got = append(got, content)
	}
	if !slices.Equal(got, want) {
		t.Errorf("copies hold %q, want %q", got, want)
	}
}

func TestInterruptedSaveIsIgnored(t *testing.T) {
	f := newFixture(t)
	f.write("one")
	f.save(Saved)
	leftover := filepath.Join(f.folder(), tempPrefix+"123")
	if err := os.WriteFile(leftover, []byte("tw"), 0o600); err != nil {
		t.Fatal(err)
	}
	f.save(Unchanged)
	f.write("two")
	f.save(Saved)
	f.wantCopies("2026-12-26T12-00-00.482Z.md=one", "2026-12-26T12-00-00.483Z.md=two")
}

func TestSaveFails(t *testing.T) {
	t.Run("named pipe", func(t *testing.T) {
		f := newFixture(t)
		if err := syscall.Mkfifo(f.path, 0o600); err != nil {
			t.Fatal(err)
		}
		if got, err := f.Save(f.path); err == nil {
			t.Errorf("Save = %v, want an error", got)
		}
	})
	t.Run("state folder is a file", func(t *testing.T) {
		f := newFixture(t)
		f.write("one")
		if err := os.WriteFile(filepath.Dir(f.dir), nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if got, err := f.Save(f.path); err == nil {
			t.Errorf("Save = %v, want an error", got)
		}
	})
	t.Run("locked", func(t *testing.T) {
		f := newFixture(t)
		f.write("one")
		if err := os.MkdirAll(f.dir, 0o700); err != nil {
			t.Fatal(err)
		}
		unlock, err := f.lock()
		if err != nil {
			t.Fatal(err)
		}
		defer unlock()
		f.lockWait = 0
		if _, err := f.Save(f.path); !errors.Is(err, ErrBusy) {
			t.Errorf("Save error = %v, want ErrBusy", err)
		}
	})
}

func TestStateDir(t *testing.T) {
	t.Setenv("HOME", "/home/ana")
	for xdg, want := range map[string]string{
		"":         "/home/ana/.local/state/consigne",
		"relative": "/home/ana/.local/state/consigne",
		"/state":   "/state/consigne",
	} {
		t.Setenv("XDG_STATE_HOME", xdg)
		if got, err := StateDir(); err != nil || got != want {
			t.Errorf("XDG_STATE_HOME=%q: StateDir = %q, %v; want %q", xdg, got, err, want)
		}
	}
}
