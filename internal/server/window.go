package server

import (
	"context"
	"net/http"
	"sync"
	"time"
)

// windows counts the pages that are open. Each holds one request open for as
// long as it is, which a browser doesn't slow down in a hidden window as it
// does timers.
type windows struct {
	mu    sync.Mutex
	open  int
	seen  bool
	since time.Time // when the count last fell to none
}

func (s *Server) window(w http.ResponseWriter, r *http.Request) {
	s.windows.mu.Lock()
	s.windows.open++
	s.windows.seen = true
	s.windows.mu.Unlock()
	defer func() {
		s.windows.mu.Lock()
		defer s.windows.mu.Unlock()
		s.windows.open--
		s.windows.since = time.Now()
	}()
	w.WriteHeader(http.StatusOK)
	if err := http.NewResponseController(w).Flush(); err != nil {
		return
	}
	<-r.Context().Done()
}

// WaitClosed returns once no page has been open for grace, which has to cover a
// reload. Before the first page it allows first instead. It also returns when
// ctx ends.
func (s *Server) WaitClosed(ctx context.Context, first, grace time.Duration) {
	tick := time.NewTicker(min(grace/4, time.Second))
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		s.windows.mu.Lock()
		wait := first
		if s.windows.seen {
			wait = grace
		}
		closed := s.windows.open == 0 && time.Since(s.windows.since) > wait
		s.windows.mu.Unlock()
		if closed {
			return
		}
	}
}
