package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"html/template"
	"io"
	"log"
	"maps"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"path"
	"strings"
)

// Every page is a template: its words come from web/text.
var pages = template.Must(template.New("").Option("missingkey=error").ParseFS(webFiles, "web/*.html"))

const (
	maxBodyBytes = 1024
	maxCodeBytes = 40 // as the field of the page
	// An address gets one more try every loginRefill; ask for a little more.
	retryAfterSeconds = "15"

	// Trusted Types stops the page's own script from ever writing HTML from a string.
	contentPolicy = "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self'; " +
		"connect-src 'self'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'; " +
		"require-trusted-types-for 'script'; trusted-types 'none'"
)

type Server struct {
	auth        *Auth
	system      System
	stats       *monitor
	requestFile string
	shareUser   string // who opens the shared folder
	hostname    func() (string, error)
}

func (s *Server) handler() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = io.WriteString(w, "ok\n")
	})
	mux.HandleFunc("GET /login", s.enter)
	mux.HandleFunc("POST /login", s.enterForm)
	for _, name := range []string{"panel.css", "icon.svg", "login.js", "welcome.js"} {
		mux.HandleFunc("GET /assets/"+name, asset(name))
	}

	mux.Handle("GET /{$}", s.private(s.index))
	mux.Handle("GET /stats", s.private(s.statsPage))
	for _, name := range []string{"panel.js", "words.js", "stats.js", "stats.css"} {
		mux.Handle("GET /assets/"+name, s.private(ofAnySession(asset(name))))
	}
	mux.Handle("GET /api/status", s.private(s.status))
	mux.Handle("GET /api/stats", s.private(s.readStats))
	mux.Handle("GET /api/sessions", s.private(withOrdersKey(s.listSessions)))
	mux.Handle("POST /api/action", s.order(s.action))
	mux.Handle("POST /api/sessions/end", s.order(s.endSession))
	mux.Handle("POST /api/sessions/end-all", s.order(s.endEverySession))
	mux.Handle("/", s.private(ofAnySession(http.NotFound)))

	return s.guard(mux)
}

// guard applies to every answer: headers, the Host list and the body limit.
func (s *Server) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header := w.Header()
		header.Set("Content-Security-Policy", contentPolicy)
		header.Set("Cache-Control", "no-store")
		header.Set("Referrer-Policy", "no-referrer")
		header.Set("X-Content-Type-Options", "nosniff")
		header.Set("X-Frame-Options", "DENY")
		header.Set("Cross-Origin-Resource-Policy", "same-origin")
		header.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")

		if !s.hostAllowed(r.Host) {
			http.Error(w, "Open the panel by the console's own name or address.", http.StatusMisdirectedRequest)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
		next.ServeHTTP(w, r)
	})
}

// hostAllowed stops DNS rebinding: a foreign name that resolves to this machine is refused.
func (s *Server) hostAllowed(hostport string) bool {
	host := hostport
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		host = h
	}
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	if _, err := netip.ParseAddr(strings.Trim(host, "[]")); err == nil {
		return true
	}
	if host == "localhost" {
		return true
	}
	name, err := s.hostname()
	if err != nil || name == "" {
		return false
	}
	name = strings.ToLower(name)
	return host == name || host == name+".local"
}

type sessionHandler func(http.ResponseWriter, *http.Request, session)

func ofAnySession(next http.HandlerFunc) sessionHandler {
	return func(w http.ResponseWriter, r *http.Request, _ session) { next(w, r) }
}

func (s *Server) private(next sessionHandler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if who, found := s.auth.sessions.of(r); found {
			next(w, r, who)
			return
		}
		if r.Method == http.MethodGet && (r.URL.Path == "/" || r.URL.Path == "/stats") {
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}
		writeError(w, r, http.StatusUnauthorized, "loginFirst")
	})
}

// order is for what changes something. It takes the cookie, the exact origin and the key for orders.
func (s *Server) order(next sessionHandler) http.Handler {
	return s.private(sameOrigin(withOrdersKey(next)))
}

// sameOrigin asks for the exact origin, port included: Jellyfin and T3 Code live on the
// same host, and for a browser that is "same-site", so SameSite=Strict lets them through.
func sameOrigin(next sessionHandler) sessionHandler {
	return func(w http.ResponseWriter, r *http.Request, who session) {
		if !fromThisPage(r) {
			writeError(w, r, http.StatusForbidden, "foreignOrder")
			return
		}
		next(w, r, who)
	}
}

// withOrdersKey asks for the second key of the session. The other services of this host receive
// the cookie from the browser, and could send it from here with any origin. They never see this
// one: the browser gets it once, when it enters, and keeps it for this page only (web/welcome.js).
func withOrdersKey(next sessionHandler) sessionHandler {
	return func(w http.ResponseWriter, r *http.Request, who session) {
		if !sameHash(r.Header.Get(ordersHeader), who.Orders) {
			writeError(w, r, http.StatusForbidden, "enterAgain")
			return
		}
		next(w, r, who)
	}
}

// fromThisPage is true only for a request that a page of this panel sent. Every browser puts the
// origin in a POST. They send Sec-Fetch-Site only to https and localhost, so it cannot be required.
func fromThisPage(r *http.Request) bool {
	site := r.Header.Get("Sec-Fetch-Site")
	return r.Header.Get("Origin") == "http://"+r.Host && (site == "" || site == "same-origin")
}

// enter shows the login page, with the code of the link or of the QR already in its place. It
// does not try the code: a foreign page can make a browser ask for any address, as if it were a
// picture, and would spend the tries of whoever is looking at it.
func (s *Server) enter(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	// "again" is for a browser that kept the cookie and lost the key for orders.
	if _, found := s.auth.sessions.of(r); found && !query.Has("again") {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	code := query.Get("code")
	if len(code) > maxCodeBytes {
		code = ""
	}
	s.renderLogin(w, r, http.StatusOK, "", code)
}

func (s *Server) enterForm(w http.ResponseWriter, r *http.Request) {
	if !fromThisPage(r) {
		s.renderLogin(w, r, http.StatusForbidden, "sameFormOnly", "")
		return
	}
	if err := r.ParseForm(); err != nil {
		s.renderLogin(w, r, http.StatusBadRequest, "codeUnreadable", "")
		return
	}
	switch result := s.auth.login(r.PostForm.Get("code"), addressOf(r)); result {
	case loginHouse, loginTemporary:
		if r.PostForm.Get("check") != "" { // ps4-code tries its code before it shows it
			w.WriteHeader(http.StatusNoContent)
			return
		}
		s.welcome(w, r, result == loginTemporary)
	case loginLimited:
		log.Printf("login: too many wrong codes (from %s)", r.RemoteAddr)
		w.Header().Set("Retry-After", retryAfterSeconds)
		s.renderLogin(w, r, http.StatusTooManyRequests, "tooManyTries", "")
	default:
		log.Printf("login: wrong code (from %s)", r.RemoteAddr)
		s.renderLogin(w, r, http.StatusUnauthorized, "wrongCode", "")
	}
}

// welcome opens the session. Its page keeps the key for orders in the browser and goes to the panel.
func (s *Server) welcome(w http.ResponseWriter, r *http.Request, temporary bool) {
	before, _ := s.auth.sessions.of(r)
	made, err := s.auth.sessions.open(temporary, deviceOf(r), before.Name)
	if err != nil {
		log.Printf("this session will not survive a restart: %v", err)
	}
	life := houseLife
	if temporary {
		life = temporaryLife
	}
	setCookie(w, made.cookie, life)
	s.render(w, r, "welcome.html", http.StatusOK, map[string]any{"Orders": made.orders})
}

func (s *Server) status(w http.ResponseWriter, _ *http.Request, _ session) {
	writeJSON(w, http.StatusOK, s.system.status())
}

func (s *Server) readStats(w http.ResponseWriter, _ *http.Request, _ session) {
	writeJSON(w, http.StatusOK, s.stats.view())
}

func (s *Server) action(w http.ResponseWriter, r *http.Request, _ session) {
	var body struct {
		Action Action `json:"action"`
	}
	if err := readJSON(r, &body); err != nil {
		writeError(w, r, http.StatusBadRequest, "orderUnreadable")
		return
	}
	switch err := writeRequest(s.requestFile, body.Action); {
	case errors.Is(err, errUnknownAction):
		writeError(w, r, http.StatusBadRequest, "orderUnknown")
	case err != nil:
		log.Printf("action %s: %v", body.Action, err)
		writeError(w, r, http.StatusInternalServerError, "orderNotSaved")
	default:
		log.Printf("action %s requested (from %s)", body.Action, r.RemoteAddr)
		writeJSON(w, http.StatusAccepted, map[string]Action{"action": body.Action})
	}
}

// sessionView is what the page shows of a session. None of it opens anything.
type sessionView struct {
	Name      string `json:"name"`
	Device    string `json:"device"`
	Entered   int64  `json:"entered"`
	Ends      int64  `json:"ends"`
	Temporary bool   `json:"temporary"`
	Current   bool   `json:"current"`
}

func (s *Server) listSessions(w http.ResponseWriter, _ *http.Request, who session) {
	views := []sessionView{}
	for _, one := range s.auth.sessions.seenBy(who) {
		views = append(views, sessionView{one.Name, one.Device, one.Entered.Unix(), one.Ends.Unix(), one.temporary, one.Name == who.Name})
	}
	writeJSON(w, http.StatusOK, map[string][]sessionView{"sessions": views})
}

func (s *Server) endSession(w http.ResponseWriter, r *http.Request, who session) {
	var body struct {
		Session string `json:"session"`
	}
	if err := readJSON(r, &body); err != nil {
		writeError(w, r, http.StatusBadRequest, "orderUnreadable")
		return
	}
	s.endSessions(w, r, who, func(one session) bool { return one.Name == body.Session })
}

func (s *Server) endEverySession(w http.ResponseWriter, r *http.Request, who session) {
	s.endSessions(w, r, who, func(session) bool { return true })
}

func (s *Server) endSessions(w http.ResponseWriter, r *http.Request, who session, match func(session) bool) {
	ended, err := s.auth.sessions.end(who, match)
	if err != nil { // over now, but it would come back with a restart
		log.Printf("end sessions: %v", err)
		writeError(w, r, http.StatusInternalServerError, "orderNotSaved")
		return
	}
	log.Printf("%d sessions ended (from %s)", ended, r.RemoteAddr)
	writeJSON(w, http.StatusOK, map[string]int{"ended": ended})
}

func asset(name string) http.HandlerFunc {
	content, err := webFiles.ReadFile("web/" + name)
	if err != nil {
		panic(err) // embedded at build time: only a typo gets here
	}
	contentType := map[string]string{
		".css": "text/css; charset=utf-8",
		".js":  "text/javascript; charset=utf-8",
		".svg": "image/svg+xml",
	}[path.Ext(name)]
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", contentType)
		_, _ = w.Write(content)
	}
}

func (s *Server) index(w http.ResponseWriter, r *http.Request, _ session) {
	s.render(w, r, "index.html", http.StatusOK, nil)
}

func (s *Server) statsPage(w http.ResponseWriter, r *http.Request, _ session) {
	s.render(w, r, "stats.html", http.StatusOK, nil)
}

// renderLogin shows the login page. problem is one of the "server" texts, or nothing.
func (s *Server) renderLogin(w http.ResponseWriter, r *http.Request, status int, problem, code string) {
	// With "no-referrer" a browser says that its own form comes from "null", as the form of any
	// foreign page can say too. With this one it says where it comes from, and only to the panel.
	w.Header().Set("Referrer-Policy", "same-origin")
	s.render(w, r, "login.html", status, map[string]any{"Error": serverText(r, problem), "Code": code})
}

func (s *Server) render(w http.ResponseWriter, r *http.Request, name string, status int, more map[string]any) {
	language := languageOf(r)
	text := languages[language]
	host := "ps4.local"
	if name, err := s.hostname(); err == nil && name != "" {
		host = strings.ToLower(name) + ".local"
	}
	values := map[string]any{"Lang": language, "Text": text.Page, "Script": text.Script, "Host": host, "User": s.shareUser}
	maps.Copy(values, more)
	var content bytes.Buffer
	err := pages.ExecuteTemplate(&content, name, values)
	if err != nil {
		log.Printf("page %s: %v", name, err)
		http.Error(w, "The page could not be made.", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = content.WriteTo(w)
}

func readJSON(r *http.Request, target any) error {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		return errors.New("not JSON")
	}
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return errors.New("extra data after the JSON")
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(value); err != nil {
		log.Printf("answer: %v", err)
	}
}

// writeError answers with one of the "server" texts.
func writeError(w http.ResponseWriter, r *http.Request, status int, key string) {
	writeJSON(w, status, map[string]string{"error": serverText(r, key)})
}
