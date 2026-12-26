// Package agents knows which global instruction files each coding agent loads.
package agents

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// Files returns the paths of the instruction files that backups cover
// (docs/design.md, Backups, Files covered; DEC-16). Main files are listed
// whether or not they exist. Paths are the ones the agents read, with symlinks
// left unresolved. The error joins one error per folder that couldn't be
// listed; the paths are valid even when it isn't nil.
func Files() ([]string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	claude, err := folder("CLAUDE_CONFIG_DIR", filepath.Join(home, ".claude"))
	if err != nil {
		return nil, err
	}
	codex, err := folder("CODEX_HOME", filepath.Join(home, ".codex"))
	if err != nil {
		return nil, err
	}
	gemini := filepath.Join(home, ".gemini")
	config := filepath.Join(gemini, "config")

	files := []string{filepath.Join(claude, "CLAUDE.md")}
	rules, claudeErr := markdown(filepath.Join(claude, "rules"), true, nil)
	files = append(files, rules...)
	files = append(files,
		filepath.Join(codex, "AGENTS.md"),
		filepath.Join(codex, "AGENTS.override.md"),
		filepath.Join(gemini, "AGENTS.md"),
		filepath.Join(gemini, "GEMINI.md"),
		filepath.Join(config, "AGENTS.md"),
		filepath.Join(config, "GEMINI.md"),
	)
	rules, geminiErr := markdown(filepath.Join(config, "rules"), false, nil)
	return append(files, rules...), errors.Join(claudeErr, geminiErr)
}

// folder returns the absolute path an environment variable gives, or fallback
// when it is unset or empty.
func folder(env, fallback string) (string, error) {
	if dir := os.Getenv(env); dir != "" {
		return filepath.Abs(dir)
	}
	return fallback, nil
}

// markdown returns the .md files in dir and, with subfolders, below it,
// following symlinks as the agents do. parents are the folders dir was reached
// through: one that leads back to itself isn't entered again.
func markdown(dir string, subfolders bool, parents []fs.FileInfo) ([]string, error) {
	info, err := os.Stat(dir)
	if missing(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	for _, p := range parents {
		if os.SameFile(p, info) {
			return nil, nil
		}
	}
	// A folder may be reached by several paths, each with its own parents, so
	// they must not share one backing array.
	parents = append(parents[:len(parents):len(parents)], info)

	entries, err := os.ReadDir(dir)
	if missing(err) {
		return nil, nil
	}
	var files []string
	errs := []error{err}
	for _, e := range entries {
		path := filepath.Join(dir, e.Name())
		isDir := e.IsDir()
		if e.Type()&fs.ModeSymlink != 0 {
			// A link that leads nowhere is left for whoever reads it.
			info, err := os.Stat(path)
			isDir = err == nil && info.IsDir()
		}
		switch {
		case isDir && subfolders:
			below, err := markdown(path, true, parents)
			files = append(files, below...)
			errs = append(errs, err)
		case !isDir && strings.HasSuffix(e.Name(), ".md"):
			files = append(files, path)
		}
	}
	return files, errors.Join(errs...)
}

// missing reports whether err means that a path doesn't exist, or runs through
// something that isn't a folder.
func missing(err error) bool {
	return errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR)
}
