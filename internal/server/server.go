// Package server is the desktop web page: read notes, chat, and approve or
// reject changes. It can write to the vault, so it listens only on this
// computer and answers only its own page.
package server

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/ARayneStovall/bonnie/internal/chat"
	"github.com/ARayneStovall/bonnie/internal/edit"
	"github.com/ARayneStovall/bonnie/internal/index"
	"github.com/ARayneStovall/bonnie/internal/vault"
)

//go:embed web
var web embed.FS

// Server holds one chat with one vault.
type Server struct {
	// ChangeVault, if set, asks the user for another vault and opens it. It
	// gives the page's new address, or "" if they kept this one. The page can
	// only ask for the question to be shown, never name a folder itself.
	ChangeVault func(context.Context) (string, error)

	editor edit.Editor
	index  *index.Index
	token  string
	hosts  []string // the Host headers the page may arrive with

	reviews string           // the file of questions to ask again
	now     func() time.Time // replaced in tests

	model  chat.Model
	speech transcriber // nil when the model can't transcribe

	practiceMu sync.Mutex // guards drill, and one practice step at a time
	drill      drill

	chatMu sync.Mutex // one question at a time
	talk   *chat.Conversation

	mu      sync.Mutex // guards what follows
	pending map[string]edit.Proposal
	order   []string // pending IDs, oldest first
	events  []string // for the next question
	next    int

	saveID string // the latest proposed practice note
	saving int    // how many finished questions it covers
	saved  int    // how many are in an approved one

	syncMu    sync.Mutex
	signature string
	version   int // goes up when the notes change

	windows windows
}

// New makes a server for the page at 127.0.0.1:port.
func New(model chat.Model, ix *index.Index, editor edit.Editor, port int) (*Server, error) {
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return nil, err
	}
	s := &Server{
		model:   model,
		editor:  editor,
		index:   ix,
		token:   hex.EncodeToString(secret),
		hosts:   []string{fmt.Sprintf("127.0.0.1:%d", port), fmt.Sprintf("localhost:%d", port)},
		talk:    chat.New(model, ix),
		pending: map[string]edit.Proposal{},
		// Beside the history, not in it: every file in there is a change.
		reviews: editor.History + "-review.json",
		now:     time.Now,
	}
	s.talk.AllowEdits(editor)
	s.windows.since = time.Now()
	s.speech, _ = model.(transcriber)
	return s, s.Refresh()
}

// URL is the address to open. The token is after #, so the browser never
// sends it in a request line or a Referer.
func (s *Server) URL() string { return "http://" + s.hosts[0] + "/#" + s.token }

// Refresh brings the index up to date with the files.
func (s *Server) Refresh() error {
	s.syncMu.Lock()
	defer s.syncMu.Unlock()
	notes, err := vault.Load(s.editor.Root, s.editor.Exclude)
	if err != nil {
		return err
	}
	var all strings.Builder
	for _, n := range notes {
		all.WriteString(n.Path + "\x00" + n.Hash + "\n")
	}
	signature := vault.Hash(all.String())
	if signature == s.signature {
		return nil
	}
	if _, err := s.index.Sync(notes); err != nil {
		return err
	}
	s.signature = signature
	s.version++
	return nil
}

// Watch refreshes every so often, so that saves in Obsidian show up. A failed
// read, such as a file caught mid-rename, is tried again next time.
func (s *Server) Watch(ctx context.Context, every time.Duration) {
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			s.Refresh()
		}
	}
}

// Handler serves the page and what it calls.
func (s *Server) Handler() http.Handler {
	files, err := fs.Sub(web, "web")
	if err != nil {
		panic(err) // the folder is built in
	}
	api := http.NewServeMux()
	api.HandleFunc("GET /api/state", s.state)
	api.HandleFunc("GET /api/window", s.window)
	api.HandleFunc("POST /api/vault", s.changeVault)
	api.HandleFunc("GET /api/notes", s.notes)
	api.HandleFunc("GET /api/note", s.note)
	api.HandleFunc("POST /api/save", s.save)
	api.HandleFunc("GET /api/history", s.history)
	api.HandleFunc("POST /api/chat", s.chat)
	api.HandleFunc("POST /api/decide", s.decide)
	api.HandleFunc("POST /api/undo", s.undo)
	api.HandleFunc("POST /api/transcribe", s.transcribe)
	api.HandleFunc("GET /api/practice/topics", s.topics)
	api.HandleFunc("POST /api/practice/next", s.nextQuestion)
	api.HandleFunc("POST /api/practice/answer", s.practiceAnswer)
	api.HandleFunc("POST /api/practice/hint", s.hint)
	api.HandleFunc("POST /api/practice/retry", s.retry)
	api.HandleFunc("POST /api/practice/add-question", s.addQuestion)
	api.HandleFunc("POST /api/practice/save", s.savePractice)

	static := http.FileServerFS(files)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; img-src 'self' data:; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cache-Control", "no-store")
		if !s.allowed(r) {
			http.Error(w, "Not allowed.", http.StatusForbidden)
			return
		}
		if !strings.HasPrefix(r.URL.Path, "/api/") {
			static.ServeHTTP(w, r) // the page itself holds nothing private
			return
		}
		if subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Token")), []byte(s.token)) != 1 {
			fail(w, http.StatusUnauthorized, errors.New("this page is out of date. Open Bonnie again, or use the address bonnie serve printed"))
			return
		}
		api.ServeHTTP(w, r)
	})
}

// allowed rejects other websites. The Host check stops a site that points its
// own name at 127.0.0.1; the others stop it calling this one directly.
func (s *Server) allowed(r *http.Request) bool {
	ours := false
	for _, host := range s.hosts {
		ours = ours || r.Host == host
	}
	if !ours {
		return false
	}
	if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+r.Host {
		return false
	}
	if strings.HasPrefix(r.URL.Path, "/api/") {
		site := r.Header.Get("Sec-Fetch-Site")
		return site == "" || site == "same-origin"
	}
	return true
}

func reply(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, status int, err error) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
}

// body reads a small JSON request.
func body(w http.ResponseWriter, r *http.Request, v any) bool {
	return bodyUpTo(w, r, v, 64<<10)
}

// bodyUpTo reads a JSON request of at most limit bytes.
func bodyUpTo(w http.ResponseWriter, r *http.Request, v any, limit int64) bool {
	if r.Header.Get("Content-Type") != "application/json" {
		fail(w, http.StatusUnsupportedMediaType, errors.New("send JSON"))
		return false
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit)).Decode(v); err != nil {
		fail(w, http.StatusBadRequest, fmt.Errorf("read request: %w", err))
		return false
	}
	return true
}
