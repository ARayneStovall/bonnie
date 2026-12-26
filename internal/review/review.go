// Package review remembers the practice questions that weren't answered right,
// and says when to ask each again.
package review

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"time"
)

// gaps are the days until a question comes back: after a miss, then after each
// time it is answered right when due. After the last, it is dropped.
var gaps = []int{1, 3, 7}

const day = "2006-01-02"

// Item is one question waiting to be asked again. Days are in local time.
type Item struct {
	Path     string `json:"path"`
	Question string `json:"question"`
	Verdict  string `json:"verdict"` // of the last answer that wasn't right
	Missed   string `json:"missed"`  // the day of that answer
	Due      string `json:"due"`
	Step     int    `json:"step"` // which of gaps set Due
}

// IsDue reports whether it is time to ask.
func (i Item) IsDue(now time.Time) bool { return i.Due <= now.Format(day) }

// List is what is kept in the file.
type List []Item

// Find returns the item for a question.
func (l List) Find(path, question string) (Item, bool) {
	i := l.index(path, question)
	if i < 0 {
		return Item{}, false
	}
	return l[i], true
}

func (l List) index(path, question string) int {
	return slices.IndexFunc(l, func(i Item) bool { return i.Path == path && i.Question == question })
}

// Record notes how a question was answered. It returns the new list and in how
// many days the question comes back, or 0 if it won't.
func (l List) Record(path, question, verdict string, now time.Time) (List, int) {
	right := verdict == "right"
	at := l.index(path, question)
	item := Item{Path: path, Question: question}
	switch {
	case !right:
	case at < 0:
		return l, 0 // right first time, so there is nothing to remember
	case !l[at].IsDue(now):
		// Right again too soon doesn't show it has stuck.
		due, err := time.ParseInLocation(day, l[at].Due, now.Location())
		if err != nil {
			return l, 0
		}
		y, m, d := now.Date()
		today := time.Date(y, m, d, 0, 0, 0, 0, now.Location())
		return l, int(due.Sub(today).Hours()/24 + 0.5) // a day can be 23 or 25 hours
	case l[at].Step+1 >= len(gaps):
		return slices.Delete(slices.Clone(l), at, at+1), 0
	default:
		item = l[at]
		item.Step++
	}
	if !right {
		item.Verdict, item.Missed = verdict, now.Format(day)
	}
	days := gaps[item.Step]
	item.Due = now.AddDate(0, 0, days).Format(day)
	l = slices.Clone(l)
	if at < 0 {
		return append(l, item), days
	}
	l[at] = item
	return l, days
}

// Load reads the file. There being none yet is an empty list.
func Load(file string) (List, error) {
	data, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read practice results: %w", err)
	}
	var l List
	if err := json.Unmarshal(data, &l); err != nil {
		return nil, fmt.Errorf("read practice results in %s: %w", file, err)
	}
	return l, nil
}

// Save writes the file in one step. It holds note text, so only the user can
// read it.
func Save(file string, l List) error {
	data, err := json.MarshalIndent(l, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(file), "*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if err := errors.Join(err, f.Sync(), f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), file)
}
