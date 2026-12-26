# signature

Signs and checks webhooks as the [Standard Webhooks](https://www.standardwebhooks.com) spec says. `modules/webhooks` sends with it. A service that only receives webhooks needs nothing else: no tables, no configuration, no other module of tegel.

```go
import "github.com/iszla/tegel/modules/webhooks/signature"

body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
// ...
if err := signature.Verify(secret, r.Header, body, 5*time.Minute); err != nil {
    http.Error(w, "bad signature", http.StatusUnauthorized)
    return
}
```

- **`Verify`** checks the headers `Webhook-Id`, `Webhook-Timestamp` and `Webhook-Signature` against the body as it was received, so read it before decoding it. The timestamp may differ from now by the tolerance you give. The error is `ErrInvalid`, or another one if the secret isn't `whsec_` and base64.
- **A delivery can come more than once,** with the same `Webhook-Id`. Verify doesn't remember them.
- **`Sign`** and **`NewSecret`** are for senders without `modules/webhooks`.
