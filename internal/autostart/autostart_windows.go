package autostart

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"golang.org/x/sys/windows/registry"
)

const runKey = `Software\Microsoft\Windows\CurrentVersion\Run`

// approvedKey is where Task Manager's Startup page records the entries the
// user turned off there. A value whose first byte is odd means off.
const approvedKey = `Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run`

// valueName is the entry's name in both keys. Tests change it.
var valueName = "notus-swap"

func (e *Entry) command() string { return `"` + e.Exe + `" -startup` }

// State reports whether Windows will start this binary at sign-in. An entry
// for another copy of notus-swap doesn't count.
func (e *Entry) State() State {
	return State{Supported: true, Enabled: e.registered() && !turnedOff()}
}

func (e *Entry) registered() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	v, _, err := k.GetStringValue(valueName)
	return err == nil && strings.EqualFold(v, e.command())
}

func turnedOff() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, approvedKey, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	v, _, err := k.GetBinaryValue(valueName)
	return err == nil && len(v) > 0 && v[0]&1 == 1
}

// SetEnabled adds or removes the entry. Turning it on also saves the
// settings to start with.
func (e *Entry) SetEnabled(on bool) error {
	if on {
		if err := e.Save(); err != nil {
			return fmt.Errorf("saving the startup settings: %w", err)
		}
	}
	// Removed either way, so an entry turned off in Task Manager can be
	// turned back on here.
	if err := deleteValue(approvedKey); err != nil {
		return err
	}
	if !on {
		if err := deleteValue(runKey); err != nil {
			return err
		}
		os.Remove(path(e.Exe))
		return nil
	}
	k, _, err := registry.CreateKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	return k.SetStringValue(valueName, e.command())
}

func deleteValue(key string) error {
	k, err := registry.OpenKey(registry.CURRENT_USER, key, registry.SET_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer k.Close()
	if err := k.DeleteValue(valueName); err != nil && !errors.Is(err, registry.ErrNotExist) {
		return err
	}
	return nil
}
