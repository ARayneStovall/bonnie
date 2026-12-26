package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestChangeVault(t *testing.T) {
	t.Setenv("BONNIE_DATA", t.TempDir())
	dir := t.TempDir()
	folder := func(note string) string {
		root := t.TempDir()
		if err := os.WriteFile(filepath.Join(root, note+".md"), []byte("# "+note+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		return root
	}
	first, second := folder("Heap"), folder("Tree")

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var chosen string
	var problem error
	v := &vaults{ctx: ctx, dir: dir, out: io.Discard, model: &scripted{}, port: 8478,
		pick: func(context.Context) (string, error) { return chosen, problem }}
	if err := v.open(settings{Vault: first, Exclude: "private"}); err != nil {
		t.Fatal(err)
	}
	defer func() { v.close() }()

	do := func(method, path, token string) (int, string) {
		r := httptest.NewRequest(method, path, strings.NewReader("{}"))
		r.Host = "127.0.0.1:8478"
		r.Header.Set("X-Token", token)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		v.ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
	tokenOf := func(address string) string {
		u, err := url.Parse(address)
		if err != nil {
			t.Fatal(err)
		}
		return u.Fragment
	}
	old := tokenOf(v.current().server.URL())

	// Cancelling, the same folder and a missing folder all keep the first vault.
	for _, c := range []struct {
		chosen  string
		problem error
		code    int
	}{
		{"", errCancelled, http.StatusOK},
		{first + "/", nil, http.StatusOK},
		{filepath.Join(first, "missing"), nil, http.StatusInternalServerError},
	} {
		chosen, problem = c.chosen, c.problem
		if code, body := do("POST", "/api/vault", old); code != c.code || strings.Contains(body, "http://") {
			t.Errorf("choosing %q: %d %s", c.chosen, code, body)
		}
		if code, body := do("GET", "/api/notes", old); code != http.StatusOK || !strings.Contains(body, "Heap") {
			t.Fatalf("after choosing %q: %d %s", c.chosen, code, body)
		}
	}

	chosen, problem = second+"/", nil
	code, body := do("POST", "/api/vault", old)
	var got struct{ Address string }
	if err := json.Unmarshal([]byte(body), &got); err != nil || code != http.StatusOK || got.Address == "" {
		t.Fatalf("change: %d %s", code, body)
	}
	if code, body := do("GET", "/api/notes", tokenOf(got.Address)); code != http.StatusOK || !strings.Contains(body, "Tree") || strings.Contains(body, "Heap") {
		t.Errorf("new vault's notes: %d %s", code, body)
	}
	if code, _ := do("GET", "/api/notes", old); code != http.StatusUnauthorized {
		t.Errorf("a page showing the old vault still works: %d", code)
	}
	if s, err := loadSettings(dir); err != nil || s != (settings{Vault: second, Exclude: "private"}) {
		t.Errorf("settings: %+v, %v", s, err)
	}
	if address, err := os.ReadFile(runningFile(dir)); err != nil || string(address) != got.Address {
		t.Errorf("running file: %s, %v", address, err)
	}
}
