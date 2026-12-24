package edit

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const heap = "---\ntags: [ds]\n---\n# Heap\nsmallest first\nrepeat\nrepeat\n"

func editor(t *testing.T, text string) (Editor, func() string) {
	t.Helper()
	e := Editor{Root: t.TempDir(), History: filepath.Join(t.TempDir(), "h")}
	file := filepath.Join(e.Root, "Heap.md")
	if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return e, func() string {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
}

func TestProposalsAreChecked(t *testing.T) {
	e, read := editor(t, heap)
	for _, c := range []struct{ old, new, want string }{
		{"", "x", "empty"},
		{"smallest", "smallest", "the same"},
		{"largest", "x", "isn't in the note"},
		{"repeat", "x", "more than once"},
		{"---\ntags", "tags", "remove the note's frontmatter"},
		{"tags: [ds]", "tags: [ds", "break the note's frontmatter"},
		{"---\n# Heap", "# Heap", "break the note's frontmatter"},
		{"smallest", "\x00", "bytes"},
	} {
		if _, err := e.Edit(nil, "Heap.md", c.old, c.new, "r"); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("Edit(%q, %q) = %v, want %q", c.old, c.new, err, c.want)
		}
	}
	for _, path := range []string{"Heap.md", "bad[1].md", "../up.md"} {
		if _, err := e.New(path, "text", "r"); err == nil {
			t.Errorf("New(%q) should fail", path)
		}
	}
	if read() != heap {
		t.Fatal("proposing changed the note")
	}
}

func TestApplyAndUndo(t *testing.T) {
	// Windows line endings, a byte order mark and no final newline all survive.
	for _, text := range []string{heap, "\ufeff" + strings.ReplaceAll(heap, "\n", "\r\n") + "end"} {
		e, read := editor(t, text)
		p, err := e.Edit(nil, "Heap.md", "smallest first\nrepeat", "biggest first\nrepeat", "flip")
		if err != nil {
			t.Fatal(err)
		}
		p, err = e.Edit(&p, "Heap.md", "# Heap", "# Max Heap", "rename")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := e.Apply(p); err != nil {
			t.Fatal(err)
		}
		want := strings.Replace(strings.Replace(text, "smallest", "biggest", 1), "# Heap", "# Max Heap", 1)
		if read() != want {
			t.Fatalf("after apply: %q, want %q", read(), want)
		}
		c, err := e.Pick("")
		if err != nil || c.Reason != "flip; rename" {
			t.Fatalf("Pick = %+v, %v", c, err)
		}
		if err := e.Undo(c); err != nil || read() != text {
			t.Fatalf("undo: %v, note %q, want %q", err, read(), text)
		}
		if _, err := e.Pick(""); !errors.Is(err, ErrNothingToUndo) {
			t.Errorf("second undo: %v", err)
		}
		if _, err := e.Pick(c.ID); err == nil {
			t.Error("undoing the same change twice should fail")
		}
	}
}

func TestStaleAndEdited(t *testing.T) {
	e, read := editor(t, heap)
	p, err := e.Edit(nil, "Heap.md", "smallest", "biggest", "r")
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(e.Root, "Heap.md")
	os.WriteFile(file, []byte(heap+"typed in Obsidian\n"), 0o644)
	if _, err := e.Apply(p); err == nil || read() != heap+"typed in Obsidian\n" {
		t.Fatalf("stale apply: %v", err)
	}
	if changes, _ := e.Changes(); len(changes) != 0 {
		t.Fatalf("a change that failed is in the history: %v", changes)
	}

	os.WriteFile(file, []byte(heap), 0o644)
	c, err := e.Apply(p)
	if err != nil {
		t.Fatal(err)
	}
	edited := read() + "typed in Obsidian\n"
	os.WriteFile(file, []byte(edited), 0o644)
	var changed *EditedError
	if err := e.Undo(c); !errors.As(err, &changed) || !strings.Contains(changed.Diff, "+ typed in Obsidian") || read() != edited {
		t.Fatalf("undo after an edit: %v", err)
	}
}

func TestNewNote(t *testing.T) {
	e, _ := editor(t, heap)
	p, err := e.New("Deque.md", "# Deque", "r")
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(e.Root, "Deque.md")
	c, err := e.Apply(p)
	if data, _ := os.ReadFile(file); err != nil || string(data) != "# Deque\n" {
		t.Fatalf("apply: %v, %q", err, data)
	}
	if err := e.Undo(c); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Error("undo left the new note")
	}
}

func TestDiff(t *testing.T) {
	a := "1\n2\n3\n4\n5\n6\n7\n8\n9\n10\n11\n12\n"
	got := Diff(a, strings.Replace(strings.Replace(a, "2\n", "two\n", 1), "11\n", "11\nx\x1b[2J\u202e\n", 1))
	want := "@@ line 1, was 1 @@\n  1\n- 2\n+ two\n  3\n  4\n  5\n@@ line 9, was 9 @@\n  9\n  10\n  11\n+ x\\u001b[2J\\u202e\n  12\n"
	if got != want {
		t.Errorf("Diff:\n%q\nwant:\n%q", got, want)
	}
	if got := Diff("a", "a\n"); !strings.Contains(got, "no newline") {
		t.Errorf("a changed final newline is hidden: %q", got)
	}
	if got := Diff("a\r\nb\r\n", "a\nb\n"); !strings.Contains(got, `\u000d`) {
		t.Errorf("changed line endings are hidden: %q", got)
	}
}

func TestDuplicates(t *testing.T) {
	before := "## Questions\n4. Why is heapify O(n) rather than O(n log n)?\nreturn x\n"
	after := before + "4. why is heapify O(n)  rather than O(n log n)?\nreturn x\n"
	if got := Duplicates(before, after); len(got) != 1 {
		t.Errorf("repeated question: got %q", got)
	}
	// Moving a line, or adding a new one, repeats nothing.
	moved := "4. Why is heapify O(n) rather than O(n log n)?\n## Questions\nreturn x\n"
	for _, after := range []string{moved, before + "5. How do you find the ten largest numbers?\n"} {
		if got := Duplicates(before, after); got != nil {
			t.Errorf("%q: got %q", after, got)
		}
	}
}
