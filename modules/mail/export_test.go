package mail

import "time"

// SetClock replaces the clock.
func SetClock(m *Mail, now func() time.Time) { m.now = now }
