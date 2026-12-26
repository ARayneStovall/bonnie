package eval

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/ARayneStovall/bonnie/internal/chat"
)

// PracticeCase is one first answer to a note's practice question, and the
// verdict it deserves.
type PracticeCase struct {
	Note     string `json:"note"`
	Question string `json:"question"`
	Answer   string `json:"answer"`
	Verdict  string `json:"verdict"` // right, partial or missed
}

// weakAnswer is given to every follow-up. A first answer's verdict mustn't
// drop because of it.
const weakAnswer = "I'm not sure."

// LoadPractice reads a file of practice cases. Every question must be in the
// note it names.
func LoadPractice(file string, notes chat.Notes) ([]PracticeCase, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	var suite struct {
		Practice []PracticeCase `json:"practice"`
	}
	if err := json.Unmarshal(data, &suite); err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	if len(suite.Practice) == 0 {
		return nil, fmt.Errorf("%s has no practice cases", file)
	}
	questions, err := chat.Questions(notes)
	if err != nil {
		return nil, err
	}
	for i, c := range suite.Practice {
		if strings.TrimSpace(c.Answer) == "" {
			return nil, fmt.Errorf("%s: case %d has no answer", file, i+1)
		}
		if !slices.Contains([]string{chat.Right, chat.Partial, chat.Missed}, c.Verdict) {
			return nil, fmt.Errorf("%s: case %d: the verdict must be right, partial or missed", file, i+1)
		}
		if !slices.ContainsFunc(questions, func(q chat.Question) bool { return q.Path == c.Note && q.Text == c.Question }) {
			return nil, fmt.Errorf("%s: %s has no question %q", file, c.Note, c.Question)
		}
	}
	return suite.Practice, nil
}

// Coached is how one practice case went.
type Coached struct {
	Case       PracticeCase
	FollowUp   string // "" if none was asked
	Verdict    string
	Unverified bool
	Err        error // there was no feedback, so it isn't scored
}

// Practice runs each case as a round of practice.
func Practice(ctx context.Context, model chat.Model, notes chat.Notes, cases []PracticeCase, pause time.Duration, each func(Coached)) error {
	return paced(ctx, len(cases), pause, func(i int) error {
		c := cases[i]
		result := Coached{Case: c}
		round := []chat.Exchange{{Question: c.Question, Answer: c.Answer}}
		result.FollowUp, result.Err = chat.FollowUp(ctx, model, notes, chat.Question{Path: c.Note, Text: c.Question}, c.Answer)
		if result.Err == nil {
			if result.FollowUp != "" {
				round = append(round, chat.Exchange{Question: result.FollowUp, Answer: weakAnswer})
			}
			var feedback chat.Answer
			feedback, result.Verdict, result.Err = chat.Feedback(ctx, model, notes, c.Note, round)
			result.Unverified = feedback.Unverified
		}
		if ctx.Err() == nil {
			each(result)
		}
		return result.Err
	})
}
