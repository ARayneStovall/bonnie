package index

import (
	"errors"
	"fmt"
	"path"
	"strings"
)

// NoteInfo names one indexed note.
type NoteInfo struct{ Path, Name string }

// Section is one section of an indexed note.
type Section struct {
	Path, Name, Heading, Trail, Body string
	Line                             int
}

// ErrNoNote means no indexed note has the given name or path.
var ErrNoNote = errors.New("no such note")

// Notes lists every indexed note by path.
func (ix *Index) Notes() ([]NoteInfo, error) {
	rows, err := ix.db.Query(`SELECT path, name FROM notes ORDER BY path`)
	if err != nil {
		return nil, fmt.Errorf("list notes: %w", err)
	}
	defer rows.Close()
	var out []NoteInfo
	for rows.Next() {
		var n NoteInfo
		if err := rows.Scan(&n.Path, &n.Name); err != nil {
			return nil, fmt.Errorf("list notes: %w", err)
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// Find returns the path of the note that ref names, by path or name,
// ignoring case. Only indexed notes are found, so a path outside the vault, or
// in an excluded folder, is simply not there.
func (ix *Index) Find(ref string) (string, error) {
	notes, err := ix.Notes()
	if err != nil {
		return "", err
	}
	var found []string
	for _, n := range notes {
		if strings.EqualFold(ref, n.Path) || strings.EqualFold(ref, strings.TrimSuffix(n.Path, path.Ext(n.Path))) {
			found = []string{n.Path}
			break
		}
		if strings.EqualFold(ref, n.Name) {
			found = append(found, n.Path)
		}
	}
	switch len(found) {
	case 0:
		return "", fmt.Errorf("%w: %q", ErrNoNote, ref)
	case 1:
		return found[0], nil
	}
	return "", fmt.Errorf("several notes are called %q, use a path: %s", ref, strings.Join(found, ", "))
}

// Read returns a note's sections in order. ref is as for Find. It reads the
// index and never the disk.
func (ix *Index) Read(ref string) ([]Section, error) {
	notePath, err := ix.Find(ref)
	if err != nil {
		return nil, err
	}

	rows, err := ix.db.Query(`SELECT path, name, heading, trail, body, line FROM sections WHERE path = ? ORDER BY line`, notePath)
	if err != nil {
		return nil, fmt.Errorf("read note: %w", err)
	}
	defer rows.Close()
	var out []Section
	for rows.Next() {
		var s Section
		if err := rows.Scan(&s.Path, &s.Name, &s.Heading, &s.Trail, &s.Body, &s.Line); err != nil {
			return nil, fmt.Errorf("read note: %w", err)
		}
		out = append(out, s)
	}
	return out, rows.Err()
}
