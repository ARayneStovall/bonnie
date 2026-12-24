package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ARayneStovall/vaultChat/internal/chat"
)

func TestApproveRejectUndo(t *testing.T) {
	root := t.TempDir()
	t.Setenv("VAULTCHAT_DATA", t.TempDir())
	t.Setenv("VAULTCHAT_VAULT", root)
	note := filepath.Join(root, "Heap.md")
	os.WriteFile(note, []byte("# Heap\nsmallest first\n"), 0o644)
	read := func() string {
		data, _ := os.ReadFile(note)
		return string(data)
	}
	propose := chat.Reply{Calls: []chat.Call{{Name: "propose_edit", Args: map[string]any{
		"note": "Heap", "old_text": "smallest", "new_text": "biggest", "reason": "asked"}}}}
	old := newModel
	t.Cleanup(func() { newModel = old })
	newModel = func(context.Context) (chat.Model, error) {
		return &scripted{[]chat.Reply{propose, {Text: "Proposed."}, propose, {Text: "Proposed."}}}, nil
	}
	cli := func(input string, args ...string) string {
		t.Helper()
		var out bytes.Buffer
		if err := run(context.Background(), args, strings.NewReader(input), &out); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out.String())
		}
		return out.String()
	}

	// Anything but yes, including no input at all, saves nothing.
	for _, input := range []string{"", "\n", "n\n", "sure\n"} {
		if got := cli(input, "ask", "flip it"); !strings.Contains(got, "+ biggest first") || !strings.Contains(got, "Not saved.") {
			t.Errorf("answer %q printed:\n%s", input, got)
		}
		if read() != "# Heap\nsmallest first\n" {
			t.Fatalf("answer %q changed the note", input)
		}
	}
	got := cli("flip it\ny\nagain\nn\n", "ask")
	if !strings.Contains(got, "Saved.") || read() != "# Heap\nbiggest first\n" {
		t.Fatalf("approve printed:\n%s\nnote %q", got, read())
	}
	if got := cli("", "history"); !strings.Contains(got, "Heap.md\n    asked") {
		t.Errorf("history printed:\n%s", got)
	}
	if got := cli("", "undo"); !strings.Contains(got, "Undone: Heap.md") || read() != "# Heap\nsmallest first\n" {
		t.Errorf("undo printed:\n%s\nnote %q", got, read())
	}
	if err := run(context.Background(), []string{"undo"}, nil, &bytes.Buffer{}); err == nil {
		t.Error("undo with nothing to undo should fail")
	}
}

func TestEvalEdits(t *testing.T) {
	root := t.TempDir()
	t.Setenv("VAULTCHAT_DATA", t.TempDir())
	t.Setenv("VAULTCHAT_VAULT", root)
	note := filepath.Join(root, "Heap.md")
	os.WriteFile(note, []byte("# Heap\nsmallest first\nkeep me\n"), 0o644)
	cases := filepath.Join(root, "edits.json")
	os.WriteFile(cases, []byte(`{"edits": [
		{"request": "right", "note": "Heap.md", "adds": ["Biggest"], "removes": ["smallest"], "max_removed": 1},
		{"request": "touches too much", "note": "Heap.md", "adds": ["biggest"], "max_removed": 1},
		{"request": "should not propose", "note": ""}]}`), 0o644)
	propose := func(old, new string) chat.Reply {
		return chat.Reply{Calls: []chat.Call{{Name: "propose_edit", Args: map[string]any{
			"note": "Heap", "old_text": old, "new_text": new, "reason": "r"}}}}
	}
	done := chat.Reply{Text: "Proposed."}
	old := newModel
	t.Cleanup(func() { newModel = old })
	newModel = func(context.Context) (chat.Model, error) {
		return &scripted{[]chat.Reply{
			propose("smallest", "biggest"), done,
			propose("smallest first\nkeep me", "biggest"), done,
			propose("smallest", "biggest"), done,
		}}, nil
	}
	var out bytes.Buffer
	if err := run(context.Background(), []string{"eval", "--edits", "--pause", "0s", cases}, nil, &out); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"ok     right", "WRONG  touches too much", "WRONG  should not propose", "right 1 of 3"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q in:\n%s", want, out.String())
		}
	}
	if data, _ := os.ReadFile(note); string(data) != "# Heap\nsmallest first\nkeep me\n" {
		t.Error("scoring edits changed the note")
	}
}
