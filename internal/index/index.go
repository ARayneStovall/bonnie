// Package index keeps a searchable copy of a vault in SQLite. It only holds
// what can be rebuilt from the notes, so the file is always safe to delete.
package index

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"unicode"

	_ "modernc.org/sqlite" // registers the "sqlite" driver

	"github.com/ARayneStovall/vaultChat/internal/vault"
)

// schemaVersion must go up whenever the tables or vault.Parse change, so that
// indexes made by an older build are rebuilt instead of trusted.
const schemaVersion = 1

const schema = `
CREATE TABLE notes (path TEXT PRIMARY KEY, name TEXT NOT NULL, hash TEXT NOT NULL);
CREATE TABLE links (path TEXT NOT NULL, target TEXT NOT NULL, line INTEGER NOT NULL);
CREATE INDEX links_path ON links(path);
CREATE VIRTUAL TABLE sections USING fts5(
	name, trail, tags, body, path UNINDEXED, heading UNINDEXED, line UNINDEXED,
	tokenize = 'porter unicode61'
);`

// Index is an open index file.
type Index struct {
	db *sql.DB

	// Demote lists headings that Search ranks lower, ignoring case. They are
	// for sections that repeat a note's words without explaining anything,
	// such as self-test questions.
	Demote []string
}

// Open opens the index at file, creating it if needed.
func Open(file string) (*Index, error) {
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return nil, fmt.Errorf("open index: %w", err)
	}
	dsn := url.URL{Scheme: "file", Path: file, RawQuery: "_pragma=busy_timeout(5000)&_txlock=immediate"}
	db, err := sql.Open("sqlite", dsn.String())
	if err != nil {
		return nil, fmt.Errorf("open index: %w", err)
	}
	ix := &Index{db: db}
	if err := ix.prepare(); err != nil {
		db.Close()
		return nil, fmt.Errorf("open index %s: %w", file, err)
	}
	return ix, nil
}

// Close closes the index file.
func (ix *Index) Close() error { return ix.db.Close() }

func (ix *Index) prepare() error {
	tx, err := ix.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var version int
	if err := tx.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil {
		return err
	}
	if version == schemaVersion {
		return nil
	}
	for _, stmt := range []string{
		`DROP TABLE IF EXISTS notes`, `DROP TABLE IF EXISTS links`, `DROP TABLE IF EXISTS sections`,
		schema, fmt.Sprintf(`PRAGMA user_version = %d`, schemaVersion),
	} {
		if _, err := tx.Exec(stmt); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Changes counts what one Sync did.
type Changes struct{ Added, Updated, Removed, Unchanged int }

// Sync makes the index match notes. Only notes whose contents changed are
// parsed again, and notes missing from the list are removed.
func (ix *Index) Sync(notes []vault.Note) (Changes, error) {
	var ch Changes
	tx, err := ix.db.Begin()
	if err != nil {
		return ch, err
	}
	defer tx.Rollback()

	old := map[string]string{}
	rows, err := tx.Query(`SELECT path, hash FROM notes`)
	if err != nil {
		return ch, err
	}
	defer rows.Close()
	for rows.Next() {
		var p, hash string
		if err := rows.Scan(&p, &hash); err != nil {
			return ch, err
		}
		old[p] = hash
	}
	if err := rows.Err(); err != nil {
		return ch, err
	}

	for _, n := range notes {
		hash, known := old[n.Path]
		delete(old, n.Path)
		switch {
		case known && hash == n.Hash:
			ch.Unchanged++
			continue
		case known:
			ch.Updated++
			if err := remove(tx, n.Path); err != nil {
				return ch, err
			}
		default:
			ch.Added++
		}
		if err := add(tx, n); err != nil {
			return ch, fmt.Errorf("index %s: %w", n.Path, err)
		}
	}
	for p := range old {
		ch.Removed++
		if err := remove(tx, p); err != nil {
			return ch, err
		}
	}
	return ch, tx.Commit()
}

func remove(tx *sql.Tx, notePath string) error {
	for _, table := range []string{"notes", "links", "sections"} {
		if _, err := tx.Exec(`DELETE FROM `+table+` WHERE path = ?`, notePath); err != nil {
			return err
		}
	}
	return nil
}

func add(tx *sql.Tx, n vault.Note) error {
	parsed := vault.Parse(n.Text)
	if _, err := tx.Exec(`INSERT INTO notes (path, name, hash) VALUES (?, ?, ?)`, n.Path, n.Name, n.Hash); err != nil {
		return err
	}
	tags := strings.Join(parsed.Tags, " ")
	for _, s := range parsed.Sections {
		if _, err := tx.Exec(`INSERT INTO sections (name, trail, tags, body, path, heading, line) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			n.Name, s.Trail, tags, s.Body, n.Path, s.Heading, s.Line); err != nil {
			return err
		}
	}
	for _, l := range parsed.Links {
		if _, err := tx.Exec(`INSERT INTO links (path, target, line) VALUES (?, ?, ?)`, n.Path, l.Target, l.Line); err != nil {
			return err
		}
	}
	return nil
}

// Result is one matching section.
type Result struct {
	Path    string
	Name    string
	Heading string
	Line    int
	Snippet string
}

// ErrEmptyQuery means the query had no letters or digits to search for.
var ErrEmptyQuery = errors.New("nothing to search for")

// Search returns the best matching sections, best first. A section doesn't
// need every word, but rarer words and words in titles count for more.
func (ix *Index) Search(query string, limit int) ([]Result, error) {
	match := matchQuery(query)
	if match == "" {
		return nil, ErrEmptyQuery
	}
	demote, err := json.Marshal(ix.Demote)
	if err != nil {
		return nil, fmt.Errorf("search: %w", err)
	}
	// The weights follow the column order: name, trail, tags, body. Scores are
	// negative and lowest is best, so halving one moves it down.
	rows, err := ix.db.Query(`
		SELECT path, name, heading, line, snippet(sections, 3, '', '', '…', 24)
		FROM sections WHERE sections MATCH ?
		ORDER BY bm25(sections, 4, 4, 2, 1) *
			CASE WHEN heading COLLATE NOCASE IN (SELECT value FROM json_each(?)) THEN 0.5 ELSE 1 END,
			path, line LIMIT ?`, match, string(demote), limit)
	if err != nil {
		return nil, fmt.Errorf("search: %w", err)
	}
	defer rows.Close()
	var out []Result
	for rows.Next() {
		var r Result
		if err := rows.Scan(&r.Path, &r.Name, &r.Heading, &r.Line, &r.Snippet); err != nil {
			return nil, fmt.Errorf("search: %w", err)
		}
		r.Snippet = strings.Join(strings.Fields(r.Snippet), " ")
		out = append(out, r)
	}
	return out, rows.Err()
}

// matchQuery turns what a person typed into an FTS5 query. Each word is
// quoted, so punctuation and words like AND or NOT have no special meaning.
func matchQuery(query string) string {
	words := strings.FieldsFunc(query, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r) && !unicode.IsMark(r)
	})
	for i, w := range words {
		words[i] = `"` + w + `"`
	}
	return strings.Join(words, " OR ")
}

// Gap is a link target that has no note yet.
type Gap struct {
	Target string
	From   []string // paths of the notes that link to it
}

// Gaps lists links to notes that don't exist, most linked first. Like
// Obsidian, it ignores case and accepts a note's name or its path.
func (ix *Index) Gaps() ([]Gap, error) {
	exists := map[string]bool{}
	rows, err := ix.db.Query(`SELECT path, name FROM notes`)
	if err != nil {
		return nil, fmt.Errorf("find gaps: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var p, name string
		if err := rows.Scan(&p, &name); err != nil {
			return nil, fmt.Errorf("find gaps: %w", err)
		}
		exists[strings.ToLower(name)] = true
		exists[strings.ToLower(strings.TrimSuffix(p, path.Ext(p)))] = true
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("find gaps: %w", err)
	}

	links, err := ix.db.Query(`SELECT DISTINCT target, path FROM links ORDER BY path, target`)
	if err != nil {
		return nil, fmt.Errorf("find gaps: %w", err)
	}
	defer links.Close()
	found := map[string]*Gap{}
	for links.Next() {
		var target, from string
		if err := links.Scan(&target, &from); err != nil {
			return nil, fmt.Errorf("find gaps: %w", err)
		}
		key := strings.ToLower(target)
		if exists[key] {
			continue
		}
		g := found[key]
		if g == nil {
			g = &Gap{Target: target}
			found[key] = g
		}
		if len(g.From) == 0 || g.From[len(g.From)-1] != from {
			g.From = append(g.From, from)
		}
	}
	if err := links.Err(); err != nil {
		return nil, fmt.Errorf("find gaps: %w", err)
	}

	gaps := make([]Gap, 0, len(found))
	for _, g := range found {
		gaps = append(gaps, *g)
	}
	sort.Slice(gaps, func(i, j int) bool {
		if len(gaps[i].From) != len(gaps[j].From) {
			return len(gaps[i].From) > len(gaps[j].From)
		}
		return gaps[i].Target < gaps[j].Target
	})
	return gaps, nil
}
