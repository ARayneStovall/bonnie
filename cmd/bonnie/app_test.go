package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestOpensAsApp(t *testing.T) {
	const inside = "/Applications/Bonnie.app/Contents/MacOS/bonnie"
	for _, c := range []struct {
		exe  string
		args []string
		want bool
	}{
		{inside, nil, true},
		{inside, []string{"--setup"}, true},
		{inside, []string{"search", "heap"}, false},
		{"/usr/local/bin/bonnie", nil, false},
	} {
		if got := opensAsApp(c.exe, c.args); got != c.want {
			t.Errorf("opensAsApp(%q, %q) = %v", c.exe, c.args, got)
		}
	}
}

func TestSettings(t *testing.T) {
	dir := t.TempDir()
	if s, err := loadSettings(dir); err != nil || s.Vault != "" {
		t.Fatalf("before saving: %+v, %v", s, err)
	}
	want := settings{Vault: "/notes", Exclude: "private"}
	if err := saveSettings(dir, want); err != nil {
		t.Fatal(err)
	}
	if got, err := loadSettings(dir); err != nil || got != want {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestRunning(t *testing.T) {
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Token") != "right" {
			w.WriteHeader(http.StatusUnauthorized)
		}
	}))
	defer web.Close()
	dir := t.TempDir()
	ctx := context.Background()
	for token, up := range map[string]bool{"right": true, "stale": false} {
		if err := writePrivate(runningFile(dir), []byte(web.URL+"/#"+token)); err != nil {
			t.Fatal(err)
		}
		if got := running(ctx, dir) != ""; got != up {
			t.Errorf("token %q: running = %v", token, got)
		}
	}
	info, err := os.Stat(runningFile(dir))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("the address can be read by others: %v, %v", info.Mode(), err)
	}
}

func TestKeyShape(t *testing.T) {
	if !apiKey.MatchString("AIza" + strings.Repeat("x_-9", 9)) {
		t.Error("refused a key")
	}
	for _, bad := range []string{"", "short", strings.Repeat("x", 30) + "\nadd-generic-password", strings.Repeat("x", 30) + " -A"} {
		if apiKey.MatchString(bad) {
			t.Errorf("took %q", bad)
		}
	}
}
