package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/ARayneStovall/vaultChat/internal/chat"
	"github.com/ARayneStovall/vaultChat/internal/edit"
	"github.com/ARayneStovall/vaultChat/internal/index"
	"github.com/ARayneStovall/vaultChat/internal/vault"
)

// session is one run of the ask command.
type session struct {
	talk   *chat.Conversation
	editor edit.Editor
	ix     *index.Index
	lines  *bufio.Scanner
	out    io.Writer
}

// ask answers one question, then asks about each change it proposed.
func (s *session) ask(ctx context.Context, question string) error {
	answer, err := s.talk.Ask(ctx, question)
	if err != nil {
		return err
	}
	if answer.NotCovered {
		fmt.Fprintln(s.out, "Your notes don't seem to cover this.")
	}
	if answer.Text != "" {
		fmt.Fprintln(s.out, edit.Visible(answer.Text))
	}
	if answer.Unverified {
		fmt.Fprintln(s.out, "\nWarning: this answer isn't properly backed by your notes. Check it before relying on it.")
	}
	if len(answer.Sources) > 0 {
		fmt.Fprintln(s.out, "\nSources:")
	}
	for i, src := range answer.Sources {
		title := src.Name
		if src.Heading != "" && src.Heading != src.Name {
			title += " > " + src.Heading
		}
		fmt.Fprintf(s.out, "  [%d] %s (%s:%d)\n", i+1, title, src.Path, src.Line)
	}
	for i, p := range answer.Proposals {
		if err := s.decide(ctx, p, i+1, len(answer.Proposals)); err != nil {
			return err
		}
	}
	return nil
}

// decide shows one change and makes it only if the user types yes.
func (s *session) decide(ctx context.Context, p edit.Proposal, n, of int) error {
	kind := ""
	if p.Create {
		kind = " (new note)"
	}
	fmt.Fprintf(s.out, "\nProposed change %d of %d: %s%s\n", n, of, edit.Visible(p.Path), kind)
	for _, line := range edit.Duplicates(p.Before, p.After) {
		fmt.Fprintf(s.out, "Warning: the note would have this line twice: %s\n", line)
	}
	fmt.Fprintf(s.out, "Why: %s\n\n%s\nApply it? [y/N] ", edit.Visible(strings.Join(p.Reasons, "; ")), edit.Diff(p.Before, p.After))
	answered := s.lines.Scan()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	reply := strings.ToLower(strings.TrimSpace(s.lines.Text()))
	if !answered || (reply != "y" && reply != "yes") {
		fmt.Fprintln(s.out, "Not saved.")
		s.talk.Tell("(I rejected your proposed change to " + p.Path + ", so it wasn't made.)")
		return s.lines.Err()
	}
	change, err := s.editor.Apply(p)
	if err != nil {
		fmt.Fprintln(s.out, err)
		s.talk.Tell("(Your proposed change to " + p.Path + " couldn't be saved.)")
		return nil
	}
	fmt.Fprintf(s.out, "Saved. To reverse it: vaultchat undo %s\n", change.ID)
	s.talk.Tell("(I approved your proposed change to " + p.Path + ", and it is saved.)")
	return s.resync()
}

// resync lets the next question see what was just saved.
func (s *session) resync() error {
	notes, err := vault.Load(s.editor.Root, s.editor.Exclude)
	if err != nil {
		return err
	}
	_, err = s.ix.Sync(notes)
	return err
}

// loop is a chat. A failed question is reported and the chat carries on.
func (s *session) loop(ctx context.Context) error {
	fmt.Fprintln(s.out, "Ask about your notes, or ask for a change. Press Ctrl-D to stop.")
	for {
		fmt.Fprint(s.out, "\n> ")
		if !s.lines.Scan() {
			fmt.Fprintln(s.out)
			return s.lines.Err()
		}
		question := strings.TrimSpace(s.lines.Text())
		if question == "" {
			continue
		}
		if err := s.ask(ctx, question); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			fmt.Fprintln(s.out, "That didn't work:", err)
		}
	}
}
