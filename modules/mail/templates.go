package mail

import (
	"bytes"
	"errors"
	"fmt"
	html "html/template"
	"io/fs"
	"path"
	"strings"
	text "text/template"
)

// Templates make the content of messages.
type Templates struct {
	text map[string]*text.Template // "reminder", "reminder.sv"
	html map[string]*html.Template
}

// Content is a rendered template, for a Message.
type Content struct{ Subject, Text, HTML string }

// ParseTemplates reads mail templates from the top of fsys:
//
//   - reminder.txt is the text, and defines the subject:
//     {{define "subject"}}Reminder{{end}}
//   - reminder.html, optional, is the same as HTML
//   - reminder.sv.txt and reminder.sv.html replace them in Swedish
//   - layout.html, optional, goes around all HTML, which is then written as
//     {{define "content"}}…{{end}} and placed with {{template "content" .}}
func ParseTemplates(fsys fs.FS) (*Templates, error) {
	t := &Templates{text: map[string]*text.Template{}, html: map[string]*html.Template{}}
	texts, err := fs.Glob(fsys, "*.txt")
	if err != nil {
		return nil, fmt.Errorf("mail: %w", err)
	}
	var errs []error
	for _, name := range texts {
		tpl, err := text.New(path.Base(name)).Option("missingkey=error").ParseFS(fsys, name)
		switch {
		case err != nil:
			errs = append(errs, fmt.Errorf("mail: %s: %w", name, err))
		case tpl.Lookup("subject") == nil:
			errs = append(errs, fmt.Errorf(`mail: %s: needs {{define "subject"}}`, name))
		default:
			t.text[strings.TrimSuffix(name, ".txt")] = tpl
		}
	}
	pages, err := fs.Glob(fsys, "*.html")
	if err != nil {
		return nil, fmt.Errorf("mail: %w", err)
	}
	const layout = "layout.html"
	hasLayout := false
	for _, name := range pages {
		hasLayout = hasLayout || name == layout
	}
	for _, name := range pages {
		if name == layout {
			continue
		}
		id := strings.TrimSuffix(name, ".html")
		files, root := []string{name}, name
		if hasLayout {
			files, root = []string{layout, name}, layout
		}
		tpl, err := html.New(root).Option("missingkey=error").ParseFS(fsys, files...)
		if err != nil {
			errs = append(errs, fmt.Errorf("mail: %s: %w", name, err))
			continue
		}
		if _, ok := t.text[id]; !ok {
			errs = append(errs, fmt.Errorf("mail: %s: needs %s.txt too, for the subject and for programs that don't show HTML", name, id))
		}
		t.html[id] = tpl
	}
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	return t, nil
}

// Render fills in template name, in lang if it exists in that language.
func (t *Templates) Render(lang, name string, data any) (Content, error) {
	id := name + "." + lang
	tpl, ok := t.text[id]
	if !ok {
		id = name
		if tpl, ok = t.text[id]; !ok {
			return Content{}, fmt.Errorf("mail: no template %s", name)
		}
	}
	var subject, body, page bytes.Buffer
	if err := tpl.ExecuteTemplate(&subject, "subject", data); err != nil {
		return Content{}, fmt.Errorf("mail: %w", err)
	}
	if err := tpl.Execute(&body, data); err != nil {
		return Content{}, fmt.Errorf("mail: %w", err)
	}
	if h, ok := t.html[id]; ok {
		if err := h.Execute(&page, data); err != nil {
			return Content{}, fmt.Errorf("mail: %w", err)
		}
	}
	return Content{
		Subject: strings.Join(strings.Fields(subject.String()), " "),
		Text:    strings.TrimLeft(body.String(), "\r\n"),
		HTML:    page.String(),
	}, nil
}
