package main

import (
	"crypto/sha256"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/wispborne/notus-swap/internal/autostart"
	"github.com/wispborne/notus-swap/internal/tray"
)

//go:generate go run winres/gen.go

// maxLog is the size at which the background log starts a new file.
const maxLog = 5 << 20

// hiddenConsole gives a worker a console without a window. The programs it
// runs, such as nvidia-smi and llama-swap, use the same console. Without
// one, Windows would open a window for each of them.
func hiddenConsole() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
}

var getConsoleProcessList = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetConsoleProcessList")

func hasConsole() bool {
	var pid uint32
	n, _, _ := getConsoleProcessList.Call(uintptr(unsafe.Pointer(&pid)), 1)
	return n > 0
}

// startedWithoutWindow reports whether there is nowhere to print to, such as
// after a double-click in Explorer. The manifest (winres/app.manifest) keeps
// Windows 11 24H2 and later from opening a console window then.
func startedWithoutWindow() bool {
	if hasConsole() {
		return false
	}
	h, err := windows.GetStdHandle(windows.STD_ERROR_HANDLE)
	if err != nil || h == 0 || h == windows.InvalidHandle {
		return true
	}
	t, err := windows.GetFileType(h)
	return err != nil || t == windows.FILE_TYPE_UNKNOWN
}

func showError(text string) {
	windows.MessageBox(0, windows.StringToUTF16Ptr(text), windows.StringToUTF16Ptr("notus-swap"), windows.MB_OK|windows.MB_ICONERROR|windows.MB_SETFOREGROUND)
}

func openPage(url string) {
	windows.ShellExecute(0, nil, windows.StringToUTF16Ptr(url), nil, nil, windows.SW_SHOWNORMAL)
}

// superviseInBackground supervises workers from a process without a window,
// with an icon in the notification area. Started from a console, it starts
// itself again without one and returns, so the console can be closed.
func superviseInBackground(log *slog.Logger, exe, listen string) int {
	url := pageURL(listen)
	if hasConsole() {
		cmd := exec.Command(exe, os.Args[1:]...)
		cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.DETACHED_PROCESS | windows.CREATE_NEW_PROCESS_GROUP}
		if err := cmd.Start(); err != nil {
			log.Error("starting notus-swap in the background", "err", err)
			return 1
		}
		fmt.Println("notus-swap is running in the background: " + url)
		return 0
	}

	// Starting it a second time opens its page, as it is already running.
	id := sha256.Sum256([]byte(strings.ToLower(exe) + "|" + listen))
	mutex, err := windows.CreateMutex(nil, false, windows.StringToUTF16Ptr(fmt.Sprintf(`Local\notus-swap-%x`, id[:8])))
	if err == windows.ERROR_ALREADY_EXISTS {
		openPage(url)
		return 0
	}
	defer windows.CloseHandle(mutex)

	logPath := strings.TrimSuffix(exe, ".exe") + ".log"
	file, err := openLogFile(logPath, maxLog)
	if err != nil {
		showError("notus-swap can't write its log.\n\n" + err.Error())
		return 1
	}
	log = slog.New(slog.NewTextHandler(file, nil))
	// llama-swap keeps writing to this pipe while notus-swap restarts, so
	// one pipe serves every worker.
	r, w, err := os.Pipe()
	if err != nil {
		showError(err.Error())
		return 1
	}
	go io.Copy(file, r)

	bg := &background{out: w}
	done := make(chan struct{})
	entry := autostart.New(exe)
	// Workers don't get -tray. After a roll back to a version from before it
	// existed, the worker would refuse to start with it.
	os.Args = append(os.Args[:1:1], entry.Settings.Args...)
	icon := &tray.Icon{}
	exit := func() {
		icon.SetTip("notus-swap (closing)")
		bg.Stop()
	}
	icon.Menu = func() []tray.Item {
		on := entry.State().Enabled
		return []tray.Item{
			{Text: "Open notus-swap", Do: func() { openPage(url) }},
			{},
			{Text: "Start with Windows", Checked: on, Do: func() {
				if err := entry.SetEnabled(!on); err != nil {
					showError("Couldn't change \"Start with Windows\".\n\n" + err.Error())
				}
			}},
			{},
			{Text: "Exit", Do: exit},
		}
	}
	icon.EndSession = func() {
		bg.Stop()
		select {
		case <-done:
		case <-time.After(4 * time.Second): // Windows ends programs after 5
		}
	}
	if err := icon.Show("notus-swap"); err != nil {
		log.Error("showing the icon in the notification area", "err", err)
	}
	code := supervise(log, exe, bg)
	close(done)
	icon.Close()
	if code != 0 && !bg.Stopping() {
		time.Sleep(200 * time.Millisecond) // for the worker's last lines to arrive
		text := "notus-swap stopped because of an error."
		if e := file.LastError(); e != "" {
			text += "\n\n" + e
		}
		showError(text + "\n\nLog: " + logPath)
	}
	return code
}
