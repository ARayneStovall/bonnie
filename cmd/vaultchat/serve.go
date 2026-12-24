package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"time"

	"github.com/ARayneStovall/vaultChat/internal/edit"
	"github.com/ARayneStovall/vaultChat/internal/index"
	"github.com/ARayneStovall/vaultChat/internal/server"
)

// serve runs the web page until interrupted. Only the port can be chosen, so
// it can't be made to listen beyond this computer.
func serve(ctx context.Context, out io.Writer, ix *index.Index, editor edit.Editor, port int) error {
	model, err := newModel(ctx)
	if err != nil {
		return err
	}
	listener, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return fmt.Errorf("start the page (is it already running? try --port): %w", err)
	}
	defer listener.Close()
	s, err := server.New(model, ix, editor, listener.Addr().(*net.TCPAddr).Port)
	if err != nil {
		return err
	}
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	go s.Watch(ctx, 2*time.Second)

	web := &http.Server{Handler: s.Handler(), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		// Give a question in progress a moment, then drop it.
		wait, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if web.Shutdown(wait) != nil {
			web.Close()
		}
	}()
	fmt.Fprintf(out, "Open this address, and press Ctrl-C to stop:\n\n  %s\n\n", s.URL())
	fmt.Fprintln(out, "Questions send the notes they need to Google's Gemini.")
	if err := web.Serve(listener); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
