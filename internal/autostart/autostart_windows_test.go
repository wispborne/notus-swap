package autostart

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows/registry"
)

func TestRegistryEntry(t *testing.T) {
	valueName = "notus-swap-test"
	t.Cleanup(func() {
		deleteValue(runKey)
		deleteValue(approvedKey)
	})
	e := &Entry{Exe: filepath.Join(t.TempDir(), "notus-swap.exe"), Settings: Settings{Dir: `C:\`}}
	set := func(on bool) {
		t.Helper()
		if err := e.SetEnabled(on); err != nil {
			t.Fatal(err)
		}
		if got := e.State().Enabled; got != on {
			t.Fatalf("enabled is %v after SetEnabled(%v)", got, on)
		}
	}
	if e.State().Enabled {
		t.Fatal("on before it was turned on")
	}
	set(false) // turning off what is off is fine
	set(true)
	if _, err := Load(e.Exe); err != nil {
		t.Fatal(err)
	}
	other := &Entry{Exe: filepath.Join(t.TempDir(), "notus-swap.exe")}
	if other.State().Enabled {
		t.Error("another copy's entry counts as this one's")
	}

	// Turned off on Task Manager's Startup page.
	k, _, err := registry.CreateKey(registry.CURRENT_USER, approvedKey, registry.SET_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	defer k.Close()
	if err := k.SetBinaryValue(valueName, []byte{3, 0, 0, 0, 1, 2, 3, 4, 5, 6, 7, 8}); err != nil {
		t.Fatal(err)
	}
	if e.State().Enabled {
		t.Error("on although Task Manager turned it off")
	}
	set(true)
	set(false)
	if _, err := os.Stat(path(e.Exe)); err == nil {
		t.Error("the settings file is still there after turning it off")
	}
}
