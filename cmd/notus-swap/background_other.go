//go:build !windows

package main

import (
	"errors"
	"log/slog"
	"syscall"
)

func hiddenConsole() *syscall.SysProcAttr { return nil }

func startedWithoutWindow() bool { return false }

func showError(string) {}

func superviseInBackground(log *slog.Logger, exe, listen string) int {
	log.Error("exiting", "err", errors.New("-tray and -startup only work on Windows"))
	return 1
}
