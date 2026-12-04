package blog

import (
	"testing"
	"time"
)

func TestPreviewTokens(t *testing.T) {
	clk := &testClock{now: time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)}
	pv := previews{key: []byte("0123456789abcdef0123456789abcdef"), now: clk.Now}
	tok := pv.token(ctxFor("acme"), "pst_1")
	if !pv.valid(ctxFor("acme"), "pst_1", tok) {
		t.Fatal("fresh token rejected")
	}
	for name, ok := range map[string]bool{
		"other post":   pv.valid(ctxFor("acme"), "pst_2", tok),
		"other tenant": pv.valid(ctxFor("beta"), "pst_1", tok),
		"garbage":      pv.valid(ctxFor("acme"), "pst_1", "abc"),
		"tampered":     pv.valid(ctxFor("acme"), "pst_1", tok[:len(tok)-2]+"AA"),
	} {
		if ok {
			t.Errorf("%s accepted", name)
		}
	}
	clk.now = clk.now.Add(24*time.Hour + time.Second)
	if pv.valid(ctxFor("acme"), "pst_1", tok) {
		t.Fatal("expired token accepted")
	}
}
