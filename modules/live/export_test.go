package live

// Polling reports whether the poller that feeds streams runs.
func Polling(l *Live) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.stop != nil
}
