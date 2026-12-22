package autostart

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestKeptArgs(t *testing.T) {
	got := keptArgs([]string{"-listen", ":8080", "-tray", "--tray=true", "-startup", "-db", "tray"})
	if want := []string{"-listen", ":8080", "-db", "tray"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestKeptEnv(t *testing.T) {
	got := keptEnv([]string{"PATH=x", "NOTUS_DB=a=b", "NOTUS_SUPERVISED=1", "NOTUS_BACKGROUND=1", "GITEA_URL=u", "GITHUB_TOKEN=t", "GITHUB_ACTIONS=true"})
	if want := map[string]string{"NOTUS_DB": "a=b", "GITEA_URL": "u", "GITHUB_TOKEN": "t"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestSaveLoadApply(t *testing.T) {
	t.Chdir(t.TempDir()) // puts the folder back afterwards
	dir := t.TempDir()
	t.Setenv("NOTUS_TEST_SET", "windows")
	t.Setenv("NOTUS_TEST_UNSET", "")
	os.Unsetenv("NOTUS_TEST_UNSET")
	e := &Entry{Exe: filepath.Join(t.TempDir(), "notus-swap.exe"), Settings: Settings{
		Dir: dir, Args: []string{"-listen", ":1"},
		Env: map[string]string{"NOTUS_TEST_SET": "saved", "NOTUS_TEST_UNSET": "saved"},
	}}
	if _, err := Load(e.Exe); err == nil {
		t.Fatal("loaded settings that were never saved")
	}
	if err := e.Save(); err != nil {
		t.Fatal(err)
	}
	s, err := Load(e.Exe)
	if err != nil || !reflect.DeepEqual(s, e.Settings) {
		t.Fatalf("got %+v %v, want %+v", s, err, e.Settings)
	}
	if err := s.Apply(); err != nil {
		t.Fatal(err)
	}
	if a, b := os.Getenv("NOTUS_TEST_SET"), os.Getenv("NOTUS_TEST_UNSET"); a != "windows" || b != "saved" {
		t.Errorf("env after Apply: %q %q", a, b)
	}
	wd, _ := os.Getwd()
	a, _ := os.Stat(wd)
	b, _ := os.Stat(dir)
	if !os.SameFile(a, b) {
		t.Errorf("folder after Apply is %s, want %s", wd, dir)
	}
}
