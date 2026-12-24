// Package vault reads an Obsidian vault, which is a folder of markdown files.
package vault

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Note is one markdown file in the vault.
type Note struct {
	Path string // relative to the vault, with forward slashes
	Name string // file name without ".md", which is what links use
	Hash string // of the file's contents, to notice changes
	Text string
}

// Load reads every note under root. It skips hidden files and folders,
// symlinks (which could lead out of the vault), and anything in exclude.
// An exclude entry is a path relative to the vault: a folder or one file.
func Load(root string, exclude []string) ([]Note, error) {
	info, err := os.Stat(root)
	if err != nil {
		return nil, fmt.Errorf("open vault: %w", err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("open vault: %s is not a folder", root)
	}
	// WalkDir doesn't enter a root that is itself a symlink.
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return nil, fmt.Errorf("open vault: %w", err)
	}

	var notes []Note
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == root {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if strings.HasPrefix(d.Name(), ".") || Excluded(rel, exclude) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() || !strings.EqualFold(filepath.Ext(path), ".md") {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		notes = append(notes, Note{
			Path: rel,
			Name: strings.TrimSuffix(d.Name(), filepath.Ext(d.Name())),
			Hash: Hash(string(data)),
			Text: string(data),
		})
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("read vault: %w", err)
	}
	return notes, nil
}

// Hash identifies a file's contents.
func Hash(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

// Excluded reports whether rel is an excluded path or inside one. Case is
// ignored, because macOS treats "Private" and "private" as the same folder.
func Excluded(rel string, exclude []string) bool {
	rel = strings.ToLower(rel)
	for _, ex := range exclude {
		ex = strings.ToLower(strings.Trim(filepath.ToSlash(filepath.Clean(strings.TrimSpace(ex))), "/"))
		if ex == "" || ex == "." {
			continue
		}
		if rel == ex || strings.HasPrefix(rel, ex+"/") {
			return true
		}
	}
	return false
}
