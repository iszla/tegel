# tracker-app

A sample app for the tracker kit (`kits/tracker`), built the way a third party would: only the tracker's public HTTP API and its signed webhooks, and only the Go standard library.

It links pull requests to tasks. When someone comments on a task with a pull request URL (`https://github.com/acme/api/pull/42`), it adds a remote link "PR #42 · open" to the task. Only `https` URLs on `PR_HOST` (default `github.com`) of the form `/<owner>/<repo>/pull/<n>` count.

## Try it

1. In the workspace, open Settings › Apps and webhooks › Install an app:
   - id `prlinks`, name `PR links`, role “Can work” (it writes links), the projects it may see;
   - webhook URL `http://localhost:8090/hook`, event `comment.created`.

   For a receiver on localhost, the tracker must allow it: `TEGEL_HTTPCLIENT_WEBHOOKS_ALLOW_PRIVATE=127.0.0.1/32` and `TEGEL_WEBHOOKS_ALLOW_HTTP=true`.
2. Copy the token and secret shown once, and run:

   ```sh
   TRACKER_URL=http://localhost:8080 TRACKER_TOKEN=tok_... WEBHOOK_SECRET=whsec_... go run .
   ```
3. Comment on a task with a pull request URL.

## What it shows

- **Verifying deliveries** (`verify` in `app.go`): the `Webhook-Signature` header is `v1,` and the base64 HMAC-SHA256 of `<Webhook-Id>.<Webhook-Timestamp>.<body>`, under the secret's key (the base64 after `whsec_`). Reject old timestamps.
- **Idempotency:** deliveries aren't ordered and may come twice. It skips ids it has handled, and setting a remote link with the same URL replaces it.
- **Retries:** answering 5xx makes the tracker try again later, backing off for up to about a day.
- **Comments are untrusted input:** anyone who can comment writes the text the app reads. It links only URLs on the configured host, so a comment can't make an arbitrary URL look like a link from the integration.
- **Access:** the app sees only what its role allows. A comment on a task in a project it can't see never reaches it.
