package chat

import (
	"errors"
	"fmt"
	"strings"

	"github.com/ARayneStovall/vaultChat/internal/index"
)

// Notes is what the tools can see. *index.Index provides it.
type Notes interface {
	Search(query string, limit int) ([]index.Result, error)
	Read(ref string) ([]index.Section, error)
	Find(ref string) (string, error)
	Notes() ([]index.NoteInfo, error)
}

// maxReadBytes limits one read_note result. The rest is listed by heading, so
// the model knows what it hasn't seen and can ask for it.
const maxReadBytes = 24_000

const searchResults = 8

func object(required []string, props map[string]any) map[string]any {
	return map[string]any{"type": "object", "properties": props, "required": required}
}

func str(description string) map[string]any {
	return map[string]any{"type": "string", "description": description}
}

// These tools only read. See edits.go for the ones that propose changes.
var tools = []Tool{
	{
		Name:        "search_notes",
		Description: "Find note sections by keyword. Returns short snippets, which are for choosing what to read and can't be cited.",
		Params:      object([]string{"query"}, map[string]any{"query": str("Keywords, e.g. \"hash collision chaining\"")}),
	},
	{
		Name:        "read_note",
		Description: "Read a note. Each section comes with an ID like S3, which is how you cite it.",
		Params: object([]string{"note"}, map[string]any{
			"note":    str("The note's path or name, from search_notes or list_notes"),
			"section": str("Optional: read only this heading and the headings under it"),
		}),
	},
	{
		Name:        "list_notes",
		Description: "List the notes, all of them or one folder's.",
		Params:      object(nil, map[string]any{"folder": str("Optional folder, e.g. \"algorithms\"")}),
	},
}

// run does one tool call. Problems go back to the model as text so it can try
// something else.
func (c *Conversation) run(call Call) Result {
	out, err := c.runTool(call)
	if err != nil {
		return Result{Call: call, Output: err.Error(), Failed: true}
	}
	return Result{Call: call, Output: out}
}

// describe says what a tool call does, for the person waiting.
func describe(call Call) string {
	arg := func(name string) string {
		s, _ := call.Args[name].(string)
		return strings.TrimSpace(s)
	}
	switch call.Name {
	case "search_notes":
		return "Searching for " + arg("query")
	case "read_note", "read_source":
		return "Reading " + arg("note")
	case "list_notes":
		return "Listing notes"
	case "propose_edit":
		return "Preparing a change to " + arg("note")
	case "propose_note":
		return "Preparing a new note, " + arg("path")
	}
	return "Working"
}

func (c *Conversation) runTool(call Call) (string, error) {
	arg := func(name string) string {
		s, _ := call.Args[name].(string)
		return strings.TrimSpace(s)
	}
	switch call.Name {
	case "search_notes":
		return c.search(arg("query"))
	case "read_note":
		return c.read(arg("note"), arg("section"))
	case "list_notes":
		return c.list(arg("folder"))
	case "read_source", "propose_edit", "propose_note":
		// Note text is passed on untrimmed, because spaces matter in it.
		return c.runEdit(call.Name, arg, func(name string) string {
			s, _ := call.Args[name].(string)
			return s
		})
	}
	return "", fmt.Errorf("there is no tool called %q", call.Name)
}

func (c *Conversation) search(query string) (string, error) {
	results, err := c.notes.Search(query, searchResults)
	if errors.Is(err, index.ErrEmptyQuery) {
		return "", errors.New("query needs at least one word")
	}
	if err != nil {
		return "", err
	}
	if len(results) == 0 {
		return "No matches. Try other words.", nil
	}
	var b strings.Builder
	for _, r := range results {
		fmt.Fprintf(&b, "- %s, section %q: %s\n", r.Path, r.Heading, r.Snippet)
	}
	return b.String(), nil
}

func (c *Conversation) read(ref, heading string) (string, error) {
	if ref == "" {
		return "", errors.New("say which note to read")
	}
	all, err := c.notes.Read(ref)
	if err != nil {
		return "", err
	}
	sections := all
	if heading != "" {
		if sections = under(all, heading); len(sections) == 0 {
			return "", fmt.Errorf("no section %q. The sections are: %s", heading, headings(all))
		}
	}
	if len(sections) == 0 {
		return "This note is empty.", nil
	}

	var b strings.Builder
	fmt.Fprintf(&b, "Note: %s\n", sections[0].Path)
	for i, s := range sections {
		if i > 0 && b.Len()+len(s.Body) > maxReadBytes {
			fmt.Fprintf(&b, "\nNot shown, to keep this short. Read these by section if you need them: %s\n", headings(sections[i:]))
			break
		}
		fmt.Fprintf(&b, "\n[%s] %s\n%s\n", c.cite(s), s.Trail, s.Body)
	}
	return b.String(), nil
}

// under returns the sections named heading, and those nested below them.
func under(sections []index.Section, heading string) []index.Section {
	var out []index.Section
	trail := ""
	for _, s := range sections {
		if strings.EqualFold(s.Heading, heading) || strings.EqualFold(s.Trail, heading) {
			trail = s.Trail
		} else if trail == "" || !strings.HasPrefix(s.Trail, trail+" > ") {
			trail = ""
			continue
		}
		out = append(out, s)
	}
	return out
}

func headings(sections []index.Section) string {
	var out []string
	for _, s := range sections {
		if s.Heading != "" {
			out = append(out, fmt.Sprintf("%q", s.Heading))
		}
	}
	return strings.Join(out, ", ")
}

func (c *Conversation) list(folder string) (string, error) {
	notes, err := c.notes.Notes()
	if err != nil {
		return "", err
	}
	folder = strings.ToLower(strings.Trim(folder, "/."))
	var b strings.Builder
	for _, n := range notes {
		if folder == "" || strings.HasPrefix(strings.ToLower(n.Path), folder+"/") {
			b.WriteString(n.Path + "\n")
		}
	}
	if b.Len() == 0 {
		return "", fmt.Errorf("no notes in %q", folder)
	}
	return b.String(), nil
}
