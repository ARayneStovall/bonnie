// Package edit turns what a model asks for into a checked proposal, and
// applies or undoes it. Nothing is written until Apply.
package edit

import (
	"errors"
	"fmt"
	"io/fs"
	"path"
	"strings"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"

	"github.com/ARayneStovall/bonnie/internal/vault"
)

// Editor changes one vault.
type Editor struct {
	Root    string
	Exclude []string
	History string // folder for undo records, outside the vault
}

// Proposal is one change to one note, not yet made.
type Proposal struct {
	Path, Before, After string
	Create              bool // the note doesn't exist yet
	Reasons             []string
}

// Source returns a note's exact text.
func (e Editor) Source(notePath string) (string, error) {
	return vault.ReadNote(e.Root, notePath, e.Exclude)
}

// Rewrite makes a proposal from the user's own edit of a whole note. was is the
// hash of the text they started from, so a save made since then in another app
// is never written over. The text is theirs, so frontmatter isn't checked.
func (e Editor) Rewrite(notePath, was, text string) (Proposal, error) {
	var none Proposal
	now, err := e.Source(notePath)
	switch {
	case errors.Is(err, fs.ErrNotExist) || (err == nil && vault.Hash(now) != was):
		return none, fmt.Errorf("%w: %s", vault.ErrChanged, notePath)
	case err != nil:
		return none, err
	case !utf8.ValidString(now):
		return none, errors.New("the note isn't UTF-8 text, so saving it here could damage it")
	case !utf8.ValidString(text) || strings.ContainsRune(text, 0):
		return none, errors.New("the text has bytes that don't belong in a note")
	}
	return Proposal{Path: notePath, Before: now, After: lineEndings(now, text), Reasons: []string{"Edited by hand"}}, nil
}

// maxStyle limits how much of the vault's writing rules is sent to the model.
const maxStyle = 8000

// Style returns the vault's CLAUDE.md, or "" if it has none. It is read for
// its writing rules even though it is normally left out of the index.
func (e Editor) Style() string {
	text, err := vault.ReadNote(e.Root, "CLAUDE.md", nil)
	if err != nil {
		return ""
	}
	if len(text) > maxStyle {
		text = strings.ToValidUTF8(text[:maxStyle], "")
	}
	return text
}

// Edit proposes replacing old with new. pending is an earlier proposal for the
// same note that the change builds on, or nil.
func (e Editor) Edit(pending *Proposal, notePath, old, new, reason string) (Proposal, error) {
	var none, p Proposal
	if pending != nil {
		p = *pending
	} else {
		text, err := e.Source(notePath)
		if err != nil {
			return none, err
		}
		p = Proposal{Path: notePath, Before: text, After: text}
	}
	old, new = lineEndings(p.After, old), lineEndings(p.After, new)
	switch at := strings.Index(p.After, old); {
	case old == "":
		return none, errors.New("old_text is empty; give the text to replace")
	case old == new:
		return none, errors.New("old_text and new_text are the same")
	case at < 0:
		return none, errors.New("old_text isn't in the note; read its source and copy the text exactly")
	case at != strings.LastIndex(p.After, old):
		return none, errors.New("old_text is in the note more than once; include more of the lines around it")
	default:
		next := p.After[:at] + new + p.After[at+len(old):]
		if err := check(p.After, next); err != nil {
			return none, err
		}
		p.After = next
	}
	p.Reasons = append(p.Reasons[:len(p.Reasons):len(p.Reasons)], reason)
	return p, nil
}

// New proposes a note that doesn't exist yet.
func (e Editor) New(notePath, text, reason string) (Proposal, error) {
	var none Proposal
	if strings.ContainsAny(path.Base(notePath), `[]#^|:`) {
		return none, errors.New("a note name can't contain [ ] # ^ | or :")
	}
	_, err := e.Source(notePath)
	if err == nil {
		return none, errors.New("that note already exists; use propose_edit")
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return none, err
	}
	if strings.TrimSpace(text) == "" {
		return none, errors.New("the note has no text")
	}
	if !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	if err := check("", text); err != nil {
		return none, err
	}
	return Proposal{Path: notePath, After: text, Create: true, Reasons: []string{reason}}, nil
}

// lineEndings gives text the same line endings as the note it goes into.
func lineEndings(note, text string) string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	if strings.Contains(note, "\r\n") {
		text = strings.ReplaceAll(text, "\n", "\r\n")
	}
	return text
}

// check refuses text that would damage the note: bad bytes, or properties
// (frontmatter) that Obsidian could no longer read.
func check(before, after string) error {
	if !utf8.ValidString(after) || strings.ContainsRune(after, 0) {
		return errors.New("the text has bytes that don't belong in a note")
	}
	hadBlock, hadErr := frontmatter(before)
	hasBlock, hasErr := frontmatter(after)
	switch {
	case hadErr != nil: // it was already broken, so don't block the edit
		return nil
	case hadBlock && !hasBlock:
		return errors.New("that would remove the note's frontmatter")
	case hasErr != nil:
		return fmt.Errorf("that would break the note's frontmatter: %w", hasErr)
	}
	return nil
}

// frontmatter reports whether text opens with a --- block, and whether that
// block is closed and readable.
func frontmatter(text string) (bool, error) {
	text = strings.ReplaceAll(strings.TrimPrefix(text, "\ufeff"), "\r\n", "\n")
	lines := strings.Split(text, "\n")
	if strings.TrimRight(lines[0], " \t") != "---" {
		return false, nil
	}
	for i := 1; i < len(lines); i++ {
		if strings.TrimRight(lines[i], " \t") == "---" {
			var properties map[string]any
			return true, yaml.Unmarshal([]byte(strings.Join(lines[1:i], "\n")), &properties)
		}
	}
	return true, errors.New("it is never closed with ---")
}
