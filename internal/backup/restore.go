package backup

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
)

var (
	// ErrNoCopy means the store has no copy with the time asked for.
	ErrNoCopy = errors.New("no such copy")
	// ErrChanged means a file no longer holds what its caller last read.
	ErrChanged = errors.New("the file changed in the meantime")
)

const (
	// A recreated file has no permissions to keep, so it gets the copies' own:
	// what the user kept private never becomes readable by others.
	newFileMode   = 0o600
	newFolderMode = 0o700

	// replacePrefix marks a replacement still being written, next to the file
	// it is for. Without a .md suffix, no agent loads one left behind.
	replacePrefix = ".consigne-"
	// maxLinks is how many symlinks one path may run through.
	maxLinks = 40
)

// Version is what a file held at one moment.
type Version struct {
	Content []byte
	Exists  bool
}

func (v Version) equal(w Version) bool {
	return v.Exists == w.Exists && bytes.Equal(v.Content, w.Content)
}

// Current reads the file at path, which may not exist.
func Current(path string) (Version, error) {
	content, err := read(path)
	if missing(err) {
		return Version{}, nil
	}
	if err != nil {
		return Version{}, err
	}
	return Version{Content: content, Exists: true}, nil
}

// Copy returns the content of the copy of the file at path, which must be
// absolute, named by at. The error is ErrNoCopy when there is none, or when at
// isn't exactly a copy's time; such a value is never used as a path.
func (s *Store) Copy(path, at string) ([]byte, error) {
	name := at + copyExt
	if _, ok := parseName(name); !ok {
		return nil, ErrNoCopy
	}
	name = filepath.Join(s.folder(path), name)
	info, err := os.Lstat(name)
	if missing(err) || (err == nil && !info.Mode().IsRegular()) {
		return nil, ErrNoCopy
	}
	if err != nil {
		return nil, err
	}
	return read(name)
}

// Replace makes content the content of the file at path, which must be
// absolute and have copies, once the version it replaces is backed up
// (docs/design.md, Backups, Restoring). It returns the time of the copy that
// holds that version, or "" when there was no file. It fails with ErrChanged
// when the file no longer holds old. After any error the file is as it was.
func (s *Store) Replace(path string, old Version, content []byte) (string, error) {
	if !filepath.IsAbs(path) {
		return "", fmt.Errorf("replace %s: not an absolute path", path)
	}
	// Held until the file is replaced, so that two restores can't interleave.
	unlock, err := s.lock()
	if err != nil {
		return "", fmt.Errorf("back up %s: %w", path, err)
	}
	defer unlock()

	saved, at, outcome, err := s.saveLocked(path, s.folder(path))
	if err != nil {
		return "", err
	}
	// What was backed up has to be what the caller saw.
	if !old.equal(Version{Content: saved, Exists: outcome != Missing}) {
		return "", ErrChanged
	}
	if err := replace(path, old, content); err != nil {
		return "", err
	}
	if !old.Exists {
		return "", nil
	}
	return at.Format(timeLayout), nil
}

// replace writes content next to the file and then moves it into place, so
// that the file is never partly written. It checks for old last, to leave as
// little time as possible for a change to go unnoticed.
func replace(path string, old Version, content []byte) error {
	// Replacing the file a symlink leads to keeps the symlink.
	target, err := resolve(path, maxLinks)
	if err != nil {
		return err
	}
	folder := filepath.Dir(target)
	var info fs.FileInfo
	if old.Exists {
		info, err = os.Stat(target)
		if missing(err) {
			return ErrChanged
		}
	} else {
		err = os.MkdirAll(folder, newFolderMode)
	}
	if err != nil {
		return err
	}

	// CreateTemp gives the file newFileMode.
	tmp, err := os.CreateTemp(folder, replacePrefix+"*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	_, err = tmp.Write(content)
	if err == nil && old.Exists {
		err = keepAccess(tmp, info)
	}
	if err == nil {
		err = tmp.Sync()
	}
	if err = errors.Join(err, tmp.Close()); err != nil {
		return err
	}

	now, err := Current(path)
	if err != nil {
		return err
	}
	if !now.equal(old) {
		return ErrChanged
	}
	if old.Exists {
		return os.Rename(tmp.Name(), target)
	}
	// Unlike a rename, a link never replaces a file that has just appeared.
	err = os.Link(tmp.Name(), target)
	if errors.Is(err, fs.ErrExist) {
		return ErrChanged
	}
	return err
}

// keepAccess gives f the owner, group and permissions that info describes.
func keepAccess(f *os.File, info fs.FileInfo) error {
	created, err := f.Stat()
	if err != nil {
		return err
	}
	was, ok := info.Sys().(*syscall.Stat_t)
	is, ok2 := created.Sys().(*syscall.Stat_t)
	if ok && ok2 && (was.Uid != is.Uid || was.Gid != is.Gid) {
		if err := f.Chown(int(was.Uid), int(was.Gid)); err != nil {
			return err
		}
	}
	return f.Chmod(info.Mode().Perm())
}

// resolve returns the path that path leads to once symlinks are followed.
// Unlike filepath.EvalSymlinks it accepts a path whose end doesn't exist, as
// when the file a symlink leads to was deleted.
func resolve(path string, links int) (string, error) {
	target, err := filepath.EvalSymlinks(path)
	if !errors.Is(err, fs.ErrNotExist) {
		return target, err
	}
	folder := filepath.Dir(path)
	if folder == path {
		return path, nil
	}
	if folder, err = resolve(folder, links); err != nil {
		return "", err
	}
	path = filepath.Join(folder, filepath.Base(path))
	target, err = os.Readlink(path)
	if err != nil {
		// Not a symlink, or nothing there: this is the place itself.
		return path, nil
	}
	if links == 0 {
		return "", &fs.PathError{Op: "resolve", Path: path, Err: syscall.ELOOP}
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(folder, target)
	}
	return resolve(target, links-1)
}
