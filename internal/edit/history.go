package edit

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/ARayneStovall/vaultChat/internal/vault"
)

// Change is a proposal that was applied, kept so it can be undone.
type Change struct {
	ID     string    `json:"-"`
	Time   time.Time `json:"time"`
	Path   string    `json:"path"`
	Reason string    `json:"reason"`
	Before string    `json:"before"`
	After  string    `json:"after"`
	Create bool      `json:"create"`
	Undone bool      `json:"undone"`
}

// ErrNothingToUndo means the history has no change left to reverse.
var ErrNothingToUndo = errors.New("nothing to undo")

// Apply makes a proposed change. The history is written first, so there is
// never a changed note without a way back.
func (e Editor) Apply(p Proposal) (Change, error) {
	now := time.Now().UTC()
	c := Change{
		ID: now.Format("20060102-150405.000000"), Time: now, Path: p.Path,
		Reason: strings.Join(p.Reasons, "; "), Before: p.Before, After: p.After, Create: p.Create,
	}
	if err := e.save(c); err != nil {
		return c, fmt.Errorf("save history, so nothing was changed: %w", err)
	}
	var err error
	if c.Create {
		err = vault.Create(e.Root, c.Path, e.Exclude, c.After)
	} else {
		err = vault.Replace(e.Root, c.Path, e.Exclude, vault.Hash(c.Before), c.After)
	}
	if err != nil {
		os.Remove(e.file(c.ID))
		return c, fmt.Errorf("not saved: %w", err)
	}
	return c, nil
}

// Changes lists the history, newest first.
func (e Editor) Changes() ([]Change, error) {
	entries, err := os.ReadDir(e.History)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read history: %w", err)
	}
	var out []Change
	for _, entry := range entries {
		id, ok := strings.CutSuffix(entry.Name(), ".json")
		if !ok {
			continue
		}
		data, err := os.ReadFile(e.file(id))
		if err != nil {
			return nil, fmt.Errorf("read history: %w", err)
		}
		c := Change{}
		if err := json.Unmarshal(data, &c); err != nil {
			return nil, fmt.Errorf("read history %s: %w", entry.Name(), err)
		}
		c.ID = id
		out = append(out, c)
	}
	slices.SortFunc(out, func(a, b Change) int { return strings.Compare(b.ID, a.ID) })
	return out, nil
}

// Pick returns the change with the given ID, or with "" the newest one that
// hasn't been undone.
func (e Editor) Pick(id string) (Change, error) {
	changes, err := e.Changes()
	if err != nil {
		return Change{}, err
	}
	for _, c := range changes {
		switch {
		case id == "" && !c.Undone, id == c.ID && !c.Undone:
			return c, nil
		case id == c.ID:
			return Change{}, fmt.Errorf("%s was already undone", id)
		}
	}
	if id != "" {
		return Change{}, fmt.Errorf("there is no change %q", id)
	}
	return Change{}, ErrNothingToUndo
}

// EditedError means a note was edited after a change, so undoing the change
// would lose that edit.
type EditedError struct{ Path, Diff string }

func (e *EditedError) Error() string {
	return e.Path + " was edited after that change, so it was left alone"
}

// Undo puts a note back to how it was before c.
func (e Editor) Undo(c Change) error {
	now, err := e.Source(c.Path)
	missing := errors.Is(err, fs.ErrNotExist)
	if err != nil && !missing {
		return err
	}
	switch {
	case c.Create && missing: // already gone
	case missing:
		return &EditedError{c.Path, Diff(c.After, "")}
	case !c.Create && now == c.Before: // already back, or never written
	case now != c.After:
		return &EditedError{c.Path, Diff(c.After, now)}
	case c.Create:
		err = vault.Remove(e.Root, c.Path, e.Exclude, vault.Hash(c.After))
	default:
		err = vault.Replace(e.Root, c.Path, e.Exclude, vault.Hash(c.After), c.Before)
	}
	if err != nil && !missing {
		return err
	}
	c.Undone = true
	return e.save(c)
}

func (e Editor) file(id string) string { return filepath.Join(e.History, id+".json") }

// save writes a history record in one step. The records hold note text, so
// only the user can read them.
func (e Editor) save(c Change) error {
	if err := os.MkdirAll(e.History, 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(e.History, "*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if err := errors.Join(err, f.Sync(), f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), e.file(c.ID))
}
