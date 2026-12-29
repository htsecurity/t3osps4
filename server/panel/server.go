package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"html/template"
	"io"
	"log"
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
	// The bucket gives one more try every loginRefill; ask for a little more.
	retryAfterSeconds = "15"

	// Trusted Types stops the page's own script from ever writing HTML from a string.
	contentPolicy = "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self'; " +
		"connect-src 'self'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'; " +
		"require-trusted-types-for 'script'; trusted-types 'none'"
)

type Server struct {
	auth        *Auth
	system      System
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
	mux.HandleFunc("GET /login/done", s.page("welcome.html"))
	mux.HandleFunc("GET /assets/panel.css", asset("panel.css"))
	mux.HandleFunc("GET /assets/icon.svg", asset("icon.svg"))

	mux.Handle("GET /{$}", s.private(s.page("index.html")))
	mux.Handle("GET /assets/panel.js", s.private(asset("panel.js")))
	mux.Handle("GET /api/status", s.private(s.status))
	mux.Handle("POST /api/action", s.private(sameOrigin(s.action)))
	mux.Handle("POST /api/code", s.private(sameOrigin(s.revealCode)))
	mux.Handle("/", s.private(http.NotFound))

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

func (s *Server) private(next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.auth.hasCookie(r) {
			next(w, r)
			return
		}
		if r.Method == http.MethodGet && r.URL.Path == "/" {
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}
		writeError(w, r, http.StatusUnauthorized, "loginFirst")
	})
}

// sameOrigin asks for the exact origin, port included: Jellyfin and T3 Code live on the
// same host, and for a browser that is "same-site", so SameSite=Strict lets them through.
// Browsers send Sec-Fetch-Site only to https and localhost, so it cannot be required.
func sameOrigin(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Origin") != "http://"+r.Host || foreignFetch(r) {
			writeError(w, r, http.StatusForbidden, "foreignOrder")
			return
		}
		next(w, r)
	}
}

func foreignFetch(r *http.Request) bool {
	site := r.Header.Get("Sec-Fetch-Site")
	return site != "" && site != "same-origin"
}

// enter shows the login page, or takes the code from the QR on the TV.
func (s *Server) enter(w http.ResponseWriter, r *http.Request) {
	if s.auth.hasCookie(r) {
		http.Redirect(w, r, "/login/done", http.StatusSeeOther)
		return
	}
	code := r.URL.Query().Get("code")
	if code == "" {
		s.renderLogin(w, r, http.StatusOK, "")
		return
	}
	s.tryCode(w, r, code)
}

func (s *Server) enterForm(w http.ResponseWriter, r *http.Request) {
	// Referrer-Policy: no-referrer makes browsers send "Origin: null" with a plain form, so
	// null has to pass here. A foreign page gains nothing: it does not know the code.
	origin := r.Header.Get("Origin")
	if (origin != "" && origin != "null" && origin != "http://"+r.Host) || foreignFetch(r) {
		s.renderLogin(w, r, http.StatusForbidden, "sameFormOnly")
		return
	}
	if err := r.ParseForm(); err != nil {
		s.renderLogin(w, r, http.StatusBadRequest, "codeUnreadable")
		return
	}
	s.tryCode(w, r, r.PostForm.Get("code"))
}

// tryCode goes through /login/done instead of straight to "/". A scanned QR can count as a
// cross-site navigation, and then a redirect to "/" would travel without the Strict cookie.
// The page at /login/done starts a new navigation of our own, which does carry it.
func (s *Server) tryCode(w http.ResponseWriter, r *http.Request, code string) {
	switch s.auth.login(code) {
	case loginOK:
		s.auth.setCookie(w)
		http.Redirect(w, r, "/login/done", http.StatusSeeOther)
	case loginLimited:
		log.Printf("login: too many wrong codes (from %s)", r.RemoteAddr)
		w.Header().Set("Retry-After", retryAfterSeconds)
		s.renderLogin(w, r, http.StatusTooManyRequests, "tooManyTries")
	default:
		log.Printf("login: wrong code (from %s)", r.RemoteAddr)
		s.renderLogin(w, r, http.StatusUnauthorized, "wrongCode")
	}
}

func (s *Server) status(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.system.status())
}

func (s *Server) action(w http.ResponseWriter, r *http.Request) {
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

func (s *Server) revealCode(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"code": s.auth.code})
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

func (s *Server) page(name string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { s.render(w, r, name, http.StatusOK, "") }
}

// renderLogin shows the login page. problem is one of the "server" texts, or nothing.
func (s *Server) renderLogin(w http.ResponseWriter, r *http.Request, status int, problem string) {
	s.render(w, r, "login.html", status, problem)
}

func (s *Server) render(w http.ResponseWriter, r *http.Request, name string, status int, problem string) {
	language := languageOf(r)
	text := languages[language]
	host := "ps4.local"
	if name, err := s.hostname(); err == nil && name != "" {
		host = strings.ToLower(name) + ".local"
	}
	var content bytes.Buffer
	err := pages.ExecuteTemplate(&content, name, map[string]any{
		"Lang": language, "Text": text.Page, "Script": text.Script, "Error": text.Server[problem], "Host": host, "User": s.shareUser,
	})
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
