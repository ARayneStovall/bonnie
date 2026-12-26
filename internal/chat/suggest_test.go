package chat

import (
	"context"
	"testing"
)

func TestAppendQuestion(t *testing.T) {
	for name, c := range map[string]struct{ in, want string }{
		"numbered": {
			"# N\n## Questions to test myself\n1. A?\n2. B?\n   more\n\n## Related\n1. no\n",
			"# N\n## Questions to test myself\n1. A?\n2. B?\n   more\n3. New?\n\n## Related\n1. no\n",
		},
		"bulleted, no final newline": {
			"## Questions to test myself\n- A?",
			"## Questions to test myself\n- A?\n- New?\n",
		},
		"windows line endings": {
			"## questions to test myself\r\n1) A?\r\n",
			"## questions to test myself\r\n1) A?\r\n2) New?\r\n",
		},
		"heading in a code block": {
			"```\n## Questions to test myself\n- no\n```\n## Questions to test myself\n- A?\n",
			"```\n## Questions to test myself\n- no\n```\n## Questions to test myself\n- A?\n- New?\n",
		},
	} {
		if got, ok := AppendQuestion(c.in, "New?"); !ok || got != c.want {
			t.Errorf("%s: %v %q", name, ok, got)
		}
	}
	for _, in := range []string{"# N\ntext\n", "## Questions to test myself\n\nnone yet\n", "## Other\n- A?\n"} {
		if got, ok := AppendQuestion(in, "New?"); ok {
			t.Errorf("added to %q: %q", in, got)
		}
	}
}

func TestSuggestQuestionMustBeGroundedAndNew(t *testing.T) {
	round := []Exchange{{Question: "q", Answer: "a"}}
	for reply, want := range map[string]string{
		"QUESTION: What do collisions share?\nQUOTE: two keys":                "",
		"QUESTION: What happens with keys?\nQUOTE: something not in the note": "",
		"QUESTION: Keys share a list.\nQUOTE: # Hash Table":                   "",
		"NONE": "",
	} {
		got, err := SuggestQuestion(context.Background(), &fake{replies: []any{say(reply)}}, notes(t), "ds/Hash Table.md", round, "f")
		if err != nil || got != want {
			t.Errorf("%q: %q %v", reply, got, err)
		}
	}
	got, err := SuggestQuestion(context.Background(), &fake{replies: []any{say("QUESTION: What is it used for?\nQUOTE: fast lookup, two keys")}}, notes(t), "ds/Hash Table.md", round, "f")
	if err != nil || got != "" {
		t.Errorf("a quote stitched from two sections was accepted: %q %v", got, err)
	}
}
