package vault

import (
	"regexp"
	"strings"
)

// Section is the text under one heading, up to the next heading of any level.
// Text before the first heading becomes a section with an empty Heading.
type Section struct {
	Heading string // the heading's own text, e.g. "Collisions"
	Trail   string // the headings above it too, e.g. "Hash Table > Collisions"
	Line    int    // 1-based line in the file where the section starts
	Body    string
}

// Link is a [[wiki link]]. Target has no alias, heading or ".md".
type Link struct {
	Target string
	Line   int
}

// Parsed is what Parse finds in one note.
type Parsed struct {
	Tags     []string
	Sections []Section
	Links    []Link
}

var (
	headingRE   = regexp.MustCompile(`^ {0,3}(#{1,6})(?:[ \t]+(.*))?$`)
	closingRE   = regexp.MustCompile(`(^|[ \t]+)#+[ \t]*$`)
	fenceRE     = regexp.MustCompile("^[ \t>]*(?:(?:[-*+]|[0-9]+[.)])[ \t]+)?(`{3,}|~{3,})(.*)$")
	linkRE      = regexp.MustCompile(`\[\[([^\[\]]+)\]\]`)
	inlineTagRE = regexp.MustCompile(`(?:^|[\s(])#([\p{L}_][\p{L}\p{N}_/-]*)`)
	tagKeyRE    = regexp.MustCompile(`^tags?:(.*)$`)
)

// Parse reads one markdown note. Headings, links and tags inside code are
// left alone: "# comment" in a Python block is not a heading, and [[1, 2]] in
// a JavaScript example is not a link.
func Parse(text string) Parsed {
	text = strings.TrimPrefix(text, "\ufeff")
	text = strings.ReplaceAll(text, "\r\n", "\n")
	lines := strings.Split(text, "\n")

	var out Parsed
	seenTag := map[string]bool{}
	addTag := func(tag string) {
		tag = strings.TrimPrefix(strings.Trim(strings.TrimSpace(tag), `"'`), "#")
		key := strings.ToLower(tag)
		if tag != "" && !seenTag[key] {
			seenTag[key] = true
			out.Tags = append(out.Tags, tag)
		}
	}

	start := frontmatterEnd(lines)
	for _, tag := range frontmatterTags(lines[:start]) {
		addTag(tag)
	}

	var trail [6]string // trail[n] is the current heading of level n+1
	cur := Section{Line: start + 1}
	var body []string
	flush := func() {
		cur.Body = strings.TrimSpace(strings.Join(body, "\n"))
		if cur.Heading != "" || cur.Body != "" {
			out.Sections = append(out.Sections, cur)
		}
		body = nil
	}

	fence := "" // the marker that opened the current code block, if any
	for i := start; i < len(lines); i++ {
		line := lines[i]
		if m := fenceRE.FindStringSubmatch(line); m != nil {
			marker, rest := m[1], m[2]
			switch {
			case fence == "" && !(marker[0] == '`' && strings.Contains(rest, "`")):
				fence = marker
				body = append(body, line)
				continue
			case fence != "" && marker[0] == fence[0] && len(marker) >= len(fence) && strings.TrimSpace(rest) == "":
				fence = ""
				body = append(body, line)
				continue
			}
		}
		if fence != "" {
			body = append(body, line)
			continue
		}

		prose := blankInlineCode(line)
		for _, m := range linkRE.FindAllStringSubmatch(prose, -1) {
			if target := linkTarget(m[1]); target != "" {
				out.Links = append(out.Links, Link{Target: target, Line: i + 1})
			}
		}
		for _, m := range inlineTagRE.FindAllStringSubmatch(linkRE.ReplaceAllString(prose, ""), -1) {
			addTag(m[1])
		}

		if m := headingRE.FindStringSubmatch(line); m != nil {
			flush()
			level := len(m[1])
			heading := strings.TrimSpace(closingRE.ReplaceAllString(m[2], ""))
			trail[level-1] = heading
			clear(trail[level:])
			var parts []string
			for _, h := range trail[:level] {
				if h != "" {
					parts = append(parts, h)
				}
			}
			cur = Section{Heading: heading, Trail: strings.Join(parts, " > "), Line: i + 1}
			continue
		}
		body = append(body, line)
	}
	flush()
	return out
}

// Body splits a note into its frontmatter and the rest. skipped is how many
// lines came before the rest, so its line numbers can be matched to the file.
func Body(text string) (rest string, skipped int) {
	text = strings.ReplaceAll(strings.TrimPrefix(text, "\ufeff"), "\r\n", "\n")
	lines := strings.Split(text, "\n")
	skipped = frontmatterEnd(lines)
	return strings.Join(lines[skipped:], "\n"), skipped
}

// frontmatterEnd returns the index of the first line after the frontmatter,
// or 0 when there is none (including when it is never closed).
func frontmatterEnd(lines []string) int {
	if strings.TrimRight(lines[0], " \t") != "---" {
		return 0
	}
	for i := 1; i < len(lines); i++ {
		if strings.TrimRight(lines[i], " \t") == "---" {
			return i + 1
		}
	}
	return 0
}

// frontmatterTags reads the three ways Obsidian writes tags: [a, b], a bare
// "a, b", and a list with one "- a" per line.
func frontmatterTags(lines []string) []string {
	var tags []string
	for i, line := range lines {
		m := tagKeyRE.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		value := strings.TrimSpace(m[1])
		if value != "" {
			value = strings.TrimSuffix(strings.TrimPrefix(value, "["), "]")
			tags = append(tags, strings.Split(value, ",")...)
			continue
		}
		for _, next := range lines[i+1:] {
			item, ok := strings.CutPrefix(strings.TrimSpace(next), "- ")
			if !ok {
				break
			}
			tags = append(tags, item)
		}
	}
	return tags
}

// blankInlineCode replaces `code` with spaces so nothing inside it is read as
// a link or tag. As in markdown, a run of backticks closes on a run of the
// same length, and an unmatched run is ordinary text.
func blankInlineCode(line string) string {
	out := []byte(line)
	for i := 0; i < len(line); {
		if line[i] != '`' {
			i++
			continue
		}
		n := runLength(line, i)
		end := -1
		for j := i + n; j < len(line); {
			if line[j] != '`' {
				j++
				continue
			}
			m := runLength(line, j)
			if m == n {
				end = j + m
				break
			}
			j += m
		}
		if end < 0 {
			i += n
			continue
		}
		for k := i; k < end; k++ {
			out[k] = ' '
		}
		i = end
	}
	return string(out)
}

func runLength(s string, i int) int {
	n := 0
	for i+n < len(s) && s[i+n] == '`' {
		n++
	}
	return n
}

// linkTarget strips the alias, heading and extension from a link's inside.
// It returns "" for a link to a heading in the same note, like [[#Setup]].
func linkTarget(inside string) string {
	target, _, _ := strings.Cut(inside, "|")
	target = strings.TrimSuffix(target, `\`) // tables write [[Note\|alias]]
	target, _, _ = strings.Cut(target, "#")
	return strings.TrimSuffix(strings.TrimSpace(target), ".md")
}
