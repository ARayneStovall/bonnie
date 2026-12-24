package vault

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func targets(p Parsed) []string {
	var out []string
	for _, l := range p.Links {
		out = append(out, l.Target)
	}
	return out
}

func TestParseSections(t *testing.T) {
	p := Parse("---\ntags: [a, b]\n---\nintro\n# Hash Table\nsummary\n## Collisions ##\ntwo keys\n### Chaining\nlists\n## C#\nlang\n")
	want := []Section{
		{"", "", 4, "intro"},
		{"Hash Table", "Hash Table", 5, "summary"},
		{"Collisions", "Hash Table > Collisions", 7, "two keys"},
		{"Chaining", "Hash Table > Collisions > Chaining", 9, "lists"},
		{"C#", "Hash Table > C#", 11, "lang"},
	}
	if !reflect.DeepEqual(p.Sections, want) {
		t.Errorf("got %+v\nwant %+v", p.Sections, want)
	}
}

func TestParseIgnoresCode(t *testing.T) {
	for name, text := range map[string]string{
		"fence":          "```python\n# no\n[[no]] #no\n```\n# Yes\n[[yes]]",
		"tilde":          "~~~\n# no\n```\n[[no]]\n~~~\n# Yes\n[[yes]]",
		"longer fence":   "````\n```\n# no\n```\n[[no]]\n````\n# Yes\n[[yes]]",
		"list fence":     "- ```\n  # no\n  [[no]]\n  ```\n# Yes\n[[yes]]",
		"inline":         "# Yes\n`new Set([[1, 2], [1, 2]])` `[[no]]` ``a ` [[no]]`` [[yes]]",
		"stray backtick": "# Yes\na ` b [[yes]]",
	} {
		t.Run(name, func(t *testing.T) {
			p := Parse(text)
			var heads []string
			for _, s := range p.Sections {
				if s.Heading != "" {
					heads = append(heads, s.Heading)
				}
			}
			if !reflect.DeepEqual(heads, []string{"Yes"}) || !reflect.DeepEqual(targets(p), []string{"yes"}) || p.Tags != nil {
				t.Errorf("headings %q, links %q, tags %q", heads, targets(p), p.Tags)
			}
		})
	}
}

func TestParseLinks(t *testing.T) {
	p := Parse("[[Heap]] [[Graphs|a graph]] [[Trie#Insert]] [[#Here]] [[go/Go Basics.md]]\n| [[Set\\|sets]] |")
	want := []string{"Heap", "Graphs", "Trie", "go/Go Basics", "Set"}
	if !reflect.DeepEqual(targets(p), want) {
		t.Errorf("got %q want %q", targets(p), want)
	}
	if p.Links[4].Line != 2 {
		t.Errorf("line = %d", p.Links[4].Line)
	}
}

func TestParseTags(t *testing.T) {
	for text, want := range map[string][]string{
		"---\ntags: [a, \"b\"]\n---\n":           {"a", "b"},
		"---\ntags: a, b\n---\n":                 {"a", "b"},
		"---\ntags:\n  - a\n  - b\nid: 1\n---\n": {"a", "b"},
		"text #a and (#b/c) but not x#y or #1":   {"a", "b/c"},
		"---\ntags: [a]\nnever closed":           nil,
	} {
		if got := Parse(text).Tags; !reflect.DeepEqual(got, want) {
			t.Errorf("%q: got %q want %q", text, got, want)
		}
	}
}

func TestParseWindowsLineEndings(t *testing.T) {
	p := Parse("---\r\ntags: [a]\r\n---\r\n# Title\r\nbody\r\n")
	if len(p.Sections) != 1 || p.Sections[0].Heading != "Title" || len(p.Tags) != 1 {
		t.Errorf("got %+v", p)
	}
}

func TestLoadSkips(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	write := func(dir, rel string) {
		t.Helper()
		path := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, rel := range []string{"A.md", "sub/B.md", "image.png", ".obsidian/C.md", "Private/D.md", "Private notes/E.md"} {
		write(root, rel)
	}
	write(outside, "secret.md")
	if err := os.Symlink(filepath.Join(outside, "secret.md"), filepath.Join(root, "link.md")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "linkdir")); err != nil {
		t.Fatal(err)
	}

	notes, err := Load(root, []string{"private/"})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, n := range notes {
		got = append(got, n.Path)
	}
	if s := strings.Join(got, ","); s != "A.md,Private notes/E.md,sub/B.md" {
		t.Errorf("got %s", s)
	}
}

func TestLoadMissingVault(t *testing.T) {
	if _, err := Load(filepath.Join(t.TempDir(), "nope"), nil); err == nil {
		t.Error("want an error")
	}
}
