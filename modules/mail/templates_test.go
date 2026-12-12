package mail_test

import (
	"strings"
	"testing"
	"testing/fstest"

	"github.com/iszla/tegel/modules/mail"
)

func TestTemplates(t *testing.T) {
	tpl, err := mail.ParseTemplates(fstest.MapFS{
		"layout.html":     {Data: []byte(`<body>{{template "content" .}}</body>`)},
		"reminder.txt":    {Data: []byte("{{define \"subject\"}}Reminder for {{.Name}}{{end}}\nHi {{.Name}},\n")},
		"reminder.html":   {Data: []byte(`{{define "content"}}<p>Hi {{.Name}}</p>{{end}}`)},
		"reminder.sv.txt": {Data: []byte("{{define \"subject\"}}Påminnelse till {{.Name}}{{end}}Hej {{.Name}},")},
		"plain.txt":       {Data: []byte(`{{define "subject"}}Plain{{end}}Text only`)},
	})
	if err != nil {
		t.Fatal(err)
	}
	data := map[string]string{"Name": "A & B"}
	en, err := tpl.Render("en", "reminder", data)
	if err != nil || en.Subject != "Reminder for A & B" || en.Text != "Hi A & B,\n" || en.HTML != "<body><p>Hi A &amp; B</p></body>" {
		t.Fatalf("%+v, %v", en, err)
	}
	// A language without its own HTML uses none, not the other language's.
	sv, err := tpl.Render("sv", "reminder", data)
	if err != nil || sv.Subject != "Påminnelse till A & B" || sv.Text != "Hej A & B," || sv.HTML != "" {
		t.Fatalf("%+v, %v", sv, err)
	}
	if c, err := tpl.Render("sv", "plain", nil); err != nil || c.Text != "Text only" || c.HTML != "" {
		t.Fatalf("%+v, %v", c, err)
	}
	// What people type can't add headers.
	if c, err := tpl.Render("en", "reminder", map[string]string{"Name": "A\r\nBcc: x@y.example"}); err != nil || strings.ContainsAny(c.Subject, "\r\n") {
		t.Fatalf("%q, %v", c.Subject, err)
	}
	if _, err := tpl.Render("en", "nothing", nil); err == nil {
		t.Fatal("rendered a template that doesn't exist")
	}
	for name, files := range map[string]fstest.MapFS{
		"no subject":     {"a.txt": {Data: []byte("text")}},
		"html only":      {"a.html": {Data: []byte("<p>")}},
		"broken":         {"a.txt": {Data: []byte("{{define \"subject\"}}x{{end}}{{.")}},
		"broken content": {"a.txt": {Data: []byte("{{define \"subject\"}}x{{end}}t")}, "a.html": {Data: []byte("{{if}}")}},
	} {
		if _, err := mail.ParseTemplates(files); err == nil || !strings.Contains(err.Error(), "a.") {
			t.Errorf("%s: %v", name, err)
		}
	}
}
