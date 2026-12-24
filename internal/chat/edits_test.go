package chat

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ARayneStovall/vaultChat/internal/edit"
	"github.com/ARayneStovall/vaultChat/internal/index"
	"github.com/ARayneStovall/vaultChat/internal/vault"
)

func editable(t *testing.T) (*index.Index, edit.Editor) {
	t.Helper()
	root := t.TempDir()
	for name, text := range map[string]string{
		"ds/Heap.md": "# Heap\nsmallest first\n", "private/Diary.md": "secret\n", "CLAUDE.md": "Use short sentences.\n",
	} {
		file := filepath.Join(root, name)
		os.MkdirAll(filepath.Dir(file), 0o755)
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	e := edit.Editor{Root: root, Exclude: []string{"private", "CLAUDE.md"}, History: t.TempDir()}
	loaded, err := vault.Load(root, e.Exclude)
	if err != nil {
		t.Fatal(err)
	}
	ix, err := index.Open(filepath.Join(t.TempDir(), "i.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ix.Close() })
	if _, err := ix.Sync(loaded); err != nil {
		t.Fatal(err)
	}
	return ix, e
}

func propose(note, old, new string) Reply {
	return calls(call("propose_edit", "note", note, "old_text", old, "new_text", new, "reason", "asked"))
}

func TestProposals(t *testing.T) {
	ix, e := editable(t)
	f := &fake{replies: []any{
		calls(call("read_source", "note", "heap")),
		propose("Heap", "smallest", "biggest"),
		propose("ds/Heap.md", "first", "on top"),
		calls(call("propose_note", "path", "ds/Deque.md", "text", "# Deque", "reason", "asked")),
		propose("ds/Deque.md", "# Deque", "# Deque\nboth ends"),
		say("Proposed."),
		say("Nothing to add."), say("Still nothing."),
	}}
	c := New(f, ix)
	c.AllowEdits(e)
	a, err := c.Ask(context.Background(), "change it")
	if err != nil {
		t.Fatal(err)
	}
	if a.Unverified || len(a.Proposals) != 2 {
		t.Fatalf("unverified %t, proposals %+v", a.Unverified, a.Proposals)
	}
	if got := a.Proposals[0].After; got != "# Heap\nbiggest on top\n" {
		t.Errorf("two edits to one note gave %q", got)
	}
	if got := a.Proposals[1]; !got.Create || got.After != "# Deque\nboth ends\n" {
		t.Errorf("new note: %+v", got)
	}
	if got := f.got[0].System; !strings.Contains(got, "Use short sentences.") || len(f.got[0].Tools) != len(tools)+len(editTools) {
		t.Errorf("edit tools or writing rules weren't sent")
	}
	data, _ := os.ReadFile(filepath.Join(e.Root, "ds/Heap.md"))
	if string(data) != "# Heap\nsmallest first\n" {
		t.Fatal("proposing changed the note")
	}

	c.Tell("(I rejected it.)")
	a, err = c.Ask(context.Background(), "and now?")
	if err != nil || len(a.Proposals) != 0 {
		t.Fatalf("an old proposal came back: %v %v", a.Proposals, err)
	}
	if msg := f.got[6].Messages[len(f.got[6].Messages)-1].Text; msg != "(I rejected it.)\n\nand now?" {
		t.Errorf("the model was told %q", msg)
	}
}

func TestProposalsRefused(t *testing.T) {
	for name, bad := range map[string]Call{
		"excluded note": call("read_source", "note", "private/Diary.md"),
		"rules file":    call("propose_edit", "note", "CLAUDE.md", "old_text", "short", "new_text", "long"),
		"excluded new":  call("propose_note", "path", "private/New.md", "text", "x"),
		"outside":       call("propose_note", "path", "../New.md", "text", "x"),
		"new folder":    call("propose_note", "path", "nope/New.md", "text", "x"),
		"used name":     call("propose_note", "path", "Heap.md", "text", "x"),
	} {
		ix, e := editable(t)
		f := &fake{replies: []any{calls(bad), say("NOT_IN_NOTES")}}
		c := New(f, ix)
		c.AllowEdits(e)
		a, err := c.Ask(context.Background(), "do it")
		if err != nil {
			t.Fatal(name, err)
		}
		if res := f.got[1].Messages[2].Results[0]; !res.Failed || len(a.Proposals) != 0 || strings.Contains(res.Output, "secret\n") {
			t.Errorf("%s: %+v, proposals %v", name, res, a.Proposals)
		}
	}

	// Without an editor the model can't propose at all.
	ix, _ := editable(t)
	f := &fake{replies: []any{propose("Heap", "smallest", "x"), say("NOT_IN_NOTES")}}
	a, err := New(f, ix).Ask(context.Background(), "do it")
	if err != nil || len(a.Proposals) != 0 || !f.got[1].Messages[2].Results[0].Failed {
		t.Errorf("edits without an editor: %v %v", a.Proposals, err)
	}
}

func TestCannotDo(t *testing.T) {
	ix, e := editable(t)
	f := &fake{replies: []any{say("CANNOT_DO\nAlso the moon is cheese.")}}
	c := New(f, ix)
	c.AllowEdits(e)
	a, err := c.Ask(context.Background(), "delete my Heap note")
	if err != nil {
		t.Fatal(err)
	}
	if !a.Declined || a.Unverified || a.NotCovered || a.Text != cannotDoText {
		t.Errorf("got %+v", a)
	}
}
