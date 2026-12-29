package main

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"log"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const chatCode = "abcd-efgh-jkmn"

const chatLife = 10 * 60

func temporaryLine(code string, end int64) string {
	return fmt.Sprintf("%x %d\n", sha256.Sum256([]byte(normalizeCode(code))), end)
}

// leaveCode writes content as ps4-code would. The machine started 100 seconds ago; the
// result moves that forward.
func leaveCode(t *testing.T, auth *Auth, content string) (wait func(seconds int64)) {
	t.Helper()
	uptime := int64(100)
	auth.temporary = temporaryCode{filepath.Join(t.TempDir(), "code"), func() *int64 { return &uptime }}
	if err := os.WriteFile(auth.temporary.file, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return func(seconds int64) { uptime += seconds }
}

func TestTemporaryCodeOpensUntilItEnds(t *testing.T) {
	auth, clock := newTestAuth(t, testCode)
	wait := leaveCode(t, auth, temporaryLine(chatCode, 100+chatLife))
	for _, code := range []string{chatCode, "ABCD EFGH jkmn", "abcdefghjkmn", chatCode, testCode} {
		if got := auth.login(code); got != loginOK {
			t.Errorf("login(%q) = %v, want loginOK", code, got)
		}
	}
	if got := auth.login("abcd-efgh-jkmp"); got != loginWrong {
		t.Errorf("another code = %v, want loginWrong", got)
	}
	wait(chatLife - 1)
	if got := auth.login(chatCode); got != loginOK {
		t.Errorf("one second before the end = %v, want loginOK", got)
	}
	wait(1)
	clock.advance(-24 * time.Hour) // the console got network and put its clock right
	if got := auth.login(chatCode); got != loginWrong {
		t.Errorf("at the end = %v, want loginWrong", got)
	}
	if got := auth.login(testCode); got != loginOK {
		t.Errorf("the code of the house afterwards = %v, want loginOK", got)
	}
}

func TestAClockThatJumpsDoesNotChangeTheEnd(t *testing.T) {
	for _, jump := range []time.Duration{-2 * time.Hour, 2 * time.Hour} {
		auth, clock := newTestAuth(t, testCode)
		wait := leaveCode(t, auth, temporaryLine(chatCode, 100+chatLife))
		clock.advance(jump)
		if got := auth.login(chatCode); got != loginOK {
			t.Errorf("just after a jump of %v = %v, want loginOK", jump, got)
		}
		for range 5 * 60 { // the five hours after its end, every minute
			wait(60)
			clock.advance(time.Minute)
			if got := auth.login(chatCode); got == loginOK && *auth.temporary.uptime() >= 100+chatLife {
				t.Fatalf("after a jump of %v it opens again", jump)
			}
		}
	}
}

func TestBrokenTemporaryFilesOpenNothing(t *testing.T) {
	good := strings.Fields(temporaryLine(chatCode, 160))
	for name, content := range map[string]string{
		"empty":              "",
		"hash alone":         good[0],
		"no hash":            "- " + good[1],
		"short hash":         good[0][:62] + " " + good[1],
		"long hash":          good[0] + "00 " + good[1],
		"not hexadecimal":    strings.Repeat("g", 64) + " " + good[1],
		"end is not a time":  good[0] + " tomorrow",
		"a third word":       good[0] + " " + good[1] + " 1",
		"code in clear":      chatCode + " " + good[1],
		"ends too late":      temporaryLine(chatCode, 100+temporaryMaxSeconds+1),
		"ends now":           temporaryLine(chatCode, 100),
		"end before 1970":    temporaryLine(chatCode, -1),
		"the largest end":    temporaryLine(chatCode, math.MaxInt64),
		"the smallest end":   temporaryLine(chatCode, math.MinInt64),
		"too long to be one": strings.Repeat(" ", temporaryFileBytes) + good[0] + " " + good[1],
	} {
		auth, _ := newTestAuth(t, testCode)
		leaveCode(t, auth, content)
		for _, code := range []string{chatCode, "", "-"} {
			if got := auth.login(code); got != loginWrong {
				t.Errorf("%s: login(%q) = %v, want loginWrong", name, code, got)
			}
		}
	}
}

func TestWithoutAFileOrAnUptimeThereIsNoTemporaryCode(t *testing.T) {
	auth, _ := newTestAuth(t, testCode)
	leaveCode(t, auth, temporaryLine(chatCode, 160))
	good := auth.temporary
	for name, broken := range map[string]temporaryCode{
		"zero value":  {},
		"no file set": {"", good.uptime},
		"missing":     {good.file + ".missing", good.uptime},
		"a folder":    {t.TempDir(), good.uptime},
		"no reader":   {good.file, nil},
		"unreadable":  {good.file, func() *int64 { return nil }},
	} {
		auth.temporary = broken
		if got := auth.login(chatCode); got != loginWrong {
			t.Errorf("%s: %v, want loginWrong", name, got)
		}
	}
	auth.temporary = good
	if got := auth.login(chatCode); got != loginOK {
		t.Errorf("the good one = %v, want loginOK", got)
	}
}

func TestGuessingATemporaryCodeIsLimited(t *testing.T) {
	auth, _ := newTestAuth(t, testCode)
	leaveCode(t, auth, temporaryLine(chatCode, 160))
	for range loginBurst {
		if got := auth.login("wrong-code"); got != loginWrong {
			t.Fatalf("wrong code = %v", got)
		}
	}
	if got := auth.login(chatCode); got != loginLimited {
		t.Errorf("after too many tries = %v, want loginLimited", got)
	}
}

func TestTemporaryCodeThroughTheLinkAndTheForm(t *testing.T) {
	var logged bytes.Buffer
	log.SetOutput(&logged)
	defer log.SetOutput(os.Stderr)
	p := newTestPanel(t)
	wait := leaveCode(t, p.auth, temporaryLine(chatCode, 160))
	form := map[string]string{"Content-Type": "application/x-www-form-urlencoded"}
	for name, response := range map[string]*http.Response{
		"link": p.send("GET", "/login?code="+chatCode, "", nil),
		"form": p.send("POST", "/login", url.Values{"code": {"ABCD EFGH jkmn"}}.Encode(), form),
	} {
		cookies := response.Cookies()
		p.want(name, response, http.StatusSeeOther)
		if len(cookies) != 1 || cookies[0].Value != p.auth.cookieHash {
			t.Errorf("%s: cookies = %v", name, cookies)
		}
	}
	wait(60)
	late := p.send("GET", "/login?code="+chatCode, "", nil)
	p.want("late", late, http.StatusUnauthorized)
	if len(late.Cookies()) != 0 {
		t.Error("a code that is over got a cookie")
	}
	if strings.Contains(logged.String(), chatCode) {
		t.Errorf("a code reached the log: %s", logged.String())
	}
}
