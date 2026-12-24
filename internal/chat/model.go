// Package chat answers questions about the notes. The model decides what to
// look up; this package runs the lookups and checks the citations.
package chat

import "context"

// Model is a language model that can ask for tools. Tests use a fake one.
type Model interface {
	Generate(ctx context.Context, req Request) (Reply, error)
}

// Request is everything the model sees for one reply.
type Request struct {
	System   string
	Messages []Message
	Tools    []Tool
	NoTools  bool // the model must answer now instead of calling a tool
}

// Message is one turn. A user turn has Text or Results; a model turn has Reply.
type Message struct {
	Text    string
	Results []Result
	Reply   *Reply
}

// Reply is what the model said.
type Reply struct {
	Text  string
	Calls []Call
	// Raw is the provider's own form of the reply. It is sent back untouched
	// on later turns, because providers attach data they need to see again.
	Raw any
}

// Call is the model asking to run a tool.
type Call struct {
	ID   string
	Name string
	Args map[string]any
}

// Result answers one Call.
type Result struct {
	Call   Call
	Output string
	Failed bool
}

// Tool describes a tool to the model. Params is a JSON schema.
type Tool struct {
	Name        string
	Description string
	Params      map[string]any
}
