package main

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

// The words that ps4-request knows, written out: a typo in either place breaks a button.
var everyAction = []Action{
	"playstation", "poweroff", "restart",
	"light-off", "light-blue", "light-white", "light-orange", "light-purple",
	"fan-normal", "fan-cool", "fan-max",
}

func TestWriteRequestWritesExactlyTheKnownWords(t *testing.T) {
	path := filepath.Join(t.TempDir(), "request")
	for _, action := range everyAction {
		if err := writeRequest(path, action); err != nil {
			t.Fatal(err)
		}
		if got := readFile(t, path); got != string(action)+"\n" {
			t.Errorf("file = %q, want %q", got, string(action)+"\n")
		}
		assertOnlyFile(t, path)
	}
}

func TestWriteRequestRejectsAnythingElse(t *testing.T) {
	path := filepath.Join(t.TempDir(), "request")
	for _, action := range []Action{"", "PlayStation", "playstation\n", " playstation", "playstation apagar", "../request", "reboot",
		"light", "light-", "light-red", "light-Blue", "light-cool", "fan-90", "fan-maximum", "fan-blue", "fan-quiet", "apply"} {
		if err := writeRequest(path, action); !errors.Is(err, errUnknownAction) {
			t.Errorf("writeRequest(%q) = %v, want errUnknownAction", action, err)
		}
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil || len(entries) != 0 {
		t.Errorf("rejected actions left files behind: %v %v", entries, err)
	}
}

// A reader that opens the file at any moment sees a whole word.
func TestWriteRequestIsAtomic(t *testing.T) {
	path := filepath.Join(t.TempDir(), "request")
	if err := writeRequest(path, ActionPowerOff); err != nil {
		t.Fatal(err)
	}
	var writers sync.WaitGroup
	for _, action := range []Action{ActionPlayStation, ActionPowerOff, ActionRestart} {
		writers.Go(func() {
			for range 200 {
				if err := writeRequest(path, action); err != nil {
					t.Error(err)
				}
			}
		})
	}
	done := make(chan struct{})
	go func() { writers.Wait(); close(done) }()
	for {
		switch got := readFile(t, path); got {
		case "playstation\n", "poweroff\n", "restart\n":
		default:
			t.Fatalf("read half a request: %q", got)
		}
		select {
		case <-done:
			assertOnlyFile(t, path)
			return
		default:
		}
	}
}

func TestWriteRequestCleansUpWhenItFails(t *testing.T) {
	dir := t.TempDir()
	if err := writeRequest(filepath.Join(dir, "missing", "request"), ActionPowerOff); err == nil {
		t.Error("a missing directory must be an error")
	}
	// A directory in the way makes the rename fail after the temp file exists.
	path := filepath.Join(dir, "request")
	if err := os.MkdirAll(filepath.Join(path, "full"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := writeRequest(path, ActionPowerOff); err == nil {
		t.Error("a failed rename must be an error")
	}
	assertOnlyFile(t, path)
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func assertOnlyFile(t *testing.T, path string) {
	t.Helper()
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != filepath.Base(path) {
		t.Errorf("leftovers next to the request file: %v", entries)
	}
}
