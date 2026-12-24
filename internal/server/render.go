package server

import (
	"bytes"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// Note text and the model's answers are untrusted. goldmark leaves out raw
// HTML and javascript: links unless told otherwise, images become their
// description so nothing is fetched, and the page's security policy is a
// second guard. Never add html.WithUnsafe: it would let a note run code.

// markdown turns one document into HTML. resolve finds the note a [[link]]
// names. sources is how many citations an answer has; 0 for a note. skipped
// is added to line numbers, for the frontmatter that was cut off.
func markdown(source string, resolve func(string) (string, bool), sources, skipped int) (string, error) {
	md := goldmark.New(
		goldmark.WithExtensions(extension.GFM),
		goldmark.WithParserOptions(
			parser.WithInlineParsers(
				util.Prioritized(&wikiParser{}, 199), // before ordinary links
				util.Prioritized(&citeParser{sources}, 198),
			),
		),
		goldmark.WithRendererOptions(renderer.WithNodeRenderers(
			util.Prioritized(&nodes{resolve}, 100),
		)),
	)
	src := []byte(source)
	doc := md.Parser().Parse(text.NewReader(src))

	// Headings are marked with their line, so a citation can scroll to one.
	ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if h, ok := n.(*ast.Heading); ok && entering && h.Lines().Len() > 0 {
			line := skipped + 1 + bytes.Count(src[:h.Lines().At(0).Start], []byte("\n"))
			h.SetAttributeString("id", []byte("L"+strconv.Itoa(line)))
		}
		return ast.WalkContinue, nil
	})

	var out bytes.Buffer
	if err := md.Renderer().Render(&out, src, doc); err != nil {
		return "", fmt.Errorf("show markdown: %w", err)
	}
	return out.String(), nil
}

type wikiLink struct {
	ast.BaseInline
	target, heading, label string
}

var wikiKind = ast.NewNodeKind("WikiLink")

func (n *wikiLink) Kind() ast.NodeKind     { return wikiKind }
func (n *wikiLink) Dump(src []byte, l int) { ast.DumpHelper(n, src, l, nil, nil) }

var wikiRE = regexp.MustCompile(`^\[\[([^\[\]]+)\]\]`)

type wikiParser struct{}

func (*wikiParser) Trigger() []byte { return []byte{'['} }

func (*wikiParser) Parse(_ ast.Node, block text.Reader, _ parser.Context) ast.Node {
	line, _ := block.PeekLine()
	m := wikiRE.FindSubmatch(line)
	if m == nil {
		return nil
	}
	block.Advance(len(m[0]))
	inside, alias, _ := strings.Cut(string(m[1]), "|")
	inside = strings.TrimSuffix(inside, `\`) // tables write [[Note\|alias]]
	target, heading, _ := strings.Cut(inside, "#")
	n := &wikiLink{target: strings.TrimSuffix(strings.TrimSpace(target), ".md"), heading: strings.TrimSpace(heading), label: alias}
	if n.label == "" {
		n.label = inside
	}
	return n
}

type citation struct {
	ast.BaseInline
	n int
}

var citeKind = ast.NewNodeKind("Citation")

func (n *citation) Kind() ast.NodeKind     { return citeKind }
func (n *citation) Dump(src []byte, l int) { ast.DumpHelper(n, src, l, nil, nil) }

var citeRE = regexp.MustCompile(`^\[([0-9]{1,3})\]`)

type citeParser struct{ sources int }

func (*citeParser) Trigger() []byte { return []byte{'['} }

func (p *citeParser) Parse(_ ast.Node, block text.Reader, _ parser.Context) ast.Node {
	line, _ := block.PeekLine()
	m := citeRE.FindSubmatch(line)
	if m == nil || bytes.HasPrefix(line[len(m[0]):], []byte("(")) {
		return nil
	}
	n, err := strconv.Atoi(string(m[1]))
	if err != nil || n < 1 || n > p.sources {
		return nil
	}
	block.Advance(len(m[0]))
	return &citation{n: n}
}

// nodes renders wiki links, citations and images.
type nodes struct {
	resolve func(string) (string, bool)
}

func (r *nodes) RegisterFuncs(reg renderer.NodeRendererFuncRegisterer) {
	reg.Register(wikiKind, r.wiki)
	reg.Register(citeKind, r.cite)
	reg.Register(ast.KindImage, r.image)
}

func (r *nodes) wiki(w util.BufWriter, _ []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, nil
	}
	n := node.(*wikiLink)
	escape := func(s string) []byte { return util.EscapeHTML([]byte(s)) }
	path, found := "", n.target == "" // [[#Heading]] is in this note
	if n.target != "" {
		path, found = r.resolve(n.target)
	}
	if !found {
		fmt.Fprintf(w, `<span class="gap" title="No note yet">%s</span>`, escape(n.label))
		return ast.WalkContinue, nil
	}
	fmt.Fprintf(w, `<a href="#" class="wiki" data-note="%s" data-heading="%s">%s</a>`, escape(path), escape(n.heading), escape(n.label))
	return ast.WalkContinue, nil
}

func (r *nodes) cite(w util.BufWriter, _ []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if entering {
		n := node.(*citation).n
		fmt.Fprintf(w, `<a href="#" class="cite" data-source="%d">[%d]</a>`, n, n)
	}
	return ast.WalkContinue, nil
}

// image shows only the description, between brackets.
func (r *nodes) image(w util.BufWriter, _ []byte, _ ast.Node, entering bool) (ast.WalkStatus, error) {
	if entering {
		w.WriteString("[image: ")
	} else {
		w.WriteString("]")
	}
	return ast.WalkContinue, nil
}
