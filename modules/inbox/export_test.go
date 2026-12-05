package inbox

import "time"

// SetClock replaces the inbox's clock.
func SetClock(i *Inbox, now func() time.Time) { i.now = now }
