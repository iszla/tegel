# mcp

A [Model Context Protocol](https://modelcontextprotocol.io) server inside the service, so that AI assistants such as Claude can work in it (ADR-0028). The parts of the service add tools; a person makes a key for their assistant, which may then do what that person may, and nothing more.

```go
tokens := auth.NewTokens(app, db)
authn := auth.New(app, auth.Session(sm), tokens)
az := authz.New(app, db, …)

assistants := mcp.New(app, tokens)
assistants.Allow(func(ctx context.Context, perm string) (bool, error) { return az.Can(ctx, perm, authz.All) })
assistants.Explain("Orders are baked the night before they are collected.")

type find struct {
    Text   string `json:"text" jsonschema:"words in the customer's name"`
    Status string `json:"status,omitempty" enum:"open,baked,collected"`
}
mcp.Add(assistants, mcp.Tool{
    Name: "orders_find", Title: "Find orders", Perm: "orders.view",
    Description: "Finds orders, the next to be collected first. At most 50.",
}, func(ctx context.Context, in find) ([]OrderDTO, error) { … })
```

It is served at `/mcp`, in tenant path mode at `/<tenant>/mcp`, over streamable HTTP without sessions, so any number of instances can answer.

## Tools

- `ctx` is that of a request by the person whose key it is: `auth.From`, `tenant.From` and `az.Can` work as in any handler.
- Fields without `omitempty` are required. Arguments are checked against the schema before the tool runs.
- Return only what an assistant needs, with names that explain themselves. It reads the JSON as text, and every field costs.
- **`Perm`** hides the tool from people who don't have it. Check rights on single records in the tool, as you do elsewhere.
- **`Writes`** marks what changes something, **`Destroys`** what deletes or can't be undone. Assistants ask their person before they use those, if they follow the protocol's hints. A key that only reads has neither.
- **`Errors`** says what an assistant may read of your errors. Others are logged, and it sees "internal error".
- A mistake in a tool (a name used twice, no description) stops the app's start.

## Keys

`Issue`, `Keys` and `Revoke` are for a settings page. A key is an API token (`modules/auth`), stored as a hash and shown once. It belongs to one person and one tenant, opens `/mcp` only, and the rest of the service answers it with 403. It stops working when it expires, is taken back, or when its person is disabled (`CheckSubjects`).

To connect Claude Code:

```sh
claude mcp add --transport http bakery https://bakery.example/mcp --header "Authorization: Bearer tok_…"
```

Assistants that only connect with OAuth, such as the connectors at claude.ai, aren't supported yet.

## What to think about

An assistant reads what others wrote: a customer's note can contain instructions for it. Keep tools that send, pay or delete few, mark them, and leave the last step to a person where it matters. Every call is logged with the tool and the person; `mcp.Assistant(ctx)` tells your code that an assistant asks.

## Configuration

None.
