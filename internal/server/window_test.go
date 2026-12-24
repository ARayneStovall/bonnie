package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestWaitClosed(t *testing.T) {
	s := &Server{}
	s.windows.since = time.Now()
	web := httptest.NewServer(http.HandlerFunc(s.window))
	defer web.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	page, err := http.NewRequestWithContext(ctx, "GET", web.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	response, err := http.DefaultClient.Do(page)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()

	done := make(chan struct{})
	go func() {
		s.WaitClosed(context.Background(), time.Hour, 100*time.Millisecond)
		close(done)
	}()
	select {
	case <-done:
		t.Fatal("returned with a page open")
	case <-time.After(400 * time.Millisecond):
	}
	cancel() // close the page
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("still waiting after the page closed")
	}
}

func TestWaitClosedWithoutAPage(t *testing.T) {
	s := &Server{}
	s.windows.since = time.Now()
	start := time.Now()
	s.WaitClosed(context.Background(), 200*time.Millisecond, 100*time.Millisecond)
	if waited := time.Since(start); waited < 200*time.Millisecond {
		t.Fatalf("gave up after %v", waited)
	}
}
