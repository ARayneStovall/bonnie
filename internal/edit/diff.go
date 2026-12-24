package edit

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"
)

// Visible shows characters that a terminal would hide or act on as escapes,
// so that what is on screen is what will be written.
func Visible(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r != '\t' && r != '\n' && (unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == '\u2028' || r == '\u2029') {
			fmt.Fprintf(&b, `\u%04x`, r)
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

const around = 3 // unchanged lines shown on each side of a change

type line struct {
	op   byte // ' ', '-' or '+'
	text string
}

// Changed returns the lines a change takes out and puts in.
func Changed(before, after string) (removed, added []string) {
	for _, l := range compare(split(before), split(after)) {
		text := strings.TrimRight(l.text, "\r\n")
		switch l.op {
		case '-':
			removed = append(removed, text)
		case '+':
			added = append(added, text)
		}
	}
	return removed, added
}

// listMarker is a bullet or a number at the start of a line.
var listMarker = regexp.MustCompile(`^\s*(?:[-*+]|\d+[.)])\s+`)

// minRepeat keeps short lines, which repeat by nature, from being reported.
const minRepeat = 20

// Duplicates returns the added lines that the changed note now has more than
// once, ignoring list numbering, spacing and case. It is a warning for the
// user, not a reason to refuse: some notes repeat a line on purpose.
func Duplicates(before, after string) []string {
	key := func(s string) string {
		s = listMarker.ReplaceAllString(s, "")
		return strings.ToLower(strings.Join(strings.Fields(s), " "))
	}
	count := map[string]int{}
	for _, l := range split(after) {
		count[key(l)]++
	}
	_, added := Changed(before, after)
	var out []string
	for _, l := range added {
		if k := key(l); len(k) >= minRepeat && count[k] > 1 {
			out = append(out, Visible(strings.TrimSpace(l)))
			count[k] = 0 // report it once
		}
	}
	return out
}

// Diff shows the lines that differ, with a few around them.
func Diff(before, after string) string {
	// Windows line endings on both sides are noise; on one side they are a change.
	if crlfOnly(before) && crlfOnly(after) {
		before = strings.ReplaceAll(before, "\r\n", "\n")
		after = strings.ReplaceAll(after, "\r\n", "\n")
	}
	lines := compare(split(before), split(after))

	show := make([]bool, len(lines))
	for i, l := range lines {
		if l.op != ' ' {
			for j := max(0, i-around); j < min(len(lines), i+around+1); j++ {
				show[j] = true
			}
		}
	}
	var b strings.Builder
	oldLine, newLine, inHunk := 1, 1, false
	for i, l := range lines {
		if show[i] {
			if !inHunk {
				fmt.Fprintf(&b, "@@ line %d, was %d @@\n", newLine, oldLine)
			}
			text, complete := strings.CutSuffix(l.text, "\n")
			fmt.Fprintf(&b, "%c %s\n", l.op, Visible(text))
			if !complete {
				b.WriteString("  (no newline at the end of the file)\n")
			}
		}
		inHunk = show[i]
		if l.op != '+' {
			oldLine++
		}
		if l.op != '-' {
			newLine++
		}
	}
	return b.String()
}

func crlfOnly(s string) bool { return strings.Count(s, "\n") == strings.Count(s, "\r\n") }

func split(s string) []string {
	lines := strings.SplitAfter(s, "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

// compare finds the longest run of lines the two share, in order.
func compare(a, b []string) []line {
	start := 0
	for start < len(a) && start < len(b) && a[start] == b[start] {
		start++
	}
	end := 0
	for end < len(a)-start && end < len(b)-start && a[len(a)-1-end] == b[len(b)-1-end] {
		end++
	}
	var out []line
	add := func(op byte, lines []string) {
		for _, l := range lines {
			out = append(out, line{op, l})
		}
	}
	add(' ', a[:start])
	x, y := a[start:len(a)-end], b[start:len(b)-end]
	// best[i][j] is how many lines x[i:] and y[j:] share.
	best := make([][]int32, len(x)+1)
	for i := range best {
		best[i] = make([]int32, len(y)+1)
	}
	for i := len(x) - 1; i >= 0; i-- {
		for j := len(y) - 1; j >= 0; j-- {
			if x[i] == y[j] {
				best[i][j] = best[i+1][j+1] + 1
			} else {
				best[i][j] = max(best[i+1][j], best[i][j+1])
			}
		}
	}
	i, j := 0, 0
	for i < len(x) || j < len(y) {
		switch {
		case i < len(x) && j < len(y) && x[i] == y[j]:
			out = append(out, line{' ', x[i]})
			i, j = i+1, j+1
		case i < len(x) && (j == len(y) || best[i+1][j] >= best[i][j+1]):
			out = append(out, line{'-', x[i]})
			i++
		default:
			out = append(out, line{'+', y[j]})
			j++
		}
	}
	add(' ', a[len(a)-end:])
	return out
}
