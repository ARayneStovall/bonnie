// Command vaultchat searches an Obsidian vault and answers questions about it.
package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"time"

	"github.com/ARayneStovall/vaultChat/internal/chat"
	"github.com/ARayneStovall/vaultChat/internal/eval"
	"github.com/ARayneStovall/vaultChat/internal/gemini"
	"github.com/ARayneStovall/vaultChat/internal/index"
	"github.com/ARayneStovall/vaultChat/internal/vault"
)

const usage = `Usage:
  vaultchat index [--gaps]          update the index; --gaps lists links to missing notes
  vaultchat search [-n 10] <words>  find sections about something
  vaultchat ask [question]          answer from your notes; with no question, start a chat
                                    (sends the notes it reads to Google's Gemini)
  vaultchat eval [--answers] [file] score search on known questions (eval/questions.json);
                                    --answers also scores answers, through Gemini
                                    --pause 10s is the wait between those questions

Options for all of them:
  --vault <folder>   the vault (or set VAULTCHAT_VAULT)
  --exclude <list>   folders or files to leave out, separated by commas
                     (or set VAULTCHAT_EXCLUDE; default "CLAUDE.md,templates")

ask and eval --answers need GEMINI_API_KEY. VAULTCHAT_MODEL picks another Gemini model.
VAULTCHAT_DEMOTE lists headings to rank lower in search, separated by commas.
Settings can also go in a file called .env in the current folder.
`

var errUsage = errors.New("usage")

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	err := loadDotEnv(".env")
	if err == nil {
		err = run(ctx, os.Args[1:], os.Stdin, os.Stdout)
	}
	switch {
	case err == nil, errors.Is(err, flag.ErrHelp):
		if err != nil {
			fmt.Print(usage)
		}
	case errors.Is(err, errUsage):
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	default:
		fmt.Fprintln(os.Stderr, "vaultchat:", err)
		os.Exit(1)
	}
}

// newModel is replaced in tests, so they never call Gemini.
var newModel = func(ctx context.Context) (chat.Model, error) {
	return gemini.New(ctx, os.Getenv("GEMINI_API_KEY"), envOr("VAULTCHAT_MODEL", gemini.DefaultModel), "")
}

func run(ctx context.Context, args []string, in io.Reader, out io.Writer) error {
	if len(args) == 0 {
		return errUsage
	}
	cmd, args := args[0], args[1:]
	if cmd == "help" || cmd == "-h" || cmd == "--help" {
		return flag.ErrHelp
	}
	if cmd != "index" && cmd != "search" && cmd != "ask" && cmd != "eval" {
		return fmt.Errorf("unknown command %q (try: vaultchat help)", cmd)
	}

	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	fs.SetOutput(io.Discard) // errors are returned, and printed once by main
	root := fs.String("vault", os.Getenv("VAULTCHAT_VAULT"), "")
	exclude := fs.String("exclude", envOr("VAULTCHAT_EXCLUDE", "CLAUDE.md,templates"), "")
	var gaps, answers *bool
	var limit *int
	var pause *time.Duration
	switch cmd {
	case "index":
		gaps = fs.Bool("gaps", false, "")
	case "search":
		limit = fs.Int("n", 10, "")
	case "eval":
		answers = fs.Bool("answers", false, "")
		pause = fs.Duration("pause", 10*time.Second, "")
	}
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *root == "" {
		return errors.New("which vault? Pass --vault <folder> or set VAULTCHAT_VAULT")
	}
	if cmd == "index" && fs.NArg() > 0 {
		return fmt.Errorf("index doesn't take %q", fs.Arg(0))
	}
	if cmd == "eval" && fs.NArg() > 1 {
		return errors.New("eval takes one file; options go before it")
	}
	if cmd == "search" && *limit < 1 {
		return errors.New("-n must be at least 1")
	}

	// Every command updates the index first, so results are never stale.
	ix, changes, err := openAndSync(*root, strings.Split(*exclude, ","))
	if err != nil {
		return err
	}
	defer ix.Close()
	for _, h := range strings.Split(envOr("VAULTCHAT_DEMOTE", "Questions to test myself,Related,How I checked it"), ",") {
		ix.Demote = append(ix.Demote, strings.TrimSpace(h))
	}

	switch cmd {
	case "ask":
		model, err := newModel(ctx)
		if err != nil {
			return err
		}
		talk := chat.New(model, ix)
		if fs.NArg() > 0 {
			return ask(ctx, out, talk, strings.Join(fs.Args(), " "))
		}
		return askLoop(ctx, in, out, talk)
	case "eval":
		file := filepath.Join("eval", "questions.json")
		if fs.NArg() > 0 {
			file = fs.Arg(0)
		}
		suite, err := eval.Load(file, ix)
		if err != nil {
			return err
		}
		if err := evalSearch(out, ix, suite); err != nil || !*answers {
			return err
		}
		return evalAnswers(ctx, out, ix, suite, *pause)
	case "search":
		return search(out, ix, strings.Join(fs.Args(), " "), *limit)
	}
	fmt.Fprintf(out, "%d notes: %d added, %d updated, %d removed, %d unchanged\n",
		changes.Added+changes.Updated+changes.Unchanged,
		changes.Added, changes.Updated, changes.Removed, changes.Unchanged)
	if *gaps {
		return printGaps(out, ix)
	}
	return nil
}

func openAndSync(root string, exclude []string) (*index.Index, index.Changes, error) {
	var none index.Changes
	notes, err := vault.Load(root, exclude)
	if err != nil {
		return nil, none, err
	}
	file, err := indexFile(root)
	if err != nil {
		return nil, none, err
	}
	ix, err := index.Open(file)
	if err != nil {
		return nil, none, err
	}
	changes, err := ix.Sync(notes)
	if err != nil {
		ix.Close()
		return nil, none, fmt.Errorf("update index: %w", err)
	}
	return ix, changes, nil
}

// indexFile gives each vault its own index, kept outside the vault. On a Mac
// that is in ~/Library/Application Support/vaultchat.
func indexFile(root string) (string, error) {
	dir := os.Getenv("VAULTCHAT_DATA")
	if dir == "" {
		base, err := os.UserConfigDir()
		if err != nil {
			return "", err
		}
		dir = filepath.Join(base, "vaultchat")
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	if abs, err = filepath.EvalSymlinks(abs); err != nil {
		return "", err
	}
	id := sha256.Sum256([]byte(abs))
	return filepath.Join(dir, fmt.Sprintf("index-%x.db", id[:6])), nil
}

func search(out io.Writer, ix *index.Index, query string, limit int) error {
	results, err := ix.Search(query, limit)
	if err != nil {
		return err
	}
	if len(results) == 0 {
		fmt.Fprintln(out, "No matches.")
	}
	for i, r := range results {
		title := r.Name
		if r.Heading != "" && r.Heading != r.Name {
			title += " > " + r.Heading
		}
		fmt.Fprintf(out, "%d. %s\n   %s:%d\n   %s\n\n", i+1, title, r.Path, r.Line, r.Snippet)
	}
	return nil
}

func printGaps(out io.Writer, ix *index.Index) error {
	gaps, err := ix.Gaps()
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "\n%d missing notes are linked to:\n", len(gaps))
	for _, g := range gaps {
		fmt.Fprintf(out, "  %s (from %s)\n", g.Target, strings.Join(g.From, ", "))
	}
	return nil
}

func envOr(name, fallback string) string {
	if v, ok := os.LookupEnv(name); ok {
		return v
	}
	return fallback
}

func ask(ctx context.Context, out io.Writer, talk *chat.Conversation, question string) error {
	answer, err := talk.Ask(ctx, question)
	if err != nil {
		return err
	}
	if answer.NotCovered {
		fmt.Fprintln(out, "Your notes don't seem to cover this.")
	}
	if answer.Text != "" {
		fmt.Fprintln(out, answer.Text)
	}
	if answer.Unverified {
		fmt.Fprintln(out, "\nWarning: this answer isn't properly backed by your notes. Check it before relying on it.")
	}
	if len(answer.Sources) > 0 {
		fmt.Fprintln(out, "\nSources:")
	}
	for i, s := range answer.Sources {
		title := s.Name
		if s.Heading != "" && s.Heading != s.Name {
			title += " > " + s.Heading
		}
		fmt.Fprintf(out, "  [%d] %s (%s:%d)\n", i+1, title, s.Path, s.Line)
	}
	return nil
}

// askLoop is a chat. A failed question is reported and the chat carries on.
func askLoop(ctx context.Context, in io.Reader, out io.Writer, talk *chat.Conversation) error {
	fmt.Fprintln(out, "Ask about your notes. Press Ctrl-D to stop.")
	lines := bufio.NewScanner(in)
	lines.Buffer(nil, 1<<20)
	for {
		fmt.Fprint(out, "\n> ")
		if !lines.Scan() {
			fmt.Fprintln(out)
			return lines.Err()
		}
		if strings.TrimSpace(lines.Text()) == "" {
			continue
		}
		if err := ask(ctx, out, talk, lines.Text()); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			fmt.Fprintln(out, "That didn't work:", err)
		}
	}
}
