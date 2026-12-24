package chat

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/ARayneStovall/vaultChat/internal/index"
)

func TestItems(t *testing.T) {
	got := items("Try these:\n\n1. First?\n2) Second, with code:\n   ```\n   x\n   ```\n- **Third**?\nnot part of it\n")
	want := []string{"First?", "Second, with code:\n```\nx\n```", "**Third**?"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q", got)
	}
}

// drilled holds one note with a question list.
type drilled struct{}

func (drilled) Notes() ([]index.NoteInfo, error) {
	return []index.NoteInfo{{Path: "ds/Heap.md", Name: "Heap"}}, nil
}

func (drilled) Search(string, int) ([]index.Result, error) { return nil, nil }

func (drilled) Find(ref string) (string, error) { return ref, nil }

func (drilled) Read(string) ([]index.Section, error) {
	section := func(heading, body string, line int) index.Section {
		return index.Section{Path: "ds/Heap.md", Name: "Heap", Heading: heading, Trail: "Heap > " + heading, Body: body, Line: line}
	}
	return []index.Section{
		section("Cost", "Push is O(log n).", 3),
		section("Questions to test myself", "1. What does push cost?", 9),
	}, nil
}

// recorder gives fixed replies and keeps what it was sent.
type recorder struct {
	replies []string
	sent    []Request
}

func (r *recorder) Generate(_ context.Context, req Request) (Reply, error) {
	r.sent = append(r.sent, req)
	text := r.replies[0]
	r.replies = r.replies[1:]
	return Reply{Text: text}, nil
}

func TestPractice(t *testing.T) {
	questions, err := Questions(drilled{})
	if err != nil || len(questions) != 1 || questions[0].Text != "What does push cost?" {
		t.Fatal(questions, err)
	}
	q := questions[0]

	model := &recorder{replies: []string{"Why?", "You were right [S1].", "No citation.", "Right [S1]."}}
	follow, err := FollowUp(context.Background(), model, drilled{}, q, "log n")
	if err != nil || follow != "Why?" {
		t.Fatal(follow, err)
	}
	if first := model.sent[0]; len(first.Tools) != 0 || !strings.Contains(first.Messages[0].Text, "Push is O(log n).") {
		t.Errorf("follow-up request: %+v", first)
	}

	round := []Exchange{{q.Text, "log n"}, {follow, "the height"}}
	got, err := Feedback(context.Background(), model, drilled{}, q.Path, round)
	if err != nil || got.Unverified || got.Text != "You were right [1]." || len(got.Sources) != 1 || got.Sources[0].Heading != "Cost" {
		t.Fatal(got, err)
	}
	asked := model.sent[1]
	text := asked.Messages[0].Text
	if asked.System != coachSystem || !strings.Contains(text, "[S1] Heap > Cost") || !strings.Contains(text, "Answer: the height") {
		t.Errorf("feedback request: %+v", asked)
	}
	// The note's own question list isn't something to cite.
	if strings.Contains(text, "[S2]") {
		t.Error("question list was offered as a source")
	}

	// Feedback without a citation is sent back once.
	if got, err := Feedback(context.Background(), model, drilled{}, q.Path, round); err != nil || got.Unverified || len(got.Sources) != 1 {
		t.Fatal(got, err)
	}
}
