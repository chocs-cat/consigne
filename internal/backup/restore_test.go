package backup

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// replaceNow replaces the file, starting from what it holds now.
func (f *fixture) replaceNow(content string) (string, error) {
	f.t.Helper()
	old, err := Current(f.path)
	if err != nil {
		f.t.Fatal(err)
	}
	return f.Replace(f.path, old, []byte(content))
}

func (f *fixture) wantFile(want string, mode fs.FileMode) {
	f.t.Helper()
	got, err := os.ReadFile(f.path)
	if err != nil || string(got) != want {
		f.t.Errorf("the file holds %q (%v), want %q", got, err, want)
	}
	info, err := os.Stat(f.path)
	if err == nil && info.Mode().Perm() != mode {
		f.t.Errorf("the file's mode is %v, want %v", info.Mode().Perm(), mode)
	}
}

// wantNoLeftovers fails if dir holds a replacement still being written.
func wantNoLeftovers(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), replacePrefix) {
			t.Errorf("%s was left behind", e.Name())
		}
	}
}

func TestReplaceBacksUpFirst(t *testing.T) {
	f := newFixture(t)
	f.write("one")
	f.save(Saved)
	f.write("two")
	if err := os.Chmod(f.path, 0o664); err != nil {
		t.Fatal(err)
	}
	at, err := f.replaceNow("new\r\n\x00")
	if err != nil {
		t.Fatal(err)
	}
	f.wantFile("new\r\n\x00", 0o664)
	f.wantCopies("2026-12-26T12-00-00.482Z.md=one", "2026-12-26T12-00-00.483Z.md=two")
	if got, err := f.Copy(f.path, at); err != nil || string(got) != "two" {
		t.Errorf("the copy at %q holds %q (%v), want the version replaced", at, got, err)
	}
	wantNoLeftovers(t, filepath.Dir(f.path))
}

func TestReplaceKeepsSymlinks(t *testing.T) {
	for _, deleted := range []bool{false, true} {
		f := newFixture(t)
		// The folder is a link, and the file a relative link in it.
		dotfiles := t.TempDir()
		target := filepath.Join(dotfiles, "shared", "agents.md")
		if err := os.Mkdir(filepath.Dir(target), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("shared/agents.md", filepath.Join(dotfiles, "AGENTS.md")); err != nil {
			t.Fatal(err)
		}
		folder := filepath.Join(filepath.Dir(f.path), ".codex")
		if err := os.Symlink(dotfiles, folder); err != nil {
			t.Fatal(err)
		}
		f.path = filepath.Join(folder, "AGENTS.md")
		f.write("one")
		f.save(Saved)
		mode := fs.FileMode(0o644)
		if deleted {
			mode = newFileMode
			if err := os.RemoveAll(filepath.Dir(target)); err != nil {
				t.Fatal(err)
			}
		}

		if _, err := f.replaceNow("new"); err != nil {
			t.Fatal(err)
		}
		f.wantFile("new", mode)
		for _, link := range []string{folder, f.path} {
			if info, err := os.Lstat(link); err != nil || info.Mode()&fs.ModeSymlink == 0 {
				t.Errorf("deleted %v: %s is no longer a symlink (%v)", deleted, link, err)
			}
		}
		if got, err := os.ReadFile(target); err != nil || string(got) != "new" {
			t.Errorf("deleted %v: the linked file holds %q (%v)", deleted, got, err)
		}
	}
}

func TestFilesFollowsLinkedBackups(t *testing.T) {
	f := newFixture(t)
	f.write("one")
	f.save(Saved)
	backups := filepath.Join(f.dir, "backups")
	moved := filepath.Join(t.TempDir(), "backups")
	if err := os.Rename(backups, moved); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(moved, backups); err != nil {
		t.Fatal(err)
	}

	files, err := f.Files()
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || files[0].Path != f.path || !slices.Equal(files[0].Times, []string{"2026-12-26T12-00-00.482Z"}) {
		t.Errorf("Files = %q, want the copy of %s", files, f.path)
	}
}

func TestReplaceFails(t *testing.T) {
	t.Run("changed", func(t *testing.T) {
		f := newFixture(t)
		f.write("one")
		f.save(Saved)
		if _, err := f.Replace(f.path, Version{Content: []byte("seen"), Exists: true}, []byte("new")); !errors.Is(err, ErrChanged) {
			t.Errorf("Replace error = %v, want ErrChanged", err)
		}
		// An empty file isn't a missing one.
		f.write("")
		if _, err := f.Replace(f.path, Version{}, []byte("new")); !errors.Is(err, ErrChanged) {
			t.Errorf("Replace error = %v, want ErrChanged", err)
		}
		f.wantFile("", 0o644)
	})
	t.Run("backup", func(t *testing.T) {
		f := newFixture(t)
		f.write("one")
		f.save(Saved)
		f.write("two")
		// With a file in the way of the copies' folder, no copy can be added.
		if err := os.RemoveAll(f.folder()); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f.folder(), nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := f.replaceNow("new"); err == nil {
			t.Error("Replace succeeded without a backup")
		}
		f.wantFile("two", 0o644)
	})
	t.Run("write", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("root can write anywhere")
		}
		f := newFixture(t)
		f.write("one")
		f.save(Saved)
		folder := filepath.Dir(f.path)
		if err := os.Chmod(folder, 0o555); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(folder, 0o755) })
		if _, err := f.replaceNow("new"); err == nil {
			t.Error("Replace succeeded in a read-only folder")
		}
		f.wantFile("one", 0o644)
		wantNoLeftovers(t, folder)
	})
	t.Run("symlink loop", func(t *testing.T) {
		link := filepath.Join(t.TempDir(), "loop")
		if err := os.Symlink(link, link); err != nil {
			t.Fatal(err)
		}
		if got, err := resolve(link, maxLinks); err == nil {
			t.Errorf("resolve = %q, want an error", got)
		}
	})
}
