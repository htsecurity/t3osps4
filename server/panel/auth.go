package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
	"unicode"
)

const (
	cookieName   = "ps4_panel"
	cookieMaxAge = 365 * 24 * time.Hour
	// Changing this label logs every browser out.
	cookieLabel = "ps4-panel cookie v1"

	minCodeLength   = 8
	maxKeyFileBytes = 256

	// Wrong codes allowed in a row, then one more every loginRefill.
	loginBurst  = 8
	loginRefill = 10 * time.Second
)

// Auth knows the access code and the cookie derived from it. The cookie depends only on
// the code, so sessions survive a restart and end when the code changes.
type Auth struct {
	code       string // as written in the key file, to show it on demand
	codeHash   [sha256.Size]byte
	cookieHash string
	limit      *bucket
	temporary  temporaryCode
}

func loadAuth(path string, now func() time.Time) (*Auth, error) {
	if path == "" {
		return nil, errors.New("no key file: use -key-file or systemd's LoadCredential=code:...")
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("key file: %w", err)
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, maxKeyFileBytes))
	if err != nil {
		return nil, fmt.Errorf("key file: %w", err)
	}
	return newAuth(string(raw), now)
}

func newAuth(rawCode string, now func() time.Time) (*Auth, error) {
	code := strings.TrimSpace(rawCode)
	normalized := normalizeCode(code)
	// Never start with an empty or truncated code: an empty one would match an empty form.
	if len(normalized) < minCodeLength {
		return nil, fmt.Errorf("key file: the code needs at least %d characters", minCodeLength)
	}
	mac := hmac.New(sha256.New, []byte(normalized))
	mac.Write([]byte(cookieLabel))
	return &Auth{
		code:       code,
		codeHash:   sha256.Sum256([]byte(normalized)),
		cookieHash: hex.EncodeToString(mac.Sum(nil)),
		limit:      newBucket(loginBurst, loginRefill, now),
	}, nil
}

// normalizeCode ignores case, spaces and any dash: phone keyboards swap "-" for "–".
func normalizeCode(code string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || unicode.Is(unicode.Pd, r) || r == '\u2212' {
			return -1
		}
		return unicode.ToLower(r)
	}, code)
}

type loginResult int

const (
	loginOK loginResult = iota
	loginWrong
	loginLimited
)

// login refuses without comparing once the bucket is empty; otherwise a right guess would
// still get through and the limit would be worth nothing. Right codes cost nothing.
func (a *Auth) login(code string) loginResult {
	if !a.limit.take() {
		return loginLimited
	}
	hash := sha256.Sum256([]byte(normalizeCode(code)))
	if subtle.ConstantTimeCompare(hash[:], a.codeHash[:]) != 1 && !a.temporary.matches(hash) {
		return loginWrong
	}
	a.limit.giveBack()
	return loginOK
}

func (a *Auth) hasCookie(r *http.Request) bool {
	for _, cookie := range r.CookiesNamed(cookieName) {
		if subtle.ConstantTimeCompare([]byte(cookie.Value), []byte(a.cookieHash)) == 1 {
			return true
		}
	}
	return false
}

// setCookie leaves Secure out on purpose: the panel is served over plain http.
func (a *Auth) setCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     cookieName,
		Value:    a.cookieHash,
		Path:     "/",
		MaxAge:   int(cookieMaxAge / time.Second),
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
	})
}

// bucket is a token bucket shared by everyone on the network.
type bucket struct {
	mu     sync.Mutex
	tokens float64
	max    float64
	refill time.Duration
	last   time.Time
	now    func() time.Time
}

func newBucket(size int, refill time.Duration, now func() time.Time) *bucket {
	return &bucket{tokens: float64(size), max: float64(size), refill: refill, last: now(), now: now}
}

func (b *bucket) take() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	now := b.now()
	if elapsed := now.Sub(b.last); elapsed > 0 {
		b.tokens = min(b.max, b.tokens+float64(elapsed)/float64(b.refill))
	}
	b.last = now
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}

func (b *bucket) giveBack() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.tokens = min(b.max, b.tokens+1)
}
