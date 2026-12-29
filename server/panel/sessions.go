package main

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	cookieName = "ps4_panel"
	// The page sends the second key of its session here. A cookie also travels to the other
	// services of this host, because browsers do not separate cookies by port. This does not.
	ordersHeader = "X-Panel-Orders"

	houseLife     = 365 * 24 * time.Hour
	temporaryLife = 12 * time.Hour

	// More than a home needs. When there is no room, the oldest one of its kind goes.
	maxHouseSessions     = 50
	maxTemporarySessions = 20
)

// session is one device that has entered. Only the hashes of its two keys are kept: whoever reads
// them cannot enter with them.
type session struct {
	Name    string    `json:"name"`   // to point at it in the list. It opens nothing
	Cookie  string    `json:"cookie"` // hash of the value of the cookie
	Orders  string    `json:"orders"` // hash of the key that every order has to bring
	Device  string    `json:"device"` // "iPhone", or nothing if the browser does not say
	Entered time.Time `json:"entered"`
	Ends    time.Time `json:"ends"`

	// It came with the code of a few minutes. It is never written to the file, so it dies with the
	// panel, and its end does not move when the clock of the console jumps: Go measures the time
	// that passes, and only a time that was in a file depends on the clock.
	temporary bool
}

// keys are what the browser gets, once. Nobody can read them here afterwards.
type keys struct{ cookie, orders string }

type sessions struct {
	mu   sync.Mutex
	file string // for the ones of the house. Empty: they are only in memory
	code string // mark of the code of the house: another code ends them all
	now  func() time.Time
	list []session
}

type sessionFile struct {
	Code     string    `json:"code"`
	Sessions []session `json:"sessions"`
}

// openSessions reads the sessions of the house that there were. A file that cannot be read means
// that everybody has to enter again, and not that the panel does not start.
func openSessions(file, code string, now func() time.Time) (*sessions, error) {
	s := &sessions{file: file, code: code, now: now}
	if file == "" {
		return s, nil
	}
	raw, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return s, fmt.Errorf("sessions: %w", err)
	}
	var saved sessionFile
	if err := json.Unmarshal(raw, &saved); err != nil {
		return s, fmt.Errorf("sessions: %w", err)
	}
	if subtle.ConstantTimeCompare([]byte(saved.Code), []byte(code)) == 1 {
		s.list = saved.Sessions
	}
	return s, nil
}

func hashOf(key string) string {
	hash := sha256.Sum256([]byte(key))
	return hex.EncodeToString(hash[:])
}

func sameHash(key, hash string) bool {
	return subtle.ConstantTimeCompare([]byte(hashOf(key)), []byte(hash)) == 1
}

// open starts a session. The one that this browser had, if any, ends.
func (s *sessions) open(temporary bool, device, before string) (keys, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	life, most := houseLife, maxHouseSessions
	if temporary {
		life, most = temporaryLife, maxTemporarySessions
	}
	made := keys{cookie: rand.Text(), orders: rand.Text()}
	now := s.now()
	kept := s.without(func(one session) bool { return one.Name == before })
	for count(kept, temporary) >= most {
		oldest := slices.IndexFunc(kept, func(one session) bool { return one.temporary == temporary })
		kept = slices.Delete(kept, oldest, oldest+1)
	}
	s.list = append(kept, session{
		Name: rand.Text(), Cookie: hashOf(made.cookie), Orders: hashOf(made.orders), Device: device,
		Entered: now, Ends: now.Add(life), temporary: temporary,
	})
	return made, s.save()
}

func count(list []session, temporary bool) (n int) {
	for _, one := range list {
		if one.temporary == temporary {
			n++
		}
	}
	return n
}

// of finds the session of a request, and forgets the ones that are over.
func (s *sessions) of(r *http.Request) (session, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.list = s.without(func(session) bool { return false })
	for _, cookie := range r.CookiesNamed(cookieName) {
		for _, one := range s.list {
			if sameHash(cookie.Value, one.Cookie) {
				return one, true
			}
		}
	}
	return session{}, false
}

// seenBy is what a session can see and end: the one of a guest, only itself.
func (s *sessions) seenBy(who session) []session {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.without(func(one session) bool { return !who.reaches(one) })
}

func (who session) reaches(other session) bool { return !who.temporary || who.Name == other.Name }

// end closes the sessions that match, among the ones that who can end. It says how many.
func (s *sessions) end(who session, match func(session) bool) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	before := len(s.list)
	s.list = s.without(func(one session) bool { return who.reaches(one) && match(one) })
	if len(s.list) == before {
		return 0, nil
	}
	return before - len(s.list), s.save()
}

// without returns a new list, with neither the ones that match nor the ones that are over.
func (s *sessions) without(match func(session) bool) []session {
	now := s.now()
	kept := make([]session, 0, len(s.list)+1)
	for _, one := range s.list {
		if now.Before(one.Ends) && !match(one) {
			kept = append(kept, one)
		}
	}
	return kept
}

// save writes the ones of the house, complete or not at all.
func (s *sessions) save() error {
	if s.file == "" {
		return nil
	}
	saved := sessionFile{Code: s.code, Sessions: []session{}}
	for _, one := range s.list {
		if !one.temporary {
			saved.Sessions = append(saved.Sessions, one)
		}
	}
	raw, err := json.Marshal(saved)
	if err != nil {
		return fmt.Errorf("sessions: %w", err)
	}
	if err := replaceFile(s.file, raw); err != nil {
		return fmt.Errorf("sessions: %w", err)
	}
	return nil
}

// setCookie leaves Secure out on purpose: the panel is served over plain http.
func setCookie(w http.ResponseWriter, value string, life time.Duration) {
	http.SetCookie(w, &http.Cookie{
		Name:     cookieName,
		Value:    value,
		Path:     "/",
		MaxAge:   int(life / time.Second),
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
	})
}

// deviceOf gives a name that people recognise. An iPad says that it is a Mac, and that is as far as it goes.
func deviceOf(r *http.Request) string {
	agent := r.UserAgent()
	for _, name := range []string{"iPhone", "iPad", "Android", "Windows", "Macintosh", "Linux"} {
		if strings.Contains(agent, name) {
			return strings.Replace(name, "Macintosh", "Mac", 1)
		}
	}
	return ""
}
