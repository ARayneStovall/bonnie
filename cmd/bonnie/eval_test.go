package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ARayneStovall/bonnie/internal/chat"
)

func TestEval(t *testing.T) {
	root := t.TempDir()
	t.Setenv("BONNIE_DATA", t.TempDir())
	t.Setenv("BONNIE_VAULT", root)
	write := func(name, text string) string {
		file := filepath.Join(root, name)
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		return file
	}
	write("Heap.md", "# Heap\nsmallest first\n## Quiz\nwhich zebra?")
	write("Trie.md", "# Trie\nletters")
	file := write("q.json", `{"ignore_sections": ["Quiz"], "questions": [
		{"question": "smallest", "notes": ["Heap.md"]},
		{"question": "zebra", "notes": ["Heap.md"]},
		{"question": "rust", "notes": []},
		{"question": "go", "notes": []}]}`)

	read := func(note string) chat.Reply {
		return chat.Reply{Calls: []chat.Call{{Name: "read_note", Args: map[string]any{"note": note}}}}
	}
	cite := chat.Reply{Text: "It is this [S1]."}
	replies := []chat.Reply{
		read("Heap"), cite, // right
		read("Heap"), {Text: "It is this [S2]."}, // cites a section that is ignored
		read("Heap"), {Text: "NOT_IN_NOTES"}, // right
		read("Heap"), cite, // answers what the notes don't cover
	}
	asked := false
	old := newModel
	t.Cleanup(func() { newModel = old })
	newModel = func(context.Context) (chat.Model, error) {
		asked = true
		return &scripted{replies}, nil
	}
	eval := func(args ...string) (string, error) {
		var out bytes.Buffer
		err := run(context.Background(), append([]string{"eval"}, args...), nil, &out)
		return out.String(), err
	}

	got, err := eval(file)
	if err != nil || asked || !strings.Contains(got, "first 1 of 2 (50%), in the top 5 1 of 2 (50%)") {
		t.Errorf("search only: asked Gemini %t, err %v, printed:\n%s", asked, err, got)
	}
	got, err = eval("--answers", "--pause", "0s", file)
	if err != nil || !strings.Contains(got, "right note 1 of 2 (50%), said so when the notes don't cover it 1 of 2 (50%)") {
		t.Errorf("answers: err %v, printed:\n%s", err, got)
	}

	// Failed questions are left out of the score, and the run says so.
	replies = replies[:2]
	got, err = eval("--answers", "--pause", "0s", file)
	if err == nil || !strings.Contains(got, "right note 1 of 1 (100%)") || !strings.Contains(got, "Not scored: 3 of 4 (3 failed)") {
		t.Errorf("failures: err %v, printed:\n%s", err, got)
	}

	for _, bad := range []string{`{}`, `nope`, `{"questions": [{"question": "", "notes": []}]}`, `{"questions": [{"question": "x"}]}`, `{"questions": [{"question": "x", "notes": ["Gone.md"]}]}`} {
		if _, err := eval(write("bad.json", bad)); err == nil {
			t.Errorf("%s should fail", bad)
		}
	}
}

func TestEvalPractice(t *testing.T) {
	root := t.TempDir()
	t.Setenv("BONNIE_DATA", t.TempDir())
	t.Setenv("BONNIE_VAULT", root)
	write := func(name, text string) string {
		file := filepath.Join(root, name)
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		return file
	}
	write("Heap.md", "# Heap\nThe smallest item is first.\n## Questions to test myself\n1. What is first?")
	one := `{"note": "Heap.md", "question": "What is first?", "answer": "the smallest", "verdict": "right"}`
	file := write("p.json", `{"practice": [`+one+`,`+one+`]}`)

	old := newModel
	t.Cleanup(func() { newModel = old })
	newModel = func(context.Context) (chat.Model, error) {
		return &scripted{[]chat.Reply{
			{Text: "QUESTION: Which end?\nQUOTE: The smallest item is first."}, {Text: "Yes [S1].\nVERDICT: right"},
			{Text: "NONE"}, {Text: "No [S1].\nVERDICT: missed"},
		}}, nil
	}
	var out bytes.Buffer
	err := run(context.Background(), []string{"eval", "--practice", "--pause", "0s", file}, nil, &out)
	got := out.String()
	if err != nil || !strings.Contains(got, "right verdict 1 of 2 (50%), follow-up asked 1 of 2 (50%), unverified 0") || !strings.Contains(got, `said "missed", want "right"`) {
		t.Errorf("err %v, printed:\n%s", err, got)
	}

	bad := write("bad.json", `{"practice": [{"note": "Heap.md", "question": "Gone?", "answer": "x", "verdict": "right"}]}`)
	if err := run(context.Background(), []string{"eval", "--practice", bad}, nil, &out); err == nil {
		t.Error("a question the note lacks should fail")
	}
}
