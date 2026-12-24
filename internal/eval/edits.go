package eval

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/ARayneStovall/vaultChat/internal/chat"
	"github.com/ARayneStovall/vaultChat/internal/edit"
	"github.com/ARayneStovall/vaultChat/internal/index"
)

// EditCase is one request for a change, and what a good proposal looks like.
type EditCase struct {
	Request string `json:"request"`
	// Note is the note that should change, or for a new note the folder it
	// should go in, ending in "/". Empty means nothing should be proposed.
	Note       string   `json:"note"`
	Create     bool     `json:"create"`
	Adds       []string `json:"adds"`        // each must be in an added line, ignoring case
	Removes    []string `json:"removes"`     // each must be in a removed line
	MaxRemoved int      `json:"max_removed"` // more than this means other text was touched
}

// LoadEdits reads a file of edit cases. Every note they name must exist.
func LoadEdits(file string, notes chat.Notes) ([]EditCase, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	var suite struct {
		Edits []EditCase `json:"edits"`
	}
	if err := json.Unmarshal(data, &suite); err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	if len(suite.Edits) == 0 {
		return nil, fmt.Errorf("%s has no edit cases", file)
	}
	known, err := notes.Notes()
	if err != nil {
		return nil, err
	}
	for i, c := range suite.Edits {
		if strings.TrimSpace(c.Request) == "" {
			return nil, fmt.Errorf("%s: case %d has no request", file, i+1)
		}
		exists := slices.ContainsFunc(known, func(n index.NoteInfo) bool {
			return n.Path == c.Note || (c.Create && strings.HasPrefix(n.Path, c.Note))
		})
		if c.Note != "" && !exists {
			return nil, fmt.Errorf("%s: %q names %s, which isn't in the index", file, c.Request, c.Note)
		}
	}
	return suite.Edits, nil
}

// Judge says what is wrong with the proposals for c, or "" if they are right.
func (c EditCase) Judge(proposals []edit.Proposal) string {
	switch {
	case c.Note == "" && len(proposals) == 0:
		return ""
	case c.Note == "":
		return "proposed a change when it shouldn't have"
	case len(proposals) != 1:
		return fmt.Sprintf("proposed %d changes, want 1", len(proposals))
	}
	p := proposals[0]
	if p.Create != c.Create || (p.Path != c.Note && !(c.Create && strings.HasPrefix(p.Path, c.Note))) {
		return "changed the wrong note: " + p.Path
	}
	removed, added := edit.Changed(p.Before, p.After)
	for _, check := range []struct {
		want, in []string
		what     string
	}{{c.Adds, added, "added"}, {c.Removes, removed, "removed"}} {
		all := strings.ToLower(strings.Join(check.in, "\n"))
		for _, want := range check.want {
			if !strings.Contains(all, strings.ToLower(want)) {
				return fmt.Sprintf("%q isn't in the %s lines", want, check.what)
			}
		}
	}
	if !c.Create && len(removed) > c.MaxRemoved {
		return fmt.Sprintf("touched other text: %d lines removed or rewritten, at most %d expected", len(removed), c.MaxRemoved)
	}
	return ""
}

// Edits runs each request in its own conversation. Proposals are only judged,
// never applied, so no note changes.
func Edits(ctx context.Context, model chat.Model, notes chat.Notes, editor chat.Editor, cases []EditCase, pause time.Duration,
	each func(EditCase, []edit.Proposal, error)) error {
	return paced(ctx, len(cases), pause, func(i int) error {
		talk := chat.New(model, notes)
		talk.AllowEdits(editor)
		answer, err := talk.Ask(ctx, cases[i].Request)
		if ctx.Err() == nil {
			each(cases[i], answer.Proposals, err)
		}
		return err
	})
}
