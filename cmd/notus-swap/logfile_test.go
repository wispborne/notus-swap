package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLogFileStartsANewFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "notus-swap.log")
	l, err := openLogFile(path, 20)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { l.f.Close() }()
	for _, s := range []string{"first line, over twenty bytes\n", "second line, over twenty bytes\n", "third\n"} {
		l.Write([]byte(s))
	}
	now, _ := os.ReadFile(path)
	old, _ := os.ReadFile(path + ".old")
	if string(now) != "third\n" || !strings.HasPrefix(string(old), "second") {
		t.Errorf("log %q, old %q", now, old)
	}
}

func TestErrorText(t *testing.T) {
	for line, want := range map[string]string{
		`time=x level=ERROR msg=exiting err="listen tcp :80: \"in use\"" more=1`: `listen tcp :80: "in use"`,
		`time=x level=ERROR msg=exiting err=EOF`:                                 `EOF`,
		`time=x level=ERROR msg="could not start"`:                               `"could not start"`,
		"": "",
	} {
		if got := errorText(line); got != want {
			t.Errorf("%s: got %s, want %s", line, got, want)
		}
	}
}
