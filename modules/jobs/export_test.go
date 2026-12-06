package jobs

import "time"

// SetQueueClock replaces the clock Prune uses.
func SetQueueClock[T any](q *Queue[T], now func() time.Time) { q.q.now = now }

// SetAfterKeyConflict runs fn between Enqueue's conflicting INSERT and its
// lookup of the waiting twin.
func SetAfterKeyConflict[T any](q *Queue[T], fn func()) { q.q.afterKeyConflict = fn }
