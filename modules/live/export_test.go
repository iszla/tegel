package live

import "context"

// Polling reports whether the poller that feeds streams runs.
func Polling(l *Live) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.stop != nil
}

// Attach registers a stream for user in tenant, as a request would, and
// returns its detach.
func Attach(ctx context.Context, l *Live, tenantID, user string) (cursor int64, detach func(), err error) {
	s := &stream{tenant: tenantID, user: user, topics: map[string]bool{}, events: make(chan row, bufferSize), waiting: newWaiting(), closed: make(chan struct{})}
	cursor, err = l.attach(ctx, s)
	if err != nil {
		return 0, nil, err
	}
	return cursor, func() { l.detach(s) }, nil
}
