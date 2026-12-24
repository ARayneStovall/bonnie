package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/ARayneStovall/bonnie/internal/server"
)

// appPort stays the same between runs, so the browser keeps the microphone
// permission. It differs from serve's, so both can run.
const appPort = 8478

// opensAsApp reports whether this is the program inside Bonnie.app, started
// without a command.
func opensAsApp(exe string, args []string) bool {
	return strings.Contains(exe, ".app/Contents/MacOS/") && (len(args) == 0 || strings.HasPrefix(args[0], "-"))
}

// settings is what the app remembers. A program opened from Finder gets none of
// the shell's variables. The API key is not here: it is in the Keychain.
type settings struct {
	Vault   string `json:"vault"`
	Exclude string `json:"exclude,omitempty"`
}

func loadSettings(dir string) (settings, error) {
	var s settings
	data, err := os.ReadFile(filepath.Join(dir, "app.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	if err := json.Unmarshal(data, &s); err != nil {
		return s, fmt.Errorf("read %s: %w", filepath.Join(dir, "app.json"), err)
	}
	return s, nil
}

func saveSettings(dir string, s settings) error {
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return writePrivate(filepath.Join(dir, "app.json"), append(data, '\n'))
}

// writePrivate writes a file only this user can read.
func writePrivate(file string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	if err := os.Remove(file); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return os.WriteFile(file, data, 0o600)
}

// A key has only these characters, which also makes it safe to hand to the
// security tool.
var apiKey = regexp.MustCompile(`^[A-Za-z0-9_.-]{20,200}$`)

// runningFile holds the address of the app's server while there is one.
func runningFile(dir string) string { return filepath.Join(dir, "app-running") }

// running gives the address of a server that is already up, or "".
func running(ctx context.Context, dir string) string {
	data, err := os.ReadFile(runningFile(dir))
	if err != nil {
		return ""
	}
	address := strings.TrimSpace(string(data))
	u, err := url.Parse(address)
	if err != nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", "http://"+u.Host+"/api/state", nil)
	if err != nil {
		return ""
	}
	req.Header.Set("X-Token", u.Fragment)
	response, err := http.DefaultClient.Do(req)
	if err != nil {
		return ""
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return ""
	}
	return address
}

// appServer serves the app's window, and stops once it has been closed.
func appServer(ctx context.Context, out io.Writer, dir string) error {
	config, err := loadSettings(dir)
	if err != nil {
		return err
	}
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
	defer ix.Close()
	demote(ix)
	model, err := newModel(ctx)
	if err != nil {
		return err
	}
	listener, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", appPort))
	if err != nil {
		listener, err = net.Listen("tcp", "127.0.0.1:0") // something else has it
	}
	if err != nil {
		return err
	}
	defer listener.Close()
	s, err := server.New(model, ix, editor, listener.Addr().(*net.TCPAddr).Port)
	if err != nil {
		return err
	}
	if err := writePrivate(runningFile(dir), []byte(s.URL())); err != nil {
		return err
	}
	defer os.Remove(runningFile(dir))
	fmt.Fprintf(out, "%s serving %s\n", time.Now().Format(time.DateTime), config.Vault)

	ctx, stop := context.WithCancel(ctx)
	defer stop()
	go func() {
		s.WaitClosed(ctx, 2*time.Minute, 10*time.Second)
		stop()
	}()
	return servePage(ctx, s, listener)
}

func appFlags(args []string) (setup, serving bool, err error) {
	set := flag.NewFlagSet("app", flag.ContinueOnError)
	set.SetOutput(io.Discard)
	set.BoolVar(&setup, "setup", false, "")
	set.BoolVar(&serving, "serve", false, "") // how the app starts its own server
	if err := set.Parse(args); err != nil {
		return false, false, err
	}
	if set.NArg() > 0 {
		return false, false, fmt.Errorf("app doesn't take %q", set.Arg(0))
	}
	return setup, serving, nil
}
