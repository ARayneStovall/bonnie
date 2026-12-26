// Command bonnie searches an Obsidian vault and answers questions about it.
package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"time"

	"github.com/ARayneStovall/bonnie/internal/chat"
	"github.com/ARayneStovall/bonnie/internal/eval"
	"github.com/ARayneStovall/bonnie/internal/gemini"
	"github.com/ARayneStovall/bonnie/internal/index"
	"github.com/ARayneStovall/bonnie/internal/vault"
)

const usage = `Usage:
  bonnie index [--gaps]          update the index; --gaps lists links to missing notes
  bonnie search [-n 10] <words>  find sections about something
  bonnie ask [question]          answer from your notes; with no question, start a chat
                                    (sends the notes it reads to Google's Gemini)
  bonnie serve [--port 8477]     open your notes and the chat in a web page,
                                    on this computer only (uses Gemini too)
  bonnie app [--setup]           open Bonnie in her own window (Mac); --setup
                                    asks for the vault and key again
  bonnie history                 list the changes you have approved
  bonnie undo [id]               reverse the newest change, or the one named
  bonnie eval [--answers] [file] score search on known questions (eval/questions.json);
                                    --answers also scores answers, through Gemini
                                    --edits scores proposed changes (eval/edits.json) instead,
                                    through Gemini, without saving any
                                    --practice scores practice feedback
                                    (eval/practice.json), through Gemini
                                    --pause 10s is the wait between Gemini questions

Options for all of them:
  --vault <folder>   the vault (or set BONNIE_VAULT)
  --exclude <list>   folders or files to leave out, separated by commas
                     (or set BONNIE_EXCLUDE; default "CLAUDE.md,templates")

ask, serve and eval with --answers, --edits or --practice need GEMINI_API_KEY. BONNIE_MODEL picks another Gemini model.
BONNIE_DEMOTE lists headings to rank lower in search, separated by commas.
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
		fmt.Fprintln(os.Stderr, "bonnie:", err)
		os.Exit(1)
	}
}

// newModel is replaced in tests, so they never call Gemini.
var newModel = func(ctx context.Context) (chat.Model, error) {
	return gemini.New(ctx, os.Getenv("GEMINI_API_KEY"), envOr("BONNIE_MODEL", gemini.DefaultModel), "")
}

func run(ctx context.Context, args []string, in io.Reader, out io.Writer) error {
	if exe, err := os.Executable(); err == nil && opensAsApp(exe, args) {
		return runApp(ctx, args)
	}
	if len(args) == 0 {
		return errUsage
	}
	cmd, args := args[0], args[1:]
	if cmd == "app" {
		return runApp(ctx, args)
	}
	if cmd == "help" || cmd == "-h" || cmd == "--help" {
		return flag.ErrHelp
	}
	if cmd != "index" && cmd != "search" && cmd != "ask" && cmd != "eval" && cmd != "history" && cmd != "undo" && cmd != "serve" {
		return fmt.Errorf("unknown command %q (try: bonnie help)", cmd)
	}

	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	fs.SetOutput(io.Discard) // errors are returned, and printed once by main
	root := fs.String("vault", os.Getenv("BONNIE_VAULT"), "")
	exclude := fs.String("exclude", envOr("BONNIE_EXCLUDE", "CLAUDE.md,templates"), "")
	var gaps, answers, edits, practice *bool
	var limit, port *int
	var pause *time.Duration
	switch cmd {
	case "index":
		gaps = fs.Bool("gaps", false, "")
	case "search":
		limit = fs.Int("n", 10, "")
	case "serve":
		port = fs.Int("port", 8477, "")
	case "eval":
		answers = fs.Bool("answers", false, "")
		edits = fs.Bool("edits", false, "")
		practice = fs.Bool("practice", false, "")
		pause = fs.Duration("pause", 10*time.Second, "")
	}
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *root == "" {
		return errors.New("which vault? Pass --vault <folder> or set BONNIE_VAULT")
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
	excluded := strings.Split(*exclude, ",")
	editor, err := newEditor(*root, excluded)
	if err != nil {
		return err
	}
	switch cmd {
	case "history":
		return history(out, editor)
	case "undo":
		if fs.NArg() > 1 {
			return errors.New("undo takes at most one id")
		}
		return undo(out, editor, fs.Arg(0))
	}
	ix, changes, err := openAndSync(*root, excluded)
	if err != nil {
		return err
	}
	defer ix.Close()
	demote(ix)

	switch cmd {
	case "serve":
		if fs.NArg() > 0 {
			return fmt.Errorf("serve doesn't take %q", fs.Arg(0))
		}
		return serve(ctx, out, ix, editor, *port)
	case "ask":
		model, err := newModel(ctx)
		if err != nil {
			return err
		}
		talk := chat.New(model, ix)
		talk.AllowEdits(editor)
		if in == nil {
			in = strings.NewReader("")
		}
		// One reader for questions and for yes or no, so neither loses input.
		lines := bufio.NewScanner(in)
		lines.Buffer(nil, 1<<20)
		s := &session{talk: talk, editor: editor, ix: ix, lines: lines, out: out}
		if fs.NArg() > 0 {
			return s.ask(ctx, strings.Join(fs.Args(), " "))
		}
		return s.loop(ctx)
	case "eval":
		if *edits && *answers || *practice && (*edits || *answers) {
			return errors.New("run --answers, --edits and --practice separately")
		}
		if *practice {
			file := filepath.Join("eval", "practice.json")
			if fs.NArg() > 0 {
				file = fs.Arg(0)
			}
			cases, err := eval.LoadPractice(file, ix)
			if err != nil {
				return err
			}
			return evalPractice(ctx, out, ix, cases, *pause)
		}
		if *edits {
			file := filepath.Join("eval", "edits.json")
			if fs.NArg() > 0 {
				file = fs.Arg(0)
			}
			cases, err := eval.LoadEdits(file, ix)
			if err != nil {
				return err
			}
			return evalEdits(ctx, out, ix, editor, cases, *pause)
		}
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

// demote ranks some headings lower in search.
func demote(ix *index.Index) {
	for _, h := range strings.Split(envOr("BONNIE_DEMOTE", "Questions to test myself,Related,How I checked it"), ",") {
		ix.Demote = append(ix.Demote, strings.TrimSpace(h))
	}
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

// dataDir is where the program keeps its own files, outside any vault. On a
// Mac that is ~/Library/Application Support/bonnie.
func dataDir() (string, error) {
	if dir := os.Getenv("BONNIE_DATA"); dir != "" {
		return dir, nil
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(base, "bonnie")
	// The app was called vaultchat. Keep its index and undo history.
	if _, err := os.Stat(dir); errors.Is(err, fs.ErrNotExist) {
		if err := os.Rename(filepath.Join(base, "vaultchat"), dir); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return "", fmt.Errorf("move the old vaultchat data: %w", err)
		}
	}
	return dir, nil
}

// indexFile gives each vault its own index.
func indexFile(root string) (string, error) {
	dir, err := dataDir()
	if err != nil {
		return "", err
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
