package main

import (
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/ARayneStovall/vaultChat/internal/edit"
)

// newEditor keeps each vault's history beside its index, outside the vault.
func newEditor(root string, exclude []string) (edit.Editor, error) {
	file, err := indexFile(root)
	if err != nil {
		return edit.Editor{}, fmt.Errorf("open vault: %w", err)
	}
	id := strings.TrimSuffix(strings.TrimPrefix(filepath.Base(file), "index-"), ".db")
	return edit.Editor{Root: root, Exclude: exclude, History: filepath.Join(filepath.Dir(file), "history-"+id)}, nil
}

func history(out io.Writer, editor edit.Editor) error {
	changes, err := editor.Changes()
	if err != nil {
		return err
	}
	if len(changes) == 0 {
		fmt.Fprintln(out, "No changes yet.")
	}
	for _, c := range changes {
		state := ""
		if c.Undone {
			state = " (undone)"
		}
		fmt.Fprintf(out, "%s  %s%s\n    %s\n", c.ID, edit.Visible(c.Path), state, edit.Visible(c.Reason))
	}
	return nil
}

func undo(out io.Writer, editor edit.Editor, id string) error {
	change, err := editor.Pick(id)
	if err != nil {
		return err
	}
	err = editor.Undo(change)
	var edited *edit.EditedError
	if errors.As(err, &edited) {
		fmt.Fprintf(out, "What changed since:\n%s\n", edited.Diff)
	}
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "Undone: %s\n%s", edit.Visible(change.Path), edit.Diff(change.After, change.Before))
	return nil
}
