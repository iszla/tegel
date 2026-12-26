// Package sse keeps a server-sent event stream open to one reader: write
// deadlines, heartbeats, a longest lifetime, shutdown and rechecking access.
// What to send, and to whom, is the handler's business. It uses only the
// standard library, and Browser has the other end. See ADR-0031.
package sse

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Browser has browser/sse.js, the module that reads a stream in a page, and
// its types. Serve it with http.FileServerFS, or copy the files into a
// frontend that is built.
//
//go:embed browser/sse.js browser/sse.d.ts
var Browser embed.FS

// HeartbeatHeader tells the reader how many milliseconds pass between
// heartbeats, so it knows when a silence is too long.
const HeartbeatHeader = "Sse-Heartbeat-Ms"

const endEvent = "end"

var (
	// ErrUnsupported is returned by Open when the response can't stream.
	ErrUnsupported = errors.New("sse: the response can't stream: a ResponseWriter wrapper without Unwrap?")
	// ErrClosed is returned when sending on a stream that is over.
	ErrClosed = errors.New("sse: the stream is closed")
)

// Options configures a stream. The zero value works.
type Options struct {
	// Heartbeat is how often a comment is sent, so that proxies keep the
	// connection and the reader knows it is alive. Default 25s.
	Heartbeat time.Duration
	// WriteTimeout is how long one write may take before the reader is let
	// go. It replaces the server's. Default 10s.
	WriteTimeout time.Duration
	// Lifetime is how long the stream stays open; the browser then connects
	// again. Default 15m.
	Lifetime time.Duration
	// Retry is how long the browser waits before it connects again.
	// Default 2s.
	Retry time.Duration
	// Stopping closes the stream when it is closed, or a graceful shutdown
	// waits for it: app.Stopping() in a tegel service.
	Stopping <-chan struct{}
	// Recheck says whether the reader may still listen. The stream closes
	// when it says no, and stays open when it fails. It gets the request's
	// context, which ends with the stream.
	Recheck func(ctx context.Context) (bool, error)
	// RecheckEvery is how often Recheck runs, and the longest it may take.
	// Default 30s.
	RecheckEvery time.Duration
	// RecheckFailed is told when Recheck fails, for a log.
	RecheckFailed func(error)
}

func (o Options) withDefaults() Options {
	for d, def := range map[*time.Duration]time.Duration{
		&o.Heartbeat: 25 * time.Second, &o.WriteTimeout: 10 * time.Second, &o.Lifetime: 15 * time.Minute,
		&o.Retry: 2 * time.Second, &o.RecheckEvery: 30 * time.Second,
	} {
		if *d <= 0 {
			*d = def
		}
	}
	return o
}

// Message is one event with everything it can have.
type Message struct {
	// ID is what the browser gives back as LastEventID when it connects
	// again. Without one, it keeps the last it got.
	ID string
	// Event is the event's name; empty is "message". "end" belongs to End.
	Event string
	// Data is sent as JSON.
	Data any
}

// Stream is an open connection to one reader. Its methods are safe to call
// from several goroutines.
type Stream struct {
	w      http.ResponseWriter
	rc     *http.ResponseController
	o      Options
	lastID string
	cancel context.CancelFunc
	done   chan struct{}

	mu     sync.Mutex // held while writing, so closing waits for a write
	closed bool
}

// Open starts a stream on w and sends its headers. If it fails with
// ErrUnsupported, nothing is written and the handler can still answer.
//
// The handler must not return before the stream is closed, so follow Open
// with defer s.Close().
func Open(w http.ResponseWriter, r *http.Request, o Options) (*Stream, error) {
	s := &Stream{
		w: w, rc: http.NewResponseController(w), o: o.withDefaults(),
		lastID: r.Header.Get("Last-Event-ID"), done: make(chan struct{}),
	}
	if err := s.rc.SetWriteDeadline(time.Time{}); err != nil {
		return nil, fmt.Errorf("%w (%w)", ErrUnsupported, err)
	}
	ctx, cancel := context.WithCancel(r.Context())
	s.cancel = cancel
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("X-Accel-Buffering", "no")
	h.Set(HeartbeatHeader, strconv.FormatInt(s.o.Heartbeat.Milliseconds(), 10))
	if r.ProtoMajor == 1 {
		// The last write deadline stays on the connection, so it can't be
		// used for another request.
		h.Set("Connection", "close")
	}
	w.WriteHeader(http.StatusOK)
	if err := s.write(fmt.Appendf(nil, "retry: %d\n\n", s.o.Retry.Milliseconds()), false); err != nil {
		return nil, err
	}
	go s.keep(ctx)
	if s.o.Recheck != nil {
		go s.recheck(ctx)
	}
	return s, nil
}

// LastEventID is the ID of the last message the browser got before it
// connected again, or empty. It comes from the client: check it.
func (s *Stream) LastEventID() string { return s.lastID }

// Done is closed when the stream is over, whoever ended it. The handler
// should then return.
func (s *Stream) Done() <-chan struct{} { return s.done }

// Send sends data as JSON, as an event with the given name.
func (s *Stream) Send(event string, data any) error {
	return s.SendMessage(Message{Event: event, Data: data})
}

// SendMessage sends m. A message that can't be sent as it is, such as one
// with a line break in its name, is an error and leaves the stream open.
// After any other error the stream is closed.
func (s *Stream) SendMessage(m Message) error {
	if m.Event == endEvent {
		return errors.New(`sse: the event name "end" is reserved, use End`)
	}
	if strings.ContainsAny(m.Event, "\r\n") {
		return fmt.Errorf("sse: line break in the event name %q", m.Event)
	}
	if strings.ContainsAny(m.ID, "\r\n\x00") {
		return fmt.Errorf("sse: line break or null in the ID %q", m.ID)
	}
	data, err := json.Marshal(m.Data) // never has line breaks
	if err != nil {
		return fmt.Errorf("sse: %w", err)
	}
	var b bytes.Buffer
	if m.ID != "" {
		b.WriteString("id: " + m.ID + "\n")
	}
	if m.Event != "" {
		b.WriteString("event: " + m.Event + "\n")
	}
	b.WriteString("data: ")
	b.Write(data)
	b.WriteString("\n\n")
	return s.write(b.Bytes(), false)
}

// End closes the stream and tells the browser that nothing more will come,
// so it doesn't connect again. A page that uses EventSource without the
// module in Browser must listen for the event "end" and close by itself.
func (s *Stream) End() error {
	return s.write([]byte("event: "+endEvent+"\ndata: {}\n\n"), true)
}

// Close closes the stream, once a write in progress is done. The browser
// connects again: use End when there is nothing more to come.
func (s *Stream) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closeLocked()
}

func (s *Stream) closeLocked() {
	if s.closed {
		return
	}
	s.closed = true
	s.cancel()
	// What the server writes after the handler, to a reader that may have
	// stalled.
	_ = s.rc.SetWriteDeadline(time.Now().Add(s.o.WriteTimeout))
	close(s.done)
}

// write sends b, and closes the stream if that fails or last is set.
func (s *Stream) write(b []byte, last bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return ErrClosed
	}
	err := s.rc.SetWriteDeadline(time.Now().Add(s.o.WriteTimeout))
	if err == nil {
		_, err = s.w.Write(b)
	}
	if err == nil {
		err = s.rc.Flush()
	}
	if err == nil {
		// HTTP/2 resets the stream when a deadline passes, even if nothing
		// is being written.
		err = s.rc.SetWriteDeadline(time.Time{})
	}
	if err != nil || last {
		s.closeLocked()
	}
	if err != nil {
		return fmt.Errorf("sse: %w", err)
	}
	return nil
}

// keep sends heartbeats until something ends the stream.
func (s *Stream) keep(ctx context.Context) {
	defer s.Close()
	lifetime := time.NewTimer(s.o.Lifetime)
	defer lifetime.Stop()
	beat := time.NewTicker(s.o.Heartbeat)
	defer beat.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-lifetime.C:
			return
		case <-s.o.Stopping:
			return
		case <-beat.C:
			if s.write([]byte(":\n\n"), false) != nil {
				return
			}
		}
	}
}

func (s *Stream) recheck(ctx context.Context) {
	tick := time.NewTicker(s.o.RecheckEvery)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		one, cancel := context.WithTimeout(ctx, s.o.RecheckEvery)
		ok, err := s.o.Recheck(one)
		cancel()
		switch {
		case ctx.Err() != nil:
			return
		case err != nil:
			if s.o.RecheckFailed != nil {
				s.o.RecheckFailed(err)
			}
		case !ok:
			s.Close()
			return
		}
	}
}
