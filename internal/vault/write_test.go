package vault

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestWrite(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	read := func(p string) string {
		data, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	note := filepath.Join(root, "A.md")
	secret := filepath.Join(outside, "Secret.md")
	for file, text := range map[string]string{note: "old", secret: "secret"} {
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	os.Mkdir(filepath.Join(root, "private"), 0o755)
	if err := os.Symlink(outside, filepath.Join(root, "out")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secret, filepath.Join(root, "link.md")); err != nil {
		t.Fatal(err)
	}

	exclude := []string{"private"}
	for _, bad := range []string{
		"../x.md", "/etc/x.md", "out/Secret.md", "out/New.md", "link.md", "private/x.md", "Private/x.md",
		".obsidian/x.md", "a/../A.md", "x.txt", `a\b.md`, "", "private",
	} {
		if err := Create(root, bad, exclude, "x"); err == nil {
			t.Errorf("Create(%q) should fail", bad)
		}
		if err := Replace(root, bad, exclude, Hash("secret"), "x"); err == nil {
			t.Errorf("Replace(%q) should fail", bad)
		}
		if _, err := ReadNote(root, bad, exclude); err == nil {
			t.Errorf("ReadNote(%q) should fail", bad)
		}
	}
	if read(secret) != "secret" {
		t.Fatal("a file outside the vault changed")
	}

	if err := Replace(root, "A.md", nil, Hash("stale"), "new"); !errors.Is(err, ErrChanged) || read(note) != "old" {
		t.Errorf("stale replace: %v, note %q", err, read(note))
	}
	if err := Create(root, "A.md", nil, "new"); !errors.Is(err, ErrChanged) || read(note) != "old" {
		t.Errorf("create over a note: %v, note %q", err, read(note))
	}
	if err := Remove(root, "A.md", nil, Hash("stale")); !errors.Is(err, ErrChanged) {
		t.Errorf("stale remove: %v", err)
	}
	if err := Replace(root, "A.md", nil, Hash("old"), "new"); err != nil || read(note) != "new" {
		t.Errorf("replace: %v", err)
	}
	if info, err := os.Stat(note); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("the file's permissions changed: %v %v", info.Mode(), err)
	}

	// A write that fails leaves the note and no temporary file behind.
	if os.Geteuid() != 0 {
		os.Chmod(root, 0o500)
		defer os.Chmod(root, 0o700)
		if err := Replace(root, "A.md", nil, Hash("new"), "newer"); err == nil || read(note) != "new" {
			t.Errorf("failed write: %v, note %q", err, read(note))
		}
		os.Chmod(root, 0o700)
	}
	if left, _ := filepath.Glob(filepath.Join(root, ".vaultchat-*")); len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}
}
