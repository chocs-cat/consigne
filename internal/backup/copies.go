package backup

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// File is a file that has copies.
type File struct {
	// Path is the absolute path the copies were taken from.
	Path string
	// Times name the copies, newest first, as the user gives them back
	// (DEC-20).
	Times []string
}

// Files returns every file with copies, sorted by path. It reads the store
// alone, so a file that was deleted or is no longer covered is included. The
// error joins one error per folder that couldn't be read; the files are valid
// even when it isn't nil.
func (s *Store) Files() ([]File, error) {
	// WalkDir doesn't follow a symlink given as its root, so resolve it first.
	root, err := filepath.EvalSymlinks(s.folder("/"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var files []File
	var errs []error
	err = filepath.WalkDir(root, func(folder string, d fs.DirEntry, err error) error {
		if err != nil {
			errs = append(errs, err)
			return nil
		}
		if !d.IsDir() {
			return nil
		}
		times, err := copyTimes(folder)
		if err != nil {
			// WalkDir reads the folder next, and reports the same error.
			return nil
		}
		if len(times) > 0 {
			path := "/" + strings.TrimPrefix(strings.TrimPrefix(folder, root), "/")
			files = append(files, File{Path: path, Times: times})
		}
		return nil
	})
	slices.SortFunc(files, func(a, b File) int { return strings.Compare(a.Path, b.Path) })
	return files, errors.Join(append(errs, err)...)
}

// Times returns the copies of the file at path, which must be absolute, newest
// first. A file without copies has none, which is not an error.
func (s *Store) Times(path string) ([]string, error) {
	times, err := copyTimes(s.folder(path))
	if missing(err) {
		return nil, nil
	}
	return times, err
}

// folder returns the folder that holds the copies of the file at path.
func (s *Store) folder(path string) string {
	return filepath.Join(s.dir, "backups", path)
}

// copyTimes returns the times of the copies in folder, newest first. Anything
// that isn't a copy is skipped: a temporary file, a file the user put there,
// or the folder of a file whose path runs through this one.
func copyTimes(folder string) ([]string, error) {
	entries, err := os.ReadDir(folder)
	if err != nil {
		return nil, err
	}
	var times []string
	// ReadDir sorts by name, which is by age.
	for _, e := range slices.Backward(entries) {
		if t, ok := parseName(e.Name()); ok && e.Type().IsRegular() {
			times = append(times, t.Format(timeLayout))
		}
	}
	return times, nil
}
