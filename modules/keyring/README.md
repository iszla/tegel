# keyring

Encrypts small secrets at rest under master keys from config: TOTP secrets, signing keys, API credentials for third parties. It uses AES-256-GCM. Each sealed value names the key that sealed it, so keys can be rotated.

```go
keys := keyring.New(app)

sealed, err := keys.Seal(secret, []byte("totp:"+userID)) // "k20261203-x7qk2m.<base64url>"
secret, err := keys.Open(sealed, []byte("totp:"+userID))
```

The second argument is associated data. It binds the value to its context (row, purpose), so a sealed value copied to another user's row won't open.

## Config (`keyring`)

| Key | Default | |
|---|---|---|
| `keys` | none (start fails without one) | key ID → base64 32-byte key. Env: `TEGEL_KEYRING_KEYS=k1=<key>,k2=<key>`. `config print` shows the IDs only |
| `primary` | the only key | the key that seals new values; required when there are several keys |

There is no zero-config default on purpose: a key generated and stored next to the database would protect nothing. Create one with:

```sh
myapp keyring generate        # prints k20261203-x7qk2m=<key>
```

In production, put that line in a secret file and set `TEGEL_KEYRING_KEYS_FILE=/run/secrets/keyring`. **Back the key up separately from the database.** Without the key, sealed values can't be recovered; the protection only works if the key and the database are stored apart.

The ID is the date plus a random suffix, so keys generated on the same day don't collide. Key IDs must be unique: in the env form a repeated ID keeps only the last key.

A missing key fails `serve` at start, but `keyring generate` still runs, so you can create the first key.

## Rotation

1. Generate a new key and add it next to the old one, making it primary: `k1=<old>,k2=<new>` with `primary: k2`.
2. New values are sealed with `k2`, and old values still open with `k1`. Use `NeedsReseal` / `Reseal` to rewrite old values, for example in a job.
3. Remove `k1` once nothing sealed with it remains.

`Derive(purpose, n)` returns a key derived from the primary (HKDF-SHA256), for libraries that need a raw key. Rotating the primary changes it, so use it only for short-lived data.
