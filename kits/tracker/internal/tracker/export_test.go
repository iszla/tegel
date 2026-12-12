package tracker

import (
	"time"

	"github.com/iszla/tegel/kits/tracker/internal/workspace"
)

// SetClock replaces the clock (tests only).
func (t *Tracker) SetClock(now func() time.Time) { t.now = now }

// Ideas are the automations to start from.
func Ideas(t *Tracker) []workspace.Idea { return t.ideas() }
