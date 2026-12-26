package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/ARayneStovall/bonnie/internal/chat"
	"github.com/ARayneStovall/bonnie/internal/edit"
	"github.com/ARayneStovall/bonnie/internal/vault"
)

type proposalView struct {
	ID       string   `json:"id"`
	Path     string   `json:"path"`
	Create   bool     `json:"create"`
	Reason   string   `json:"reason"`
	Warnings []string `json:"warnings"`
	Diff     string   `json:"diff"`
}

func view(id string, p edit.Proposal) proposalView {
	return proposalView{
		ID: id, Path: edit.Visible(p.Path), Create: p.Create,
		Reason:   edit.Visible(strings.Join(p.Reasons, "; ")),
		Warnings: edit.Duplicates(p.Before, p.After),
		Diff:     edit.Diff(p.Before, p.After),
	}
}

// state is polled by the page: has anything changed, and what is waiting?
func (s *Server) state(w http.ResponseWriter, _ *http.Request) {
	s.syncMu.Lock()
	version := s.version
	s.syncMu.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	waiting := []proposalView{}
	for _, id := range s.order {
		waiting = append(waiting, view(id, s.pending[id]))
	}
	state := map[string]any{"version": version, "pending": waiting}
	if s.ChangeVault != nil {
		state["vault"] = filepath.Base(s.editor.Root)
	}
	reply(w, state)
}

func (s *Server) changeVault(w http.ResponseWriter, r *http.Request) {
	var none struct{}
	if !body(w, r, &none) {
		return
	}
	if s.ChangeVault == nil {
		fail(w, http.StatusNotFound, errors.New("only the Bonnie app can change vaults; use --vault instead"))
		return
	}
	address, err := s.ChangeVault(r.Context())
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	reply(w, map[string]string{"address": address})
}

func (s *Server) notes(w http.ResponseWriter, _ *http.Request) {
	notes, err := s.index.Notes()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	type item struct {
		Path string `json:"path"`
		Name string `json:"name"`
	}
	out := []item{}
	for _, n := range notes {
		out = append(out, item{n.Path, n.Name})
	}
	reply(w, out)
}

func (s *Server) resolve(ref string) (string, bool) {
	path, err := s.index.Find(ref)
	return path, err == nil
}

// note shows one note. Its path comes from the index, so nothing excluded or
// outside the vault can be asked for.
func (s *Server) note(w http.ResponseWriter, r *http.Request) {
	path, err := s.index.Find(r.URL.Query().Get("path"))
	if err != nil {
		fail(w, http.StatusNotFound, err)
		return
	}
	source, err := s.editor.Source(path)
	if err != nil {
		fail(w, http.StatusNotFound, err)
		return
	}
	rest, skipped := vault.Body(source)
	page, err := markdown(rest, s.resolve, 0, skipped)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	tags := vault.Parse(source).Tags
	if tags == nil {
		tags = []string{}
	}
	reply(w, map[string]any{"path": path, "tags": tags, "html": page, "source": source, "hash": vault.Hash(source)})
}

// maxNote is the largest note the page can save.
const maxNote = 4 << 20

// save writes a note the user edited on the page. It goes into the history like
// an approved change, so it can be undone.
func (s *Server) save(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Path string `json:"path"`
		Hash string `json:"hash"`
		Text string `json:"text"`
	}
	if !bodyUpTo(w, r, &in, maxNote) {
		return
	}
	// Only a note the page lists, so nothing excluded or outside the vault.
	path, err := s.index.Find(in.Path)
	if err != nil || path != in.Path {
		fail(w, http.StatusNotFound, errors.New("that note isn't there any more"))
		return
	}
	p, err := s.editor.Rewrite(path, in.Hash, in.Text)
	if err == nil && p.After != p.Before {
		_, err = s.editor.Apply(p)
		if err == nil {
			s.mu.Lock()
			s.events = append(s.events, "(I edited "+path+" myself, so read it again before relying on it.)")
			s.mu.Unlock()
		}
	}
	if err != nil {
		fail(w, http.StatusConflict, err)
		return
	}
	if err := s.Refresh(); err != nil {
		fail(w, http.StatusInternalServerError, fmt.Errorf("saved, but the notes couldn't be reread: %w", err))
		return
	}
	reply(w, map[string]any{"saved": true})
}

type sourceView struct {
	Path  string `json:"path"`
	Title string `json:"title"`
	Line  int    `json:"line"`
}

// chat answers one question. It sends one JSON object per line: each lookup as
// it happens, then the answer once its citations have been checked.
func (s *Server) chat(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Question string `json:"question"`
		Learn    bool   `json:"learn"`
	}
	if !body(w, r, &in) {
		return
	}
	if !s.chatMu.TryLock() {
		fail(w, http.StatusConflict, errors.New("still answering the last question"))
		return
	}
	defer s.chatMu.Unlock()

	w.Header().Set("Content-Type", "application/x-ndjson")
	send := func(v any) {
		json.NewEncoder(w).Encode(v)
		http.NewResponseController(w).Flush()
	}
	if err := s.Refresh(); err != nil {
		send(map[string]string{"error": err.Error()})
		return
	}
	s.mu.Lock()
	events := s.events
	s.events = nil
	s.mu.Unlock()
	for _, e := range events {
		s.talk.Tell(e)
	}
	s.talk.OnStep = func(step string) { send(map[string]string{"step": edit.Visible(step)}) }

	s.talk.Learning = in.Learn
	answer, err := s.talk.Ask(r.Context(), in.Question)
	if err != nil {
		send(map[string]string{"error": err.Error()})
		return
	}
	out, err := s.answerView(answer)
	if err != nil {
		send(map[string]string{"error": err.Error()})
		return
	}
	send(map[string]any{"answer": out})
}

func (s *Server) answerView(a chat.Answer) (map[string]any, error) {
	page, err := markdown(a.Text, s.resolve, len(a.Sources), 0)
	if err != nil {
		return nil, err
	}
	// No sources are passed, so nothing in these two becomes a citation.
	outside, err := markdown(a.Outside, s.resolve, 0, 0)
	if err != nil {
		return nil, err
	}
	question, err := markdown(a.Question, s.resolve, 0, 0)
	if err != nil {
		return nil, err
	}
	sources := []sourceView{}
	for _, src := range a.Sources {
		title := src.Name
		if src.Heading != "" && src.Heading != src.Name {
			title += " > " + src.Heading
		}
		sources = append(sources, sourceView{src.Path, title, src.Line})
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	proposals := []proposalView{}
	for _, p := range a.Proposals {
		s.next++
		id := strconv.Itoa(s.next)
		s.pending[id] = p
		s.order = append(s.order, id)
		proposals = append(proposals, view(id, p))
	}
	return map[string]any{
		"html": page, "outside": outside, "question": question, "sources": sources, "proposals": proposals,
		"notCovered": a.NotCovered, "unverified": a.Unverified,
	}, nil
}

// decide saves or drops one proposed change. Each can be decided once.
func (s *Server) decide(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID      string `json:"id"`
		Approve bool   `json:"approve"`
	}
	if !body(w, r, &in) {
		return
	}
	s.mu.Lock()
	p, ok := s.pending[in.ID]
	delete(s.pending, in.ID)
	s.order = slices.DeleteFunc(s.order, func(id string) bool { return id == in.ID })
	s.mu.Unlock()
	if !ok {
		fail(w, http.StatusNotFound, errors.New("that change is no longer waiting"))
		return
	}
	tell := func(format string) {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.events = append(s.events, fmt.Sprintf(format, p.Path))
	}
	if !in.Approve {
		tell("(I rejected your proposed change to %s, so it wasn't made.)")
		reply(w, map[string]any{"saved": false})
		return
	}
	change, err := s.editor.Apply(p)
	if err != nil {
		tell("(Your proposed change to %s couldn't be saved.)")
		fail(w, http.StatusConflict, err)
		return
	}
	tell("(I approved your proposed change to %s, and it is saved.)")
	s.mu.Lock()
	if in.ID == s.saveID {
		s.saved = s.saving
	}
	s.mu.Unlock()
	if err := s.Refresh(); err != nil {
		fail(w, http.StatusInternalServerError, fmt.Errorf("saved, but the notes couldn't be reread: %w", err))
		return
	}
	reply(w, map[string]any{"saved": true, "change": change.ID})
}

func (s *Server) history(w http.ResponseWriter, _ *http.Request) {
	changes, err := s.editor.Changes()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	type item struct {
		ID     string `json:"id"`
		Path   string `json:"path"`
		Reason string `json:"reason"`
		Undone bool   `json:"undone"`
	}
	out := []item{}
	for _, c := range changes {
		out = append(out, item{c.ID, edit.Visible(c.Path), edit.Visible(c.Reason), c.Undone})
	}
	reply(w, out)
}

func (s *Server) undo(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID string `json:"id"`
	}
	if !body(w, r, &in) {
		return
	}
	if in.ID == "" {
		fail(w, http.StatusBadRequest, errors.New("say which change to undo"))
		return
	}
	// Pick only returns IDs that are in the history, so in.ID can't be a path.
	change, err := s.editor.Pick(in.ID)
	if err == nil {
		err = s.editor.Undo(change)
	}
	var edited *edit.EditedError
	if errors.As(err, &edited) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusConflict)
		json.NewEncoder(w).Encode(map[string]string{"error": edited.Error(), "diff": edited.Diff})
		return
	}
	if err != nil {
		fail(w, http.StatusConflict, err)
		return
	}
	s.mu.Lock()
	s.events = append(s.events, "(I undid the change to "+change.Path+".)")
	s.mu.Unlock()
	if err := s.Refresh(); err != nil {
		fail(w, http.StatusInternalServerError, fmt.Errorf("undone, but the notes couldn't be reread: %w", err))
		return
	}
	reply(w, map[string]any{"undone": true})
}
