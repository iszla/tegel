package mcp

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/iszla/tegel/modules/auth"
)

// attr in a token's principal makes it an assistant's key: attrReads or
// attrWrites.
const (
	attr       = "mcp"
	attrReads  = "read"
	attrWrites = "write"
)

// Errors of keys.
var (
	ErrInvalid = errors.New("mcp: invalid key")
	ErrNoKey   = errors.New("mcp: no such key")
)

// NewKey is a key to make.
type NewKey struct {
	// Name tells its owner which assistant has it.
	Name string
	// Writes lets the assistant change things. Without it, it only reads.
	Writes bool
	// Expires is when it stops working. Zero: never.
	Expires time.Time
}

// Key is what is known of a key. The key itself is shown once, by Issue.
type Key struct {
	ID, Name               string
	Writes                 bool
	Created, Used, Expires time.Time // Used and Expires may be zero
}

func keyOf(t auth.TokenInfo) Key {
	return Key{ID: t.ID, Name: t.Label, Writes: t.Attrs[attr] == attrWrites, Created: t.Created, Used: t.LastUsed, Expires: t.Expires}
}

// Issue makes a key for an assistant of the signed-in person, in the tenant
// of ctx. The assistant may do what they may at any time, through the tools
// only: their password, settings and the rest of the API stay closed to it.
func (s *Server) Issue(ctx context.Context, in NewKey) (string, Key, error) {
	p, ok := auth.From(ctx)
	in.Name = strings.TrimSpace(in.Name)
	switch {
	case !ok:
		return "", Key{}, fmt.Errorf("%w: nobody is signed in", ErrInvalid)
	case p.Attrs[attr] != "":
		return "", Key{}, fmt.Errorf("%w: an assistant can't make keys", ErrInvalid)
	case in.Name == "" || utf8.RuneCountInString(in.Name) > 100:
		return "", Key{}, fmt.Errorf("%w: a name has 1 to 100 characters", ErrInvalid)
	case !in.Expires.IsZero() && !in.Expires.After(s.now()):
		return "", Key{}, fmt.Errorf("%w: it would have expired already", ErrInvalid)
	}
	attrs := maps.Clone(p.Attrs)
	if attrs == nil {
		attrs = map[string]string{}
	}
	attrs[attr] = attrReads
	if in.Writes {
		attrs[attr] = attrWrites
	}
	key, info, err := s.tokens.Issue(ctx, auth.TokenSpec{
		Principal: auth.Principal{Subject: p.Subject, Name: p.Name, Roles: p.Roles, Attrs: attrs}, Label: in.Name, Expires: in.Expires,
	})
	return key, keyOf(info), err
}

// Keys are the signed-in person's keys in the tenant of ctx, oldest first.
func (s *Server) Keys(ctx context.Context) ([]Key, error) {
	out := []Key{}
	p, ok := auth.From(ctx)
	if !ok {
		return out, nil
	}
	list, err := s.tokens.List(ctx, p.Subject)
	for _, t := range list {
		if t.Attrs[attr] != "" {
			out = append(out, keyOf(t))
		}
	}
	return out, err
}

// Revoke takes back one of the signed-in person's keys.
func (s *Server) Revoke(ctx context.Context, id string) error {
	list, err := s.Keys(ctx)
	if err != nil {
		return err
	}
	for _, k := range list {
		if k.ID == id {
			return s.tokens.Revoke(ctx, id)
		}
	}
	return ErrNoKey
}

// Assistant reports whether ctx is a request of an assistant, and the name
// is whose key it uses.
func Assistant(ctx context.Context) bool {
	p, ok := auth.From(ctx)
	return ok && p.Attrs[attr] != ""
}
