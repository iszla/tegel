package jobs

import (
	"testing"
	"time"

	"github.com/robfig/cron/v3"
)

// Cron specs without a zone run in UTC whatever the host's zone; robfig
// would use time.Local. Checked on the parsed schedule, since changing
// time.Local in a test races with every goroutine that reads the clock.
func TestCronDefaultsToUTC(t *testing.T) {
	tokyo, err := time.LoadLocation("Asia/Tokyo")
	if err != nil {
		t.Skip("no tzdata:", err)
	}
	for spec, want := range map[string]*time.Location{
		"0 0 * * *":                    time.UTC,
		"@daily":                       time.UTC,
		"CRON_TZ=Asia/Tokyo 0 0 * * *": tokyo,
		"TZ=Asia/Tokyo @daily":         tokyo,
	} {
		s, err := parseSchedule(spec)
		if err != nil {
			t.Fatalf("%s: %v", spec, err)
		}
		cs, ok := s.(*cron.SpecSchedule)
		if !ok {
			t.Fatalf("%s: schedule %T", spec, s)
		}
		if cs.Location.String() != want.String() || (want == time.UTC && cs.Location != time.UTC) {
			t.Errorf("%s: location %v, want %v", spec, cs.Location, want)
		}
	}
}
