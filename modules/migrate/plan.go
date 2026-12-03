package migrate

import (
	"errors"
	"fmt"
	"strings"
)

// Type values in the history table.
const (
	typeSQL      = "SQL"
	typeBaseline = "BASELINE"
)

// States shown by `migrate info`.
const (
	StatePending       = "Pending"
	StateSuccess       = "Success"
	StateBaseline      = "Baseline"
	StateBelowBaseline = "Below baseline"
	StateMissing       = "Missing"
	StateChanged       = "Changed"
	StateOutOfOrder    = "Out of order"
	StateOutdated      = "Outdated"
	StateFailed        = "Failed"
)

// row is one entry of the history table.
type row struct {
	rank        int
	version     string // "" for repeatable
	description string
	typ         string
	script      string
	checksum    int64
	installedOn string
	success     bool
}

// Status is one line of `migrate info`.
type Status struct {
	Version     string
	Description string
	Type        string
	Script      string
	State       string
	InstalledOn string
}

type plan struct {
	pending []script
	info    []Status
	errs    []error
}

func (p plan) err() error {
	if len(p.errs) == 0 {
		return nil
	}
	return joinErrors(p.errs)
}

func joinErrors(errs []error) error {
	msgs := make([]string, len(errs))
	for i, e := range errs {
		msgs[i] = e.Error()
	}
	return errors.New(strings.Join(msgs, "; "))
}

// makePlan compares local scripts with the history and decides what to run.
func makePlan(scripts []script, applied []row, outOfOrder bool) plan {
	var p plan
	byVersion := map[string]row{}
	lastRepeatable := map[string]row{}
	var baseline, highest version
	for _, r := range applied {
		switch {
		case !r.success:
			p.errs = append(p.errs, fmt.Errorf("migration %s (%s) failed earlier; fix the database and delete its history row", r.version, r.script))
		case r.typ == typeBaseline:
			baseline, _ = parseVersion(r.version)
		case r.version == "":
			lastRepeatable[r.description] = r
			continue
		}
		if r.version != "" {
			byVersion[r.version] = r
			if v, err := parseVersion(r.version); err == nil && v.compare(highest) > 0 {
				highest = v
			}
		}
	}

	local := map[string]bool{}
	for _, s := range scripts {
		if s.repeatable() {
			continue
		}
		key := s.version.String()
		local[key] = true
		st := Status{Version: key, Description: s.description, Type: typeSQL, Script: s.name}
		r, done := byVersion[key]
		switch {
		case done && r.typ == typeBaseline:
			st.State, st.InstalledOn, st.Type = StateBaseline, r.installedOn, typeBaseline
		case done && r.checksum != s.checksum:
			st.State, st.InstalledOn = StateChanged, r.installedOn
			p.errs = append(p.errs, fmt.Errorf("%s was changed after it was applied (checksum %d, applied %d); add a new migration instead", s.name, s.checksum, r.checksum))
		case done:
			st.State, st.InstalledOn = StateSuccess, r.installedOn
		case baseline != nil && s.version.compare(baseline) <= 0:
			st.State = StateBelowBaseline
		case highest != nil && s.version.compare(highest) < 0:
			st.State = StateOutOfOrder
			if outOfOrder {
				p.pending = append(p.pending, s)
			} else {
				p.errs = append(p.errs, fmt.Errorf("%s is older than the latest applied version %s; set migrate.out_of_order=true to apply it", s.name, highest))
			}
		default:
			st.State = StatePending
			p.pending = append(p.pending, s)
		}
		p.info = append(p.info, st)
	}
	for _, r := range applied {
		if r.version != "" && r.typ != typeBaseline && !local[r.version] {
			p.info = append(p.info, Status{Version: r.version, Description: r.description, Type: r.typ, Script: r.script, State: StateMissing, InstalledOn: r.installedOn})
			p.errs = append(p.errs, fmt.Errorf("migration %s (%s) was applied but is missing locally", r.version, r.script))
		}
		if r.typ == typeBaseline && !local[r.version] {
			p.info = append(p.info, Status{Version: r.version, Description: r.description, Type: typeBaseline, State: StateBaseline, InstalledOn: r.installedOn})
		}
	}

	for _, s := range scripts {
		if !s.repeatable() {
			continue
		}
		st := Status{Description: s.description, Type: typeSQL, Script: s.name}
		r, done := lastRepeatable[s.description]
		switch {
		case !done:
			st.State = StatePending
			p.pending = append(p.pending, s)
		case r.checksum != s.checksum:
			st.State, st.InstalledOn = StateOutdated, r.installedOn
			p.pending = append(p.pending, s)
		default:
			st.State, st.InstalledOn = StateSuccess, r.installedOn
		}
		p.info = append(p.info, st)
	}
	return p
}
