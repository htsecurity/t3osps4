package main

import (
	"net/netip"
	"os"
	"path/filepath"
	"testing"
	"time"
)

const testCode = "fake-0001"

var home = netip.MustParseAddr("192.0.2.1") // the address of httptest too

type fakeClock struct{ at time.Time }

func (c *fakeClock) now() time.Time          { return c.at }
func (c *fakeClock) advance(d time.Duration) { c.at = c.at.Add(d) }

func newTestAuth(t *testing.T, code string) (*Auth, *fakeClock) {
	t.Helper()
	clock := &fakeClock{at: time.Unix(1_800_000_000, 0)}
	auth, err := newAuth(code, "", clock.now)
	if err != nil {
		t.Fatal(err)
	}
	return auth, clock
}

func TestLoginIgnoresCaseSpacesAndHyphens(t *testing.T) {
	auth, _ := newTestAuth(t, testCode+"\n")
	for _, code := range []string{"fake-0001", "FAKE-0001", "fake0001", " fa ke – 00 01 ", "fake\u00a00001", "fake—0001"} {
		if got := auth.login(code, home); got != loginHouse {
			t.Errorf("login(%q) = %v, want loginHouse", code, got)
		}
	}
	for _, code := range []string{"", "-", "fake-000", "fake-0001t", "fake_0001", "0001-fake"} {
		if got := auth.login(code, home); got != loginWrong {
			t.Errorf("login(%q) = %v, want loginWrong", code, got)
		}
	}
}

func TestKeyFileMustHoldACode(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	for name, path := range map[string]string{
		"no flag and no credentials": "",
		"missing":                    filepath.Join(dir, "nope"),
		"empty":                      write("empty", ""),
		"only separators":            write("separators", " --- \n"),
		"truncated":                  write("short", "fake\n"),
	} {
		if _, err := loadAuth(path, "", time.Now); err == nil {
			t.Errorf("%s: the panel would start without a usable code", name)
		}
	}
	if _, err := loadAuth(write("good", testCode+"\n"), "", time.Now); err != nil {
		t.Errorf("good key file: %v", err)
	}
}

func TestDefaultKeyFileComesFromSystemdCredentials(t *testing.T) {
	t.Setenv("CREDENTIALS_DIRECTORY", "/run/credentials/ps4-panel.service")
	if got := defaultKeyFile(); got != "/run/credentials/ps4-panel.service/code" {
		t.Errorf("defaultKeyFile() = %q", got)
	}
	t.Setenv("CREDENTIALS_DIRECTORY", "")
	if got := defaultKeyFile(); got != "" {
		t.Errorf("defaultKeyFile() without credentials = %q", got)
	}
}
