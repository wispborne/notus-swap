package main

import (
	"io"
	"net"
	"os"
	"os/exec"
	"sync"

	"github.com/wispborne/notus-swap/internal/autostart"
)

// In the background (Windows only), the supervisor has no window. It shows
// an icon in the notification area instead, and writes its own log and its
// worker's to a file next to the binary. It keeps its worker's standard
// input open; closing it asks the worker to stop, because Windows has no way
// to send Ctrl-C to a program without a window. If the supervisor itself is
// ended, Windows closes it, so the worker and llama-swap stop too.

// backgroundEnv is set to "1" in the environment of a worker that must stop
// when its standard input closes.
const backgroundEnv = "NOTUS_BACKGROUND"

// background is what the supervisor needs to run workers without a window.
type background struct {
	out *os.File // where workers write their output

	mu       sync.Mutex
	stdin    io.Closer // the running worker's
	stopping bool
}

// start starts a worker that writes to b.out and stops when Stop is called.
func (b *background) start(cmd *exec.Cmd) error {
	cmd.Stdin = nil
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	cmd.Stdout, cmd.Stderr = b.out, b.out
	cmd.Env = append(cmd.Env, backgroundEnv+"=1")
	cmd.SysProcAttr = hiddenConsole()
	if err := cmd.Start(); err != nil {
		return err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.stdin = in
	if b.stopping {
		in.Close()
	}
	return nil
}

// Stop asks the worker to stop, and the supervisor not to start another.
func (b *background) Stop() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.stopping = true
	if b.stdin != nil {
		b.stdin.Close()
	}
}

func (b *background) Stopping() bool {
	if b == nil {
		return false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.stopping
}

// stopWithSupervisor calls stop once the supervisor closes this worker's
// standard input. It does nothing for a worker with a window.
func stopWithSupervisor(stop func()) {
	if os.Getenv(backgroundEnv) != "1" {
		return
	}
	go func() {
		io.Copy(io.Discard, os.Stdin)
		stop()
	}()
}

// loadStartup puts back the settings saved for -startup, before the flags
// are read. args are the program's arguments; it returns the ones to use.
func loadStartup(exe string, args []string) ([]string, error) {
	s, err := autostart.Load(exe)
	if err != nil {
		return nil, err
	}
	if err := s.Apply(); err != nil {
		return nil, err
	}
	return append([]string{args[0], "-tray"}, s.Args...), nil
}

// pageURL is the address of notus-swap's pages on this computer, for the
// -listen address.
func pageURL(listen string) string {
	host, port, err := net.SplitHostPort(listen)
	if err != nil {
		return "http://" + listen + "/notus/"
	}
	if ip := net.ParseIP(host); host == "" || ip != nil && ip.IsUnspecified() {
		host = "localhost"
	}
	return "http://" + net.JoinHostPort(host, port) + "/notus/"
}
