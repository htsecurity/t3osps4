package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"net/netip"
	"os"
	"strings"
	"time"
	"unicode"
)

const (
	minCodeLength   = 8
	maxKeyFileBytes = 256
)

// Auth knows the code of the house, only as a hash, and who has entered with it.
type Auth struct {
	codeHash  [sha256.Size]byte
	limit     *limiter
	temporary temporaryCode
	sessions  *sessions
}

func loadAuth(path, sessionsFile string, now func() time.Time) (*Auth, error) {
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
	return newAuth(string(raw), sessionsFile, now)
}

func newAuth(rawCode, sessionsFile string, now func() time.Time) (*Auth, error) {
	normalized := normalizeCode(rawCode)
	// Never start with an empty or truncated code: an empty one would match an empty form.
	if len(normalized) < minCodeLength {
		return nil, fmt.Errorf("key file: the code needs at least %d characters", minCodeLength)
	}
	// It only says in the file which code the sessions came with. No cookie comes from the code.
	mark := hmac.New(sha256.New, []byte(normalized))
	mark.Write([]byte("ps4-panel sessions"))
	open, err := openSessions(sessionsFile, hex.EncodeToString(mark.Sum(nil)), now)
	if err != nil {
		log.Printf("everybody has to enter again: %v", err)
	}
	return &Auth{codeHash: sha256.Sum256([]byte(normalized)), limit: newLimiter(now), sessions: open}, nil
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
	loginHouse loginResult = iota
	loginTemporary
	loginWrong
	loginLimited
)

// login says which code it is. Once an address has no tries left it refuses without comparing;
// otherwise a right guess would still get through and the limit would be worth nothing. Right
// codes cost nothing.
func (a *Auth) login(code string, from netip.Addr) loginResult {
	if !a.limit.take(from) {
		return loginLimited
	}
	hash := sha256.Sum256([]byte(normalizeCode(code)))
	result := loginWrong
	if subtle.ConstantTimeCompare(hash[:], a.codeHash[:]) == 1 {
		result = loginHouse
	} else if a.temporary.matches(hash) {
		result = loginTemporary
	}
	if result != loginWrong {
		a.limit.giveBack(from)
	}
	return result
}
