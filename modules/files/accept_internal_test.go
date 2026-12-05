package files

import "testing"

// Type entries need the name and the content to agree; content sniffing
// can't name every format, so a generic sniff passes except for images.
// No entry lets HTML content through under another name.
func TestAcceptedNeedsNameAndContentToAgree(t *testing.T) {
	for _, c := range []struct {
		accept  string
		name    string
		sniffed string
		want    bool
	}{
		{"image/*", "a.png", "image/png", true},
		{"image/*", "evil.png", "text/html; charset=utf-8", false},
		{"image/*", "x.svg", "text/xml; charset=utf-8", false},
		{"image/*", "a.png", "application/octet-stream", false},
		{"image/*", "photo", "image/jpeg", false},
		{"application/pdf", "r.pdf", "application/pdf", true},
		{"application/pdf", "r.pdf", "text/html; charset=utf-8", false},
		{"application/zip", "a.zip", "application/zip", true},
		{"application/vnd.openxmlformats-officedocument.wordprocessingml.document", "a.docx", "application/zip", true},
		{"text/csv", "a.csv", "text/plain; charset=utf-8", true},
		{".pdf", "r.pdf", "application/pdf", true},
		{".pdf", "r.pdf", "text/html; charset=utf-8", false},
		{".zip", "a.zip", "application/zip", true},
		{".html", "page.html", "text/html; charset=utf-8", true},
		{"text/html", "page.html", "text/html; charset=utf-8", true},
	} {
		if got := accepted([]string{c.accept}, c.name, c.sniffed); got != c.want {
			t.Errorf("%s %s (%s): %v, want %v", c.accept, c.name, c.sniffed, got, c.want)
		}
	}
}
