package review

import (
	"path/filepath"
	"testing"
	"time"
)

func on(date string) time.Time {
	t, err := time.ParseInLocation(day, date, time.Local)
	if err != nil {
		panic(err)
	}
	return t.Add(20 * time.Hour) // an evening, to show that days count, not hours
}

func TestSchedule(t *testing.T) {
	var l List
	step := func(date, verdict string, want int) {
		t.Helper()
		got := 0
		if l, got = l.Record("n.md", "q?", verdict, on(date)); got != want {
			t.Fatalf("%s %s: again in %d, want %d", date, verdict, got, want)
		}
	}
	step("2026-03-01", "right", 0)
	if len(l) != 0 {
		t.Fatal("kept a question answered right first time")
	}
	step("2026-03-01", "missed", 1)
	if i := l[0]; i.IsDue(on("2026-03-01")) || !i.IsDue(on("2026-03-02").Add(-19*time.Hour)) {
		t.Fatalf("should be due from the next morning: %+v", i)
	}
	step("2026-03-02", "right", 3)
	step("2026-03-03", "right", 2) // early, so it keeps its date
	step("2026-03-09", "right", 7)
	step("2026-03-20", "partial", 1) // wrong again starts over
	if i := l[0]; i.Verdict != "partial" || i.Missed != "2026-03-20" || i.Step != 0 {
		t.Fatalf("%+v", i)
	}
	step("2026-03-21", "right", 3)
	step("2026-03-24", "right", 7)
	step("2026-03-31", "right", 0)
	if len(l) != 0 {
		t.Fatalf("still kept: %+v", l)
	}
}

func TestSaveAndLoad(t *testing.T) {
	file := filepath.Join(t.TempDir(), "sub", "r.json")
	if l, err := Load(file); err != nil || l != nil {
		t.Fatal(l, err)
	}
	l, _ := List(nil).Record("n.md", "q?", "missed", on("2026-03-01"))
	if err := Save(file, l); err != nil {
		t.Fatal(err)
	}
	got, err := Load(file)
	if item, ok := got.Find("n.md", "q?"); err != nil || !ok || item != l[0] {
		t.Fatal(got, err)
	}
}
