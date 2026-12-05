package tracker_test

import (
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/iszla/tegel/kits/tracker/internal/tracker"
)

func TestAttachments(t *testing.T) {
	w := newWorld(t)
	task := w.create("olle", tracker.NewTask{ProjectID: w.be.ID, TypeID: "task", Title: "Invoices"})
	a, err := w.tr.Attach(w.as("anna"), task.Key, "layout.pdf", "application/pdf", strings.NewReader("%PDF-1.7 hello"))
	w.must(err)
	if a.Name != "layout.pdf" || a.Size != 14 || a.Author != "anna" || a.TaskID != task.ID {
		t.Fatalf("attached %+v", a)
	}
	if _, err := w.tr.Attach(w.as("anna"), task.ID, "", "text/plain", strings.NewReader("x")); !errors.Is(err, tracker.ErrInvalid) {
		t.Fatalf("no name: %v", err)
	}
	list, err := w.tr.Attachments(w.as("bert"), task.ID)
	w.must(err)
	if len(list) != 1 || list[0].ID != a.ID {
		t.Fatalf("list %+v", list)
	}
	got, f, err := w.tr.OpenAttachment(w.as("bert"), a.ID)
	w.must(err)
	body, _ := io.ReadAll(f)
	_ = f.Close()
	if string(body) != "%PDF-1.7 hello" || got.ContentType != "application/pdf" {
		t.Fatalf("opened %+v %q", got, body)
	}
	if err := w.tr.DeleteAttachment(w.as("bert"), a.ID); !errors.Is(err, tracker.ErrForbidden) {
		t.Fatalf("delete someone else's: %v", err)
	}
	w.must(w.tr.DeleteAttachment(w.as("olle"), a.ID)) // a lead of the project
	if list, _ := w.tr.Attachments(w.as("anna"), task.ID); len(list) != 0 {
		t.Fatalf("after delete %+v", list)
	}
	if _, _, err := w.tr.OpenAttachment(w.as("anna"), a.ID); !errors.Is(err, tracker.ErrNotFound) {
		t.Fatalf("open deleted: %v", err)
	}

	secret := w.create("olle", tracker.NewTask{ProjectID: w.sec.ID, TypeID: "task", Title: "Audit"})
	s, err := w.tr.Attach(w.as("olle"), secret.ID, "keys.txt", "text/plain", strings.NewReader("k"))
	w.must(err)
	if _, _, err := w.tr.OpenAttachment(w.as("anna"), s.ID); !errors.Is(err, tracker.ErrNotFound) {
		t.Fatalf("hidden attachment: %v", err)
	}
	if _, err := w.tr.Attach(w.as("anna"), secret.ID, "x.txt", "text/plain", strings.NewReader("x")); !errors.Is(err, tracker.ErrNotFound) {
		t.Fatalf("attach to hidden: %v", err)
	}
}
