package main

import (
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func requestWith(k keys) *http.Request {
	request := httptest.NewRequest("GET", "/", nil)
	request.Header.Set("Cookie", cookieOf(k))
	return request
}

func (p *testPanel) sessions(k keys) []sessionView {
	p.Helper()
	response := p.send("GET", "/api/sessions", "", ordersOf(k))
	var answer struct{ Sessions []sessionView }
	if err := json.NewDecoder(response.Body).Decode(&answer); err != nil || response.StatusCode != http.StatusOK {
		p.Fatalf("sessions: %d, %v", response.StatusCode, err)
	}
	return answer.Sessions
}

// guest enters with a code of ten minutes.
func (p *testPanel) guest() keys {
	p.Helper()
	leaveCode(p.T, p.auth, temporaryLine(chatCode, 160))
	return p.enter(chatCode)
}

func TestATemporaryCodeDoesNotOpenTheHouse(t *testing.T) {
	p := newTestPanel(t)
	guest := p.guest()
	if guest.cookie == p.keys.cookie {
		t.Fatal("the guest has the cookie of the house")
	}
	seen := p.sessions(guest)
	if len(seen) != 1 || !seen[0].Temporary || !seen[0].Current {
		t.Errorf("a guest sees %+v", seen)
	}
	p.want("the panel", p.send("GET", "/api/status", "", map[string]string{"Cookie": cookieOf(guest)}), http.StatusOK)
	p.want("the code of the house", p.send("POST", "/api/code", "{}", ordersOf(guest)), http.StatusNotFound)

	// It cannot put the owner out: neither one by one, nor all together.
	house := p.sessions(p.keys)[0].Name
	p.want("end the owner's", p.send("POST", "/api/sessions/end", `{"session":"`+house+`"}`, ordersOf(guest)), http.StatusOK)
	p.want("the owner", p.send("GET", "/api/status", "", map[string]string{"Cookie": p.cookie()}), http.StatusOK)
	p.want("end all", p.send("POST", "/api/sessions/end-all", "{}", ordersOf(guest)), http.StatusOK)
	p.want("the owner", p.send("GET", "/api/status", "", map[string]string{"Cookie": p.cookie()}), http.StatusOK)
	p.want("the guest", p.send("GET", "/api/status", "", map[string]string{"Cookie": cookieOf(guest)}), http.StatusUnauthorized)
}

func TestATemporarySessionLastsTwelveHoursAtMost(t *testing.T) {
	p := newTestPanel(t)
	leaveCode(t, p.auth, temporaryLine(chatCode, 160))
	response := p.login(chatCode, nil)
	cookie := response.Cookies()[0]
	if cookie.MaxAge != 12*60*60 {
		t.Errorf("the cookie lasts %d seconds", cookie.MaxAge)
	}
	guest := map[string]string{"Cookie": cookieName + "=" + cookie.Value}
	p.clock.advance(12*time.Hour - time.Second)
	p.want("one second before", p.send("GET", "/api/status", "", guest), http.StatusOK)
	p.clock.advance(time.Second)
	p.want("at the end", p.send("GET", "/api/status", "", guest), http.StatusUnauthorized)
	p.want("the owner", p.send("GET", "/api/status", "", map[string]string{"Cookie": p.cookie()}), http.StatusOK)
	p.clock.advance(houseLife)
	p.want("the owner, a year later", p.send("GET", "/api/status", "", map[string]string{"Cookie": p.cookie()}), http.StatusUnauthorized)
}

func TestSessionsAreEndedOneByOneAndAllTogether(t *testing.T) {
	p := newTestPanel(t)
	phone, laptop, guest := p.enter(testCode), p.enter(testCode), p.guest()
	inside := func(k keys) bool {
		return p.send("GET", "/api/status", "", map[string]string{"Cookie": cookieOf(k)}).StatusCode == http.StatusOK
	}
	views := p.sessions(p.keys)
	if len(views) != 4 || !views[0].Current || views[0].Device != "iPhone" || views[0].Temporary || !views[3].Temporary {
		t.Fatalf("sessions = %+v", views)
	}
	p.want("end the phone", p.send("POST", "/api/sessions/end", `{"session":"`+views[1].Name+`"}`, p.actionHeaders()), http.StatusOK)
	if inside(phone) || !inside(laptop) || !inside(guest) || !inside(p.keys) {
		t.Error("ending one session ended another, or did not end it")
	}
	p.want("end the guest", p.send("POST", "/api/sessions/end", `{"session":"`+views[3].Name+`"}`, p.actionHeaders()), http.StatusOK)
	if inside(guest) {
		t.Error("the session of a guest did not end")
	}
	for name, headers := range map[string]map[string]string{
		"no key for orders": with(p.actionHeaders(), ordersHeader, ""), "another origin": with(p.actionHeaders(), "Origin", "http://ps4.local:3773"),
	} {
		p.want(name, p.send("POST", "/api/sessions/end-all", "{}", headers), http.StatusForbidden)
	}
	p.want("the list without the key", p.send("GET", "/api/sessions", "", with(p.actionHeaders(), ordersHeader, "")), http.StatusForbidden)
	p.want("end all", p.send("POST", "/api/sessions/end-all", "{}", p.actionHeaders()), http.StatusOK)
	if inside(laptop) || inside(p.keys) || len(p.auth.sessions.list) != 0 {
		t.Error("somebody is still in")
	}
}

func TestEnteringAgainReplacesTheSessionOfThatBrowser(t *testing.T) {
	p := newTestPanel(t)
	response := p.login(testCode, map[string]string{"Cookie": p.cookie(), "User-Agent": "Mozilla/5.0 (Linux; Android 16)"})
	p.want("again", response, http.StatusOK)
	if list := p.auth.sessions.list; len(list) != 1 || list[0].Device != "Android" {
		t.Errorf("sessions = %+v", list)
	}
	p.want("the old cookie", p.send("GET", "/api/status", "", map[string]string{"Cookie": p.cookie()}), http.StatusUnauthorized)
}

func TestOnlySessionsOfTheHouseSurviveARestart(t *testing.T) {
	file := filepath.Join(t.TempDir(), "sessions.json")
	clock := &fakeClock{at: time.Unix(1_800_000_000, 0)}
	start := func(code string) *Auth {
		auth, err := newAuth(code, file, clock.now)
		if err != nil {
			t.Fatal(err)
		}
		return auth
	}
	enter := func(auth *Auth, temporary bool) keys {
		made, err := auth.sessions.open(temporary, "Mac", "")
		if err != nil {
			t.Fatal(err)
		}
		return made
	}
	inside := func(auth *Auth, k keys) bool {
		_, found := auth.sessions.of(requestWith(k))
		return found
	}
	first := start(testCode)
	house, other, guest := enter(first, false), enter(first, false), enter(first, true)
	raw := readFile(t, file)
	for _, secret := range []string{house.cookie, house.orders, guest.cookie, hashOf(guest.cookie), testCode, normalizeCode(testCode)} {
		if strings.Contains(raw, secret) {
			t.Error("the file has a key, a code or the session of a guest")
		}
	}
	if info, err := os.Stat(file); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("mode of the file: %v, %v", info.Mode(), err)
	}

	second := start(strings.ToUpper(testCode))
	if !inside(second, house) || !inside(second, other) || inside(second, guest) {
		t.Error("after a restart: the house has to stay in, and the guest has to be out")
	}
	who, _ := second.sessions.of(requestWith(house))
	if _, err := second.sessions.end(who, func(one session) bool { return one.Name != who.Name }); err != nil {
		t.Fatal(err)
	}
	if third := start(testCode); !inside(third, house) || inside(third, other) {
		t.Error("a session that was ended came back with a restart")
	}
	if changed := start("other-code"); inside(changed, house) {
		t.Error("a new code of the house has to end the old sessions")
	}
	if err := os.WriteFile(file, []byte(`{"code":`), 0o600); err != nil {
		t.Fatal(err)
	}
	log.SetOutput(io.Discard)
	defer log.SetOutput(os.Stderr)
	if broken := start(testCode); inside(broken, house) {
		t.Error("a broken file opens a session")
	}
}

func TestASessionThatCannotBeForgottenIsReported(t *testing.T) {
	p := newTestPanel(t)
	log.SetOutput(io.Discard)
	defer log.SetOutput(os.Stderr)
	p.auth.sessions.file = filepath.Join(t.TempDir(), "missing", "sessions.json")
	p.want("end all", p.send("POST", "/api/sessions/end-all", "{}", p.actionHeaders()), http.StatusInternalServerError)
}

func TestThereIsRoomForAFewSessionsAndTheOldestGoes(t *testing.T) {
	auth, _ := newTestAuth(t, testCode)
	open := func(temporary bool) keys {
		made, err := auth.sessions.open(temporary, "", "")
		if err != nil {
			t.Fatal(err)
		}
		return made
	}
	house, first, second := open(false), open(true), open(true)
	for range maxTemporarySessions - 1 {
		open(true)
	}
	for name, test := range map[string]struct {
		keys keys
		want bool
	}{"house": {house, true}, "first guest": {first, false}, "second guest": {second, true}} {
		if _, found := auth.sessions.of(requestWith(test.keys)); found != test.want {
			t.Errorf("%s: inside = %v", name, found)
		}
	}
}

func TestCookieAttributes(t *testing.T) {
	recorder := httptest.NewRecorder()
	setCookie(recorder, "x", houseLife)
	cookie := recorder.Result().Cookies()[0]
	if !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode || cookie.MaxAge != 31536000 || cookie.Path != "/" {
		t.Errorf("cookie = %v", cookie)
	}
	if cookie.Secure {
		t.Error("a Secure cookie would never come back over http://ps4.local")
	}
}

func TestNamesOfTheDevices(t *testing.T) {
	for agent, want := range map[string]string{
		"Mozilla/5.0 (iPhone; CPU iPhone OS 26_0 like Mac OS X)": "iPhone", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7)": "Mac",
		"Mozilla/5.0 (Linux; Android 16)": "Android", "Mozilla/5.0 (X11; Linux x86_64)": "Linux", "curl/8.0": "", "": "",
	} {
		request := httptest.NewRequest("GET", "/", nil)
		request.Header.Set("User-Agent", agent)
		if got := deviceOf(request); got != want {
			t.Errorf("%q = %q, want %q", agent, got, want)
		}
	}
}
