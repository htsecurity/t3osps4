package main

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"log"
	"math"
	"net/http"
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
	for _, code := range []string{chatCode, "ABCD EFGH jkmn", "abcdefghjkmn", chatCode} {
		if got := auth.login(code, home); got != loginTemporary {
			t.Errorf("login(%q) = %v, want loginTemporary", code, got)
		}
	}
	if got := auth.login("abcd-efgh-jkmp", home); got != loginWrong {
		t.Errorf("another code = %v, want loginWrong", got)
	}
	wait(chatLife - 1)
	if got := auth.login(chatCode, home); got != loginTemporary {
		t.Errorf("one second before the end = %v, want loginTemporary", got)
	}
	wait(1)
	clock.advance(-24 * time.Hour) // the console got network and put its clock right
	if got := auth.login(chatCode, home); got != loginWrong {
		t.Errorf("at the end = %v, want loginWrong", got)
	}
	if got := auth.login(testCode, home); got != loginHouse {
		t.Errorf("the code of the house afterwards = %v, want loginHouse", got)
	}
}

func TestAClockThatJumpsDoesNotChangeTheEnd(t *testing.T) {
	for _, jump := range []time.Duration{-2 * time.Hour, 2 * time.Hour} {
		auth, clock := newTestAuth(t, testCode)
		wait := leaveCode(t, auth, temporaryLine(chatCode, 100+chatLife))
		clock.advance(jump)
		if got := auth.login(chatCode, home); got != loginTemporary {
			t.Errorf("just after a jump of %v = %v, want loginTemporary", jump, got)
		}
		for range 5 * 60 { // the five hours after its end, every minute
			wait(60)
			clock.advance(time.Minute)
			if got := auth.login(chatCode, home); got == loginTemporary && *auth.temporary.uptime() >= 100+chatLife {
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
			if got := auth.login(code, home); got != loginWrong {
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
		if got := auth.login(chatCode, home); got != loginWrong {
			t.Errorf("%s: %v, want loginWrong", name, got)
		}
	}
	auth.temporary = good
	if got := auth.login(chatCode, home); got != loginTemporary {
		t.Errorf("the good one = %v, want loginTemporary", got)
	}
}

func TestGuessingATemporaryCodeIsLimited(t *testing.T) {
	auth, _ := newTestAuth(t, testCode)
	leaveCode(t, auth, temporaryLine(chatCode, 160))
	for range loginBurst {
		if got := auth.login("wrong-code", home); got != loginWrong {
			t.Fatalf("wrong code = %v", got)
		}
	}
	if got := auth.login(chatCode, home); got != loginLimited {
		t.Errorf("after too many tries = %v, want loginLimited", got)
	}
}

func TestTheCodeOfTheHouseWorksWhileThereIsATemporaryOne(t *testing.T) {
	auth, _ := newTestAuth(t, testCode)
	leaveCode(t, auth, temporaryLine(chatCode, 160))
	if got := auth.login(testCode, home); got != loginHouse {
		t.Errorf("the code of the house = %v, want loginHouse", got)
	}
}

func TestATemporaryCodeInTheFormUntilItEnds(t *testing.T) {
	var logged bytes.Buffer
	log.SetOutput(&logged)
	defer log.SetOutput(os.Stderr)
	p := newTestPanel(t)
	wait := leaveCode(t, p.auth, temporaryLine(chatCode, 160))
	p.enter("ABCD EFGH jkmn")
	wait(60)
	late := p.login(chatCode, nil)
	p.want("late", late, http.StatusUnauthorized)
	if len(late.Cookies()) != 0 {
		t.Error("a code that is over got a cookie")
	}
	if strings.Contains(logged.String(), chatCode) {
		t.Errorf("a code reached the log: %s", logged.String())
	}
}
