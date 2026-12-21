package customers_test

import (
	"strings"
	"testing"

	"github.com/iszla/tegel/kits/customers/internal/customers"
	"github.com/iszla/tegel/modules/mcp"
	"github.com/iszla/tegel/modules/mcp/mcptest"
)

type args = map[string]any

func (e *env) assistant(user string) *mcptest.Assistant {
	e.t.Helper()
	key, _, err := e.mcp.Issue(as(a, user), mcp.NewKey{Name: "Claude", Writes: true})
	must(e.t, err)
	out, err := mcptest.Connect(e.t.(*testing.T), e.srv, "/"+a, key)
	must(e.t, err)
	return out
}

func TestAssistantKeepsCustomers(t *testing.T) {
	e := start(t)
	must(t, e.c.SetFields(as(a, "olle"), []customers.Field{{Name: "Windows", Kind: customers.FieldNumber}}))
	anna := e.assistant("anna")

	type customer struct {
		ID, Name, City, Owner, Email, URL string
		Fields                            map[string]string
		Tags                              []string
		Contacts                          []struct{ ID, Name, Email string }
	}
	var acme, got customer
	anna.Call("customers_create", args{"kind": "company", "name": "Acme", "number": "559999-0008", "city": "Uppsala", "owner": "me", "tags": []string{"vip"}, "fields": args{"windows": "12"}, "contacts": []args{{"name": "Ali", "email": "ali@acme.example"}}}, &acme)
	if acme.Owner != "Anna" || acme.Fields["Windows"] != "12" || len(acme.Contacts) != 1 || !strings.HasSuffix(acme.URL, "/app/customers/"+acme.ID) {
		t.Fatalf("%+v", acme)
	}
	if _, err := anna.Try("customers_create", args{"kind": "company", "name": "acme"}); err == nil || !strings.Contains(err.Error(), acme.ID) {
		t.Fatalf("%v", err)
	}
	anna.Call("customers_create", args{"kind": "company", "name": "Acme", "another": true}, &got)
	if _, err := anna.Try("customers_get", args{"customer": "Acme"}); err == nil || !strings.Contains(err.Error(), got.ID) || !strings.Contains(err.Error(), acme.ID) {
		t.Fatalf("%v", err)
	}
	anna.Call("customers_archive", args{"id": got.ID}, nil)

	got = customer{}
	anna.Call("customers_update", args{"customer": "acme", "city": "Sala", "owner": "nobody"}, &got)
	if got.City != "Sala" || got.Owner != "" || got.Fields["Windows"] != "12" || len(got.Tags) != 1 {
		t.Fatalf("%+v", got)
	}
	anna.Call("customers_set_contact", args{"customer": "Acme", "id": acme.Contacts[0].ID, "email": "a@acme.example"}, nil)
	anna.Call("customers_set_contact", args{"customer": "Acme", "name": "Bo"}, nil)
	got = customer{}
	anna.Call("customers_get", args{"customer": acme.ID}, &got)
	if len(got.Contacts) != 2 || got.Contacts[0].Name != "Ali" || got.Contacts[0].Email != "a@acme.example" {
		t.Fatalf("%+v", got)
	}
	var list struct {
		Customers []customer
		Total     int
	}
	anna.Call("customers_find", args{"text": "sala", "tag": "vip"}, &list)
	if list.Total != 1 || list.Customers[0].ID != acme.ID {
		t.Fatalf("%+v", list)
	}

	// An accountant may look.
	elin := e.assistant("elin")
	elin.Call("customers_find", nil, &list)
	if text, err := elin.Try("customers_update", args{"customer": "Acme", "city": "Lund"}); err == nil {
		t.Fatal(text)
	}
}
