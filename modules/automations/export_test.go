package automations

import "time"

// SetClock replaces the clock of rules and runs.
func SetClock(a *Automations, now func() time.Time) { a.now = now }
