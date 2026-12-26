package chat

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

// The markers that set parts of a reply apart from what the notes say.
const (
	outsideMark  = "OUTSIDE"
	questionMark = "QUESTION"
)

// learnRules replace brevity with teaching. They are added to the system prompt.
const learnRules = `

The user has turned on "Help me learn". Your job now is to get them to understand, so that they do the thinking.

The most important rule: when they ask about an idea you haven't discussed with them yet, don't explain it. Read the notes, then reply with one line and nothing else: a ` + questionMark + `: asking what they already think or expect. "Why does X happen?" gets something like "` + questionMark + `: What do you think changes inside X when that happens?" The only exception is when they say to just tell them, or ask for a change to a note.

After that:
- When they try, say what was right and what was wrong or missing, with citations. Be honest: an answer that is vague or misses the reason isn't right yet, so don't praise it as if it were. If they are close, give a hint and let them finish it. If they are stuck, explain.
- When you explain, give the reason why, not only the fact.
- End with one question that makes them use the idea on a case the note doesn't spell out.
- If they say "just tell me", answer straight away and ask nothing.
- Don't ask more than one question at a time, and don't keep quizzing once they have it or want to move on.

Lay the reply out like this, leaving out any part you don't need:
1. What the notes say, cited as usual.
2. A line starting ` + outsideMark + `: followed by an analogy or a worked example of your own, when it would make the idea click. This is the one place you may use your own knowledge. Don't cite anything in it, keep it short, and only give one alongside a cited explanation.
3. A last line starting ` + questionMark + `: with your one question, on that line alone, ending in a question mark. Put no facts or answers in it.

A reply that is only a question needs no citations. Anything you state about the subject outside the ` + outsideMark + ` part still does.`

// learnReminder goes with each message. The rules alone lose to the habit of
// answering a question as soon as it is asked.
const learnReminder = `(Help me learn is on. Is this a question about an idea we haven't discussed yet, without "just tell me"? Then read the notes and reply with only the ` + questionMark + `: line, explaining nothing. If instead they only offer to explain something, reply ` + goAhead + ` alone.)`

// maxQuestion keeps an explanation from being passed off as a question, which
// needs no citations.
const maxQuestion = 300

var markRE = regexp.MustCompile(`(?m)^[ \t*_#]*(` + outsideMark + `|` + questionMark + `)[ \t*_]*:[ \t*_]*`)

// split takes a reply apart at its markers. body is what must be cited. A
// question is only set apart while learning, and only if it is one short line
// that asks something; otherwise it stays in body.
func split(text string, learning bool) (body, outside, question string) {
	marks := markRE.FindAllStringSubmatchIndex(text, -1)
	if len(marks) == 0 {
		return text, "", ""
	}
	body = text[:marks[0][0]]
	for i, m := range marks {
		end := len(text)
		if i+1 < len(marks) {
			end = marks[i+1][0]
		}
		part := strings.TrimSpace(text[m[1]:end])
		switch {
		case text[m[2]:m[3]] == outsideMark:
			outside = strings.TrimSpace(outside + "\n\n" + part)
		case learning && question == "" && asks(part):
			question = strings.TrimRight(part, "*_ ")
		default:
			body += "\n" + text[m[0]:end]
		}
	}
	return strings.TrimSpace(body), outside, question
}

func asks(line string) bool {
	line = strings.TrimRight(line, `*_ "'”)`)
	return strings.HasSuffix(line, "?") && !strings.Contains(line, "\n") && utf8.RuneCountInString(line) <= maxQuestion
}
