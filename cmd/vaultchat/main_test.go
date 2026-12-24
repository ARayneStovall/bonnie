package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCommands(t *testing.T) {
	root := t.TempDir()
	t.Setenv("VAULTCHAT_DATA", t.TempDir())
	t.Setenv("VAULTCHAT_VAULT", root)
	t.Setenv("VAULTCHAT_EXCLUDE", "private")
	os.Mkdir(filepath.Join(root, "private"), 0o755)
	for name, text := range map[string]string{
		"Heap.md":          "# Heap\nsmallest first, see [[Trie]]",
		"private/Diary.md": "smallest secret [[Hidden]]",
	} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct{ args, want, not string }{
		{"index --gaps", "Trie (from Heap.md)", "Hidden"},
		{"search smallest", "Heap.md:1", "Diary"},
		{"search zebra", "No matches.", "Heap"},
	} {
		var out bytes.Buffer
		if err := run(strings.Fields(c.args), &out); err != nil {
			t.Fatalf("%s: %v", c.args, err)
		}
		if !strings.Contains(out.String(), c.want) || strings.Contains(out.String(), c.not) {
			t.Errorf("%s printed:\n%s", c.args, out.String())
		}
	}
	for _, args := range []string{"", "nope", "search", "search -n 0 heap", "index extra", "index --vault /does/not/exist"} {
		if err := run(strings.Fields(args), &bytes.Buffer{}); err == nil {
			t.Errorf("%q should fail", args)
		}
	}
}
