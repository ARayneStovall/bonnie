// Command vaultchat searches an Obsidian vault.
package main

import (
	"crypto/sha256"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/ARayneStovall/vaultChat/internal/index"
	"github.com/ARayneStovall/vaultChat/internal/vault"
)

const usage = `Usage:
  vaultchat index [--gaps]          update the index; --gaps lists links to missing notes
  vaultchat search [-n 10] <words>  find sections about something

Options for both:
  --vault <folder>   the vault (or set VAULTCHAT_VAULT)
  --exclude <list>   folders or files to leave out, separated by commas
                     (or set VAULTCHAT_EXCLUDE; default "CLAUDE.md,templates")
`

var errUsage = errors.New("usage")

func main() {
	err := run(os.Args[1:], os.Stdout)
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

func run(args []string, out io.Writer) error {
	if len(args) == 0 {
		return errUsage
	}
	cmd, args := args[0], args[1:]
	if cmd == "help" || cmd == "-h" || cmd == "--help" {
		return flag.ErrHelp
	}
	if cmd != "index" && cmd != "search" {
		return fmt.Errorf("unknown command %q (try: vaultchat help)", cmd)
	}

	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	fs.SetOutput(io.Discard) // errors are returned, and printed once by main
	root := fs.String("vault", os.Getenv("VAULTCHAT_VAULT"), "")
	exclude := fs.String("exclude", envOr("VAULTCHAT_EXCLUDE", "CLAUDE.md,templates"), "")
	var gaps *bool
	var limit *int
	if cmd == "index" {
		gaps = fs.Bool("gaps", false, "")
	} else {
		limit = fs.Int("n", 10, "")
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
	if cmd == "search" && *limit < 1 {
		return errors.New("-n must be at least 1")
	}

	// Every command updates the index first, so results are never stale.
	ix, changes, err := openAndSync(*root, strings.Split(*exclude, ","))
	if err != nil {
		return err
	}
	defer ix.Close()

	if cmd == "search" {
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
