package jobs

import "time"

// SetQueueClock replaces the clock Prune uses.
func SetQueueClock[T any](q *Queue[T], now func() time.Time) { q.q.now = now }
