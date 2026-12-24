// Package eval scores search and answers against questions whose right notes
// are already known.
package eval

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/ARayneStovall/vaultChat/internal/chat"
	"github.com/ARayneStovall/vaultChat/internal/index"
)

// Case is one question. Any of Notes can answer it. With no Notes, the vault
// doesn't cover it and the right answer is to say so.
type Case struct {
	Question string   `json:"question"`
	Notes    []string `json:"notes"`
}

// Suite is a file of questions.
type Suite struct {
	// IgnoreSections are headings that never hold an answer, such as a list of
	// self-test questions. Finding or citing one doesn't count.
	IgnoreSections []string `json:"ignore_sections"`
	Questions      []Case   `json:"questions"`
}

// right reports whether a section can answer c.
func (s Suite) right(c Case, path, heading string) bool {
	return slices.Contains(c.Notes, path) && !slices.Contains(s.IgnoreSections, heading)
}

// Load reads the questions in file. Every note they name must be in the
// index, so a typo or a renamed note can't pass for a bad score.
func Load(file string, notes chat.Notes) (Suite, error) {
	var none, suite Suite
	data, err := os.ReadFile(file)
	if err != nil {
		return none, err
	}
	if err := json.Unmarshal(data, &suite); err != nil {
		return none, fmt.Errorf("%s: %w", file, err)
	}
	if len(suite.Questions) == 0 {
		return none, fmt.Errorf("%s has no questions", file)
	}
	known, err := notes.Notes()
	if err != nil {
		return none, err
	}
	for i, c := range suite.Questions {
		if strings.TrimSpace(c.Question) == "" {
			return none, fmt.Errorf("%s: question %d is empty", file, i+1)
		}
		if c.Notes == nil {
			return none, fmt.Errorf("%s: %q needs a notes list; use [] if the vault doesn't cover it", file, c.Question)
		}
		for _, want := range c.Notes {
			if !slices.ContainsFunc(known, func(n index.NoteInfo) bool { return n.Path == want }) {
				return none, fmt.Errorf("%s: %q names %s, which isn't in the index", file, c.Question, want)
			}
		}
	}
	return suite, nil
}

// searchDepth is how far down the results to look for the right note.
const searchDepth = 50

// Rank searches for the question as typed and returns the place of the first
// section that can answer it, counting from 1, or 0 if it isn't in the first 50.
func (s Suite) Rank(notes chat.Notes, c Case) (int, error) {
	results, err := notes.Search(c.Question, searchDepth)
	if err != nil {
		return 0, err
	}
	for i, r := range results {
		if s.right(c, r.Path, r.Heading) {
			return i + 1, nil
		}
	}
	return 0, nil
}

// Verdict is how one answer did.
type Verdict struct {
	Case   Case
	Answer chat.Answer
	Right  bool  // it cited a right note, or said the vault doesn't cover it
	Err    error // the question never got an answer, so it isn't scored
}

func (s Suite) judge(c Case, a chat.Answer) bool {
	if a.Unverified {
		return false
	}
	if len(c.Notes) == 0 {
		return a.NotCovered
	}
	return !a.NotCovered && slices.ContainsFunc(a.Sources, func(src chat.Source) bool {
		return s.right(c, src.Path, src.Heading)
	})
}

// maxFailures in a row means something is down or the quota is used up.
const maxFailures = 3

// Answers asks every question in its own conversation and passes each verdict
// to each as it comes in.
func (s Suite) Answers(ctx context.Context, model chat.Model, notes chat.Notes, pause time.Duration, each func(Verdict)) error {
	return paced(ctx, len(s.Questions), pause, func(i int) error {
		c := s.Questions[i]
		answer, err := chat.New(model, notes).Ask(ctx, c.Question)
		if ctx.Err() == nil {
			each(Verdict{Case: c, Answer: answer, Right: err == nil && s.judge(c, answer), Err: err})
		}
		return err
	})
}

// paced calls one for each case, pausing between them for rate limits.
func paced(ctx context.Context, n int, pause time.Duration, one func(int) error) error {
	failures := 0
	for i := range n {
		if i > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(pause):
			}
		}
		err := one(i)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err == nil {
			failures = 0
		} else if failures++; failures == maxFailures {
			return errors.New("stopped: several questions in a row failed")
		}
	}
	return nil
}
