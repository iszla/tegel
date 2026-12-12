package workspace_test

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/iszla/tegel/kits/customers/internal/workspace"
	"github.com/iszla/tegel/modules/tenant/tenanttest"
)

func TestPostings(t *testing.T) {
	var got []workspace.Posting
	full := errors.New("full")
	e := start(t, func(w *workspace.Workspace) {
		w.PostingRoles(workspace.PostingRole{ID: "bank", Label: "x", Kind: "asset"})
		w.OnPost(func(_ context.Context, _ *sql.Tx, p workspace.Posting) error {
			if p.ID == "full" {
				return full
			}
			got = append(got, p)
			return nil
		})
	})
	if r := e.ws.Roles(); len(r) != 1 || r[0].ID != "bank" {
		t.Fatalf("%+v", r)
	}
	post := func(p workspace.Posting) error {
		ctx := as(tenanttest.TenantA, "anna")
		return e.db.Tx(ctx, func(tx *sql.Tx) error { return e.ws.Post(ctx, tx, p) })
	}
	lines := []workspace.PostingLine{{Role: "bank", Amount: 5}, {Role: "sales", Amount: -5}}
	must(t, post(workspace.Posting{ID: "1", Date: "2026-01-01", Text: "x", Lines: lines}))
	if len(got) != 1 || got[0].ID != "1" {
		t.Fatalf("%+v", got)
	}
	if err := post(workspace.Posting{ID: "full", Date: "2026-01-01", Text: "x", Lines: lines}); !errors.Is(err, full) {
		t.Fatal(err)
	}
	for _, p := range []workspace.Posting{
		{Date: "2026-01-01", Text: "x", Lines: lines},
		{ID: "2", Text: "x", Lines: lines},
		{ID: "2", Date: "2026-01-01", Lines: lines},
		{ID: "2", Date: "2026-01-01", Text: "x"},
		{ID: "2", Date: "2026-01-01", Text: "x", Lines: lines[:1]},
	} {
		if post(p) == nil {
			t.Errorf("%+v was taken", p)
		}
	}
}
