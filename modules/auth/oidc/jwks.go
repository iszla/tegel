package oidc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"

	jose "github.com/go-jose/go-jose/v4"
)

// keySet verifies tokens against the provider's JWKS. One keySet lives as
// long as the provider, so keys are fetched once and reused. Unknown key IDs
// refetch the JWKS, at most every refetchAfter, so tokens with made-up key
// IDs can't make every request call the provider. go-oidc's own key set
// drops keys whose algorithm it doesn't know (ML-DSA-65, for one) and
// refetches on every unknown key ID, so this one is used throughout.
type keySet struct {
	url    string
	client *http.Client
	algs   []jose.SignatureAlgorithm

	mu        sync.Mutex
	keys      jose.JSONWebKeySet
	attempted time.Time
	lastErr   error
}

const refetchAfter = 10 * time.Second

// verifiableAlgs are the algorithms keySet verifies: go-oidc's and
// ML-DSA-65, which go-jose verifies but go-oidc drops from key sets.
func verifiableAlgs() []string {
	return append(goOIDCAlgs(), string(jose.MLDSA65))
}

// goOIDCAlgs are the algorithms go-oidc knows. The verifier still narrows
// them to the provider's discovery list before the key set sees a token.
func goOIDCAlgs() []string {
	return []string{"RS256", "RS384", "RS512", "ES256", "ES384", "ES512", "PS256", "PS384", "PS512", "EdDSA"}
}

func newKeySet(url string, client *http.Client, algs []string) *keySet {
	if len(algs) == 0 {
		algs = goOIDCAlgs()
	}
	ks := &keySet{url: url, client: client}
	for _, a := range algs {
		ks.algs = append(ks.algs, jose.SignatureAlgorithm(a))
	}
	return ks
}

// fetchErrKey carries a *error through go-oidc, which flattens the key
// set's errors into strings, so Bearer can tell a JWKS outage from a bad
// token.
type fetchErrKey struct{}

func withFetchErr(ctx context.Context, err *error) context.Context {
	return context.WithValue(ctx, fetchErrKey{}, err)
}

// VerifySignature implements go-oidc's KeySet.
func (k *keySet) VerifySignature(ctx context.Context, token string) ([]byte, error) {
	jws, err := jose.ParseSignedCompact(token, k.algs)
	if err != nil {
		return nil, fmt.Errorf("oidc: malformed jwt: %w", err)
	}
	if len(jws.Signatures) != 1 {
		return nil, errors.New("oidc: want exactly one signature")
	}
	kid := jws.Signatures[0].Header.KeyID
	if payload, ok := k.try(jws, kid); ok {
		return payload, nil
	}
	if err := k.refresh(ctx); err != nil {
		if p, ok := ctx.Value(fetchErrKey{}).(*error); ok {
			*p = err
		}
		return nil, err
	}
	if payload, ok := k.try(jws, kid); ok {
		return payload, nil
	}
	return nil, errors.New("oidc: no key verifies the token")
}

func (k *keySet) try(jws *jose.JSONWebSignature, kid string) ([]byte, bool) {
	k.mu.Lock()
	keys := k.keys.Keys
	k.mu.Unlock()
	for i := range keys {
		if kid != "" && keys[i].KeyID != kid {
			continue
		}
		if payload, err := jws.Verify(&keys[i]); err == nil {
			return payload, true
		}
	}
	return nil, false
}

// refresh fetches the JWKS unless that was tried within refetchAfter; then
// it reports that attempt's result again.
func (k *keySet) refresh(ctx context.Context) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if time.Since(k.attempted) < refetchAfter {
		return k.lastErr
	}
	k.attempted = time.Now()
	// The result is shared, so a client hanging up mustn't fail it for others.
	set, err := k.fetch(context.WithoutCancel(ctx))
	k.lastErr = err
	if err == nil {
		k.keys = set
	}
	return err
}

func (k *keySet) fetch(ctx context.Context) (jose.JSONWebKeySet, error) {
	var set jose.JSONWebKeySet
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, k.url, nil)
	if err != nil {
		return set, err
	}
	res, err := k.client.Do(req)
	if err != nil {
		return set, fmt.Errorf("oidc: fetching keys: %w", err)
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return set, fmt.Errorf("oidc: fetching keys: %s", res.Status)
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&set); err != nil {
		return set, fmt.Errorf("oidc: decoding keys: %w", err)
	}
	return set, nil
}
