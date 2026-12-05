package tracker_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/iszla/tegel/kits/tracker/internal/tracker"
)

// seed inserts n tasks into the BE project straight into the table (going
// through CreateTask would take minutes), then lets Reconcile build the
// closure and counters. Every task has a few words from a small
// vocabulary, so searches match a known share of them.
func seed(b *testing.B, w *world, n int) {
	b.Helper()
	now := time.Now().UnixMilli() // done tasks stay on boards for a while
	statuses := []string{"todo", "in-progress", "blocked", "done"}
	for i, s := range statuses {
		w.corrupt(b, fmt.Sprintf(`WITH RECURSIVE seq(i) AS (SELECT %d UNION ALL SELECT i + 4 FROM seq WHERE i + 4 < %d)
INSERT INTO tracker_tasks (tenant_id, id, project_id, number, type_id, title, search_text, status_id, assignee_id, created_ms, updated_ms)
SELECT 'acme', 'tsk_b' || i, '%s', 1000 + i, 'task', 'Task ' || i, 'task ' || i || ' word' || (i %% 1000) || ' area' || (i %% 37), '%s',
	CASE WHEN i %% 3 = 0 THEN 'anna' ELSE '' END, %d, %d
FROM seq`, i, n, w.be.ID, s, now, now))
	}
	if _, err := w.tr.Reconcile(w.in("acme")); err != nil {
		b.Fatal(err)
	}
}

func BenchmarkBoardView2k(b *testing.B) {
	w := newWorld(b)
	seed(b, w, 2000)
	boards, err := w.tr.Boards(w.as("anna"))
	w.must(err)
	ctx := w.as("anna")
	b.ResetTimer()
	for b.Loop() {
		v, err := w.tr.BoardView(ctx, boards[0].ID)
		if err != nil || v.Truncated || cards(v) != 2000 {
			b.Fatalf("%v: %d cards, truncated=%v", err, cards(v), v.Truncated)
		}
	}
}

func BenchmarkSearch100k(b *testing.B) {
	w := newWorld(b)
	seed(b, w, 100_000)
	ctx := w.as("anna")
	for name, words := range map[string]string{
		"100 hits":    "word42",       // every 1000th task
		"no hits":     "nothing",      // the whole table scanned
		"two words":   "word42 area5", // both must match
		"common word": "task",         // stops at the limit
		"key prefix":  "task 9999",    // like typing a number
	} {
		b.Run(name, func(b *testing.B) {
			for b.Loop() {
				if _, err := w.tr.List(ctx, tracker.ListOptions{Filter: tracker.Filter{Field: tracker.FieldText, Values: []string{words}}, Limit: 50}); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func cards(v tracker.View) int {
	n := 0
	for _, c := range v.Columns {
		n += len(c.Cards)
	}
	return n
}
