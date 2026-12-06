// Package markdown renders user-written markdown (GFM) to safe HTML, with
// mentions (@[Name](user:<id>)) and references (such as task keys) resolved
// per viewer. Raw HTML is never rendered, links are limited to http, https,
// mailto and relative URLs, and images to configured origins. See ADR-0019.
package markdown

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"html"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// Person is how a mentioned user is shown.
type Person struct {
	Name string
	// URL links the mention; empty renders it without a link.
	URL string
}

// Link is how a reference is shown.
type Link struct {
	URL   string
	Title string
}

// Resolvers look up mentions and references for the viewer in ctx. Each is
// called at most once per Render, with every id or reference in the text.
// Leaving something out of the result means unknown or not visible: a
// mention then shows its stored name without a link, a reference plain text.
type Resolvers struct {
	People     func(ctx context.Context, ids []string) (map[string]Person, error)
	References func(ctx context.Context, refs []string) (map[string]Link, error)
}

// Reference is a pattern for references in text, such as task keys. A match
// counts only on word boundaries, and never inside code or links.
type Reference struct {
	Pattern *regexp.Regexp
}

// Doc is what Parse extracts from a text, to store next to it.
type Doc struct {
	// Mentions are the mentioned user ids, in order, without repeats.
	Mentions []string
	// References are the references, in order, without repeats.
	References []string
	// Text is the plain text, for search: one line per block.
	Text string
}

// Option configures New.
type Option func(*Markdown)

// WithImageOrigins allows images whose URL starts with one of prefixes
// (such as "/files/" or "https://cdn.example/"). Other images show their
// alt text. By default no images are shown. A prefix always ends at a
// path boundary: "/files" is read as "/files/", so it allows neither
// "/files-private/" nor, for "https://cdn.example", another host such as
// "https://cdn.example.evil/". Empty prefixes are ignored.
func WithImageOrigins(prefixes ...string) Option {
	return func(m *Markdown) {
		for _, p := range prefixes {
			if p == "" {
				continue
			}
			if !strings.HasSuffix(p, "/") {
				p += "/"
			}
			m.imageOrigins = append(m.imageOrigins, p)
		}
	}
}

// DefaultMaxLength is the longest text, in bytes, accepted by default.
const DefaultMaxLength = 128 << 10

// ErrTooLong is returned for text longer than the maximum length.
var ErrTooLong = errors.New("markdown: text too long")

// WithMaxLength sets the longest text, in bytes, that Render accepts and
// Parse reads (default DefaultMaxLength). Deeply nested markdown costs more
// than linear time to parse, so keep it as low as the use allows.
func WithMaxLength(n int) Option {
	return func(m *Markdown) { m.maxLength = n }
}

// WithReferences recognises references matching refs.
func WithReferences(refs ...Reference) Option {
	return func(m *Markdown) { m.refs = append(m.refs, refs...) }
}

// Markdown parses and renders markdown. It is safe for concurrent use.
type Markdown struct {
	imageOrigins []string
	refs         []Reference
	maxLength    int
	gm           goldmark.Markdown
}

// New returns a Markdown with GFM (tables, task lists, strikethrough,
// autolinks).
func New(opts ...Option) *Markdown {
	m := &Markdown{maxLength: DefaultMaxLength}
	for _, o := range opts {
		o(m)
	}
	m.gm = goldmark.New(
		goldmark.WithExtensions(extension.GFM),
		goldmark.WithParserOptions(
			parser.WithInlineParsers(util.Prioritized(mentionParser{}, 50)),
			parser.WithASTTransformers(util.Prioritized(&transformer{m: m}, 50)),
		),
		goldmark.WithRendererOptions(
			renderer.WithNodeRenderers(util.Prioritized(nodeRenderer{}, 50)),
		),
	)
	return m
}

func (m *Markdown) parse(src []byte) ast.Node {
	return m.gm.Parser().Parse(text.NewReader(src))
}

// Check reports ErrTooLong when src is longer than the maximum length:
// validate text with it before storing.
func (m *Markdown) Check(src string) error {
	if len(src) > m.maxLength {
		return fmt.Errorf("%w: %d bytes, at most %d", ErrTooLong, len(src), m.maxLength)
	}
	return nil
}

// Parse extracts mentions, references and plain text from src. Of a text
// longer than the maximum length, only that much is read.
func (m *Markdown) Parse(src string) Doc {
	if len(src) > m.maxLength {
		end := m.maxLength
		for end > 0 && end > m.maxLength-utf8.UTFMax && !utf8.RuneStart(src[end]) {
			end--
		}
		src = src[:end]
	}
	source := []byte(src)
	root := m.parse(source)
	var d Doc
	var mentions, refs []string
	var b strings.Builder
	_ = ast.Walk(root, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		switch n := n.(type) {
		case *Mention:
			if entering {
				mentions = append(mentions, n.ID)
				b.WriteString("@" + n.Name)
			}
		case *Ref:
			if entering {
				refs = append(refs, n.Key)
				b.WriteString(n.Key)
			}
		case *ast.Text:
			if entering {
				b.Write(n.Segment.Value(source))
				if n.SoftLineBreak() || n.HardLineBreak() {
					b.WriteByte(' ')
				}
			}
		case *ast.String:
			if entering {
				b.Write(n.Value)
			}
		case *ast.AutoLink:
			if entering {
				b.Write(n.Label(source))
			}
		default:
			if !entering && n.Type() == ast.TypeBlock && !n.HasChildren() || !entering && isTextBlock(n) {
				b.WriteByte('\n')
			}
			if entering && isCodeBlock(n) {
				lines := n.Lines()
				for i := range lines.Len() {
					seg := lines.At(i)
					b.Write(seg.Value(source))
				}
			}
		}
		return ast.WalkContinue, nil
	})
	var lines []string
	for line := range strings.SplitSeq(b.String(), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			lines = append(lines, line)
		}
	}
	d.Text = strings.Join(lines, "\n")
	d.Mentions = unique(mentions, func(id string) string { return id })
	d.References = unique(refs, func(key string) string { return key })
	return d
}

func isTextBlock(n ast.Node) bool {
	switch n.Kind() {
	case ast.KindParagraph, ast.KindHeading, ast.KindTextBlock, ast.KindFencedCodeBlock, ast.KindCodeBlock:
		return true
	}
	return n.Kind().String() == "TableCell"
}

func isCodeBlock(n ast.Node) bool {
	return n.Kind() == ast.KindFencedCodeBlock || n.Kind() == ast.KindCodeBlock
}

// Render returns src as safe HTML, with mentions and references resolved
// through r for the viewer in ctx.
//
// Text longer than the maximum length is refused with ErrTooLong.
func (m *Markdown) Render(ctx context.Context, src string, r Resolvers) (string, error) {
	if err := m.Check(src); err != nil {
		return "", err
	}
	source := []byte(src)
	root := m.parse(source)
	var mentions []*Mention
	var refs []*Ref
	_ = ast.Walk(root, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if entering {
			switch n := n.(type) {
			case *Mention:
				mentions = append(mentions, n)
			case *Ref:
				refs = append(refs, n)
			}
		}
		return ast.WalkContinue, nil
	})
	if len(mentions) > 0 && r.People != nil {
		ids := unique(mentions, func(n *Mention) string { return n.ID })
		people, err := r.People(ctx, ids)
		if err != nil {
			return "", fmt.Errorf("markdown: resolving mentions: %w", err)
		}
		for _, n := range mentions {
			if p, ok := people[n.ID]; ok {
				n.resolved = &p
			}
		}
	}
	if len(refs) > 0 && r.References != nil {
		keys := unique(refs, func(n *Ref) string { return n.Key })
		links, err := r.References(ctx, keys)
		if err != nil {
			return "", fmt.Errorf("markdown: resolving references: %w", err)
		}
		for _, n := range refs {
			if l, ok := links[n.Key]; ok {
				n.resolved = &l
			}
		}
	}
	var buf bytes.Buffer
	if err := m.gm.Renderer().Render(&buf, source, root); err != nil {
		return "", err
	}
	return buf.String(), nil
}

func unique[T any](nodes []T, key func(T) string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, n := range nodes {
		if k := key(n); !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	return out
}

// --- Mentions

// KindMention is the AST kind of a mention.
//
//nolint:gochecknoglobals // goldmark node kinds are registered once per process
var KindMention = ast.NewNodeKind("Mention")

// Mention is @[Name](user:<id>) in the AST.
type Mention struct {
	ast.BaseInline
	ID, Name string
	resolved *Person
}

// Kind implements ast.Node.
func (*Mention) Kind() ast.NodeKind { return KindMention }

// Dump implements ast.Node.
func (n *Mention) Dump(source []byte, level int) {
	ast.DumpHelper(n, source, level, map[string]string{"ID": n.ID, "Name": n.Name}, nil)
}

// Mention names and ids are bounded, so a failed match costs the same
// whatever the length of the line: "@[@[@[…" stays linear.
const (
	maxMentionName = 200
	maxMentionID   = 200
	maxMentionLen  = len("@[](user:)") + maxMentionName + maxMentionID
)

var mentionSyntax = regexp.MustCompile(fmt.Sprintf(`^@\[([^\]\n]{1,%d})\]\(user:([^()\s]{1,%d})\)`, maxMentionName, maxMentionID))

type mentionParser struct{}

func (mentionParser) Trigger() []byte { return []byte{'@'} }

func (mentionParser) Parse(_ ast.Node, block text.Reader, _ parser.Context) ast.Node {
	line, _ := block.PeekLine()
	m := mentionSyntax.FindSubmatch(line[:min(len(line), maxMentionLen)])
	if m == nil {
		return nil
	}
	block.Advance(len(m[0]))
	return &Mention{ID: string(m[2]), Name: string(m[1])}
}

// --- References

// KindRef is the AST kind of a reference.
//
//nolint:gochecknoglobals // goldmark node kinds are registered once per process
var KindRef = ast.NewNodeKind("Reference")

// Ref is a reference in the AST.
type Ref struct {
	ast.BaseInline
	Key      string
	resolved *Link
}

// Kind implements ast.Node.
func (*Ref) Kind() ast.NodeKind { return KindRef }

// Dump implements ast.Node.
func (n *Ref) Dump(source []byte, level int) {
	ast.DumpHelper(n, source, level, map[string]string{"Key": n.Key}, nil)
}

// --- Safety and references, after parsing

type transformer struct{ m *Markdown }

func (t *transformer) Transform(doc *ast.Document, reader text.Reader, _ parser.Context) {
	source := reader.Source()
	// The tree changes only after the walk: replacing a node during it ends
	// the walk of its siblings.
	var unwrap, remove []ast.Node
	var autolinks []*ast.AutoLink
	var texts []*ast.Text
	inLink := 0 // no references inside links; images there are still checked
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			if l, ok := n.(*ast.Link); ok && safeLink(string(l.Destination)) {
				inLink--
			}
			return ast.WalkContinue, nil
		}
		switch n := n.(type) {
		case *ast.HTMLBlock, *ast.RawHTML:
			remove = append(remove, n)
			return ast.WalkSkipChildren, nil
		case *ast.Link:
			if !safeLink(string(n.Destination)) {
				unwrap = append(unwrap, n)
			} else {
				inLink++
			}
			return ast.WalkContinue, nil
		case *ast.AutoLink:
			if !safeLink(string(n.URL(source))) {
				autolinks = append(autolinks, n)
			}
			return ast.WalkSkipChildren, nil
		case *ast.Image:
			if !t.m.safeImage(string(n.Destination)) {
				unwrap = append(unwrap, n)
			}
			return ast.WalkSkipChildren, nil
		case *ast.CodeSpan:
			return ast.WalkSkipChildren, nil
		case *ast.Text:
			if len(t.m.refs) > 0 && inLink == 0 {
				texts = append(texts, n)
			}
		}
		return ast.WalkContinue, nil
	})
	for _, n := range remove {
		n.Parent().RemoveChild(n.Parent(), n)
	}
	for _, n := range autolinks {
		n.Parent().ReplaceChild(n.Parent(), n, ast.NewString(n.Label(source)))
	}
	for _, n := range unwrap {
		parent := n.Parent()
		for c := n.FirstChild(); c != nil; {
			next := c.NextSibling()
			parent.InsertBefore(parent, n, c)
			c = next
		}
		parent.RemoveChild(parent, n)
	}
	for _, n := range texts {
		t.splitRefs(n, source)
	}
}

// splitRefs replaces a text node containing references with text and Ref
// nodes.
func (t *transformer) splitRefs(n *ast.Text, source []byte) {
	if n.Parent() == nil {
		return
	}
	value := n.Segment.Value(source)
	type match struct{ start, end int }
	var found []match
	for _, ref := range t.m.refs {
		for _, loc := range ref.Pattern.FindAllIndex(value, -1) {
			if boundary(value, loc[0], loc[1]) {
				found = append(found, match{loc[0], loc[1]})
			}
		}
	}
	if len(found) == 0 {
		return
	}
	slices.SortFunc(found, func(a, b match) int { return a.start - b.start })
	parent, seg, pos := n.Parent(), n.Segment, 0
	for _, f := range found {
		if f.start < pos {
			continue // overlapping matches of several patterns
		}
		if f.start > pos {
			parent.InsertBefore(parent, n, ast.NewTextSegment(text.NewSegment(seg.Start+pos, seg.Start+f.start)))
		}
		parent.InsertBefore(parent, n, &Ref{Key: string(value[f.start:f.end])})
		pos = f.end
	}
	rest := ast.NewTextSegment(text.NewSegment(seg.Start+pos, seg.Stop))
	rest.SetSoftLineBreak(n.SoftLineBreak())
	rest.SetHardLineBreak(n.HardLineBreak())
	parent.ReplaceChild(parent, n, rest)
}

func boundary(b []byte, start, end int) bool {
	if start > 0 {
		r, _ := utf8.DecodeLastRune(b[:start])
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-' {
			return false
		}
	}
	if end < len(b) {
		r, _ := utf8.DecodeRune(b[end:])
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' {
			return false
		}
	}
	return true
}

// browserURL is dest as a browser reads it: entities decoded, and the tabs
// and newlines it drops removed (so "java&#x09;script:" is "javascript:").
func browserURL(dest string) string {
	d := html.UnescapeString(dest)
	d = strings.Map(func(r rune) rune {
		if r == '\t' || r == '\n' || r == '\r' {
			return -1
		}
		return r
	}, d)
	return strings.TrimLeftFunc(d, func(r rune) bool { return r <= ' ' })
}

func safeLink(dest string) bool {
	d := browserURL(dest)
	i := strings.IndexAny(d, ":/?#")
	if i < 0 || d[i] != ':' {
		return true // relative
	}
	switch strings.ToLower(d[:i]) {
	case "http", "https", "mailto":
		return true
	}
	return false
}

func (m *Markdown) safeImage(dest string) bool {
	d := browserURL(dest)
	// Undo %-escapes (repeatedly, for double-encoding) before looking for
	// a way out of the allowed prefix.
	plain := d
	for range 3 {
		next, err := url.PathUnescape(plain)
		if err != nil {
			return false
		}
		if next == plain {
			break
		}
		plain = next
	}
	if strings.Contains(plain, "..") || strings.Contains(plain, `\`) || strings.Contains(plain, "%") {
		return false
	}
	for _, p := range m.imageOrigins {
		if strings.HasPrefix(d, p) {
			return true
		}
	}
	return false
}

// --- Rendering

type nodeRenderer struct{}

func (nodeRenderer) RegisterFuncs(reg renderer.NodeRendererFuncRegisterer) {
	reg.Register(KindMention, renderMention)
	reg.Register(KindRef, renderRef)
}

func renderMention(w util.BufWriter, _ []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, nil
	}
	n := node.(*Mention)
	name := n.Name
	if n.resolved != nil && n.resolved.Name != "" {
		name = n.resolved.Name
	}
	id := html.EscapeString(n.ID)
	if n.resolved != nil && n.resolved.URL != "" {
		_, _ = fmt.Fprintf(w, `<a href="%s" class="mention" data-user="%s">@%s</a>`, html.EscapeString(n.resolved.URL), id, html.EscapeString(name))
	} else {
		_, _ = fmt.Fprintf(w, `<span class="mention" data-user="%s">@%s</span>`, id, html.EscapeString(name))
	}
	return ast.WalkSkipChildren, nil
}

func renderRef(w util.BufWriter, _ []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, nil
	}
	n := node.(*Ref)
	key := html.EscapeString(n.Key)
	if n.resolved == nil {
		_, _ = w.WriteString(key)
		return ast.WalkSkipChildren, nil
	}
	_, _ = fmt.Fprintf(w, `<a href="%s" class="reference" title="%s">%s</a>`, html.EscapeString(n.resolved.URL), html.EscapeString(n.resolved.Title), key)
	return ast.WalkSkipChildren, nil
}
