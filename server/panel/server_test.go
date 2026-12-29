package main

import (
	"bytes"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

const testHost = "ps4.local"

type testPanel struct {
	*testing.T
	handler     http.Handler
	auth        *Auth
	clock       *fakeClock
	requestFile string
	keys        keys // of a device that entered with the code of the house
}

func newTestPanel(t *testing.T) *testPanel {
	t.Helper()
	auth, clock := newTestAuth(t, testCode)
	house, err := auth.sessions.open(false, "iPhone", "")
	if err != nil {
		t.Fatal(err)
	}
	requestFile := filepath.Join(t.TempDir(), "request")
	system := System{root: t.TempDir(), instance: "abc", probe: closedPorts, thermometer: &thermometer{}, fan: &fanReader{}}
	server := &Server{
		auth:        auth,
		system:      system,
		stats:       newMonitor(system),
		requestFile: requestFile,
		shareUser:   "ps4",
		hostname:    func() (string, error) { return "PS4", nil },
	}
	return &testPanel{T: t, handler: server.handler(), auth: auth, clock: clock, requestFile: requestFile, keys: house}
}

func (p *testPanel) cookie() string { return cookieOf(p.keys) }

func cookieOf(k keys) string { return cookieName + "=" + k.cookie }

// login sends the form as the page does. more: other headers, or "" to take one away.
func (p *testPanel) login(code string, more map[string]string) *http.Response {
	headers := map[string]string{"Content-Type": "application/x-www-form-urlencoded", "Origin": "http://" + testHost}
	for name, value := range more {
		headers = with(headers, name, value)
	}
	return p.send("POST", "/login", url.Values{"code": {code}}.Encode(), headers)
}

// enter is a device that types the code, and what its browser keeps.
func (p *testPanel) enter(code string) keys {
	p.Helper()
	response := p.login(code, nil)
	body, err := io.ReadAll(response.Body)
	found := regexp.MustCompile(`<script id="orders" type="application/json">"(\w+)"</script>`).FindSubmatch(body)
	cookies := response.Cookies()
	if err != nil || response.StatusCode != http.StatusOK || len(cookies) != 1 || found == nil {
		p.Fatalf("login: %d with cookies %v, %v: %s", response.StatusCode, cookies, err, body)
	}
	return keys{cookies[0].Value, string(found[1])}
}

func (p *testPanel) send(method, target, body string, headers map[string]string) *http.Response {
	request := httptest.NewRequest(method, target, strings.NewReader(body))
	request.Host = testHost
	for name, value := range headers {
		if name == "Host" {
			request.Host = value
			continue
		}
		if name == "RemoteAddr" {
			request.RemoteAddr = value
			continue
		}
		request.Header.Set(name, value)
	}
	recorder := httptest.NewRecorder()
	p.handler.ServeHTTP(recorder, request)
	return recorder.Result()
}

func (p *testPanel) want(name string, got *http.Response, status int) {
	p.Helper()
	if got.StatusCode != status {
		p.Errorf("%s: status %d, want %d", name, got.StatusCode, status)
	}
}

func (p *testPanel) actionHeaders() map[string]string { return ordersOf(p.keys) }

func ordersOf(k keys) map[string]string {
	return map[string]string{"Cookie": cookieOf(k), ordersHeader: k.orders, "Origin": "http://" + testHost, "Content-Type": "application/json"}
}

func with(headers map[string]string, name, value string) map[string]string {
	result := map[string]string{}
	for k, v := range headers {
		result[k] = v
	}
	if value == "" {
		delete(result, name)
	} else {
		result[name] = value
	}
	return result
}

func TestOnlyLoginAssetsAndHealthAreOpen(t *testing.T) {
	p := newTestPanel(t)
	for _, path := range []string{"/health", "/login", "/assets/panel.css", "/assets/icon.svg", "/assets/login.js", "/assets/welcome.js"} {
		p.want("open "+path, p.send("GET", path, "", nil), http.StatusOK)
	}
	for _, path := range []string{"/api/status", "/api/stats", "/api/sessions", "/assets/panel.js", "/assets/stats.js", "/assets/stats.css", "/assets/words.js", "/stats/", "/assets/", "/nothing", "/web/index.html"} {
		p.want("closed "+path, p.send("GET", path, "", nil), http.StatusUnauthorized)
	}
	for _, path := range []string{"/api/action", "/api/sessions/end", "/api/sessions/end-all"} {
		p.want("closed "+path, p.send("POST", path, "{}", with(p.actionHeaders(), "Cookie", "")), http.StatusUnauthorized)
	}
	for _, path := range []string{"/", "/stats"} {
		page := p.send("GET", path, "", nil)
		if page.StatusCode != http.StatusSeeOther || page.Header.Get("Location") != "/login" {
			t.Errorf("%s without cookie: %d to %q", path, page.StatusCode, page.Header.Get("Location"))
		}
	}
	for _, cookie := range []string{cookieName + "=", cookieName + "=" + testCode, cookieName + "=" + hashOf(p.keys.cookie), cookieName + "=" + p.keys.orders} {
		p.want("forged cookie", p.send("GET", "/api/status", "", map[string]string{"Cookie": cookie}), http.StatusUnauthorized)
	}
	for _, path := range []string{"/", "/stats", "/api/status", "/api/stats", "/assets/panel.js", "/assets/stats.js", "/assets/stats.css", "/assets/words.js"} {
		p.want("with cookie "+path, p.send("GET", path, "", map[string]string{"Cookie": p.cookie()}), http.StatusOK)
	}
	body, err := io.ReadAll(p.send("GET", "/health", "", nil).Body)
	if err != nil || string(body) != "ok\n" {
		t.Errorf("/health = %q, %v", body, err)
	}
}

func TestTheFormOpensAndOnlyFromThisPage(t *testing.T) {
	p := newTestPanel(t)
	first, second := p.enter("FAKE 0001"), p.enter(testCode)
	if first == second || strings.Contains(first.cookie+first.orders, "fake") {
		t.Errorf("two logins gave %v and %v", first, second)
	}
	p.want("trustworthy fetch", p.login(testCode, map[string]string{"Sec-Fetch-Site": "same-origin"}), http.StatusOK)
	// A foreign page can send a form with "null" as its origin, so our own page never does.
	for name, headers := range map[string]map[string]string{
		"foreign origin": {"Origin": "http://evil.example"},
		"other port":     {"Origin": "http://" + testHost + ":8096"},
		"null origin":    {"Origin": "null"},
		"no origin":      {"Origin": ""},
		"cross-site":     {"Sec-Fetch-Site": "cross-site"},
	} {
		for range loginBurst + 1 { // and it does not spend the tries of this address
			response := p.login("wrong-code", headers)
			if response.StatusCode != http.StatusForbidden || len(response.Cookies()) != 0 {
				t.Fatalf("%s: %d with cookies %v", name, response.StatusCode, response.Cookies())
			}
		}
	}
	p.want("the owner, from the same address", p.login(testCode, nil), http.StatusOK)
	if got := p.send("GET", "/login", "", nil).Header.Get("Referrer-Policy"); got != "same-origin" {
		t.Errorf("Referrer-Policy of the form = %q: with no-referrer its origin would be null", got)
	}
}

func TestALinkFillsTheFormAndTriesNothing(t *testing.T) {
	p := newTestPanel(t)
	picture := map[string]string{"Sec-Fetch-Site": "cross-site", "Sec-Fetch-Dest": "image"}
	for range loginBurst * 3 {
		response := p.send("GET", "/login?code=wrong-code", "", picture)
		p.want("a picture of a foreign page", response, http.StatusOK)
	}
	response := p.send("GET", "/login?code="+testCode, "", nil)
	body, err := io.ReadAll(response.Body)
	if err != nil || !strings.Contains(string(body), `value="`+testCode+`"`) || len(response.Cookies()) != 0 {
		t.Errorf("the QR: cookies %v, %v, %s", response.Cookies(), err, body)
	}
	p.want("and then the button", p.login(testCode, nil), http.StatusOK)
	long, err := io.ReadAll(p.send("GET", "/login?code="+strings.Repeat("a", maxCodeBytes+1), "", nil).Body)
	if err != nil || !strings.Contains(string(long), `value=""`) {
		t.Errorf("something that is not a code is in the field: %s, %v", long, err)
	}
	withCookie := map[string]string{"Cookie": p.cookie()}
	inside := p.send("GET", "/login?code="+testCode, "", withCookie)
	if inside.StatusCode != http.StatusSeeOther || inside.Header.Get("Location") != "/" {
		t.Errorf("the QR again: %d to %q", inside.StatusCode, inside.Header.Get("Location"))
	}
	p.want("a browser that lost its key for orders", p.send("GET", "/login?again", "", withCookie), http.StatusOK)
}

func TestOneAddressThatGuessesDoesNotLockOutTheOthers(t *testing.T) {
	p := newTestPanel(t)
	var logged bytes.Buffer
	log.SetOutput(&logged)
	defer log.SetOutput(os.Stderr)

	guesser := map[string]string{"RemoteAddr": "192.0.2.66:5000"}
	for range loginBurst {
		response := p.login("wrong-code", guesser)
		p.want("wrong code", response, http.StatusUnauthorized)
		if len(response.Cookies()) != 0 {
			t.Fatal("a wrong code got a cookie")
		}
	}
	for i, port := range []string{"5000", "5001"} {
		// Whatever it says about where it comes from.
		limited := p.login(testCode, map[string]string{"RemoteAddr": "192.0.2.66:" + port, "X-Forwarded-For": fmt.Sprintf("192.0.2.%d", i+70)})
		p.want("limited", limited, http.StatusTooManyRequests)
		if limited.Header.Get("Retry-After") == "" || len(limited.Cookies()) != 0 {
			t.Errorf("limited answer: %v", limited.Header)
		}
	}
	p.want("the owner, from another address", p.login(testCode, nil), http.StatusOK)
	p.want("page with cookie", p.send("GET", "/", "", map[string]string{"Cookie": p.cookie(), "RemoteAddr": "192.0.2.66:5000"}), http.StatusOK)
	if strings.Contains(logged.String(), "wrong-code") || strings.Contains(logged.String(), testCode) {
		t.Errorf("a code reached the log: %s", logged.String())
	}
}

func TestACodeCanBeCheckedWithoutEntering(t *testing.T) {
	p := newTestPanel(t)
	form := map[string]string{"Content-Type": "application/x-www-form-urlencoded", "Origin": "http://" + testHost}
	response := p.send("POST", "/login", "check=yes&code="+testCode, form)
	if response.StatusCode != http.StatusNoContent || len(response.Cookies()) != 0 || len(p.auth.sessions.list) != 1 {
		t.Errorf("check: %d, cookies %v, %d sessions", response.StatusCode, response.Cookies(), len(p.auth.sessions.list))
	}
	p.want("a wrong one", p.send("POST", "/login", "check=yes&code=wrong-code", form), http.StatusUnauthorized)
}

func TestHostList(t *testing.T) {
	p := newTestPanel(t)
	for _, host := range []string{
		"ps4.local", "PS4.local", "ps4.local.", "ps4", "localhost", "localhost:8080", "ps4.local:80",
		"192.0.2.20", "192.0.2.20:80", "[fe80::1]", "[::1]:8080",
	} {
		p.want("host "+host, p.send("GET", "/health", "", map[string]string{"Host": host}), http.StatusOK)
	}
	for _, host := range []string{
		"", "evil.example", "ps4.local.evil.example", "evil-ps4.local", "192.0.2.20.nip.io", "localhost.evil.example", "ps4.example", ".local",
	} {
		for _, path := range []string{"/health", "/", "/login?code=" + testCode} {
			response := p.send("GET", path, "", map[string]string{"Host": host, "Cookie": p.cookie()})
			p.want("host "+host+path, response, http.StatusMisdirectedRequest)
			if len(response.Cookies()) != 0 {
				t.Errorf("host %q got a cookie", host)
			}
		}
	}
}

func TestActionsReachTheRequestFile(t *testing.T) {
	p := newTestPanel(t)
	for _, action := range everyAction {
		word := string(action)
		p.want(word, p.send("POST", "/api/action", `{"action":"`+word+`"}`, p.actionHeaders()), http.StatusAccepted)
		if got := readFile(t, p.requestFile); got != word+"\n" {
			t.Errorf("request file = %q, want %q", got, word+"\n")
		}
	}
}

func TestActionsThatMustNotReachTheRequestFile(t *testing.T) {
	p := newTestPanel(t)
	good := p.actionHeaders()
	const body = `{"action":"poweroff"}`
	for name, test := range map[string]struct {
		method, body string
		headers      map[string]string
		status       int
	}{
		"GET":                 {"GET", "", good, http.StatusNotFound},
		"PUT":                 {"PUT", body, good, http.StatusNotFound},
		"no cookie":           {"POST", body, with(good, "Cookie", ""), http.StatusUnauthorized},
		"no origin":           {"POST", body, with(good, "Origin", ""), http.StatusForbidden},
		"cookie and origin":   {"POST", body, with(good, ordersHeader, ""), http.StatusForbidden},
		"the cookie twice":    {"POST", body, with(good, ordersHeader, p.keys.cookie), http.StatusForbidden},
		"null origin":         {"POST", body, with(good, "Origin", "null"), http.StatusForbidden},
		"foreign origin":      {"POST", body, with(good, "Origin", "http://evil.example"), http.StatusForbidden},
		"Jellyfin's origin":   {"POST", body, with(good, "Origin", "http://ps4.local:8096"), http.StatusForbidden},
		"https origin":        {"POST", body, with(good, "Origin", "https://ps4.local"), http.StatusForbidden},
		"same-site fetch":     {"POST", body, with(good, "Sec-Fetch-Site", "same-site"), http.StatusForbidden},
		"cross-site fetch":    {"POST", body, with(good, "Sec-Fetch-Site", "cross-site"), http.StatusForbidden},
		"form content type":   {"POST", body, with(good, "Content-Type", "text/plain"), http.StatusBadRequest},
		"unknown word":        {"POST", `{"action":"reboot"}`, good, http.StatusBadRequest},
		"unknown light":       {"POST", `{"action":"light-red"}`, good, http.StatusBadRequest},
		"fan in degrees":      {"POST", `{"action":"fan-90"}`, good, http.StatusBadRequest},
		"word with a newline": {"POST", `{"action":"poweroff\nplaystation"}`, good, http.StatusBadRequest},
		"empty":               {"POST", `{}`, good, http.StatusBadRequest},
		"not JSON":            {"POST", `poweroff`, good, http.StatusBadRequest},
		"extra field":         {"POST", `{"action":"poweroff","x":1}`, good, http.StatusBadRequest},
		"two objects":         {"POST", body + body, good, http.StatusBadRequest},
		"too long":            {"POST", `{"action":"` + strings.Repeat("a", 2*maxBodyBytes) + `"}`, good, http.StatusBadRequest},
	} {
		p.want(name, p.send(test.method, "/api/action", test.body, test.headers), test.status)
		if _, err := os.Stat(p.requestFile); !os.IsNotExist(err) {
			t.Fatalf("%s: wrote the request file", name)
		}
	}
}

func TestActionReportsAFailedWrite(t *testing.T) {
	p := newTestPanel(t)
	if err := os.RemoveAll(filepath.Dir(p.requestFile)); err != nil {
		t.Fatal(err)
	}
	log.SetOutput(io.Discard)
	defer log.SetOutput(os.Stderr)
	response := p.send("POST", "/api/action", `{"action":"poweroff"}`, p.actionHeaders())
	p.want("no directory", response, http.StatusInternalServerError)
	body, err := io.ReadAll(response.Body)
	if err != nil || strings.Contains(string(body), "/") {
		t.Errorf("the answer leaks a path: %s %v", body, err)
	}
}

func TestNothingShowsTheCodeOfTheHouseNorTheKeys(t *testing.T) {
	p := newTestPanel(t)
	good := p.actionHeaders()
	p.want("the old way", p.send("POST", "/api/code", "{}", good), http.StatusNotFound)
	for _, path := range []string{"/", "/stats", "/api/status", "/api/stats", "/api/sessions", "/assets/panel.js", "/login?again"} {
		body, err := io.ReadAll(p.send("GET", path, "", good).Body)
		if err != nil {
			t.Fatal(err)
		}
		for name, secret := range map[string]string{"code": testCode, "cookie": p.keys.cookie, "key for orders": p.keys.orders, "hash": hashOf(p.keys.cookie)} {
			if strings.Contains(string(body), secret) {
				t.Errorf("%s contains the %s", path, name)
			}
		}
	}
}

func TestSecurityHeadersOnEveryAnswer(t *testing.T) {
	p := newTestPanel(t)
	for _, target := range []string{"/", "/login", "/health", "/stats", "/api/status", "/api/stats", "/nothing"} {
		header := p.send("GET", target, "", nil).Header
		for name, want := range map[string]string{
			"Cache-Control":          "no-store",
			"X-Content-Type-Options": "nosniff", "X-Frame-Options": "DENY",
		} {
			if got := header.Get(name); got != want {
				t.Errorf("%s: %s = %q, want %q", target, name, got, want)
			}
		}
		if got := header.Get("Referrer-Policy"); got != "no-referrer" && target != "/login" {
			t.Errorf("%s: Referrer-Policy = %q", target, got)
		}
		policy := header.Get("Content-Security-Policy")
		if !strings.Contains(policy, "default-src 'none'") || strings.Contains(policy, "unsafe") {
			t.Errorf("%s: policy = %q", target, policy)
		}
	}
}

func TestTheCodeIsEscapedAndAWrongOneIsNotRepeated(t *testing.T) {
	p := newTestPanel(t)
	log.SetOutput(io.Discard)
	defer log.SetOutput(os.Stderr)
	const nasty = `"><script>alert(1)`
	filled, err := io.ReadAll(p.send("GET", "/login?code="+url.QueryEscape(nasty), "", nil).Body)
	if err != nil || strings.Contains(string(filled), nasty) || strings.Contains(string(filled), "<script>alert") {
		t.Errorf("login page = %s, %v", filled, err)
	}
	wrong, err := io.ReadAll(p.login(nasty, nil).Body)
	if err != nil || strings.Contains(string(wrong), "alert(1)") || !strings.Contains(string(wrong), "That is not the code") {
		t.Errorf("login page = %s, %v", wrong, err)
	}
}
