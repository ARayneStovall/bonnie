package server

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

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

	if _, body := do("GET", "/api/practice/topics", ""); body != `[{"id":"","count":1,"due":0},{"id":"ds/","count":1,"due":0},{"id":"ds/Queue.md","count":1,"due":0}]`+"\n" {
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

func TestMissedQuestionsComeBack(t *testing.T) {
	round := func(verdict string) []chat.Reply {
		return []chat.Reply{{Text: "NONE"}, {Text: "Noted [S1].\nVERDICT: " + verdict}}
	}
	model := script(append(round("missed"), round("right")...))
	s, do, root := setup(t, &model)
	text := "# Queue\n\n## Order\nFirst in, first out.\n\n## Questions to test myself\n\n1. What order?\n2. Which end?\n"
	if err := os.WriteFile(filepath.Join(root, "ds/Queue.md"), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := s.Refresh(); err != nil {
		t.Fatal(err)
	}
	today := time.Date(2026, 3, 1, 12, 0, 0, 0, time.Local)
	s.now = func() time.Time { return today }
	next := func() string {
		t.Helper()
		code, body := do("POST", "/api/practice/next", `{"topic":"ds/Queue.md"}`)
		if code != http.StatusOK {
			t.Fatal("next:", code, body)
		}
		return body
	}
	asks := func(body string) string {
		if strings.Contains(body, "What order?") {
			return "What order?"
		}
		return "Which end?"
	}

	missed := asks(next())
	if _, body := do("POST", "/api/practice/answer", `{"text":"no idea"}`); !strings.Contains(body, `"againIn":1`) {
		t.Fatal("answer:", body)
	}
	// The same day it is held back.
	for range 5 {
		if body := next(); asks(body) == missed || strings.Contains(body, `"again"`) {
			t.Fatal("asked too soon:", body)
		}
	}
	today = today.AddDate(0, 0, 1)
	if _, body := do("GET", "/api/practice/topics", ""); !strings.Contains(body, `{"id":"","count":2,"due":1}`) {
		t.Fatal("topics:", body)
	}
	body := next()
	if asks(body) != missed || !strings.Contains(body, `"again":{"day":"2026-03-01","verdict":"missed"}`) {
		t.Fatal("not brought back:", body)
	}
	if _, body := do("POST", "/api/practice/answer", `{"text":"fifo"}`); !strings.Contains(body, `"againIn":3`) {
		t.Fatal("answer:", body)
	}
}

func TestAddQuestionAfterAMiss(t *testing.T) {
	model := script{
		{Text: "NONE"}, {Text: "Noted [S1].\nVERDICT: missed"},
		{Text: "QUESTION: Which item leaves first?\nQUOTE: First in, first out."},
	}
	s, do, root := setup(t, &model)
	file := filepath.Join(root, "ds/Queue.md")
	text := "# Queue\n\n## Order\nFirst in, first out.\n\n## Questions to test myself\n\n1. What order?\n"
	if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := s.Refresh(); err != nil {
		t.Fatal(err)
	}
	add := func() (int, string) { return do("POST", "/api/practice/add-question", `{}`) }
	if code, _ := add(); code != http.StatusConflict {
		t.Error("added with nothing missed:", code)
	}
	do("POST", "/api/practice/next", `{"topic":"ds/Queue.md"}`)
	if _, body := do("POST", "/api/practice/answer", `{"text":"no idea"}`); !strings.Contains(body, `"canAdd":true`) {
		t.Fatal("answer:", body)
	}
	if code, body := add(); code != http.StatusOK || !strings.Contains(body, "Which item leaves first?") {
		t.Fatal("add:", code, body)
	}
	if now, _ := os.ReadFile(file); string(now) != text {
		t.Fatal("written before approval")
	}
	if code, _ := add(); code != http.StatusConflict {
		t.Error("added twice:", code)
	}
	if code, body := do("POST", "/api/decide", `{"id":"1","approve":true}`); code != http.StatusOK {
		t.Fatal("approve:", code, body)
	}
	if now, _ := os.ReadFile(file); string(now) != text+"2. Which item leaves first?\n" {
		t.Fatalf("note: %q", now)
	}
}

func TestHintAndNotKnowing(t *testing.T) {
	model := script{
		{Text: "HINT: Think of a line at a shop.\nQUOTE: First in, first out."},
		{Text: "HINT: made up\nQUOTE: not in this note at all"},
		{Text: "NONE"}, {Text: "Yes [S1].\nVERDICT: right"},
		{Text: "The first one in leaves first [S1]."},
	}
	s, do, root := setup(t, &model)
	text := "# Queue\n\n## Order\nFirst in, first out.\n\n## Questions to test myself\n\n1. What order?\n"
	if err := os.WriteFile(filepath.Join(root, "ds/Queue.md"), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := s.Refresh(); err != nil {
		t.Fatal(err)
	}
	next := func() { do("POST", "/api/practice/next", `{"topic":"ds/Queue.md"}`) }

	if code, _ := do("POST", "/api/practice/hint", `{}`); code != http.StatusConflict {
		t.Error("hint with no question:", code)
	}
	next()
	if code, body := do("POST", "/api/practice/hint", `{}`); code != http.StatusOK || !strings.Contains(body, "line at a shop") {
		t.Fatal("hint:", code, body)
	}
	// A hint the note doesn't back up is not shown.
	if _, body := do("POST", "/api/practice/hint", `{}`); !strings.Contains(body, `"none":true`) {
		t.Fatal("unbacked hint:", body)
	}
	// Right with a hint still comes back.
	if _, body := do("POST", "/api/practice/answer", `{"text":"fifo"}`); !strings.Contains(body, `"againIn":1`) || !strings.Contains(body, `"hinted":true`) {
		t.Fatal("hinted answer:", body)
	}
	// Not knowing shows the answer, with no follow-up and nothing to add.
	next()
	_, body := do("POST", "/api/practice/answer", `{"unknown":true}`)
	if !strings.Contains(body, "leaves first") || !strings.Contains(body, `"againIn":1`) || strings.Contains(body, "canAdd") || strings.Contains(body, "hinted") {
		t.Fatal("not knowing:", body)
	}
	if len(model) != 0 {
		t.Error("replies left:", len(model))
	}
}

func TestSayItBackAndSave(t *testing.T) {
	model := script{
		{Text: "The first one in leaves first [S1]."}, {Text: "Yes [S1].\nVERDICT: right"},
		{Text: "NONE"}, {Text: "Yes [S1].\nVERDICT: right"},
	}
	s, do, root := setup(t, &model)
	text := "# Queue\n\n## Order\nFirst in, first out.\n\n## Questions to test myself\n\n1. What order?\n"
	if err := os.WriteFile(filepath.Join(root, "ds/Queue.md"), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := s.Refresh(); err != nil {
		t.Fatal(err)
	}
	next := func() { do("POST", "/api/practice/next", `{"topic":"ds/Queue.md"}`) }

	next()
	if code, _ := do("POST", "/api/practice/retry", `{}`); code != http.StatusConflict {
		t.Error("retry before answering:", code)
	}
	if _, body := do("POST", "/api/practice/answer", `{"unknown":true}`); !strings.Contains(body, `"canRetry":true`) {
		t.Fatal("not offered:", body)
	}
	if code, body := do("POST", "/api/practice/retry", `{}`); code != http.StatusOK || !strings.Contains(body, "What order?") {
		t.Fatal("retry:", code, body)
	}
	// Feedback only: no follow-up, and the question's date stays.
	if _, body := do("POST", "/api/practice/answer", `{"text":"fifo"}`); !strings.Contains(body, "This time: right") || strings.Contains(body, "againIn") {
		t.Fatal("said back:", body)
	}

	// Only one note waits at a time, and an approved one isn't repeated.
	if code, body := do("POST", "/api/practice/save", `{}`); code != http.StatusOK {
		t.Fatal("save:", code, body)
	}
	if code, _ := do("POST", "/api/practice/save", `{}`); code != http.StatusConflict {
		t.Error("second save while one waits:", code)
	}
	do("POST", "/api/decide", `{"id":"1","approve":true}`)
	if code, body := do("POST", "/api/practice/save", `{}`); code != http.StatusConflict || !strings.Contains(body, "since you last saved") {
		t.Fatal("saved twice:", code, body)
	}
	s.now = func() time.Time { return time.Now().Add(time.Minute) } // a new file name
	next()
	if _, body := do("POST", "/api/practice/answer", `{"text":"new answer"}`); strings.Contains(body, "canRetry") {
		t.Error("offered after a right answer:", body)
	}
	_, body := do("POST", "/api/practice/save", `{}`)
	if !strings.Contains(body, "new answer") || strings.Contains(body, "I don") {
		t.Fatal("second note:", body)
	}
}
