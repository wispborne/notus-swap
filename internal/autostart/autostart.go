// Package autostart starts notus-swap when the user signs in to Windows.
//
// Windows runs "<exe> -startup" from the user's Run key in the registry. The
// key can't say which folder to start in or which environment variables to
// set, and it allows only 260 characters. So the folder, flags and settings
// notus-swap last ran with are kept in "<exe>.startup.json", and -startup
// reads them back.
package autostart

import (
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
)

// Settings are what notus-swap was started with.
type Settings struct {
	Dir  string            `json:"dir"`
	Args []string          `json:"args"`
	Env  map[string]string `json:"env"`
}

// ErrUnsupported is returned by SetEnabled on systems other than Windows.
var ErrUnsupported = errors.New("starting with the system is only supported on Windows")

// Entry is the startup entry for one notus-swap binary.
type Entry struct {
	Exe      string   // full path of the binary
	Settings Settings // how the next sign-in should start it
}

// State is what the Settings page shows.
type State struct {
	Supported bool `json:"supported"`
	Enabled   bool `json:"enabled"`
}

// New returns the entry for exe, with this process's folder, flags and
// environment.
func New(exe string) *Entry {
	dir, _ := os.Getwd()
	return &Entry{Exe: exe, Settings: Settings{Dir: dir, Args: keptArgs(os.Args[1:]), Env: keptEnv(os.Environ())}}
}

func path(exe string) string { return exe + ".startup.json" }

// Save writes the settings for the next sign-in.
func (e *Entry) Save() error {
	b, err := json.MarshalIndent(e.Settings, "", "  ")
	if err != nil {
		return err
	}
	// Only for this user, because the settings can include tokens.
	return os.WriteFile(path(e.Exe), b, 0o600)
}

// Load reads the settings saved for exe.
func Load(exe string) (Settings, error) {
	var s Settings
	b, err := os.ReadFile(path(exe))
	if err != nil {
		return s, err
	}
	return s, json.Unmarshal(b, &s)
}

// Apply moves this process to the saved folder and sets the saved
// environment variables. One that is already set was set in Windows itself,
// so it may be newer and is kept.
func (s Settings) Apply() error {
	for k, v := range s.Env {
		if _, set := os.LookupEnv(k); !set {
			os.Setenv(k, v)
		}
	}
	return os.Chdir(s.Dir)
}

// keptArgs leaves out the flags that say how to start, because -startup
// always runs in the background.
func keptArgs(args []string) []string {
	return slices.DeleteFunc(slices.Clone(args), func(a string) bool {
		name, _, _ := strings.Cut(strings.TrimLeft(a, "-"), "=")
		return strings.HasPrefix(a, "-") && (name == "tray" || name == "startup")
	})
}

// keptEnv picks the variables notus-swap reads. NOTUS_SUPERVISED and
// NOTUS_BACKGROUND are set by notus-swap for its own worker.
func keptEnv(environ []string) map[string]string {
	out := map[string]string{}
	for _, kv := range environ {
		k, v, _ := strings.Cut(kv, "=")
		if k == "NOTUS_SUPERVISED" || k == "NOTUS_BACKGROUND" {
			continue
		}
		if strings.HasPrefix(k, "NOTUS_") || strings.HasPrefix(k, "GITEA_") || k == "GITHUB_TOKEN" {
			out[k] = v
		}
	}
	return out
}
