package blog

import (
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// node is a TipTap (ProseMirror) JSON node.
type node struct {
	Type    string         `json:"type"`
	Attrs   map[string]any `json:"attrs,omitempty"`
	Content []node         `json:"content,omitempty"`
	Text    string         `json:"text,omitempty"`
	Marks   []mark         `json:"marks,omitempty"`
}

type mark struct {
	Type  string         `json:"type"`
	Attrs map[string]any `json:"attrs,omitempty"`
}

// rendered is a post body as published.
type rendered struct {
	HTML string
	// Text is the plain text, for search and feed summaries.
	Text string
	// Dropped names the node and mark types left out ("mark:x" for marks):
	// unknown to this renderer, or with an untrusted URL.
	Dropped []string
}

const maxDepth = 64

// imagePathRE is what may follow the image prefix in an image src: an
// image ID and a size, nothing a browser would resolve elsewhere.
var imagePathRE = regexp.MustCompile(`^img_[a-z0-9]+/(orig|[0-9]+)$`)

// render turns a TipTap document into HTML from a known set of nodes and
// marks. Everything else is dropped, so no HTML from the browser is ever
// stored or served. Images must live under imagePrefix.
func render(doc []byte, imagePrefix string) (rendered, error) {
	var root node
	if err := json.Unmarshal(doc, &root); err != nil {
		return rendered{}, fmt.Errorf("body: %w", err)
	}
	if root.Type != "doc" {
		return rendered{}, errors.New("body: not a document")
	}
	r := &renderer{imagePrefix: imagePrefix}
	if err := r.children(root.Content, 0); err != nil {
		return rendered{}, err
	}
	return rendered{HTML: r.html.String(), Text: strings.Join(strings.Fields(r.text.String()), " "), Dropped: r.dropped}, nil
}

type renderer struct {
	imagePrefix string
	html, text  strings.Builder
	dropped     []string
}

// blockTag is the element of a block node that only wraps its children.
func blockTag(typ string) (string, bool) {
	switch typ {
	case "paragraph":
		return "p", true
	case "blockquote":
		return "blockquote", true
	case "bulletList":
		return "ul", true
	case "listItem":
		return "li", true
	}
	return "", false
}

func (r *renderer) children(ns []node, depth int) error {
	if depth > maxDepth {
		return errors.New("body: nested too deeply")
	}
	for _, n := range ns {
		if err := r.node(n, depth); err != nil {
			return err
		}
	}
	return nil
}

func (r *renderer) wrap(tag string, n node, depth int) error {
	r.html.WriteString("<" + tag + ">")
	if err := r.children(n.Content, depth+1); err != nil {
		return err
	}
	r.html.WriteString("</" + tag + ">")
	r.text.WriteString("\n")
	return nil
}

func (r *renderer) node(n node, depth int) error {
	if tag, ok := blockTag(n.Type); ok {
		return r.wrap(tag, n, depth)
	}
	switch n.Type {
	case "text":
		r.textNode(n)
	case "heading":
		level := min(max(intAttr(n.Attrs, "level", 2), 1), 6)
		return r.wrap("h"+strconv.Itoa(level), n, depth)
	case "orderedList":
		start := intAttr(n.Attrs, "start", 1)
		if start == 1 {
			return r.wrap("ol", n, depth)
		}
		fmt.Fprintf(&r.html, `<ol start="%d">`, start)
		if err := r.children(n.Content, depth+1); err != nil {
			return err
		}
		r.html.WriteString("</ol>")
	case "codeBlock":
		r.html.WriteString("<pre><code")
		if lang, _ := n.Attrs["language"].(string); lang != "" && isWord(lang) {
			r.html.WriteString(` class="language-` + lang + `"`)
		}
		r.html.WriteString(">")
		for _, c := range n.Content {
			r.html.WriteString(html.EscapeString(c.Text))
			r.text.WriteString(c.Text)
		}
		r.html.WriteString("</code></pre>")
		r.text.WriteString("\n")
	case "hardBreak":
		r.html.WriteString("<br>")
		r.text.WriteString("\n")
	case "horizontalRule":
		r.html.WriteString("<hr>")
	case "image":
		src, _ := n.Attrs["src"].(string)
		if rest, ok := strings.CutPrefix(src, r.imagePrefix); !ok || !imagePathRE.MatchString(rest) {
			r.dropped = append(r.dropped, "image")
			return nil
		}
		alt, _ := n.Attrs["alt"].(string)
		fmt.Fprintf(&r.html, `<img src="%s" alt="%s" loading="lazy">`, html.EscapeString(src), html.EscapeString(alt))
	default:
		r.dropped = append(r.dropped, n.Type)
	}
	return nil
}

// markTag is the element of a formatting mark.
func markTag(typ string) (string, bool) {
	switch typ {
	case "bold":
		return "strong", true
	case "italic":
		return "em", true
	case "strike":
		return "s", true
	case "code":
		return "code", true
	case "underline":
		return "u", true
	}
	return "", false
}

func (r *renderer) textNode(n node) {
	var open, closing, link string
	for _, m := range n.Marks {
		if tag, ok := markTag(m.Type); ok {
			open, closing = open+"<"+tag+">", "</"+tag+">"+closing
			continue
		}
		if m.Type == "link" {
			if href, _ := m.Attrs["href"].(string); safeHref(href) {
				link = href
			}
			continue
		}
		r.dropped = append(r.dropped, "mark:"+m.Type)
	}
	if link != "" { // outermost: <a><em>x</em></a>
		open, closing = `<a href="`+html.EscapeString(link)+`" rel="noopener">`+open, closing+"</a>"
	}
	r.html.WriteString(open + html.EscapeString(n.Text) + closing)
	r.text.WriteString(n.Text)
}

func safeHref(href string) bool {
	// Browsers drop tabs and newlines and read a backslash as "/", which
	// would turn "/\t/host" or "/\\host" into another site.
	if strings.ContainsFunc(href, func(r rune) bool { return r < 0x20 || r == 0x7f }) {
		return false
	}
	if strings.HasPrefix(href, "/") {
		return !strings.HasPrefix(href, "//") && !strings.HasPrefix(href, "/\\")
	}
	u, err := url.Parse(href)
	return err == nil && (u.Scheme == "https" || u.Scheme == "http" || u.Scheme == "mailto")
}

func intAttr(attrs map[string]any, key string, def int) int {
	if f, ok := attrs[key].(float64); ok {
		return int(f)
	}
	return def
}

func isWord(s string) bool {
	for _, c := range s {
		if (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && (c < '0' || c > '9') && c != '-' && c != '+' && c != '#' {
			return false
		}
	}
	return len(s) <= 32
}
