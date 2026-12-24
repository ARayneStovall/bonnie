package chat

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ARayneStovall/vaultChat/internal/index"
	"github.com/ARayneStovall/vaultChat/internal/vault"
)

// fake plays back replies and records what it was sent.
type fake struct {
	replies []any // Reply, or error
	got     []Request
}

func (f *fake) Generate(_ context.Context, req Request) (Reply, error) {
	req.Messages = append([]Message(nil), req.Messages...)
	f.got = append(f.got, req)
	if len(f.replies) == 0 {
		return Reply{}, errors.New("the fake has no more replies")
	}
	next := f.replies[0]
	f.replies = f.replies[1:]
	if err, ok := next.(error); ok {
		return Reply{}, err
	}
	return next.(Reply), nil
}

// lastResult is what the most recent tool call returned to the model.
func (f *fake) lastResult(t *testing.T) Result {
	t.Helper()
	msgs := f.got[len(f.got)-1].Messages
	res := msgs[len(msgs)-1].Results
	if len(res) == 0 {
		t.Fatal("the last message has no tool result")
	}
	return res[len(res)-1]
}

func call(name string, kv ...string) Call {
	args := map[string]any{}
	for i := 0; i < len(kv); i += 2 {
		args[kv[i]] = kv[i+1]
	}
	return Call{Name: name, Args: args}
}
func calls(c ...Call) Reply { return Reply{Calls: c} }
func say(text string) Reply { return Reply{Text: text} }
func readHash() Reply       { return calls(call("read_note", "note", "Hash Table")) }

func notes(t *testing.T) *index.Index {
	t.Helper()
	ix, err := index.Open(filepath.Join(t.TempDir(), "i.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ix.Close() })
	long := "# Long\nstart\n"
	for i := 1; i <= 4; i++ {
		long += fmt.Sprintf("## Part %d\n%s\n", i, strings.Repeat("word ", 2000))
	}
	_, err = ix.Sync([]vault.Note{
		{Path: "ds/Hash Table.md", Name: "Hash Table", Hash: "1", Text: "# Hash Table\nfast lookup\n## Collisions\ntwo keys\n### Chaining\nsmall lists\n## Uses\ncaches"},
		{Path: "ds/Long.md", Name: "Long", Hash: "1", Text: long},
	})
	if err != nil {
		t.Fatal(err)
	}
	return ix
}

func ask(t *testing.T, replies ...any) (Answer, *fake) {
	t.Helper()
	f := &fake{replies: replies}
	a, err := New(f, notes(t)).Ask(context.Background(), "q")
	if err != nil {
		t.Fatal(err)
	}
	return a, f
}

func TestCitationsBecomeSources(t *testing.T) {
	a, _ := ask(t,
		calls(call("search_notes", "query", "collision")),
		readHash(),
		say("Lists [S3], for two keys [S2, S3]. Again [S2]."))
	if a.Text != "Lists [1], for two keys [2][1]. Again [2]." || a.Unverified || a.NotCovered || a.Calls != 2 {
		t.Errorf("got %+v", a)
	}
	if len(a.Sources) != 2 || a.Sources[0] != (Source{"ds/Hash Table.md", "Hash Table", "Chaining", 5}) {
		t.Errorf("sources %+v", a.Sources)
	}
}

func TestMadeUpCitationIsSentBackThenFlagged(t *testing.T) {
	a, f := ask(t, readHash(), say("Yes [S9]."), say("Yes [S1]."))
	if a.Unverified || a.Text != "Yes [1]." {
		t.Errorf("fixed answer: %+v", a)
	}
	msgs := f.got[2].Messages
	if !strings.Contains(msgs[len(msgs)-1].Text, "S9") {
		t.Error("the model wasn't told which citation was wrong")
	}

	a, _ = ask(t, readHash(), say("Yes [S9]."), say("Yes [S1] and [S9]."))
	if !a.Unverified || strings.Contains(a.Text, "S9") || len(a.Sources) != 1 {
		t.Errorf("unfixed answer: %+v", a)
	}
}

func TestSnippetsCannotBeCited(t *testing.T) {
	search := calls(call("search_notes", "query", "collision"))
	a, _ := ask(t, search, say("Yes [S1]."), say("Yes [S1]."))
	if !a.Unverified || len(a.Sources) != 0 {
		t.Errorf("got %+v", a)
	}
}

func TestNoCitations(t *testing.T) {
	a, _ := ask(t, say("From memory."), say("Still from memory."))
	if !a.Unverified {
		t.Errorf("got %+v", a)
	}
}

func TestNotCovered(t *testing.T) {
	search := calls(call("search_notes", "query", "zebra"))
	a, _ := ask(t, search, say("NOT_IN_NOTES\nOnly hash tables."))
	if !a.NotCovered || a.Unverified || a.Text != "Only hash tables." {
		t.Errorf("got %+v", a)
	}
	// Giving up without looking gets one push to look.
	a, f := ask(t, say("NOT_IN_NOTES"), readHash(), say("Found it [S1]."))
	if a.NotCovered || a.Unverified || len(f.got) != 3 {
		t.Errorf("got %+v after %d requests", a, len(f.got))
	}
}

func TestToolCallLimit(t *testing.T) {
	list := call("list_notes")
	five := calls(list, list, list, list, list)
	seven := calls(list, list, list, list, list, list, call("read_note", "note", "Hash Table"))
	a, f := ask(t, five, seven, say("NOT_IN_NOTES"))
	if a.Calls != MaxCalls {
		t.Errorf("ran %d calls", a.Calls)
	}
	if !f.got[2].NoTools || f.got[1].NoTools {
		t.Error("tools should be off only once the limit is reached")
	}
	if r := f.lastResult(t); !r.Failed || !strings.Contains(r.Output, "Answer now") {
		t.Errorf("got %+v", r)
	}

	f = &fake{replies: []any{five, seven, five}}
	if _, err := New(f, notes(t)).Ask(context.Background(), "q"); err == nil {
		t.Error("a model that never stops looking should be an error")
	}
}

func TestReadNote(t *testing.T) {
	for _, c := range []struct {
		args      []string
		want, not string
		failed    bool
	}{
		{[]string{"note", "ds/hash table.md"}, "[S4] Hash Table > Uses\ncaches", "", false},
		{[]string{"note", "Hash Table", "section", "collisions"}, "small lists", "caches", false},
		{[]string{"note", "Hash Table", "section", "nope"}, `"Uses"`, "caches", true},
		{[]string{"note", "../../etc/passwd"}, "no such note", "", true},
		{[]string{"note", ""}, "which note", "", true},
		{[]string{"note", "Long"}, `by section if you need them: "Part 3", "Part 4"`, "> Part 3", false},
		{[]string{"note", "Long", "section", "Part 4"}, "] Long > Part 4", "Part 3", false},
	} {
		_, f := ask(t, calls(call("read_note", c.args...)), say("NOT_IN_NOTES"))
		r := f.lastResult(t)
		if !strings.Contains(r.Output, c.want) || (c.not != "" && strings.Contains(r.Output, c.not)) || r.Failed != c.failed {
			t.Errorf("%q: failed=%v\n%.300s", c.args, r.Failed, r.Output)
		}
	}
}

func TestOddToolCalls(t *testing.T) {
	for _, c := range []Call{
		call("delete_note", "note", "Hash Table"),
		call("search_notes", "query", "?!"),
		{Name: "search_notes", Args: map[string]any{"query": 7}},
		{Name: "search_notes"},
		call("list_notes", "folder", "nope"),
	} {
		_, f := ask(t, calls(c), say("NOT_IN_NOTES"))
		if r := f.lastResult(t); !r.Failed || r.Output == "" {
			t.Errorf("%+v: got %+v", c, r)
		}
	}
}

func TestFollowUpsAndFailures(t *testing.T) {
	f := &fake{replies: []any{readHash(), say("Yes [S2]."), errors.New("offline"), say("More [S2].")}}
	c := New(f, notes(t))
	ctx := context.Background()
	if _, err := c.Ask(ctx, "one"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Ask(ctx, "two"); err == nil {
		t.Fatal("want the model's error")
	}
	a, err := c.Ask(ctx, "three")
	if err != nil || len(a.Sources) != 1 || a.Sources[0].Heading != "Collisions" || a.Unverified {
		t.Errorf("follow-up: %+v, %v", a, err)
	}
	for _, m := range f.got[len(f.got)-1].Messages {
		if m.Text == "two" {
			t.Error("the failed question is still in the conversation")
		}
	}
}
