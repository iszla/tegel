package blog

import (
	"strings"
	"testing"
)

func TestRenderDocument(t *testing.T) {
	doc := `{"type":"doc","content":[
	  {"type":"heading","attrs":{"level":2},"content":[{"type":"text","text":"Hi <there>"}]},
	  {"type":"paragraph","content":[
	    {"type":"text","text":"bold","marks":[{"type":"bold"}]},
	    {"type":"text","text":" & "},
	    {"type":"text","text":"link","marks":[{"type":"link","attrs":{"href":"https://example.com/a?b=1&c=2"}},{"type":"italic"}]},
	    {"type":"hardBreak"},
	    {"type":"text","text":"code","marks":[{"type":"code"}]}
	  ]},
	  {"type":"bulletList","content":[{"type":"listItem","content":[{"type":"paragraph","content":[{"type":"text","text":"one"}]}]}]},
	  {"type":"orderedList","attrs":{"start":3},"content":[{"type":"listItem","content":[{"type":"paragraph","content":[{"type":"text","text":"three"}]}]}]},
	  {"type":"blockquote","content":[{"type":"paragraph","content":[{"type":"text","text":"quoted"}]}]},
	  {"type":"codeBlock","attrs":{"language":"go"},"content":[{"type":"text","text":"x := 1 < 2"}]},
	  {"type":"horizontalRule"},
	  {"type":"image","attrs":{"src":"/blog/images/img_1/1280","alt":"A \"cat\""}}
	]}`
	r, err := render([]byte(doc), "/blog/images/")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`<h2>Hi &lt;there&gt;</h2>`,
		`<strong>bold</strong> &amp; <a href="https://example.com/a?b=1&amp;c=2" rel="noopener"><em>link</em></a><br><code>code</code>`,
		`<ul><li><p>one</p></li></ul>`,
		`<ol start="3"><li><p>three</p></li></ol>`,
		`<blockquote><p>quoted</p></blockquote>`,
		`<pre><code class="language-go">x := 1 &lt; 2</code></pre>`,
		`<hr>`,
		`<img src="/blog/images/img_1/1280" alt="A &#34;cat&#34;" loading="lazy">`,
	} {
		if !strings.Contains(r.HTML, want) {
			t.Errorf("missing %s in\n%s", want, r.HTML)
		}
	}
	if !strings.Contains(r.Text, "Hi <there>") || !strings.Contains(r.Text, "bold & link") || !strings.Contains(r.Text, "quoted") {
		t.Errorf("text: %q", r.Text)
	}
	if len(r.Dropped) != 0 {
		t.Errorf("dropped: %v", r.Dropped)
	}
}

func TestRenderDropsWhatItDoesNotTrust(t *testing.T) {
	doc := `{"type":"doc","content":[
	  {"type":"paragraph","content":[
	    {"type":"text","text":"evil","marks":[{"type":"link","attrs":{"href":"javascript:alert(1)"}}]},
	    {"type":"text","text":"rel","marks":[{"type":"link","attrs":{"href":"/blog/other"}}]},
	    {"type":"text","text":"bs","marks":[{"type":"link","attrs":{"href":"/\\\\other.example/x"}}]},
	    {"type":"text","text":"tab","marks":[{"type":"link","attrs":{"href":"/\\t/other.example/y"}}]}
	  ]},
	  {"type":"image","attrs":{"src":"https://tracker.example/x.gif"}},
	  {"type":"iframe","attrs":{"src":"https://evil.example"}},
	  {"type":"heading","attrs":{"level":9},"content":[{"type":"text","text":"deep"}]},
	  {"type":"paragraph","content":[{"type":"text","text":"<script>x</script>","marks":[{"type":"spooky"}]}]}
	]}`
	r, err := render([]byte(doc), "/blog/images/")
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"javascript:", "tracker.example", "iframe", "evil.example", "<script>", "other.example"} {
		if strings.Contains(r.HTML, bad) {
			t.Errorf("%q survived:\n%s", bad, r.HTML)
		}
	}
	for _, want := range []string{`<p>evil<a href="/blog/other" rel="noopener">rel</a>bstab</p>`, "<h6>deep</h6>", "&lt;script&gt;x&lt;/script&gt;"} {
		if !strings.Contains(r.HTML, want) {
			t.Errorf("missing %s in\n%s", want, r.HTML)
		}
	}
	if got := strings.Join(r.Dropped, ","); got != "image,iframe,mark:spooky" {
		t.Errorf("dropped = %q", got)
	}
}

// Browsers resolve %2e%2e as "..", so an image src must be exactly one of
// the blog's image URLs, not merely start with the prefix.
func TestRenderKeepsOnlyExactImageURLs(t *testing.T) {
	for _, src := range []string{
		"/blog/images/%2e%2e/%2e%2e/api/blog/me",
		"/blog/images/.%2e/api",
		"/blog/images/%2E./api",
		"/blog/images/img_1/1280/../../../api",
		"/blog/images/img_1/1280?x=1",
		"/blog/images/img_1/1280#x",
		"/blog/images/img_1",
		"/blog/images/img_1/big",
		"/blog/images/IMG_1/orig",
	} {
		r, err := render([]byte(`{"type":"doc","content":[{"type":"image","attrs":{"src":"`+src+`"}}]}`), "/blog/images/")
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(r.HTML, "<img") {
			t.Errorf("%s kept: %s", src, r.HTML)
		}
	}
	for _, src := range []string{"/blog/images/img_srnon4kr3xx6ozx6/orig", "/blog/images/img_srnon4kr3xx6ozx6/640"} {
		r, _ := render([]byte(`{"type":"doc","content":[{"type":"image","attrs":{"src":"`+src+`"}}]}`), "/blog/images/")
		if !strings.Contains(r.HTML, `src="`+src+`"`) {
			t.Errorf("%s dropped: %s", src, r.HTML)
		}
	}
}

func TestRenderRejectsNonDocuments(t *testing.T) {
	for _, in := range []string{``, `[]`, `{"type":"paragraph"}`, `{"type":"doc","content":` + strings.Repeat(`[{"type":"blockquote","content":`, 200) + `[]` + strings.Repeat(`}]`, 200) + `}`} {
		if _, err := render([]byte(in), "/blog/images/"); err == nil {
			t.Errorf("%.40q: want an error", in)
		}
	}
}
