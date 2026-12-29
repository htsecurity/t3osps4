package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const testCode = "fake-0001"

type fakeClock struct{ at time.Time }

func (c *fakeClock) now() time.Time          { return c.at }
func (c *fakeClock) advance(d time.Duration) { c.at = c.at.Add(d) }

func newTestAuth(t *testing.T, code string) (*Auth, *fakeClock) {
	t.Helper()
	clock := &fakeClock{at: time.Unix(1_800_000_000, 0)}
	auth, err := newAuth(code, clock.now)
	if err != nil {
		t.Fatal(err)
	}
	return auth, clock
}

func TestLoginIgnoresCaseSpacesAndHyphens(t *testing.T) {
	auth, _ := newTestAuth(t, testCode+"\n")
	for _, code := range []string{"fake-0001", "FAKE-0001", "fake0001", " fa ke – 00 01 ", "fake\u00a00001", "fake—0001"} {
		if got := auth.login(code); got != loginOK {
			t.Errorf("login(%q) = %v, want loginOK", code, got)
		}
	}
	for _, code := range []string{"", "-", "fake-000", "fake-0001t", "fake_0001", "0001-fake"} {
		if got := auth.login(code); got != loginWrong {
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
		if _, err := loadAuth(path, time.Now); err == nil {
			t.Errorf("%s: the panel would start without a usable code", name)
		}
	}
	if _, err := loadAuth(write("good", testCode+"\n"), time.Now); err != nil {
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

func TestCookieIsDerivedStableAndFollowsTheCode(t *testing.T) {
	first, _ := newTestAuth(t, testCode)
	again, _ := newTestAuth(t, "FAKE0001")
	other, _ := newTestAuth(t, "zzzz-9999")

	if strings.Contains(first.cookieHash, "fake") || len(first.cookieHash) != 64 {
		t.Errorf("cookie should be a 64-digit HMAC, got %q", first.cookieHash)
	}
	if first.cookieHash != again.cookieHash {
		t.Error("the cookie must survive a restart of the panel")
	}
	if first.cookieHash == other.cookieHash {
		t.Error("a new code must end the old sessions")
	}
}

func TestCookieAttributes(t *testing.T) {
	auth, _ := newTestAuth(t, testCode)
	recorder := httptest.NewRecorder()
	auth.setCookie(recorder)
	cookie := recorder.Result().Cookies()[0]
	if !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode || cookie.MaxAge != 31536000 || cookie.Path != "/" {
		t.Errorf("cookie = %v", cookie)
	}
	if cookie.Secure {
		t.Error("a Secure cookie would never come back over http://ps4.local")
	}
}

func TestRateLimitOnWrongCodes(t *testing.T) {
	auth, clock := newTestAuth(t, testCode)
	for range loginBurst * 3 {
		if got := auth.login(testCode); got != loginOK {
			t.Fatalf("right codes must not use up tries, got %v", got)
		}
	}
	for i := range loginBurst {
		if got := auth.login("wrong"); got != loginWrong {
			t.Fatalf("try %d = %v, want loginWrong", i, got)
		}
	}
	if got := auth.login("wrong"); got != loginLimited {
		t.Errorf("after the burst = %v, want loginLimited", got)
	}
	if got := auth.login(testCode); got != loginLimited {
		t.Errorf("the right code must not be told apart while limited, got %v", got)
	}
	clock.advance(loginRefill)
	if got := auth.login(testCode); got != loginOK {
		t.Errorf("after one refill = %v, want loginOK", got)
	}
	clock.advance(24 * time.Hour)
	for range loginBurst {
		auth.login("wrong")
	}
	if got := auth.login("wrong"); got != loginLimited {
		t.Error("a quiet day must not save up more than one burst")
	}
}
