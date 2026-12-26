package server

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ARayneStovall/bonnie/internal/chat"
)

func TestPracticeRound(t *testing.T) {
	model := script{
		{Text: "QUESTION: Why that?\nQUOTE: First in, first out."}, {Text: "Good [S1]."},
		{Text: "NONE"}, {Text: "Still good [S1]."},
	}
	s, do, root := setup(t, &model)
	for name, text := range map[string]string{
		"ds/Queue.md":       "# Queue\n\n## Order\nFirst in, first out.\n\n## Questions to test myself\n\n1. What order?\n",
		"private/Secret.md": "## Questions to test myself\n\n1. Hidden?\n",
	} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Refresh(); err != nil {
		t.Fatal(err)
	}

	if _, body := do("GET", "/api/practice/topics", ""); body != `[{"id":"","count":1},{"id":"ds/","count":1},{"id":"ds/Queue.md","count":1}]`+"\n" {
		t.Fatal("topics:", body)
	}
	if code, _ := do("POST", "/api/practice/answer", `{"text":"early"}`); code != http.StatusConflict {
		t.Error("answer with no question:", code)
	}
	if code, _ := do("POST", "/api/practice/save", `{}`); code != http.StatusConflict {
		t.Error("save with nothing practised:", code)
	}
	if code, _ := do("POST", "/api/practice/next", `{"topic":"private/"}`); code != http.StatusNotFound {
		t.Error("excluded topic:", code)
	}
	// Asked twice, so the only question comes round again.
	for range 2 {
		if code, body := do("POST", "/api/practice/next", `{"topic":"ds/"}`); code != http.StatusOK || !strings.Contains(body, "What order?") {
			t.Fatal("next:", code, body)
		}
	}
	if len(model) != 4 {
		t.Fatal("the model was asked to pick a question")
	}
	if code, body := do("POST", "/api/practice/answer", `{"text":"fifo"}`); code != http.StatusOK || !strings.Contains(body, "Why that?") {
		t.Fatal("follow-up:", code, body)
	}
	if code, body := do("POST", "/api/practice/answer", `{"text":"# because\nit is"}`); code != http.StatusOK || !strings.Contains(body, `"title":"Queue \u003e Order"`) {
		t.Fatal("feedback:", code, body)
	}

	// With nothing to follow up, the first answer gets feedback.
	do("POST", "/api/practice/next", `{"topic":"ds/"}`)
	if code, body := do("POST", "/api/practice/answer", `{"text":"fifo"}`); code != http.StatusOK || !strings.Contains(body, "Still good") {
		t.Fatal("no follow-up:", code, body)
	}

	code, body := do("POST", "/api/practice/save", `{}`)
	if code != http.StatusOK || !strings.Contains(body, `"create":true`) {
		t.Fatal("save:", code, body)
	}
	saved := func() []string {
		files, _ := filepath.Glob(filepath.Join(root, "Practice *.md"))
		return files
	}
	if len(saved()) != 0 {
		t.Fatal("written before approval")
	}
	if code, body := do("POST", "/api/decide", `{"id":"1","approve":true}`); code != http.StatusOK || len(saved()) != 1 {
		t.Fatal("approve:", code, body)
	}
	note, _ := os.ReadFile(saved()[0])
	for _, want := range []string{"[[ds/Queue]]", "> fifo", "> # because\n> it is", "**Asked:** Why that?", "Good [1].", "1. [[ds/Queue#Order]]"} {
		if !strings.Contains(string(note), want) {
			t.Errorf("note lacks %q:\n%s", want, note)
		}
	}
	// A saved practice has no question list, so it adds no questions.
	if all, err := chat.Questions(s.index); err != nil || len(all) != 1 {
		t.Error(all, err)
	}
}
