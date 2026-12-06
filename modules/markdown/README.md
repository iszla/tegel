# markdown

Safe rendering of user-written markdown (GFM), with mentions and references resolved for each viewer (ADR-0019). Store the markdown; render it when shown.

```go
md := markdown.New(
	markdown.WithImageOrigins("/files/"),
	markdown.WithReferences(markdown.Reference{Pattern: regexp.MustCompile(`[A-Z][A-Z0-9]+-\d+`)}),
)

// On write: refuse text that is too long, then store these next to it
if err := md.Check(body); err != nil { … } // markdown.ErrTooLong
doc := md.Parse(body)  // doc.Mentions (user ids), doc.References, doc.Text (plain text for LIKE search)

// On read: per viewer
html, err := md.Render(ctx, body, markdown.Resolvers{
	People:     func(ctx context.Context, ids []string) (map[string]markdown.Person, error) { … },
	References: func(ctx context.Context, refs []string) (map[string]markdown.Link, error) { … },
})
```

## Dialect

- **GFM:** tables, task lists, strikethrough, autolinks.
- **Raw HTML is never rendered**, whether a block or inline.
- **Links:** `http`, `https`, `mailto` and relative URLs. Others (`javascript:`, `data:`, …) show their text without a link.
- **Images:** only from the prefixes given to `WithImageOrigins`, never with `..`. A prefix ends at a path boundary: `/files` means `/files/` and `https://cdn.example` means `https://cdn.example/`, so neither matches a sibling directory or another host. Others show their alt text. No images by default.
- **Mentions:** `@[Name](user:<id>)`. The id is what counts. The name is looked up through `Resolvers.People` when rendered; the stored name is shown, unlinked, when the resolver doesn't return the id (a deleted user, or none given). `user:` works only as a mention, never as a link. Name and id are at most 200 bytes each; longer ones stay plain text.
- **References:** text matching a `Reference` pattern on word boundaries, outside code and links. Rendered as a link when `Resolvers.References` returns it; as plain text when not (unknown, or hidden from this viewer).

## Rendering

- Each resolver is called at most once per `Render`, with every id or reference in the text, so it can answer with one query.
- Output is per viewer: don't share rendered HTML between viewers with different permissions.
- Mentions render as `<a class="mention" data-user="…">` (or `<span>` without a URL); references as `<a class="reference" title="…">`.
- **Length:** at most 128 KiB (`markdown.DefaultMaxLength`), changed with `WithMaxLength(bytes)`. Deeply nested markdown costs more than linear time to parse, so the bound keeps one text from pinning a core. `Render` refuses longer text with `ErrTooLong`; `Parse` reads only that much. Validate on write with `md.Check`, and keep API limits (such as `maxLength`) within it.
- `Markdown` is safe for concurrent use. It has no config section and needs no `app`.
