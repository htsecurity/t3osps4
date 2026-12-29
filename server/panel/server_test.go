package main

import (
	"bytes"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const testHost = "ps4.local"

type testPanel struct {
	*testing.T
	handler     http.Handler
	auth        *Auth
	requestFile string
}

func newTestPanel(t *testing.T) *testPanel {
	t.Helper()
	auth, _ := newTestAuth(t, testCode)
	requestFile := filepath.Join(t.TempDir(), "request")
	server := &Server{
		auth:        auth,
		system:      System{root: t.TempDir(), instance: "abc", probe: closedPorts, thermometer: &thermometer{}, fan: &fanReader{}},
		requestFile: requestFile,
		shareUser:   "ps4",
		hostname:    func() (string, error) { return "PS4", nil },
	}
	return &testPanel{T: t, handler: server.handler(), auth: auth, requestFile: requestFile}
}

func (p *testPanel) cookie() string { return cookieName + "=" + p.auth.cookieHash }

func (p *testPanel) send(method, target, body string, headers map[string]string) *http.Response {
	request := httptest.NewRequest(method, target, strings.NewReader(body))
	request.Host = testHost
	for name, value := range headers {
		if name == "Host" {
			request.Host = value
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

func (p *testPanel) actionHeaders() map[string]string {
	return map[string]string{"Cookie": p.cookie(), "Origin": "http://" + testHost, "Content-Type": "application/json"}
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
	for _, path := range []string{"/health", "/login", "/login/done", "/assets/panel.css", "/assets/icon.svg"} {
		p.want("open "+path, p.send("GET", path, "", nil), http.StatusOK)
	}
	for _, path := range []string{"/api/status", "/assets/panel.js", "/assets/", "/nothing", "/web/index.html"} {
		p.want("closed "+path, p.send("GET", path, "", nil), http.StatusUnauthorized)
	}
	for _, path := range []string{"/api/action", "/api/code"} {
		p.want("closed "+path, p.send("POST", path, "{}", with(p.actionHeaders(), "Cookie", "")), http.StatusUnauthorized)
	}
	home := p.send("GET", "/", "", nil)
	if home.StatusCode != http.StatusSeeOther || home.Header.Get("Location") != "/login" {
		t.Errorf("home without cookie: %d to %q", home.StatusCode, home.Header.Get("Location"))
	}
	for _, cookie := range []string{cookieName + "=", cookieName + "=" + testCode, cookieName + "=" + strings.Repeat("0", 64)} {
		p.want("forged cookie", p.send("GET", "/api/status", "", map[string]string{"Cookie": cookie}), http.StatusUnauthorized)
	}
	for _, path := range []string{"/", "/api/status", "/assets/panel.js"} {
		p.want("with cookie "+path, p.send("GET", path, "", map[string]string{"Cookie": p.cookie()}), http.StatusOK)
	}
	body, err := io.ReadAll(p.send("GET", "/health", "", nil).Body)
	if err != nil || string(body) != "ok\n" {
		t.Errorf("/health = %q, %v", body, err)
	}
}

func TestLoginThroughTheQRAndTheForm(t *testing.T) {
	p := newTestPanel(t)
	form := map[string]string{"Content-Type": "application/x-www-form-urlencoded"}
	body := url.Values{"code": {"FAKE 0001"}}.Encode()
	for name, response := range map[string]*http.Response{
		"QR":                      p.send("GET", "/login?code=fake-0001", "", nil),
		"form, same origin":       p.send("POST", "/login", body, with(form, "Origin", "http://"+testHost)),
		"form, null origin":       p.send("POST", "/login", body, with(form, "Origin", "null")),
		"form, no origin at all":  p.send("POST", "/login", body, form),
		"form, trustworthy fetch": p.send("POST", "/login", body, with(form, "Sec-Fetch-Site", "same-origin")),
	} {
		cookies := response.Cookies()
		if response.StatusCode != http.StatusSeeOther || response.Header.Get("Location") != "/login/done" {
			t.Errorf("%s: %d to %q", name, response.StatusCode, response.Header.Get("Location"))
		}
		if len(cookies) != 1 || cookies[0].Value != p.auth.cookieHash || strings.Contains(cookies[0].String(), "fake") {
			t.Errorf("%s: cookies = %v", name, cookies)
		}
	}
	for name, headers := range map[string]map[string]string{
		"foreign origin": with(form, "Origin", "http://evil.example"),
		"other port":     with(form, "Origin", "http://"+testHost+":8096"),
		"cross-site":     with(form, "Sec-Fetch-Site", "cross-site"),
	} {
		response := p.send("POST", "/login", body, headers)
		if response.StatusCode != http.StatusForbidden || len(response.Cookies()) != 0 {
			t.Errorf("%s: %d with cookies %v", name, response.StatusCode, response.Cookies())
		}
	}
}

func TestWrongCodesAreLimitedButCookiesKeepWorking(t *testing.T) {
	p := newTestPanel(t)
	var logged bytes.Buffer
	log.SetOutput(&logged)
	defer log.SetOutput(os.Stderr)

	for range loginBurst {
		response := p.send("GET", "/login?code=wrong-code", "", nil)
		p.want("wrong code", response, http.StatusUnauthorized)
		if len(response.Cookies()) != 0 {
			t.Fatal("a wrong code got a cookie")
		}
	}
	limited := p.send("GET", "/login?code="+testCode, "", nil)
	p.want("limited", limited, http.StatusTooManyRequests)
	if limited.Header.Get("Retry-After") == "" || len(limited.Cookies()) != 0 {
		t.Errorf("limited answer: %v", limited.Header)
	}
	withCookie := map[string]string{"Cookie": p.cookie()}
	p.want("page with cookie", p.send("GET", "/", "", withCookie), http.StatusOK)
	p.want("QR again with cookie", p.send("GET", "/login?code=wrong-code", "", withCookie), http.StatusSeeOther)
	p.want("action with cookie", p.send("POST", "/api/action", `{"action":"poweroff"}`, p.actionHeaders()), http.StatusAccepted)
	if strings.Contains(logged.String(), "wrong-code") || strings.Contains(logged.String(), testCode) {
		t.Errorf("a code reached the log: %s", logged.String())
	}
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

func TestCodeIsShownOnlyToAnAuthenticatedPost(t *testing.T) {
	p := newTestPanel(t)
	good := p.actionHeaders()
	body, err := io.ReadAll(p.send("POST", "/api/code", "{}", good).Body)
	if err != nil || strings.TrimSpace(string(body)) != `{"code":"fake-0001"}` {
		t.Errorf("code = %s, %v", body, err)
	}
	p.want("GET", p.send("GET", "/api/code", "", good), http.StatusNotFound)
	p.want("other origin", p.send("POST", "/api/code", "{}", with(good, "Origin", "http://ps4.local:8096")), http.StatusForbidden)
	for _, path := range []string{"/", "/api/status", "/assets/panel.js"} {
		body, err := io.ReadAll(p.send("GET", path, "", good).Body)
		if err != nil || strings.Contains(string(body), testCode) {
			t.Errorf("%s contains the code (%v)", path, err)
		}
	}
}

func TestSecurityHeadersOnEveryAnswer(t *testing.T) {
	p := newTestPanel(t)
	for _, target := range []string{"/", "/login", "/health", "/api/status", "/nothing"} {
		header := p.send("GET", target, "", nil).Header
		for name, want := range map[string]string{
			"Cache-Control": "no-store", "Referrer-Policy": "no-referrer",
			"X-Content-Type-Options": "nosniff", "X-Frame-Options": "DENY",
		} {
			if got := header.Get(name); got != want {
				t.Errorf("%s: %s = %q, want %q", target, name, got, want)
			}
		}
		policy := header.Get("Content-Security-Policy")
		if !strings.Contains(policy, "default-src 'none'") || strings.Contains(policy, "unsafe") {
			t.Errorf("%s: policy = %q", target, policy)
		}
	}
}

func TestLoginErrorIsEscapedAndCodeIsNotEchoed(t *testing.T) {
	p := newTestPanel(t)
	log.SetOutput(io.Discard)
	defer log.SetOutput(os.Stderr)
	body, err := io.ReadAll(p.send("GET", "/login?code=%3Cscript%3Ealert(1)", "", nil).Body)
	if err != nil || strings.Contains(string(body), "alert(1)") || !strings.Contains(string(body), "That is not the code") {
		t.Errorf("login page = %s, %v", body, err)
	}
}
