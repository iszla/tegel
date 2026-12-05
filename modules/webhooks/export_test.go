package webhooks

import "time"

// SetClock replaces the clock.
func SetClock(w *Webhooks, now func() time.Time) { w.now = now }
