package server

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

type listener struct{ script }

func (listener) Transcribe(_ context.Context, wav []byte) (string, error) { return "a heap", nil }

func TestTranscribe(t *testing.T) {
	_, do, _ := setup(t, &listener{})
	wav := "RIFF" + strings.Repeat("\x00", 40) + strings.Repeat("\x00\x20", 1600) // a loud tone
	silent := "RIFF" + strings.Repeat("\x00", 40+32000)
	if code, body := do("POST", "/api/transcribe", silent, "Content-Type", "audio/wav"); code != http.StatusOK || strings.Contains(body, "a heap") {
		t.Fatal("silence was sent to the model:", code, body)
	}
	if code, body := do("POST", "/api/transcribe", wav, "Content-Type", "audio/wav"); code != http.StatusOK || !strings.Contains(body, "a heap") {
		t.Fatal(code, body)
	}
	for name, tc := range map[string]struct {
		body, kind, token string
		want              int
	}{
		"not audio": {wav, "text/plain", "", http.StatusUnsupportedMediaType},
		"not WAV":   {strings.Repeat("x", 100), "audio/wav", "", http.StatusBadRequest},
		"too long":  {"RIFF" + strings.Repeat("x", maxAudio), "audio/wav", "", http.StatusRequestEntityTooLarge},
		"no token":  {wav, "audio/wav", "guess", http.StatusUnauthorized},
	} {
		headers := []string{"Content-Type", tc.kind}
		if tc.token != "" {
			headers = append(headers, "X-Token", tc.token)
		}
		if code, _ := do("POST", "/api/transcribe", tc.body, headers...); code != tc.want {
			t.Errorf("%s: got %d, want %d", name, code, tc.want)
		}
	}

	_, do, _ = setup(t, &script{})
	if code, _ := do("POST", "/api/transcribe", wav, "Content-Type", "audio/wav"); code != http.StatusNotImplemented {
		t.Error("model without speech:", code)
	}
}
