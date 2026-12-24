// Package gemini connects the chat to Google's Gemini API.
package gemini

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"google.golang.org/genai"

	"github.com/ARayneStovall/vaultChat/internal/chat"
)

// DefaultModel is used unless another is chosen.
const DefaultModel = "gemini-3.5-flash-lite"

// Model is a chat.Model backed by Gemini.
type Model struct {
	client *genai.Client
	name   string
}

// New connects to Gemini. baseURL is empty except in tests.
func New(ctx context.Context, apiKey, name, baseURL string) (*Model, error) {
	if apiKey == "" {
		return nil, errors.New("set GEMINI_API_KEY, in the environment or in .env")
	}
	timeout := 90 * time.Second
	client, err := genai.NewClient(ctx, &genai.ClientConfig{
		APIKey:  apiKey,
		Backend: genai.BackendGeminiAPI,
		HTTPOptions: genai.HTTPOptions{
			BaseURL: baseURL,
			Timeout: &timeout,
			// The free tier often says "too many requests" for a few seconds.
			RetryOptions: &genai.HTTPRetryOptions{
				Attempts:        genai.Ptr[int32](3),
				InitialDelay:    genai.Ptr(2.0),
				HTTPStatusCodes: []int32{429, 500, 503},
			},
		},
	})
	if err != nil {
		return nil, fmt.Errorf("connect to Gemini: %w", err)
	}
	return &Model{client, name}, nil
}

// Generate implements chat.Model.
func (m *Model) Generate(ctx context.Context, req chat.Request) (chat.Reply, error) {
	var none chat.Reply
	contents, err := toContents(req.Messages)
	if err != nil {
		return none, err
	}
	config := &genai.GenerateContentConfig{
		SystemInstruction: &genai.Content{Parts: []*genai.Part{{Text: req.System}}},
	}
	if len(req.Tools) > 0 {
		mode := genai.FunctionCallingConfigModeAuto
		if req.NoTools {
			mode = genai.FunctionCallingConfigModeNone
		}
		config.Tools = toTools(req.Tools)
		config.ToolConfig = &genai.ToolConfig{FunctionCallingConfig: &genai.FunctionCallingConfig{Mode: mode}}
	}
	resp, err := m.client.Models.GenerateContent(ctx, m.name, contents, config)
	if err != nil {
		return none, explain(err)
	}
	if len(resp.Candidates) == 0 {
		if resp.PromptFeedback != nil && resp.PromptFeedback.BlockReason != "" {
			return none, fmt.Errorf("Gemini blocked the question (%s)", resp.PromptFeedback.BlockReason)
		}
		return none, errors.New("Gemini sent back nothing; try again")
	}

	candidate := resp.Candidates[0]
	if r := candidate.FinishReason; r != "" && r != genai.FinishReasonStop {
		return none, fmt.Errorf("Gemini stopped before finishing (%s); try again or ask something narrower", r)
	}
	if candidate.Content == nil || len(candidate.Content.Parts) == 0 {
		return none, errors.New("Gemini sent back an empty answer; try again")
	}
	reply := chat.Reply{Raw: candidate.Content}
	for _, part := range candidate.Content.Parts {
		switch {
		case part.FunctionCall != nil:
			fc := part.FunctionCall
			reply.Calls = append(reply.Calls, chat.Call{ID: fc.ID, Name: fc.Name, Args: fc.Args})
		case !part.Thought:
			reply.Text += part.Text
		}
	}
	return reply, nil
}

func toContents(messages []chat.Message) ([]*genai.Content, error) {
	var out []*genai.Content
	for _, msg := range messages {
		if msg.Reply != nil {
			raw, ok := msg.Reply.Raw.(*genai.Content)
			if !ok {
				return nil, errors.New("this conversation was started with a different model")
			}
			out = append(out, raw)
			continue
		}
		content := &genai.Content{Role: genai.RoleUser}
		for _, r := range msg.Results {
			key := "output"
			if r.Failed {
				key = "error"
			}
			content.Parts = append(content.Parts, &genai.Part{FunctionResponse: &genai.FunctionResponse{
				ID: r.Call.ID, Name: r.Call.Name, Response: map[string]any{key: r.Output},
			}})
		}
		if msg.Text != "" {
			content.Parts = append(content.Parts, &genai.Part{Text: msg.Text})
		}
		out = append(out, content)
	}
	return out, nil
}

func toTools(tools []chat.Tool) []*genai.Tool {
	var decls []*genai.FunctionDeclaration
	for _, t := range tools {
		decls = append(decls, &genai.FunctionDeclaration{
			Name: t.Name, Description: t.Description, ParametersJsonSchema: t.Params,
		})
	}
	return []*genai.Tool{{FunctionDeclarations: decls}}
}

// explain puts the errors people will actually meet into plain words.
func explain(err error) error {
	var api genai.APIError
	if !errors.As(err, &api) {
		return fmt.Errorf("ask Gemini: %w", err)
	}
	switch api.Code {
	case http.StatusTooManyRequests:
		return fmt.Errorf("Gemini's usage limit was reached; wait a minute, or until tomorrow if the daily limit is used up: %s", api.Message)
	case http.StatusUnauthorized, http.StatusForbidden:
		return fmt.Errorf("Gemini refused the API key (a key in your shell wins over .env): %s", api.Message)
	}
	return fmt.Errorf("Gemini error %d: %s", api.Code, api.Message)
}
