package tracker

import "time"

// SetClock replaces the clock (tests only).
func (t *Tracker) SetClock(now func() time.Time) { t.now = now }
