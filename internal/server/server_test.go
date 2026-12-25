package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ARayneStovall/bonnie/internal/chat"
	"github.com/ARayneStovall/bonnie/internal/edit"
	"github.com/ARayneStovall/bonnie/internal/index"
)

// script is a model that gives the same replies every time it is run.
type script []chat.Reply

func (s *script) Generate(context.Context, chat.Request) (chat.Reply, error) {
	r := (*s)[0]
	*s = (*s)[1:]
	return r, nil
}

const heap = `---
tags: [ds]
---
# Heap
See [[Tree]], [[Missing]] and ` + "`[[not a link]]`" + `.

<script>alert(1)</script> <img src=x onerror=alert(1)>

[bad](javascript:alert(1)) ![pic](http://example.com/leak.png)
`

func setup(t *testing.T, model chat.Model) (*Server, func(method, path, body string, headers ...string) (int, string), string) {
	t.Helper()
	root := t.TempDir()
	for name, text := range map[string]string{"ds/Heap.md": heap, "ds/Tree.md": "# Tree\n", "private/Diary.md": "secret\n"} {
		file := filepath.Join(root, name)
		os.MkdirAll(filepath.Dir(file), 0o755)
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	ix, err := index.Open(filepath.Join(t.TempDir(), "i.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ix.Close() })
	s, err := New(model, ix, edit.Editor{Root: root, Exclude: []string{"private"}, History: t.TempDir()}, 8477)
	if err != nil {
		t.Fatal(err)
	}
	handler := s.Handler()
	// headers are name, value pairs that replace the page's own.
	do := func(method, path, body string, headers ...string) (int, string) {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Host = "127.0.0.1:8477"
		r.Header.Set("X-Token", s.token)
		r.Header.Set("Content-Type", "application/json")
		for i := 0; i < len(headers); i += 2 {
			if headers[i] == "Host" {
				r.Host = headers[i+1]
				continue
			}
			r.Header.Set(headers[i], headers[i+1])
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		out, _ := io.ReadAll(w.Result().Body)
		return w.Code, string(out)
	}
	return s, do, root
}

func TestOnlyOurPage(t *testing.T) {
	_, do, _ := setup(t, &script{})
	if code, body := do("GET", "/api/notes", ""); code != http.StatusOK {
		t.Fatalf("own page: %d %s", code, body)
	}
	for name, headers := range map[string][]string{
		"another name for this computer": {"Host", "evil.example:8477"},
		"another site":                   {"Origin", "http://evil.example"},
		"another site, no Origin":        {"Sec-Fetch-Site", "cross-site"},
		"another local port":             {"Sec-Fetch-Site", "same-site"},
		"no token":                       {"X-Token", ""},
		"wrong token":                    {"X-Token", "guess"},
	} {
		for _, path := range []string{"/api/notes", "/api/decide"} {
			method := "GET"
			if path == "/api/decide" {
				method = "POST"
			}
			if code, _ := do(method, path, `{"id":"1","approve":true}`, headers...); code != http.StatusForbidden && code != http.StatusUnauthorized {
				t.Errorf("%s %s: got %d", name, path, code)
			}
		}
	}
	if code, _ := do("POST", "/api/undo", `{"id":"x"}`, "Content-Type", "text/plain"); code != http.StatusUnsupportedMediaType {
		t.Errorf("form post: got %d", code)
	}
}

func TestNoteIsShownSafely(t *testing.T) {
	_, do, _ := setup(t, &script{})
	code, body := do("GET", "/api/note?path=ds/Heap.md", "")
	if code != http.StatusOK {
		t.Fatal(code, body)
	}
	var note struct {
		HTML string
		Tags []string
	}
	if err := json.Unmarshal([]byte(body), &note); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"<script", "onerror", "javascript:", "<img", "leak.png"} {
		if strings.Contains(note.HTML, bad) {
			t.Errorf("page has %q:\n%s", bad, note.HTML)
		}
	}
	for _, want := range []string{`data-note="ds/Tree.md"`, `class="gap" title="No note yet">Missing`, "<code>[[not a link]]</code>", `id="L4"`, "[image: pic]"} {
		if !strings.Contains(note.HTML, want) {
			t.Errorf("page lacks %q:\n%s", want, note.HTML)
		}
	}
	if len(note.Tags) != 1 {
		t.Error("tags:", note.Tags)
	}
	for _, path := range []string{"private/Diary.md", "../secret.md", "/etc/passwd"} {
		if code, _ := do("GET", "/api/note?path="+path, ""); code != http.StatusNotFound {
			t.Errorf("%s: got %d", path, code)
		}
	}
}

func TestCitationsInAnswers(t *testing.T) {
	got, err := markdown("Smallest first [1]. Not one: `a[1]`, [2] or [1](http://example.com).", nil, 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(got, `class="cite"`) != 1 || !strings.Contains(got, "<code>a[1]</code>") {
		t.Error(got)
	}
}

func TestProposeDecideUndo(t *testing.T) {
	change := func(old, new string) []chat.Reply {
		return []chat.Reply{
			{Calls: []chat.Call{{Name: "propose_edit", Args: map[string]any{"note": "Tree", "old_text": old, "new_text": new, "reason": "asked"}}}},
			{Text: "Proposed."},
		}
	}
	model := script(append(change("# Tree", "# Trees"), change("# Tree", "# Forest")...))
	_, do, root := setup(t, &model)
	read := func() string {
		data, err := os.ReadFile(filepath.Join(root, "ds/Tree.md"))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}

	_, body := do("POST", "/api/chat", `{"question":"rename it"}`)
	if !strings.Contains(body, `"step":"Preparing a change to Tree"`) || !strings.Contains(body, `"id":"1"`) {
		t.Fatal(body)
	}
	if read() != "# Tree\n" {
		t.Fatal("written before approval")
	}
	if _, body := do("GET", "/api/state", ""); !strings.Contains(body, `"id":"1"`) {
		t.Error("not listed as waiting:", body)
	}
	if code, body := do("POST", "/api/decide", `{"id":"1","approve":false}`); code != 200 || read() != "# Tree\n" {
		t.Fatal("reject:", code, body)
	}
	if code, _ := do("POST", "/api/decide", `{"id":"1","approve":true}`); code != http.StatusNotFound || read() != "# Tree\n" {
		t.Fatal("approved after rejecting:", code)
	}

	do("POST", "/api/chat", `{"question":"rename it again"}`)
	code, body := do("POST", "/api/decide", `{"id":"2","approve":true}`)
	if code != 200 || read() != "# Forest\n" {
		t.Fatal("approve:", code, body)
	}
	var done struct{ Change string }
	json.Unmarshal([]byte(body), &done)

	// Undo refuses once the note has been edited, then works when it hasn't.
	os.WriteFile(filepath.Join(root, "ds/Tree.md"), []byte("# Forest\nmine\n"), 0o644)
	if code, body := do("POST", "/api/undo", `{"id":"`+done.Change+`"}`); code != http.StatusConflict || !strings.Contains(body, "mine") {
		t.Fatal("undo over an edit:", code, body)
	}
	os.WriteFile(filepath.Join(root, "ds/Tree.md"), []byte("# Forest\n"), 0o644)
	if code, body := do("POST", "/api/undo", `{"id":"`+done.Change+`"}`); code != 200 || read() != "# Tree\n" {
		t.Fatal("undo:", code, body)
	}
}

func TestOutsideEditsAreSeen(t *testing.T) {
	s, _, root := setup(t, &script{})
	before := s.version
	if err := s.Refresh(); err != nil || s.version != before {
		t.Fatal("version moved with no change", err)
	}
	os.WriteFile(filepath.Join(root, "ds/Graph.md"), []byte("# Graph\n"), 0o644)
	if err := s.Refresh(); err != nil || s.version != before+1 {
		t.Fatal("new note not seen", err)
	}
}

func TestHandEdit(t *testing.T) {
	_, do, root := setup(t, &script{})
	file := filepath.Join(root, "ds/Tree.md")
	read := func() string {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	os.WriteFile(file, []byte("# Tree\r\n"), 0o644)
	save := func(path, was, text string) (int, string) {
		data, _ := json.Marshal(map[string]string{"path": path, "hash": was, "text": text})
		return do("POST", "/api/save", string(data))
	}
	_, body := do("GET", "/api/note?path=ds/Tree.md", "")
	var note struct{ Source, Hash string }
	if err := json.Unmarshal([]byte(body), &note); err != nil || note.Source != "# Tree\r\n" {
		t.Fatal(err, body)
	}

	// The page sends \n; the note keeps the line endings it had. A note longer
	// than the other requests may be is fine.
	long := strings.Repeat("leaf\n", 20000)
	if code, body := save("ds/Tree.md", note.Hash, "# Trees\n"+long); code != 200 || read() != "# Trees\r\n"+strings.ReplaceAll(long, "\n", "\r\n") {
		t.Fatal("save:", code, body)
	}
	// The note has moved on, so the old hash writes nothing.
	saved := read()
	if code, _ := save("ds/Tree.md", note.Hash, "lost\n"); code != http.StatusConflict || read() != saved {
		t.Fatal("saved over a newer note:", code)
	}
	for _, path := range []string{"private/Diary.md", "../secret.md", "ds/New.md", "Tree"} {
		if code, _ := save(path, note.Hash, "x"); code != http.StatusNotFound {
			t.Errorf("%s: got %d", path, code)
		}
	}

	_, body = do("GET", "/api/history", "")
	var changes []struct{ ID, Reason string }
	if err := json.Unmarshal([]byte(body), &changes); err != nil || len(changes) != 1 || changes[0].Reason != "Edited by hand" {
		t.Fatal(err, body)
	}
	if code, body := do("POST", "/api/undo", `{"id":"`+changes[0].ID+`"}`); code != 200 || read() != "# Tree\r\n" {
		t.Fatal("undo:", code, body)
	}
}
