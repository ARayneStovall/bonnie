package index

import (
	"errors"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/ARayneStovall/vaultChat/internal/vault"
)

func open(t *testing.T, file string) *Index {
	t.Helper()
	ix, err := Open(file)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ix.Close() })
	return ix
}

func sync(t *testing.T, ix *Index, notes ...vault.Note) Changes {
	t.Helper()
	ch, err := ix.Sync(notes)
	if err != nil {
		t.Fatal(err)
	}
	return ch
}

func search(t *testing.T, ix *Index, q string) []Result {
	t.Helper()
	res, err := ix.Search(q, 10)
	if err != nil {
		t.Fatalf("search %q: %v", q, err)
	}
	return res
}

var (
	hash = vault.Note{Path: "ds/Hash Table.md", Name: "Hash Table", Hash: "1", Text: "---\ntags: [lookup]\n---\n# Hash Table\nfast\n## Collisions\ntwo keys, one bucket\nsee [[Heap]] and [[Trie]]"}
	heap = vault.Note{Path: "ds/Heap.md", Name: "Heap", Hash: "1", Text: "# Heap\nsmallest first, unlike a [[hash table]]. Buckets of keys. [[trie]] [[ds/Hash Table]] [[Set]]"}
)

func TestSearch(t *testing.T) {
	ix := open(t, filepath.Join(t.TempDir(), "odd name?#%", "i.db"))
	sync(t, ix, hash, heap)

	res := search(t, ix, "hash collision")
	if len(res) == 0 || res[0].Heading != "Collisions" || res[0].Path != hash.Path || res[0].Line != 6 {
		t.Errorf("got %+v", res)
	}
	if res := search(t, ix, "lookup"); len(res) != 2 {
		t.Errorf("tag search got %+v", res)
	}
	if res := search(t, ix, "zebra"); len(res) != 0 {
		t.Errorf("got %+v", res)
	}
}

func TestSearchOddQueries(t *testing.T) {
	ix := open(t, filepath.Join(t.TempDir(), "i.db"))
	sync(t, ix, hash)
	for _, q := range []string{`"`, `fast"`, `AND`, `NOT fast`, `name:fast`, `O(n log n)`, `fast*`, `C++ - ^`} {
		if _, err := ix.Search(q, 5); err != nil && !errors.Is(err, ErrEmptyQuery) {
			t.Errorf("%q: %v", q, err)
		}
	}
	if _, err := ix.Search(" ?! ", 5); !errors.Is(err, ErrEmptyQuery) {
		t.Errorf("got %v", err)
	}
}

func TestSyncOnlyTouchesChanges(t *testing.T) {
	file := filepath.Join(t.TempDir(), "i.db")
	ix := open(t, file)
	if ch := sync(t, ix, hash, heap); ch != (Changes{Added: 2}) {
		t.Errorf("first: %+v", ch)
	}
	ix.Close()

	ix = open(t, file)
	edited := hash
	edited.Hash, edited.Text = "2", "# Hash Table\nzebra"
	if ch := sync(t, ix, edited, heap); ch != (Changes{Updated: 1, Unchanged: 1}) {
		t.Errorf("edit: %+v", ch)
	}
	if len(search(t, ix, "zebra")) != 1 || len(search(t, ix, "collisions")) != 0 {
		t.Error("the old text is still indexed, or the new text isn't")
	}
	if ch := sync(t, ix, heap); ch != (Changes{Removed: 1, Unchanged: 1}) {
		t.Errorf("remove: %+v", ch)
	}
	if res := search(t, ix, "zebra"); len(res) != 0 {
		t.Errorf("removed note still found: %+v", res)
	}
}

func TestOldSchemaIsRebuilt(t *testing.T) {
	file := filepath.Join(t.TempDir(), "i.db")
	ix := open(t, file)
	sync(t, ix, hash)
	if _, err := ix.db.Exec(`PRAGMA user_version = 999`); err != nil {
		t.Fatal(err)
	}
	ix.Close()
	if ch := sync(t, open(t, file), hash); ch != (Changes{Added: 1}) {
		t.Errorf("got %+v", ch)
	}
}

func TestGaps(t *testing.T) {
	ix := open(t, filepath.Join(t.TempDir(), "i.db"))
	sync(t, ix, hash, heap)
	got, err := ix.Gaps()
	if err != nil {
		t.Fatal(err)
	}
	want := []Gap{{"Trie", []string{hash.Path, heap.Path}}, {"Set", []string{heap.Path}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v want %+v", got, want)
	}
}

func TestRead(t *testing.T) {
	ix := open(t, filepath.Join(t.TempDir(), "i.db"))
	other := vault.Note{Path: "misc/Heap.md", Name: "Heap", Hash: "1", Text: "other"}
	sync(t, ix, hash, heap, other)
	for _, ref := range []string{"Hash Table", "hash table", "ds/Hash Table.md", "DS/hash table"} {
		s, err := ix.Read(ref)
		if err != nil || len(s) != 2 || s[1].Trail != "Hash Table > Collisions" || s[1].Line != 6 {
			t.Errorf("%q: %+v, %v", ref, s, err)
		}
	}
	if s, err := ix.Read("misc/Heap"); err != nil || len(s) != 1 || s[0].Body != "other" {
		t.Errorf("by path: %+v, %v", s, err)
	}
	if _, err := ix.Read("Heap"); err == nil || errors.Is(err, ErrNoNote) {
		t.Errorf("two notes share this name, got %v", err)
	}
	if _, err := ix.Read("/etc/hosts"); !errors.Is(err, ErrNoNote) {
		t.Errorf("got %v", err)
	}
	// Excluding a note later removes it, so it can't be read any more.
	sync(t, ix, hash)
	if _, err := ix.Read("ds/Heap.md"); !errors.Is(err, ErrNoNote) {
		t.Errorf("got %v", err)
	}
}

func TestDemote(t *testing.T) {
	ix, err := Open(filepath.Join(t.TempDir(), "i.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer ix.Close()
	text := "# Locks\n## Quiz\nWhat is a deadlock?\n## Fixing it\nAvoid deadlock by taking the locks in one fixed order every time."
	if _, err := ix.Sync([]vault.Note{{Path: "Locks.md", Name: "Locks", Text: text, Hash: "1"}}); err != nil {
		t.Fatal(err)
	}
	first := func() string {
		results, err := ix.Search("deadlock", 5)
		if err != nil || len(results) != 2 {
			t.Fatalf("got %v, %v; want both sections", results, err)
		}
		return results[0].Heading
	}
	if got := first(); got != "Quiz" {
		t.Fatalf("without Demote %q came first, so this test proves nothing", got)
	}
	ix.Demote = []string{"quiz"}
	if got := first(); got != "Fixing it" {
		t.Errorf("with Demote %q came first", got)
	}
}
