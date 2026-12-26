package main

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/ARayneStovall/bonnie/internal/edit"
	"github.com/ARayneStovall/bonnie/internal/eval"
	"github.com/ARayneStovall/bonnie/internal/index"
)

func evalSearch(out io.Writer, ix *index.Index, suite eval.Suite) error {
	covered, first, top5 := 0, 0, 0
	fmt.Fprintln(out, "Place of the first section that can answer it:")
	for _, c := range suite.Questions {
		if len(c.Notes) == 0 {
			continue
		}
		rank, err := suite.Rank(ix, c)
		if err != nil {
			return fmt.Errorf("%q: %w", c.Question, err)
		}
		covered++
		place := fmt.Sprint(rank)
		switch {
		case rank == 0:
			place = "-"
		case rank == 1:
			first++
			top5++
		case rank <= 5:
			top5++
		}
		fmt.Fprintf(out, "  %3s  %s\n", place, c.Question)
	}
	fmt.Fprintf(out, "\nSearch: right section first %s, in the top 5 %s\n", share(first, covered), share(top5, covered))
	return nil
}

func evalAnswers(ctx context.Context, out io.Writer, ix *index.Index, suite eval.Suite, pause time.Duration) error {
	model, err := newModel(ctx)
	if err != nil {
		return err
	}
	var covered, cited, missing, admitted, unverified, failed int
	fmt.Fprintln(out, "\nAnswers:")
	err = suite.Answers(ctx, model, ix, pause, func(v eval.Verdict) {
		mark := "ok"
		if !v.Right {
			mark = "WRONG"
		}
		if v.Err != nil {
			failed++
			fmt.Fprintf(out, "  error  %s\n         %v\n", v.Case.Question, v.Err)
			return
		}
		if len(v.Case.Notes) == 0 {
			missing++
			if v.Right {
				admitted++
			}
		} else {
			covered++
			if v.Right {
				cited++
			}
		}
		if v.Answer.Unverified {
			unverified++
		}
		fmt.Fprintf(out, "  %-5s  %s\n", mark, v.Case.Question)
		if !v.Right {
			var paths []string
			for _, s := range v.Answer.Sources {
				paths = append(paths, s.Path)
			}
			fmt.Fprintf(out, "         said not covered: %t, unverified: %t, cited: %s\n",
				v.Answer.NotCovered, v.Answer.Unverified, strings.Join(paths, ", "))
		}
	})
	fmt.Fprintf(out, "\nAnswers: cited a right note %s, said so when the notes don't cover it %s, unverified %d\n",
		share(cited, covered), share(admitted, missing), unverified)
	if left := len(suite.Questions) - covered - missing; left > 0 {
		fmt.Fprintf(out, "Not scored: %d of %d (%d failed)\n", left, len(suite.Questions), failed)
		if err == nil {
			err = fmt.Errorf("%d questions got no answer, so these scores are incomplete", left)
		}
	}
	return err
}

func evalEdits(ctx context.Context, out io.Writer, ix *index.Index, editor edit.Editor, cases []eval.EditCase, pause time.Duration) error {
	model, err := newModel(ctx)
	if err != nil {
		return err
	}
	right, scored := 0, 0
	fmt.Fprintln(out, "Proposed edits (nothing is saved):")
	err = eval.Edits(ctx, model, ix, editor, cases, pause, func(c eval.EditCase, proposals []edit.Proposal, err error) {
		if err != nil {
			fmt.Fprintf(out, "  error  %s\n         %v\n", c.Request, err)
			return
		}
		scored++
		problem := c.Judge(proposals)
		if problem == "" {
			right++
			fmt.Fprintf(out, "  ok     %s\n", c.Request)
			return
		}
		fmt.Fprintf(out, "  WRONG  %s\n         %s\n", c.Request, edit.Visible(problem))
		for _, p := range proposals {
			fmt.Fprintf(out, "%s\n%s", edit.Visible(p.Path), edit.Diff(p.Before, p.After))
		}
	})
	fmt.Fprintf(out, "\nEdits: right %s\n", share(right, scored))
	if scored < len(cases) && err == nil {
		err = fmt.Errorf("%d requests got no answer, so this score is incomplete", len(cases)-scored)
	}
	return err
}

func evalPractice(ctx context.Context, out io.Writer, ix *index.Index, cases []eval.PracticeCase, pause time.Duration) error {
	model, err := newModel(ctx)
	if err != nil {
		return err
	}
	right, scored, asked, unverified := 0, 0, 0, 0
	fmt.Fprintln(out, "Verdicts on first answers:")
	err = eval.Practice(ctx, model, ix, cases, pause, func(r eval.Coached) {
		if r.Err != nil {
			fmt.Fprintf(out, "  error  %s: %s\n         %v\n", r.Case.Question, r.Case.Answer, r.Err)
			return
		}
		scored++
		mark := "WRONG"
		if r.Verdict == r.Case.Verdict {
			right++
			mark = "ok"
		}
		fmt.Fprintf(out, "  %-5s  %s\n         answer: %s\n", mark, r.Case.Question, r.Case.Answer)
		if mark != "ok" {
			fmt.Fprintf(out, "         said %q, want %q\n", r.Verdict, r.Case.Verdict)
		}
		if r.FollowUp != "" {
			asked++
			fmt.Fprintf(out, "         follow-up: %s\n", edit.Visible(r.FollowUp))
		}
		if r.Unverified {
			unverified++
		}
	})
	fmt.Fprintf(out, "\nPractice: right verdict %s, follow-up asked %s, unverified %d\n",
		share(right, scored), share(asked, scored), unverified)
	if scored < len(cases) && err == nil {
		err = fmt.Errorf("%d answers got no feedback, so this score is incomplete", len(cases)-scored)
	}
	return err
}

func share(n, of int) string {
	if of == 0 {
		return "0 of 0"
	}
	return fmt.Sprintf("%d of %d (%.0f%%)", n, of, 100*float64(n)/float64(of))
}
