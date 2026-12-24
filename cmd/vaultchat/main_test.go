package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ARayneStovall/vaultChat/internal/chat"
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
		if err := run(context.Background(), strings.Fields(c.args), nil, &out); err != nil {
			t.Fatalf("%s: %v", c.args, err)
		}
		if !strings.Contains(out.String(), c.want) || strings.Contains(out.String(), c.not) {
			t.Errorf("%s printed:\n%s", c.args, out.String())
		}
	}
	for _, args := range []string{"", "nope", "search", "search -n 0 heap", "index extra", "index --vault /does/not/exist"} {
		if err := run(context.Background(), strings.Fields(args), nil, &bytes.Buffer{}); err == nil {
			t.Errorf("%q should fail", args)
		}
	}
}

// scripted replies in order, then fails.
type scripted struct{ replies []chat.Reply }

func (s *scripted) Generate(context.Context, chat.Request) (chat.Reply, error) {
	if len(s.replies) == 0 {
		return chat.Reply{}, errors.New("out of replies")
	}
	r := s.replies[0]
	s.replies = s.replies[1:]
	return r, nil
}

func TestAskChat(t *testing.T) {
	root := t.TempDir()
	t.Setenv("VAULTCHAT_DATA", t.TempDir())
	if err := os.WriteFile(filepath.Join(root, "Heap.md"), []byte("# Heap\nsmallest first"), 0o644); err != nil {
		t.Fatal(err)
	}
	read := chat.Reply{Calls: []chat.Call{{Name: "read_note", Args: map[string]any{"note": "Heap"}}}}
	old := newModel
	t.Cleanup(func() { newModel = old })
	newModel = func(context.Context) (chat.Model, error) {
		return &scripted{[]chat.Reply{read, {Text: "The smallest [S1]."}, {Text: "NOT_IN_NOTES\nNo tries."}}}, nil
	}
	var out bytes.Buffer
	in := strings.NewReader("what is first?\n\nwhat is a trie?\nthis one fails\n")
	if err := run(context.Background(), []string{"ask", "--vault", root}, in, &out); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"The smallest [1].", "[1] Heap (Heap.md:1)", "don't seem to cover this", "That didn't work: out of replies"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q in:\n%s", want, out.String())
		}
	}
}

func TestLoadDotEnv(t *testing.T) {
	file := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(file, []byte("# note\nVC_A=\"one two\"\nexport VC_B='x=y'\nVC_C=file\n\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("VC_C", "shell")
	for _, k := range []string{"VC_A", "VC_B"} {
		t.Cleanup(func() { os.Unsetenv(k) })
	}
	if err := loadDotEnv(file); err != nil {
		t.Fatal(err)
	}
	if a, b, c := os.Getenv("VC_A"), os.Getenv("VC_B"), os.Getenv("VC_C"); a != "one two" || b != "x=y" || c != "shell" {
		t.Errorf("got %q %q %q", a, b, c)
	}
	if err := loadDotEnv(file + ".missing"); err != nil {
		t.Errorf("a missing file is fine, got %v", err)
	}
	if err := os.WriteFile(file, []byte("my-secret-key"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := loadDotEnv(file); err == nil || strings.Contains(err.Error(), "secret") {
		t.Errorf("want an error that doesn't print the line, got %v", err)
	}
}
