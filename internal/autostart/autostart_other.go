//go:build !windows

package autostart

func (e *Entry) State() State { return State{} }

func (e *Entry) SetEnabled(bool) error { return ErrUnsupported }
