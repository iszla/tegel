# examples/process

Runs a command and shows it on a page while it works: memory and CPU time every second, and each line it writes. It uses [`modules/sse`](../../modules/sse) and otherwise only the standard library, with a sign-in of its own (ADR-0031).

```sh
go run . ping localhost
```

Open http://localhost:8091 and sign in with the password it prints. `ADDR` and `PASSWORD` change them.

What to look at:

- **`server.go`, `stream`:** lines are sent with an ID, so a page that lost its connection gets the ones it missed. Figures have none, since only the latest matters.
- **The process ends:** `End` tells the page, and it stops connecting.
- **Sign out in another tab:** `Recheck` closes the stream within five seconds, and the page shows the sign-in form.
- **Hide the tab** for more than five seconds: the page lets go of its connection, and catches up when you are back.

Memory and CPU time are only shown on Linux.
