package main

import (
	"bytes"
	"os"
	"strconv"
	"strings"
	"sync"
)

// logFile is the log of a notus-swap running in the background, where there
// is no window to print to. When it passes max bytes, it is renamed to
// "<path>.old", replacing the one before, and a new one is started.
type logFile struct {
	path string
	max  int64

	mu        sync.Mutex
	f         *os.File
	size      int64
	lastError string
}

func openLogFile(path string, max int64) (*logFile, error) {
	l := &logFile{path: path, max: max}
	return l, l.open()
}

func (l *logFile) open() error {
	f, err := os.OpenFile(l.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	l.f, l.size = f, 0
	if st, err := f.Stat(); err == nil {
		l.size = st.Size()
	}
	return nil
}

func (l *logFile) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for line := range bytes.Lines(p) {
		if bytes.Contains(line, []byte("level=ERROR")) {
			l.lastError = string(line)
		}
	}
	if l.size > l.max && l.f != nil {
		l.f.Close()
		os.Rename(l.path, l.path+".old")
		if err := l.open(); err != nil {
			l.f = nil
		}
	}
	// A log that can't be written must not stop the programs writing to it.
	if l.f != nil {
		n, _ := l.f.Write(p)
		l.size += int64(n)
	}
	return len(p), nil
}

// LastError is the message of the last error logged, or "".
func (l *logFile) LastError() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return errorText(l.lastError)
}

// errorText takes the err value from a log line, or else its msg value and
// what follows.
func errorText(line string) string {
	line = strings.TrimSpace(line)
	if _, v, ok := strings.Cut(line, " err="); ok {
		if q, err := strconv.QuotedPrefix(v); err == nil {
			if s, err := strconv.Unquote(q); err == nil {
				return s
			}
		}
		return v
	}
	if _, v, ok := strings.Cut(line, " msg="); ok {
		return v
	}
	return line
}
