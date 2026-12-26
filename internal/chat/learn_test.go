package chat

import (
	"context"
	"strings"
	"testing"
)

func learn(t *testing.T, replies ...any) (Answer, *fake) {
	t.Helper()
	f := &fake{replies: replies}
	c := New(f, notes(t))
	c.Learning = true
	a, err := c.Ask(context.Background(), "q")
	if err != nil {
		t.Fatal(err)
	}
	return a, f
}

func TestAskingFirstNeedsNoCitations(t *testing.T) {
	a, f := learn(t, readHash(), say("QUESTION: What do you think happens when two keys collide?"))
	if a.Question != "What do you think happens when two keys collide?" || a.Text != "" || a.Unverified || len(f.got) != 2 {
		t.Errorf("got %+v after %d requests", a, len(f.got))
	}
	if !strings.Contains(f.got[0].System, "Help me learn") {
		t.Error("the learning rules weren't sent")
	}
	if !strings.HasSuffix(f.got[0].Messages[0].Text, learnReminder) {
		t.Error("no reminder with the question")
	}
}

func TestAskingWithoutLookingIsSentBack(t *testing.T) {
	a, f := learn(t, say("QUESTION: What is it?"), readHash(), say("QUESTION: What is it for?"))
	if a.Question != "What is it for?" || a.Unverified || len(f.got) != 3 {
		t.Errorf("got %+v after %d requests", a, len(f.got))
	}
}

func TestExampleAndQuestionAreSetApart(t *testing.T) {
	a, _ := learn(t, readHash(), say("Keys share a list [S3].\n\n**OUTSIDE:** Like coats on one hook [S3].\n\nQUESTION: What if every key collides [S3]?"))
	if a.Text != "Keys share a list [1]." || a.Outside != "Like coats on one hook." || a.Question != "What if every key collides?" || a.Unverified {
		t.Errorf("got %+v", a)
	}
}

func TestExampleAloneIsNotAnAnswer(t *testing.T) {
	bad := say("OUTSIDE: Like coats on one hook.\nQUESTION: See?")
	a, f := learn(t, readHash(), bad, bad)
	if !a.Unverified || len(f.got) != 3 {
		t.Errorf("got %+v after %d requests", a, len(f.got))
	}
}

// An explanation can't skip its citations by calling itself a question.
func TestOnlyAShortQuestionGoesUncited(t *testing.T) {
	for _, text := range []string{
		"QUESTION: Keys share a list.",
		"QUESTION: Keys share a list.\nSee?",
		"QUESTION: " + strings.Repeat("keys share a list and ", 20) + "see?",
		"Keys share a list.\nQUESTION: See?",
	} {
		a, _ := learn(t, readHash(), say(text), say(text))
		if !a.Unverified {
			t.Errorf("accepted %q: %+v", text, a)
		}
	}
}

func TestNormalModeDoesNotTreatQuestionsApart(t *testing.T) {
	bare := say("QUESTION: What is it?")
	a, f := ask(t, readHash(), bare, bare)
	if a.Question != "" || !a.Unverified {
		t.Errorf("got %+v", a)
	}
	if strings.Contains(f.got[0].System, "Help me learn") {
		t.Error("the learning rules were sent with the switch off")
	}
}
