package chat

import (
	"strings"
	"testing"
)

func TestOfferingToExplainGetsAGoAhead(t *testing.T) {
	a, f := ask(t, say("GO_AHEAD"))
	if a.Text != goAheadText || a.Unverified || len(f.got) != 1 {
		t.Errorf("got %+v after %d requests", a, len(f.got))
	}
	if !strings.Contains(f.got[0].System, "**Missing**") {
		t.Error("the rules for checking an explanation weren't sent")
	}
}

// Anything besides the marker is an ordinary reply, and needs citations.
func TestGoAheadCannotCarryClaims(t *testing.T) {
	bad := say("GO_AHEAD Heaps are sorted.")
	a, _ := ask(t, readHash(), bad, bad)
	if !a.Unverified {
		t.Errorf("got %+v", a)
	}
}
