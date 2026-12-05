# 0019 — markdown: safe rendering with mentions and references

**Status:** accepted · 2026-12-05

The tracker kit (ADR-0013) stores descriptions and comments as markdown, and its public API accepts and returns markdown. Rendering user-written markdown to HTML is security code: a mistake is an XSS everywhere it is rendered. It must be fixed in one place, so it is a module.

## Decision

A new module, `modules/markdown`, on goldmark.

- **Dialect:** GFM, including tables, task lists, strikethrough and autolinks. **Raw HTML is off.** Link schemes are limited to `http`, `https` and `mailto`, plus the module's own `user:`. Images are allowed only from configured origins (the service's own `files` by default).
- **Mentions:** `@[Name](user:<id>)`. The id is the truth. When rendered, the name is looked up through a resolver the consumer supplies, and the stored name is only a fallback for deleted users.
- **References:** the consumer registers patterns (the tracker registers `[A-Z][A-Z0-9]+-\d+`) and a resolver. References are ignored inside code spans, code blocks and links. When the resolver reports a reference as unknown or not visible to the viewer, it renders as plain text.
- **Rendering is per viewer**, because names and references resolve under the viewer's permissions. Parsing (the AST and the lists of mentions and references) is cached per text; the HTML is not shared between viewers. Resolvers are batched: one call per document.
- **Outputs from one parse:** safe HTML, plain text (for `LIKE` search), and the lists of mentions and references (for inbox triggers and links).
- **Round-trip with the editor:** the TipTap schema used by consumers is limited to what this dialect can express, with custom tokenizers for mentions on both sides. "Round-trip" means that after one normalisation pass, converting again changes nothing. A shared set of test cases runs in both Go and the web tests.
- The blog kit keeps TipTap JSON for now. Moving it over is a separate decision.

## Considered

- **Kept in the kit:** the blog kit already has its own renderer, so a second copy of sanitising code is exactly what modules are for.
- **Rendering markdown, then sanitising the HTML (bluemonday):** a second parser to keep in sync. With raw HTML off and allowlisted schemes, the output is safe by construction.
