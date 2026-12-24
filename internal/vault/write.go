package vault

// This file is the only code that changes notes.

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// ErrChanged means a note is no longer what the caller last saw.
var ErrChanged = errors.New("the note has changed")

// open checks that rel names a note that may be read and written, and opens
// the vault so that nothing outside it can be reached.
func open(root, rel string, exclude []string) (*os.Root, error) {
	switch {
	case !filepath.IsLocal(rel) || path.Clean(rel) != rel || strings.Contains(rel, `\`):
		return nil, fmt.Errorf("%q isn't a path inside the vault", rel)
	case !strings.EqualFold(path.Ext(rel), ".md"):
		return nil, fmt.Errorf("%q isn't a .md note", rel)
	case strings.HasPrefix(rel, ".") || strings.Contains(rel, "/."):
		return nil, fmt.Errorf("%q is hidden", rel)
	case Excluded(rel, exclude):
		return nil, fmt.Errorf("%q is excluded", rel)
	}
	r, err := os.OpenRoot(root)
	if err != nil {
		return nil, fmt.Errorf("open vault: %w", err)
	}
	// A symlink could point out of the vault or into an excluded folder.
	parts := strings.Split(rel, "/")
	for i := range parts {
		info, err := r.Lstat(path.Join(parts[:i+1]...))
		if errors.Is(err, fs.ErrNotExist) {
			break
		}
		if err == nil && info.Mode()&fs.ModeSymlink != 0 {
			err = fmt.Errorf("%q goes through a symlink", rel)
		}
		if err == nil && i == len(parts)-1 && !info.Mode().IsRegular() {
			err = fmt.Errorf("%q isn't a file", rel)
		}
		if err != nil {
			r.Close()
			return nil, err
		}
	}
	return r, nil
}

// ReadNote returns the text of one note. A missing note gives fs.ErrNotExist.
func ReadNote(root, rel string, exclude []string) (string, error) {
	r, err := open(root, rel, exclude)
	if err != nil {
		return "", err
	}
	defer r.Close()
	data, err := r.ReadFile(rel)
	return string(data), err
}

// temp writes text to a new hidden file beside rel and returns its name.
func temp(r *os.Root, rel, text string, mode fs.FileMode) (string, error) {
	name := path.Join(path.Dir(rel), ".vaultchat-"+rand.Text()+".tmp")
	f, err := r.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return "", err
	}
	_, err = f.WriteString(text)
	err = errors.Join(err, f.Chmod(mode), f.Sync(), f.Close())
	if err != nil {
		r.Remove(name)
		return "", err
	}
	return name, nil
}

// unchanged checks that rel still has the contents with hash want.
func unchanged(r *os.Root, rel, want string) error {
	data, err := r.ReadFile(rel)
	if errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("%w: %s is gone", ErrChanged, rel)
	}
	if err != nil {
		return err
	}
	if Hash(string(data)) != want {
		return fmt.Errorf("%w: %s", ErrChanged, rel)
	}
	return nil
}

// Replace gives an existing note new text, if it still has the contents with
// hash want. The file is swapped in one step, so a crash can't leave half of it.
func Replace(root, rel string, exclude []string, want, text string) error {
	r, err := open(root, rel, exclude)
	if err != nil {
		return err
	}
	defer r.Close()
	if err := unchanged(r, rel, want); err != nil {
		return err
	}
	info, err := r.Stat(rel)
	if err != nil {
		return err
	}
	name, err := temp(r, rel, text, info.Mode().Perm())
	if err != nil {
		return err
	}
	// Look again: writing the temporary file took a moment.
	if err = unchanged(r, rel, want); err == nil {
		err = r.Rename(name, rel)
	}
	if err != nil {
		r.Remove(name)
	}
	return err
}

// Create writes a new note in an existing folder. It never overwrites.
func Create(root, rel string, exclude []string, text string) error {
	r, err := open(root, rel, exclude)
	if err != nil {
		return err
	}
	defer r.Close()
	name, err := temp(r, rel, text, 0o644)
	if err != nil {
		return err
	}
	defer r.Remove(name)
	// Unlike a rename, a link fails if the note already exists.
	if err := r.Link(name, rel); errors.Is(err, fs.ErrExist) {
		return fmt.Errorf("%w: %s already exists", ErrChanged, rel)
	} else if err != nil {
		return err
	}
	return nil
}

// Remove deletes a note that still has the contents with hash want. It is
// only used to undo creating one.
func Remove(root, rel string, exclude []string, want string) error {
	r, err := open(root, rel, exclude)
	if err != nil {
		return err
	}
	defer r.Close()
	if err := unchanged(r, rel, want); err != nil {
		return err
	}
	return r.Remove(rel)
}
