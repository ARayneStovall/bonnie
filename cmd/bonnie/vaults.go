package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/ARayneStovall/bonnie/internal/chat"
	"github.com/ARayneStovall/bonnie/internal/index"
	"github.com/ARayneStovall/bonnie/internal/server"
)

var errCancelled = errors.New("cancelled")

// vaults serves the app's vault, and can change to another while it runs. Each
// vault gets a new server with its own secret, so a page still showing the old
// one can't save or approve anything in the new one.
type vaults struct {
	ctx   context.Context
	dir   string // where the settings are
	out   io.Writer
	model chat.Model
	port  int
	pick  func(context.Context) (string, error) // asks for a folder

	picking sync.Mutex // one folder dialog at a time

	mu  sync.Mutex // guards now, and joining now.use
	now *openVault
}

type openVault struct {
	root    string
	server  *server.Server
	handler http.Handler
	index   *index.Index
	stop    context.CancelFunc // ends the watch for saves
	use     sync.WaitGroup     // requests in progress, and the watch
}

// open starts serving the vault in config. If it can't, the one before stays.
func (v *vaults) open(config settings) error {
	exclude := config.Exclude
	if exclude == "" {
		exclude = envOr("BONNIE_EXCLUDE", "CLAUDE.md,templates")
	}
	excluded := strings.Split(exclude, ",")
	editor, err := newEditor(config.Vault, excluded)
	if err != nil {
		return err
	}
	ix, _, err := openAndSync(config.Vault, excluded)
	if err != nil {
		return err
	}
	demote(ix)
	s, err := server.New(v.model, ix, editor, v.port)
	if err == nil {
		s.ChangeVault = v.change
		err = saveSettings(v.dir, config)
	}
	if err == nil {
		err = writePrivate(runningFile(v.dir), []byte(s.URL()))
	}
	if err != nil {
		ix.Close()
		return err
	}

	ctx, stop := context.WithCancel(v.ctx)
	next := &openVault{root: config.Vault, server: s, handler: s.Handler(), index: ix, stop: stop}
	next.use.Add(1)
	go func() {
		defer next.use.Done()
		s.Watch(ctx, 2*time.Second)
	}()
	v.mu.Lock()
	old := v.now
	v.now = next
	v.mu.Unlock()
	fmt.Fprintf(v.out, "%s serving %s\n", time.Now().Format(time.DateTime), config.Vault)
	if old != nil {
		old.stop()
		go func() {
			old.use.Wait() // an answer may still be reading the index
			old.index.Close()
		}()
	}
	return nil
}

// change asks for a folder and opens it. It gives the page's new address, or
// "" if the vault stays the same.
func (v *vaults) change(ctx context.Context) (string, error) {
	if !v.picking.TryLock() {
		return "", errors.New("the window for choosing a vault is already open")
	}
	defer v.picking.Unlock()
	chosen, err := v.pick(ctx)
	if errors.Is(err, errCancelled) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	chosen = filepath.Clean(chosen)
	before, err := os.Stat(v.current().root)
	if after, err2 := os.Stat(chosen); err == nil && err2 == nil && os.SameFile(before, after) {
		return "", nil
	}
	config, err := loadSettings(v.dir)
	if err != nil {
		return "", err
	}
	config.Vault = chosen
	if err := v.open(config); err != nil {
		return "", err
	}
	return v.current().server.URL(), nil
}

func (v *vaults) current() *openVault {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.now
}

func (v *vaults) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	v.mu.Lock()
	now := v.now
	now.use.Add(1)
	v.mu.Unlock()
	defer now.use.Done()
	now.handler.ServeHTTP(w, r)
}

// waitClosed returns once the window has been closed, whichever vault it shows.
func (v *vaults) waitClosed(ctx context.Context, first, grace time.Duration) {
	for {
		now := v.current()
		now.server.WaitClosed(ctx, first, grace)
		if ctx.Err() != nil || v.current() == now {
			return
		}
	}
}

func (v *vaults) close() {
	now := v.current()
	now.stop()
	now.index.Close()
}
