package main

import (
	"bufio"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
)

const keepLines = 500

// line is one line that the process wrote, numbered from 1.
type line struct {
	N    int    `json:"n"`
	Text string `json:"text"`
}

// lineLog keeps the latest lines for any number of readers.
type lineLog struct {
	mu    sync.Mutex
	keep  int
	lines []line
	last  int
	over  bool
	more  chan struct{} // closed, and replaced, when something happens
}

func newLog(keep int) *lineLog { return &lineLog{keep: keep, more: make(chan struct{})} }

func (l *lineLog) add(text string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.last++
	l.lines = append(l.lines, line{l.last, text})
	if len(l.lines) > l.keep {
		l.lines = l.lines[1:]
	}
	close(l.more)
	l.more = make(chan struct{})
}

func (l *lineLog) end() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.over = true
	close(l.more)
	l.more = make(chan struct{})
}

// after returns the lines after number n that are still kept, a channel
// that is closed when there is more, and whether there never will be. A
// number that hasn't been given out, as from before a restart, counts as 0.
func (l *lineLog) after(n int) (lines []line, more <-chan struct{}, over bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if n < 0 || n > l.last {
		n = 0
	}
	skip := max(0, n-(l.last-len(l.lines)))
	return append([]line(nil), l.lines[skip:]...), l.more, l.over
}

// usage is what the process uses right now. Memory and CPU are only known
// on Linux, and 0 elsewhere.
type usage struct {
	Seconds    int     `json:"seconds"`
	MemoryMB   float64 `json:"memoryMB"`
	CPUSeconds float64 `json:"cpuSeconds"`
}

type process struct {
	log     *lineLog
	cmd     *exec.Cmd
	started time.Time
	result  string // read it once log is over
}

// watch starts cmd and collects what it writes.
func watch(cmd *exec.Cmd, log *slog.Logger) (*process, error) {
	p := &process{log: newLog(keepLines), cmd: cmd, started: time.Now()}
	r, w := io.Pipe()
	cmd.Stdout, cmd.Stderr = w, w
	cmd.WaitDelay = 5 * time.Second
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start %s: %w", cmd.Path, err)
	}
	read := make(chan struct{})
	go func() {
		defer close(read)
		lines := bufio.NewScanner(r)
		lines.Buffer(nil, 1<<20)
		for lines.Scan() {
			p.log.add(strings.ToValidUTF8(lines.Text(), "\uFFFD"))
		}
		if err := lines.Err(); err != nil {
			log.Warn("no longer reading what the process writes", "err", err)
			_, _ = io.Copy(io.Discard, r) // or it would wait for us
		}
	}()
	go func() {
		err := cmd.Wait()
		_ = w.Close()
		<-read
		p.result = "exit status 0"
		if err != nil {
			p.result = err.Error()
		}
		log.Info("the process is done", "result", p.result)
		p.log.end()
	}()
	return p, nil
}

func (p *process) usage() usage {
	u := usage{Seconds: int(time.Since(p.started).Seconds())}
	dir := "/proc/" + strconv.Itoa(p.cmd.Process.Pid)
	if b, err := os.ReadFile(dir + "/statm"); err == nil { //nolint:gosec // our own process id
		if f := strings.Fields(string(b)); len(f) > 1 {
			pages, _ := strconv.Atoi(f[1])
			u.MemoryMB = float64(pages*os.Getpagesize()) / (1 << 20)
		}
	}
	if b, err := os.ReadFile(dir + "/stat"); err == nil { //nolint:gosec // our own process id
		// The name, in parentheses, may have spaces. After it, user and
		// system time are fields 12 and 13, in hundredths of a second.
		if f := strings.Fields(string(b[strings.LastIndexByte(string(b), ')')+1:])); len(f) > 12 {
			user, _ := strconv.Atoi(f[11])
			system, _ := strconv.Atoi(f[12])
			u.CPUSeconds = float64(user+system) / 100
		}
	}
	return u
}
