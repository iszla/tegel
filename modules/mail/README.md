# mail

Email from a durable queue (ADR-0022). Messages are queued in the caller's transaction, sent over SMTP, retried with backoff and logged per tenant.

```go
mailFiles := store.Dir("mail")
mailer := mail.New(app, db, j, mail.WithAttachments(mailFiles.FS()))

err = db.Tx(ctx, func(tx *sql.Tx) error {
    // ... the change the mail is about ...
    _, err := mailer.Send(ctx, tx, mail.Message{
        To:          []mail.Address{{Name: "Anna Ek", Email: "anna@customer.example"}},
        Subject:     "Your invoice",
        Text:        text,
        HTML:        html, // optional; give both
        Attachments: []mail.Attachment{{Name: "Invoice 42.pdf", File: "acme/invoice-42.pdf"}},
        Ref:         "invoice:42",
    })
    return err
})

entries, err := mailer.List(ctx, mail.Filter{Ref: "invoice:42"}) // queued, sent or failed, and why
err = mailer.Retry(ctx, id)                                      // a failed one, again
```

With `tx` nil, `Send` queues at once.

## How it works

- **Sending** runs on the `jobs` queue `mail.send` (the service needs `jobs` with a SQL database). An answer of 5xx fails the message at once. Anything else is retried, waiting from 1 minute up to 2 hours, for `retry_for`.
- **`sent` means the mail server took it**, not that it arrived. Bounces come back as mail to the sender's address.
- **At least once:** if the process dies between sending and recording, the message goes out again with the same `Message-ID`. An error after the server has accepted the message counts as sent.
- **All recipients or none:** if the server refuses one of several recipients, nobody gets the message. Send separate messages when that matters. At most 50 recipients.
- **Without a server configured**, the service starts with a warning, and messages are logged as `failed`. `Send` doesn't return an error, so the caller's change is kept. `Configured()` tells.
- **The log** (`tegel_mail_messages`) keeps recipients, subject, `Ref`, state and the last error. The content is deleted once the message is sent, and kept for a failed one so it can be retried. Sent and failed messages are deleted after `retention`.
- **Tenants:** messages belong to the tenant of `ctx`. Mail about no tenant (a password reset, say) works too, and is listed only without a tenant.
- **Attachments** are read when the message is sent. Keep the file until then. A missing file fails the message.
- **Encryption:** with `starttls` (the default) a server that can't encrypt gets nothing. A username and password are refused with `tls: none`.

`<service> mail test you@example.com` sends a test message right away and prints the server's error, if any.

## Templates

```go
tpl, err := mail.ParseTemplates(views) // *.txt and *.html at the top of an fs.FS
c, err := tpl.Render("sv", "reminder", data)
msg.Subject, msg.Text, msg.HTML = c.Subject, c.Text, c.HTML
```

`reminder.txt` holds the text and `{{define "subject"}}…{{end}}`. `reminder.html` is optional. `layout.html`, if there is one, goes around all HTML: it has `{{template "content" .}}`, and the others are written as `{{define "content"}}…{{end}}`.

For several languages, either pass an `i18n` printer in the data and keep one template, or write `reminder.sv.txt` (and `reminder.sv.html`) next to it. A language without its own files gets the plain ones.

## Configuration (`mail` section)

| Key | Default | |
|---|---|---|
| `from` | | the sender, `Acme <hello@acme.example>`; required with a server |
| `smtp.host` | | the mail server |
| `smtp.port` | `587` (`starttls`), `465` (`tls`), `25` (`none`) | |
| `smtp.username`, `smtp.password` | | login, if the server needs it (`TEGEL_MAIL_SMTP_PASSWORD_FILE` reads a file) |
| `smtp.tls` | `starttls` | `tls` encrypts from the first byte; `none` is for development |
| `smtp.timeout` | `30s` | for connecting and for each command |
| `retry_for` | `24h` | how long a message is tried |
| `retention` | `2160h` (90 days) | how long the log keeps it |
| `concurrency` | `2` | messages at once per instance |
| `max_attachments` | `15728640` (15 MiB) | bytes of attachments in one message |

Most providers have an SMTP endpoint, Amazon SES and Brevo among them. The domain in `from` needs the SPF and DKIM records your provider asks for, or mail ends up as spam.

## Development and tests

Generated services run [Mailpit](https://github.com/axllent/mailpit) in `compose.dev.yaml`. It catches everything; read it at http://localhost:8025. `task run` and `task dev` use it too, after `docker compose -f compose.dev.yaml up -d mailpit`.

In tests, `mailtest.New()` collects messages: `mail.WithSender(out)`, then `out.Messages()`; `out.Fail(n, err)` makes attempts fail.

## Escape hatches

- `mail.WithSender(s)` replaces SMTP with anything implementing `Sender`. Return `mail.Permanent(err)` when retrying can't help.
- `mail.WithQueueOptions(...)` adds `jobs` queue options.

Errors: `ErrInvalid` (no recipient, bad address, line breaks in headers, no subject or content), `ErrNotFound`, `ErrNotFailed` (`Retry` on a message that hasn't failed).
