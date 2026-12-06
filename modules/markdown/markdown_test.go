package markdown_test

import (
	"context"
	"errors"
	"math"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/iszla/tegel/modules/markdown"
)

var ctx = context.Background()

var keys = markdown.Reference{Pattern: regexp.MustCompile(`[A-Z][A-Z0-9]+-\d+`)}

type people map[string]string

func (p people) resolve(_ context.Context, ids []string) (map[string]markdown.Person, error) {
	out := map[string]markdown.Person{}
	for _, id := range ids {
		if name, ok := p[id]; ok {
			out[id] = markdown.Person{Name: name, URL: "/people/" + id}
		}
	}
	return out, nil
}

type tasks map[string]string // key -> title; missing = unknown or hidden

func (t tasks) resolve(_ context.Context, refs []string) (map[string]markdown.Link, error) {
	out := map[string]markdown.Link{}
	for _, r := range refs {
		if title, ok := t[r]; ok {
			out[r] = markdown.Link{URL: "/tasks/" + r, Title: title}
		}
	}
	return out, nil
}

func render(t *testing.T, md *markdown.Markdown, src string, r markdown.Resolvers) string {
	t.Helper()
	html, err := md.Render(ctx, src, r)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(html)
}

func contains(t *testing.T, html string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(html, w) {
			t.Errorf("missing %q in\n%s", w, html)
		}
	}
}

func lacks(t *testing.T, html string, bad ...string) {
	t.Helper()
	for _, b := range bad {
		if strings.Contains(html, b) {
			t.Errorf("unexpected %q in\n%s", b, html)
		}
	}
}

func TestGFM(t *testing.T) {
	md := markdown.New()
	html := render(t, md, "# Title\n\n**bold** ~~gone~~ https://example.com\n\n| a | b |\n|---|---|\n| 1 | 2 |\n\n- [x] done\n- [ ] todo\n", markdown.Resolvers{})
	contains(t, html, "<h1>Title</h1>", "<strong>bold</strong>", "<del>gone</del>", `<a href="https://example.com"`, "<table>", "<td>1</td>", `type="checkbox"`)
}

func TestRawHTMLIsNeverRendered(t *testing.T) {
	md := markdown.New()
	html := render(t, md, "<script>alert(1)</script>\n\nhi <img src=x onerror=alert(1)> there\n", markdown.Resolvers{})
	lacks(t, html, "<script", "<img", "onerror")
}

func TestOnlySafeLinkSchemes(t *testing.T) {
	md := markdown.New()
	html := render(t, md, "[a](javascript:alert(1)) [b](data:text/html,x) [c](vbscript:x) <javascript:alert(2)> [d](https://ok.example) [e](mailto:a@b.c) [f](/tasks/BE-1) [g](#top)", markdown.Resolvers{})
	lacks(t, html, "javascript:alert(1)", `href="javascript`, "data:", "vbscript:")
	contains(t, html, `href="https://ok.example"`, `href="mailto:a@b.c"`, `href="/tasks/BE-1"`, `href="#top"`, "<p>a b c ")
}

func TestImagesOnlyFromAllowedOrigins(t *testing.T) {
	md := markdown.New(markdown.WithImageOrigins("/files/", "https://cdn.example/"))
	html := render(t, md, "![ok](/files/a.png) ![cdn](https://cdn.example/b.png) ![tracker](https://evil.example/pixel.gif) ![sneaky](/files/../admin)", markdown.Resolvers{})
	contains(t, html, `src="/files/a.png"`, `src="https://cdn.example/b.png"`, "tracker", "sneaky")
	lacks(t, html, "evil.example", "/files/../admin")
}

// An origin given without a trailing slash still ends at a path boundary:
// it must not match another host or a sibling directory.
func TestImageOriginsEndAtPathBoundary(t *testing.T) {
	md := markdown.New(markdown.WithImageOrigins("https://cdn.example.com", "/files"))
	html := render(t, md, "![a](https://cdn.example.com.evil.net/t.png) ![b](https://cdn.example.com@evil.net/t.png) ![c](/files-private/x.png) ![ok](https://cdn.example.com/i.png) ![ok2](/files/y.png)", markdown.Resolvers{})
	lacks(t, html, "evil.net", "/files-private")
	contains(t, html, `src="https://cdn.example.com/i.png"`, `src="/files/y.png"`)
}

// A link's text can hold an image (a badge); it is checked like any other.
func TestImagesInsideLinksAreChecked(t *testing.T) {
	md := markdown.New(markdown.WithImageOrigins("/files/"), markdown.WithReferences(keys))
	html := render(t, md, "[![a](https://evil.example/t.png)](https://example.com) [![b](/api/logout)][r] [![ok](/files/b.png) BE-1](/x)\n\n[r]: /x", markdown.Resolvers{
		References: tasks{"BE-1": "t"}.resolve,
	})
	lacks(t, html, "evil.example", "/api/logout", `href="/tasks/BE-1"`)
	contains(t, html, `<a href="https://example.com">a</a>`, `src="/files/b.png"`)
}

// Dropping an unsafe autolink must not stop the checks on what follows it.
func TestContentAfterUnsafeAutolinkIsChecked(t *testing.T) {
	md := markdown.New(markdown.WithImageOrigins("/files/"), markdown.WithReferences(keys))
	html := render(t, md, "ftp://a.example.com ![x](https://evil.example/t.png) [call](tel:123) BE-1\n\n<ftp://a> [x](intent://x#Intent;scheme=http;end) ![a](/api/logout)", markdown.Resolvers{
		References: tasks{"BE-1": "t"}.resolve,
	})
	lacks(t, html, "evil.example", `href="tel:`, `href="intent:`, "/api/logout", `href="ftp:`)
	contains(t, html, "ftp://a.example.com", `href="/tasks/BE-1"`)
}

// linear fails when f on 4n units takes far more than 4x as long as on n:
// a quadratic f takes 16x. The fastest of a few runs evens out noise.
func linear(t *testing.T, n int, f func(n int)) {
	t.Helper()
	fastest := func(n int) time.Duration {
		best := time.Duration(math.MaxInt64)
		for range 3 {
			start := time.Now()
			f(n)
			best = min(best, time.Since(start))
		}
		return best
	}
	small, big := fastest(n), fastest(4*n)
	if big > 8*small {
		t.Errorf("4x the input took %.1fx as long (%v vs %v)", float64(big)/float64(small), big, small)
	}
}

func TestMentionParsingIsLinear(t *testing.T) {
	md := markdown.New()
	linear(t, 500, func(n int) { md.Parse(strings.Repeat("@[", n)) })
}

// Some markdown (deep nesting) costs more than linear time in the parser, so
// input is bounded: Render refuses longer text, Check tells the write path,
// and Parse reads only the allowed length.
func TestInputLengthIsBounded(t *testing.T) {
	md := markdown.New(markdown.WithMaxLength(20))
	src := "@[A](user:1) " + strings.Repeat("x", 10) + " @[B](user:2)"
	if _, err := md.Render(ctx, src, markdown.Resolvers{}); !errors.Is(err, markdown.ErrTooLong) {
		t.Fatalf("render: %v", err)
	}
	if err := md.Check(src); !errors.Is(err, markdown.ErrTooLong) {
		t.Fatalf("check: %v", err)
	}
	if err := md.Check(src[:20]); err != nil {
		t.Fatalf("check at the limit: %v", err)
	}
	if doc := md.Parse(src); !slices.Equal(doc.Mentions, []string{"1"}) {
		t.Fatalf("parse: %+v", doc)
	}

	def := markdown.New()
	if _, err := def.Render(ctx, strings.Repeat(">", markdown.DefaultMaxLength+1), markdown.Resolvers{}); !errors.Is(err, markdown.ErrTooLong) {
		t.Fatalf("default: %v", err)
	}
	if _, err := def.Render(ctx, strings.Repeat("a", markdown.DefaultMaxLength), markdown.Resolvers{}); err != nil {
		t.Fatalf("default at the limit: %v", err)
	}
}

func TestMentions(t *testing.T) {
	md := markdown.New()
	src := "Hi @[Anna](user:42) and @[Old Name](user:7), see `@[Code](user:9)`."
	doc := md.Parse(src)
	if !slices.Equal(doc.Mentions, []string{"42", "7"}) {
		t.Fatalf("mentions %v", doc.Mentions)
	}
	html := render(t, md, src, markdown.Resolvers{People: people{"42": "Anna Berg"}.resolve})
	contains(t, html, `<a href="/people/42" class="mention" data-user="42">@Anna Berg</a>`, `<span class="mention" data-user="7">@Old Name</span>`, "<code>@[Code](user:9)</code>")
	lacks(t, html, "user:42", "user:7")
	if doc.Text != "Hi @Anna and @Old Name, see @[Code](user:9)." {
		t.Fatalf("text %q", doc.Text)
	}
}

func TestUserSchemeOnlyAsMention(t *testing.T) {
	md := markdown.New()
	html := render(t, md, "[click](user:42)", markdown.Resolvers{})
	lacks(t, html, "user:42", "<a")
}

func TestReferences(t *testing.T) {
	md := markdown.New(markdown.WithReferences(keys))
	src := "Fixes BE-12 and XBE-1x, see INFRA-3.\n\n`BE-99` and [link BE-98](https://x.example) and https://x.example/BE-97\n\n```\nBE-96\n```\n"
	doc := md.Parse(src)
	if !slices.Equal(doc.References, []string{"BE-12", "INFRA-3"}) {
		t.Fatalf("refs %v", doc.References)
	}
	html := render(t, md, src, markdown.Resolvers{References: tasks{"BE-12": "Login page"}.resolve})
	contains(t, html, `<a href="/tasks/BE-12" class="reference" title="Login page">BE-12</a>`, "INFRA-3")
	lacks(t, html, `href="/tasks/INFRA-3"`, `href="/tasks/BE-99"`, `href="/tasks/BE-96"`)
}

func TestPlainText(t *testing.T) {
	md := markdown.New()
	doc := md.Parse("# Title\n\nSome *emphasis* and a [link](https://x.example).\n\n- one\n- two\n")
	if doc.Text != "Title\nSome emphasis and a link.\none\ntwo" {
		t.Fatalf("%q", doc.Text)
	}
}

func TestResolversAreBatched(t *testing.T) {
	md := markdown.New(markdown.WithReferences(keys))
	calls := 0
	r := markdown.Resolvers{
		People: func(_ context.Context, ids []string) (map[string]markdown.Person, error) {
			calls++
			if len(ids) != 2 {
				t.Errorf("people %v", ids)
			}
			return nil, nil
		},
		References: func(_ context.Context, refs []string) (map[string]markdown.Link, error) {
			calls++
			if len(refs) != 2 {
				t.Errorf("refs %v", refs)
			}
			return nil, nil
		},
	}
	render(t, md, "@[A](user:1) @[B](user:2) @[A](user:1) BE-1 BE-2 BE-1", r)
	if calls != 2 {
		t.Fatalf("calls %d", calls)
	}
}

func TestMentionsAndReferencesAreEscaped(t *testing.T) {
	md := markdown.New(markdown.WithReferences(keys))
	html := render(t, md, `@[<b onclick=x>Eve</b>](user:"x) [JS](JavaScript:alert(1)) BE-1`, markdown.Resolvers{
		References: func(context.Context, []string) (map[string]markdown.Link, error) {
			return map[string]markdown.Link{"BE-1": {URL: `/t?a="b"`, Title: `<script>`}}, nil
		},
	})
	lacks(t, html, "<b", "<script", `"b"`, `href="JavaScript`)
	contains(t, html, "&lt;b onclick=x&gt;Eve&lt;/b&gt;", `data-user="&#34;x"`, "&lt;script&gt;")
}

func TestReadme(t *testing.T) {
	md := markdown.New(markdown.WithImageOrigins("/files/"), markdown.WithReferences(keys))
	doc := md.Parse("Assigned to @[Anna](user:42), blocks BE-7")
	if !slices.Equal(doc.Mentions, []string{"42"}) || !slices.Equal(doc.References, []string{"BE-7"}) || doc.Text != "Assigned to @Anna, blocks BE-7" {
		t.Fatalf("%+v", doc)
	}
}

// Entities and escapes are decoded by the browser, so the checks look at
// the decoded URL.
func TestEncodedURLsAreCheckedDecoded(t *testing.T) {
	md := markdown.New(markdown.WithImageOrigins("/files/"))
	html := render(t, md, "[a](ms-officecmd&#58;foo) [b](java&#x09;script:alert(1)) [c](javascript&colon;alert(2))\n\n![x](/files/&#46;&#46;/secret) ![y](/files/%2e%2e/secret) ![z](/files/%252e%252e/secret)", markdown.Resolvers{})
	lacks(t, html, `href="ms-officecmd`, `href="java`, "../secret", "%2e%2e", "%252e")
}
