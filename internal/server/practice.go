package server

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/ARayneStovall/bonnie/internal/chat"
	"github.com/ARayneStovall/bonnie/internal/edit"
	"github.com/ARayneStovall/bonnie/internal/index"
	"github.com/ARayneStovall/bonnie/internal/review"
	"github.com/ARayneStovall/bonnie/internal/vault"
)

// drill is one sitting of interview practice.
type drill struct {
	current  *chat.Question
	round    []chat.Exchange // the current question's exchanges so far
	follow   string          // the follow-up waiting for an answer
	asked    map[chat.Question]bool
	done     []practised
	missed   *practised     // the last round, while a question can be added for it
	hints    []string       // given for the question now waiting
	hinted   bool           // the first question had a hint
	last     *chat.Question // the question just answered badly, to try again
	retrying bool           // the question now waiting is that second try
}

// maxHints is how many hints one question gets.
const maxHints = 2

// unknown is recorded as the answer when the person says they don't know.
const unknown = "I don't know."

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
	results, err := review.Load(s.reviews)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	counts, due := map[string]int{}, map[string]int{}
	for _, q := range questions {
		in := []string{"", q.Path}
		for i, r := range q.Path {
			if r == '/' {
				in = append(in, q.Path[:i+1])
			}
		}
		item, ok := results.Find(q.Path, q.Text)
		for _, id := range in {
			counts[id]++
			if ok && item.IsDue(s.now()) {
				due[id]++
			}
		}
	}
	type topic struct {
		ID    string `json:"id"`
		Count int    `json:"count"`
		Due   int    `json:"due"`
	}
	out := []topic{}
	for id, n := range counts {
		out = append(out, topic{id, n, due[id]})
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

// nextQuestion picks a question from the topic. One that is due to be asked
// again comes first. Otherwise it is one not asked yet this sitting, leaving
// out those waiting for a later day unless there is nothing else.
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
	results, err := review.Load(s.reviews)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	// ready leaves out the ones waiting for a later day.
	var matching, ready []chat.Question
	for _, q := range all {
		if !inTopic(q.Path, in.Topic) {
			continue
		}
		matching = append(matching, q)
		if item, ok := results.Find(q.Path, q.Text); !ok || item.IsDue(s.now()) {
			ready = append(ready, q)
		}
	}
	if len(matching) == 0 {
		fail(w, http.StatusNotFound, fmt.Errorf("no %q questions there", "Questions to test myself"))
		return
	}
	if len(ready) == 0 {
		ready = matching
	}
	var fresh []chat.Question
	for _, q := range ready {
		if !s.drill.asked[q] {
			fresh = append(fresh, q)
		}
	}
	if len(fresh) == 0 { // every one has been asked, so start over
		for _, q := range ready {
			delete(s.drill.asked, q)
		}
		fresh = ready
	}
	q := fresh[rand.IntN(len(fresh))]
	var again *review.Item // the longest overdue comes before anything else
	for _, c := range fresh {
		if item, ok := results.Find(c.Path, c.Text); ok && item.IsDue(s.now()) && (again == nil || item.Due < again.Due) {
			again, q = &item, c
		}
	}
	if s.drill.asked == nil {
		s.drill.asked = map[chat.Question]bool{}
	}
	s.drill.asked[q] = true
	s.drill.current, s.drill.round, s.drill.follow = &q, nil, ""
	s.drill.missed = nil
	s.drill.hints, s.drill.hinted = nil, false
	s.drill.last, s.drill.retrying = nil, false

	page, err := markdown(q.Text, s.resolve, 0, 0)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	out := map[string]any{"html": page, "note": q.Name}
	if again != nil {
		out["again"] = map[string]string{"verdict": again.Verdict, "day": again.Missed}
	}
	reply(w, out)
}

// hint nudges toward the answer of the question now waiting.
func (s *Server) hint(w http.ResponseWriter, r *http.Request) {
	var in struct{}
	if !body(w, r, &in) {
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
	if len(d.hints) >= maxHints {
		reply(w, map[string]any{"none": true})
		return
	}
	question := d.current.Text
	if len(d.round) > 0 {
		question = d.follow
	}
	hint, err := chat.Hint(r.Context(), s.model, s.index, d.current.Path, question, d.hints)
	if err != nil {
		fail(w, http.StatusBadGateway, err)
		return
	}
	if hint == "" {
		reply(w, map[string]any{"none": true})
		return
	}
	page, err := markdown(hint, s.resolve, 0, 0)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	d.hints = append(d.hints, hint)
	if len(d.round) == 0 {
		d.hinted = true
	}
	reply(w, map[string]any{"hint": page, "more": len(d.hints) < maxHints})
}

// retry asks the last question again, so that an answer just read or just
// corrected can be said in the person's own words.
func (s *Server) retry(w http.ResponseWriter, r *http.Request) {
	var in struct{}
	if !body(w, r, &in) {
		return
	}
	if !s.practiceMu.TryLock() {
		fail(w, http.StatusConflict, errors.New("still working on the last answer"))
		return
	}
	defer s.practiceMu.Unlock()
	d := &s.drill
	if d.last == nil {
		fail(w, http.StatusConflict, errors.New("there is no question to try again"))
		return
	}
	page, err := markdown(d.last.Text, s.resolve, 0, 0)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	d.current, d.round, d.follow = d.last, nil, ""
	d.last, d.retrying = nil, true
	reply(w, map[string]any{"html": page})
}

// practiceAnswer takes an answer. The first usually gets a follow-up question,
// and the answer to that gets feedback. Saying they don't know the first question
// shows the answer instead. If the model fails, nothing moves on, so the same
// answer can be sent again.
func (s *Server) practiceAnswer(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Text    string `json:"text"`
		Unknown bool   `json:"unknown"`
	}
	if !body(w, r, &in) {
		return
	}
	text := strings.TrimSpace(in.Text)
	if in.Unknown {
		text = unknown
	}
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
	if d.retrying { // feedback only: the answer was just seen, so nothing is recorded
		if in.Unknown {
			fail(w, http.StatusConflict, errors.New("say it back in your own words, or move to another question"))
			return
		}
		feedback, _, err := chat.Feedback(r.Context(), s.model, s.index, d.current.Path, round)
		if err != nil {
			fail(w, http.StatusBadGateway, err)
			return
		}
		feedback.Text = strings.Replace(feedback.Text, "**First answer: ", "**This time: ", 1)
		out, err := s.answerView(feedback)
		if err != nil {
			fail(w, http.StatusInternalServerError, err)
			return
		}
		d.current, d.retrying = nil, false
		reply(w, map[string]any{"feedback": out, "retried": true})
		return
	}
	gaveUp := in.Unknown && len(d.round) == 0 // there is no answer to judge
	if len(d.round) == 0 && !gaveUp {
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
	} else if len(d.round) > 0 {
		round = append(slices.Clip(d.round), chat.Exchange{Question: d.follow, Answer: text})
	}

	var feedback chat.Answer
	var verdict string
	var err error
	if gaveUp {
		feedback, err = chat.Reveal(r.Context(), s.model, s.index, d.current.Path, d.current.Text)
		verdict = chat.Missed
	} else {
		feedback, verdict, err = chat.Feedback(r.Context(), s.model, s.index, d.current.Path, round)
	}
	if err != nil {
		fail(w, http.StatusBadGateway, err)
		return
	}
	out, err := s.answerView(feedback)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	result := map[string]any{"feedback": out}
	if verdict != "" {
		// The feedback is worth showing even if it can't be remembered.
		kept := verdict
		if d.hinted && kept == chat.Right {
			kept = chat.Partial // right with help hasn't stuck yet
			result["hinted"] = true
		}
		days, err := s.record(*d.current, kept)
		switch {
		case err != nil:
			result["notKept"] = err.Error()
		case days > 0:
			result["againIn"] = days
		}
	}
	d.done = append(d.done, practised{*d.current, round, feedback})
	d.missed = nil
	if !gaveUp && (verdict == chat.Partial || verdict == chat.Missed) {
		d.missed = &d.done[len(d.done)-1]
		result["canAdd"] = true
	}
	if gaveUp || d.missed == &d.done[len(d.done)-1] {
		d.last = d.current
		result["canRetry"] = true
	}
	d.current, d.round, d.follow = nil, nil, ""
	reply(w, result)
}

// record remembers how a question was answered, and says in how many days it
// will be asked again.
func (s *Server) record(q chat.Question, verdict string) (int, error) {
	results, err := review.Load(s.reviews)
	if err != nil {
		return 0, err
	}
	results, days := results.Record(q.Path, q.Text, verdict, s.now())
	if err := review.Save(s.reviews, results); err != nil {
		return 0, fmt.Errorf("save practice results: %w", err)
	}
	if days > 0 {
		delete(s.drill.asked, q) // its date decides when it comes back
	}
	return days, nil
}

// addQuestion proposes a new self-test question about what the last answer got
// wrong. The model writes only the question; where it goes is decided here, and
// nothing is written until it is approved.
func (s *Server) addQuestion(w http.ResponseWriter, r *http.Request) {
	var in struct{}
	if !body(w, r, &in) {
		return
	}
	if !s.practiceMu.TryLock() {
		fail(w, http.StatusConflict, errors.New("still working on the last answer"))
		return
	}
	defer s.practiceMu.Unlock()
	m := s.drill.missed
	if m == nil {
		fail(w, http.StatusConflict, errors.New("there is no missed answer to add a question for"))
		return
	}
	path := m.question.Path
	question, err := chat.SuggestQuestion(r.Context(), s.model, s.index, path, m.round, m.feedback.Text)
	if err != nil {
		fail(w, http.StatusBadGateway, err)
		return
	}
	if question == "" {
		reply(w, map[string]any{"none": true})
		return
	}
	source, err := s.editor.Source(path)
	if err != nil {
		fail(w, http.StatusConflict, err)
		return
	}
	text, ok := chat.AppendQuestion(source, question)
	if !ok {
		fail(w, http.StatusConflict, errors.New("the note's list of questions isn't there any more"))
		return
	}
	p, err := s.editor.Rewrite(path, vault.Hash(source), text)
	if err != nil {
		fail(w, http.StatusConflict, err)
		return
	}
	p.Reasons = []string{"Add a practice question about what you missed"}
	s.drill.missed = nil // one for each miss
	s.mu.Lock()
	defer s.mu.Unlock()
	s.next++
	id := strconv.Itoa(s.next)
	s.pending[id] = p
	s.order = append(s.order, id)
	reply(w, map[string]any{"proposal": view(id, p)})
}

// savePractice proposes a note of the questions finished since the last one
// that was saved. Like any change, nothing is written until it is approved.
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
	s.mu.Lock()
	saved := s.saved
	_, waiting := s.pending[s.saveID]
	s.mu.Unlock()
	if waiting {
		fail(w, http.StatusConflict, errors.New("approve or reject the practice note already waiting"))
		return
	}
	if len(s.drill.done) == 0 {
		fail(w, http.StatusConflict, errors.New("finish a question first"))
		return
	}
	if len(s.drill.done) == saved {
		fail(w, http.StatusConflict, errors.New("you haven't finished a question since you last saved"))
		return
	}
	notes, err := s.index.Notes()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	name := "Practice " + s.now().Format("2006-01-02 150405") + ".md"
	if slices.ContainsFunc(notes, func(n index.NoteInfo) bool { return strings.HasPrefix(n.Path, "inbox/") }) {
		name = "inbox/" + name
	}
	p, err := s.editor.New(name, summary(s.drill.done[saved:]), "Save this practice")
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
	s.saveID, s.saving = id, len(s.drill.done)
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
