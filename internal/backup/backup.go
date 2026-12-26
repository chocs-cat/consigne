// Package backup keeps exact, timestamped copies of files, so that any change
// to one can be recovered (docs/design.md, Backups).
//
// Each file has a folder in the store that repeats its absolute path, and its
// copies are named by UTC time. Those paths and names are the only record, and
// later versions must keep reading them.
package backup

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// Outcome says what Save did when it didn't fail.
type Outcome int

const (
	// Unchanged means the last copy already holds the file's content.
	Unchanged Outcome = iota + 1
	// Saved means a new copy was added.
	Saved
	// Missing means there is no such file, so there is nothing to copy.
	Missing
)

// ErrBusy means another process kept the store locked for too long.
var ErrBusy = errors.New("another consigne process is saving copies")

const (
	// nameLayout names a copy (DEC-19). Names have a fixed width, so sorting
	// them sorts the copies by age.
	nameLayout = "2006-01-02T15-04-05.000Z.md"
	// tempPrefix marks a copy still being written.
	tempPrefix = ".tmp-"
	lockWait   = 5 * time.Second
)

// Store holds the copies under one state folder.
type Store struct {
	dir      string
	now      func() time.Time
	lockWait time.Duration
}

// New returns the store in the state folder dir. It creates nothing until
// there is a copy to save.
func New(dir string) *Store {
	return &Store{dir: dir, now: time.Now, lockWait: lockWait}
}

// StateDir returns consigne's state folder: consigne in $XDG_STATE_HOME, or in
// ~/.local/state when that is unset or, as its specification asks, relative.
func StateDir() (string, error) {
	if base := os.Getenv("XDG_STATE_HOME"); filepath.IsAbs(base) {
		return filepath.Join(base, "consigne"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "state", "consigne"), nil
}

// Save copies the file at path, which must be absolute, unless its last copy
// has the same content. A symlink is followed for the content, but the copy is
// kept under path itself. When Save returns an error, the file's current
// content may not be backed up, so a caller about to replace it must not.
func (s *Store) Save(path string) (Outcome, error) {
	if !filepath.IsAbs(path) {
		return 0, fmt.Errorf("back up %s: not an absolute path", path)
	}
	folder := filepath.Join(s.dir, "backups", path)

	// Most calls find nothing new, and need neither the lock nor a write.
	if _, _, outcome, err := compare(path, folder); err != nil || outcome != 0 {
		return outcome, err
	}

	if err := os.MkdirAll(folder, 0o700); err != nil {
		return 0, fmt.Errorf("back up %s: %w", path, err)
	}
	unlock, err := s.lock()
	if err != nil {
		return 0, fmt.Errorf("back up %s: %w", path, err)
	}
	defer unlock()

	// The file or its copies may have changed while waiting for the lock.
	content, last, outcome, err := compare(path, folder)
	if err != nil || outcome != 0 {
		return outcome, err
	}
	if err := s.add(folder, last, content); err != nil {
		return 0, fmt.Errorf("back up %s: %w", path, err)
	}
	return Saved, nil
}

// compare reads the file and its last copy. The outcome is zero when the
// content needs a new copy; last is then the last copy's time, or zero.
func compare(path, folder string) (content []byte, last time.Time, outcome Outcome, err error) {
	content, err = read(path)
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
		return nil, last, Missing, nil
	}
	if err != nil {
		return nil, last, 0, err
	}
	last, err = lastCopy(folder)
	if err != nil {
		return nil, last, 0, err
	}
	if last.IsZero() {
		return content, last, 0, nil
	}
	// A last copy that can't be read counts as different: one copy too many
	// is better than none.
	old, err := os.ReadFile(filepath.Join(folder, last.Format(nameLayout)))
	if err == nil && bytes.Equal(old, content) {
		return nil, last, Unchanged, nil
	}
	return content, last, 0, nil
}

// read returns a regular file's content. It opens without blocking, so that a
// named pipe is refused rather than waited on.
func read(path string) ([]byte, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, &fs.PathError{Op: "read", Path: path, Err: errors.New("not a regular file")}
	}
	return io.ReadAll(f)
}

// lastCopy returns the time of the newest copy in folder, or the zero time
// when there is none.
func lastCopy(folder string) (time.Time, error) {
	entries, err := os.ReadDir(folder)
	if errors.Is(err, fs.ErrNotExist) {
		return time.Time{}, nil
	}
	if err != nil {
		return time.Time{}, err
	}
	// ReadDir sorts by name. Anything that isn't a copy is skipped: a
	// temporary file, a file the user put there, or the folder of a file whose
	// path runs through this one.
	for i := len(entries) - 1; i >= 0; i-- {
		if t, ok := parseName(entries[i].Name()); ok && entries[i].Type().IsRegular() {
			return t, nil
		}
	}
	return time.Time{}, nil
}

// parseName returns the time a copy's name stands for, and whether it is
// exactly a name a copy would get.
func parseName(name string) (time.Time, bool) {
	t, err := time.Parse(nameLayout, name)
	return t, err == nil && t.Format(nameLayout) == name
}

// add writes content as a copy newer than last. The store must be locked.
func (s *Store) add(folder string, last time.Time, content []byte) error {
	if err := removeTemps(folder); err != nil {
		return err
	}
	// CreateTemp makes the file readable by the user only.
	tmp, err := os.CreateTemp(folder, tempPrefix+"*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	_, err = tmp.Write(content)
	if err == nil {
		err = tmp.Sync()
	}
	if err = errors.Join(err, tmp.Close()); err != nil {
		return err
	}

	// When the clock hasn't moved past the last copy, or went back, the new
	// copy still has to sort after it.
	at := s.now().UTC().Truncate(time.Millisecond)
	if !at.After(last) {
		at = last.Add(time.Millisecond)
	}
	for {
		name := at.Format(nameLayout)
		if _, ok := parseName(name); !ok {
			return fmt.Errorf("the time %s can't name a copy", at)
		}
		// Unlike a rename, a link never replaces an existing file.
		err := os.Link(tmp.Name(), filepath.Join(folder, name))
		if !errors.Is(err, fs.ErrExist) {
			return err
		}
		at = at.Add(time.Millisecond)
	}
}

// removeTemps deletes what interrupted saves left in folder. With the store
// locked, no temporary file there is still in use.
func removeTemps(folder string) error {
	entries, err := os.ReadDir(folder)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), tempPrefix) && e.Type().IsRegular() {
			if err := os.Remove(filepath.Join(folder, e.Name())); err != nil {
				return err
			}
		}
	}
	return nil
}

// lock takes the store's lock, so that sessions starting together don't save
// the same content twice or out of order. The system releases it if the
// process dies.
func (s *Store) lock() (unlock func(), err error) {
	f, err := os.OpenFile(filepath.Join(s.dir, "backup.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	deadline := time.Now().Add(s.lockWait)
	for {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			// Closing the file releases the lock.
			return func() { _ = f.Close() }, nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) && !errors.Is(err, syscall.EINTR) {
			_ = f.Close()
			return nil, &fs.PathError{Op: "lock", Path: f.Name(), Err: err}
		}
		if time.Now().After(deadline) {
			_ = f.Close()
			return nil, ErrBusy
		}
		time.Sleep(5 * time.Millisecond)
	}
}
