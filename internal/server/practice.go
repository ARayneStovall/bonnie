package server

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ARayneStovall/bonnie/internal/chat"
	"github.com/ARayneStovall/bonnie/internal/edit"
	"github.com/ARayneStovall/bonnie/internal/index"
)

// drill is one sitting of interview practice.
type drill struct {
	current *chat.Question
	round   []chat.Exchange // the current question's exchanges so far
	follow  string          // the follow-up waiting for an answer
	asked   map[chat.Question]bool
	done    []practised
}

type practised struct {
	question chat.Question
	round    []chat.Exchange
	feedback chat.Answer
}

// inTopic reports whether a note is in a topic: "" is every note, "folder/" is
// one folder, and anything else is one note's path.
func inTopic(path, topic string) bool {
	if topic == "" || path == topic {
		return true
	}
	return strings.HasSuffix(topic, "/") && strings.HasPrefix(path, topic)
}

// topics lists what can be practised, with how many questions each has.
func (s *Server) topics(w http.ResponseWriter, _ *http.Request) {
	questions, err := chat.Questions(s.index)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	counts := map[string]int{}
	for _, q := range questions {
		counts[""]++
		counts[q.Path]++
		for i, r := range q.Path {
			if r == '/' {
				counts[q.Path[:i+1]]++
			}
		}
	}
	type topic struct {
		ID    string `json:"id"`
		Count int    `json:"count"`
	}
	out := []topic{}
	for id, n := range counts {
		out = append(out, topic{id, n})
	}
	// Everything first, then folders, then single notes.
	rank := func(id string) int {
		switch {
		case id == "":
			return 0
		case strings.HasSuffix(id, "/"):
			return 1
		}
		return 2
	}
	slices.SortFunc(out, func(a, b topic) int {
		if d := rank(a.ID) - rank(b.ID); d != 0 {
			return d
		}
		return strings.Compare(a.ID, b.ID)
	})
	reply(w, out)
}

// nextQuestion picks a question from the topic that hasn't been asked yet.
func (s *Server) nextQuestion(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Topic string `json:"topic"`
	}
	if !body(w, r, &in) {
		return
	}
	if !s.practiceMu.TryLock() {
		fail(w, http.StatusConflict, errors.New("still working on the last answer"))
		return
	}
	defer s.practiceMu.Unlock()

	all, err := chat.Questions(s.index)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	var matching, fresh []chat.Question
	for _, q := range all {
		if inTopic(q.Path, in.Topic) {
			matching = append(matching, q)
			if !s.drill.asked[q] {
				fresh = append(fresh, q)
			}
		}
	}
	if len(matching) == 0 {
		fail(w, http.StatusNotFound, fmt.Errorf("no %q questions there", "Questions to test myself"))
		return
	}
	if len(fresh) == 0 { // every one has been asked, so start over
		for _, q := range matching {
			delete(s.drill.asked, q)
		}
		fresh = matching
	}
	q := fresh[rand.IntN(len(fresh))]
	if s.drill.asked == nil {
		s.drill.asked = map[chat.Question]bool{}
	}
	s.drill.asked[q] = true
	s.drill.current, s.drill.round, s.drill.follow = &q, nil, ""

	page, err := markdown(q.Text, s.resolve, 0, 0)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	reply(w, map[string]any{"html": page, "note": q.Name})
}

// practiceAnswer takes an answer. The first usually gets a follow-up question,
// and the answer to that gets feedback. If the model fails, nothing moves on, so the
// same answer can be sent again.
func (s *Server) practiceAnswer(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Text string `json:"text"`
	}
	if !body(w, r, &in) {
		return
	}
	text := strings.TrimSpace(in.Text)
	if text == "" {
		fail(w, http.StatusBadRequest, errors.New("say or type an answer first"))
		return
	}
	if !s.practiceMu.TryLock() {
		fail(w, http.StatusConflict, errors.New("still working on the last answer"))
		return
	}
	defer s.practiceMu.Unlock()
	d := &s.drill
	if d.current == nil {
		fail(w, http.StatusConflict, errors.New("get a question first"))
		return
	}

	round := []chat.Exchange{{Question: d.current.Text, Answer: text}}
	if len(d.round) == 0 {
		follow, err := chat.FollowUp(r.Context(), s.model, s.index, *d.current, text)
		if err != nil {
			fail(w, http.StatusBadGateway, err)
			return
		}
		if follow != "" { // with nothing to follow up, go straight to feedback
			page, err := markdown(follow, s.resolve, 0, 0)
			if err != nil {
				fail(w, http.StatusInternalServerError, err)
				return
			}
			d.round, d.follow = round, follow
			reply(w, map[string]any{"followUp": page})
			return
		}
	} else {
		round = append(slices.Clip(d.round), chat.Exchange{Question: d.follow, Answer: text})
	}

	feedback, _, err := chat.Feedback(r.Context(), s.model, s.index, d.current.Path, round)
	if err != nil {
		fail(w, http.StatusBadGateway, err)
		return
	}
	out, err := s.answerView(feedback)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	d.done = append(d.done, practised{*d.current, round, feedback})
	d.current, d.round, d.follow = nil, nil, ""
	reply(w, map[string]any{"feedback": out})
}

// savePractice proposes a note of this sitting. Like any change, nothing is
// written until it is approved.
func (s *Server) savePractice(w http.ResponseWriter, r *http.Request) {
	var in struct{}
	if !body(w, r, &in) {
		return
	}
	if !s.practiceMu.TryLock() {
		fail(w, http.StatusConflict, errors.New("still working on the last answer"))
		return
	}
	defer s.practiceMu.Unlock()
	if len(s.drill.done) == 0 {
		fail(w, http.StatusConflict, errors.New("finish a question first"))
		return
	}
	notes, err := s.index.Notes()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	name := "Practice " + time.Now().Format("2006-01-02 150405") + ".md"
	if slices.ContainsFunc(notes, func(n index.NoteInfo) bool { return strings.HasPrefix(n.Path, "inbox/") }) {
		name = "inbox/" + name
	}
	p, err := s.editor.New(name, summary(s.drill.done), "Save this practice")
	if err != nil {
		fail(w, http.StatusConflict, err)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.next++
	id := strconv.Itoa(s.next)
	s.pending[id] = p
	s.order = append(s.order, id)
	reply(w, view(id, p))
}

// quote keeps what was said or written from being read as headings.
func quote(text string) string {
	return "> " + strings.ReplaceAll(edit.Visible(text), "\n", "\n> ")
}

func summary(done []practised) string {
	var b strings.Builder
	b.WriteString("---\ntags: [practice]\n---\n# Interview practice\n")
	for i, p := range done {
		fmt.Fprintf(&b, "\n## Question %d, from [[%s]]\n", i+1, strings.TrimSuffix(p.question.Path, ".md"))
		for _, e := range p.round {
			fmt.Fprintf(&b, "\n**Asked:** %s\n\n**I answered:**\n\n%s\n", e.Question, quote(e.Answer))
		}
		fmt.Fprintf(&b, "\n### Feedback\n\n%s\n", p.feedback.Text)
		if p.feedback.Unverified {
			b.WriteString("\n*This feedback isn't properly backed by the notes.*\n")
		}
		for n, src := range p.feedback.Sources {
			link := strings.TrimSuffix(src.Path, ".md")
			if src.Heading != "" {
				link += "#" + src.Heading
			}
			fmt.Fprintf(&b, "\n%d. [[%s]]", n+1, link)
		}
		if len(p.feedback.Sources) > 0 {
			b.WriteString("\n")
		}
	}
	return b.String()
}
