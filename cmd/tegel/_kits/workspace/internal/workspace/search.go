package workspace

import (
	"context"
	"strings"
	"unicode/utf8"
)

// Hit is something a search found.
type Hit struct {
	// Title and Detail are what the person sees: "Karin Holm", "Brf
	// Tallbacken".
	Title, Detail string
	// Path is its page inside the workspace: "customers/cus_1".
	Path string
}

// Source finds one kind of thing. Kits register theirs with Search.
type Source struct {
	// Kind names it for the screens, which have its heading and icon:
	// "customer".
	Kind string
	// Perm is what the caller needs, anywhere in the company, for Find to
	// be asked at all. Find still answers only with what they may see.
	Perm string
	Find func(ctx context.Context, q string, limit int) ([]Hit, error)
}

// Group is what one source found.
type Group struct {
	Kind string
	Hits []Hit
}

const hitsPerSource = 5

// Search adds a source to the search across kits. Call it from the kit's
// New. Results come in the order sources were added.
func (w *Workspace) Search(s Source) { w.sources = append(w.sources, s) }

// Find searches every source the caller may use. A source that fails is
// logged and left out, so the others still answer.
func (w *Workspace) Find(ctx context.Context, q string) ([]Group, error) {
	q = strings.TrimSpace(q)
	if utf8.RuneCountInString(q) < 2 {
		return nil, nil
	}
	var out []Group
	for _, s := range w.sources {
		scopes, all, err := w.Authz.Scopes(ctx, s.Perm)
		if err != nil {
			return nil, err
		}
		if !all && len(scopes) == 0 {
			continue
		}
		hits, err := s.Find(ctx, q, hitsPerSource)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err != nil {
			w.log.ErrorContext(ctx, "search failed", "kind", s.Kind, "err", err)
			continue
		}
		if len(hits) > 0 {
			out = append(out, Group{Kind: s.Kind, Hits: hits})
		}
	}
	return out, nil
}
