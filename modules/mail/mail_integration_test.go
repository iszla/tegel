//go:build integration

package mail_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"path/filepath"
	"testing"

	"github.com/iszla/tegel/modules/db/postgres"
	"github.com/iszla/tegel/modules/db/sqlite"
	"github.com/iszla/tegel/modules/mail"
	"github.com/iszla/tegel/modules/tenant/tenanttest"
	"github.com/iszla/tegel/tegeltest"
	"github.com/iszla/tegel/tegeltest/containers"
)

func TestMailpit(t *testing.T) {
	addr, api := containers.Mailpit(t)
	app := tegeltest.New(t, tegeltest.WithEnv(smtpEnv(addr)...))
	e := setupWith(t, app, sqlite.New(app, sqlite.WithPath(filepath.Join(t.TempDir(), "mail.db"))), mail.WithSender(nil))
	m := hello()
	m.Subject = "Faktura åäö " + t.Name()
	m.Attachments = []mail.Attachment{{Name: "Faktura.pdf", File: "acme/invoice.pdf"}}
	e.waitFor(acme(), e.send(acme(), m), mail.Sent)

	req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, api+"/api/v1/search?query="+url.QueryEscape(`subject:"`+t.Name()+`"`), nil)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	var got struct {
		Messages []struct {
			Subject     string
			Attachments int
			To          []struct{ Name, Address string }
		} `json:"messages"`
	}
	if err := json.NewDecoder(res.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if len(got.Messages) != 1 || got.Messages[0].Subject != m.Subject || got.Messages[0].Attachments != 1 || got.Messages[0].To[0].Name != "Åsa Ek" {
		t.Fatalf("%+v", got)
	}
}

func TestPostgres(t *testing.T) {
	app := tegeltest.New(t, tegeltest.WithEnv("TEGEL_MAIL_FROM=hello@acme.example", "TEGEL_DB_URL="+containers.Postgres(t)))
	e := setupWith(t, app, postgres.New(app))
	tenanttest.Schema(t, e.db, "tegel_mail_messages")
	ctx := acme()
	e.waitFor(ctx, e.send(ctx, hello()), mail.Sent)
	if got, err := e.mail.List(ctx, mail.Filter{Ref: "customer:1", Status: mail.Sent}); err != nil || len(got) != 1 {
		t.Fatalf("%v, %v", got, err)
	}
	if _, err := e.mail.Prune(ctx); err != nil {
		t.Fatal(err)
	}
}
