package main

import (
	"io/fs"
	"os"
	"path/filepath"
)

// copyTree copies one directory tree out to dst, for installing a plugin from a
// folder the user picks. (The app ships no example plugins to seed.)
func copyTree(fsys fs.FS, src, dst string) error {
	return fs.WalkDir(fsys, src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		out := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(out, 0o755)
		}
		data, err := fs.ReadFile(fsys, path)
		if err != nil {
			return err
		}
		return os.WriteFile(out, data, 0o644)
	})
}
