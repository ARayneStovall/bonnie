package gemini

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ARayneStovall/vaultChat/internal/chat"
)

// serve starts a stand-in for Google's server that plays back responses.
func serve(t *testing.T, status int, bodies ...string) (*Model, *[]map[string]any) {
	t.Helper()
	var got []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		var req map[string]any
		if err := json.Unmarshal(data, &req); err != nil {
			t.Errorf("bad request: %v", err)
		}
		got = append(got, req)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		io.WriteString(w, bodies[min(len(got), len(bodies))-1])
	}))
	t.Cleanup(srv.Close)
	m, err := New(context.Background(), "test-key", "test-model", srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	return m, &got
}

func TestToolRoundTrip(t *testing.T) {
	m, got := serve(t, 200,
		`{"candidates":[{"finishReason":"STOP","content":{"role":"model","parts":[
			{"text":"hmm","thought":true},
			{"functionCall":{"id":"c1","name":"read_note","args":{"note":"Heap"}},"thoughtSignature":"c2ln"}]}}]}`,
		`{"candidates":[{"finishReason":"STOP","content":{"role":"model","parts":[{"text":"Done "},{"text":"[S1]."}]}}]}`)
	ctx := context.Background()
	req := chat.Request{System: "be brief", Messages: []chat.Message{{Text: "q"}},
		Tools: []chat.Tool{{Name: "read_note", Params: map[string]any{"type": "object"}}}}

	first, err := m.Generate(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if len(first.Calls) != 1 || first.Calls[0].Args["note"] != "Heap" || first.Text != "" {
		t.Fatalf("got %+v", first)
	}
	req.Messages = append(req.Messages, chat.Message{Reply: &first},
		chat.Message{Results: []chat.Result{{Call: first.Calls[0], Output: "text"}}})
	req.NoTools = true
	second, err := m.Generate(ctx, req)
	if err != nil || second.Text != "Done [S1]." {
		t.Fatalf("got %+v, %v", second, err)
	}

	sent, _ := json.Marshal((*got)[1])
	for _, want := range []string{`"thoughtSignature":"c2ln"`, `"functionResponse":{"id":"c1"`, `"output":"text"`, `"mode":"NONE"`, "be brief", "parametersJsonSchema"} {
		if !strings.Contains(string(sent), want) {
			t.Errorf("the second request is missing %s:\n%s", want, sent)
		}
	}
}

func TestProblemsAreErrors(t *testing.T) {
	for name, c := range map[string]struct {
		status     int
		body, want string
	}{
		"bad key":   {403, `{"error":{"code":403,"message":"nope"}}`, "API key"},
		"cut off":   {200, `{"candidates":[{"finishReason":"MAX_TOKENS","content":{"parts":[{"text":"half"}]}}]}`, "before finishing"},
		"blocked":   {200, `{"promptFeedback":{"blockReason":"SAFETY"}}`, "blocked"},
		"no answer": {200, `{"candidates":[{"finishReason":"STOP"}]}`, "empty"},
	} {
		t.Run(name, func(t *testing.T) {
			m, _ := serve(t, c.status, c.body)
			_, err := m.Generate(context.Background(), chat.Request{Messages: []chat.Message{{Text: "q"}}})
			if err == nil || !strings.Contains(err.Error(), c.want) || strings.Contains(err.Error(), "test-key") {
				t.Errorf("got %v", err)
			}
		})
	}
	if _, err := New(context.Background(), "", "m", ""); err == nil {
		t.Error("a missing key should be an error")
	}
}

func TestNoToolsSendsNoToolSettings(t *testing.T) {
	m, got := serve(t, 200, `{"candidates":[{"finishReason":"STOP","content":{"role":"model","parts":[{"text":"Why?"}]}}]}`)
	if _, err := m.Generate(context.Background(), chat.Request{Messages: []chat.Message{{Text: "q"}}, NoTools: true}); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"tools", "toolConfig"} {
		if _, ok := (*got)[0][key]; ok {
			t.Error("sent", key)
		}
	}
}
