package main

import (
	"net/http"
	"net/netip"
	"sync"
	"time"
)

const (
	// Wrong codes allowed in a row from one address, then one more every loginRefill.
	loginBurst  = 8
	loginRefill = 10 * time.Second

	// For all the addresses together. One alone can never empty it: it gets its tries back 20 times faster.
	everyoneBurst  = 200
	everyoneRefill = 500 * time.Millisecond

	maxAddresses = 1024
)

// limiter counts wrong codes for each address, so that somebody on the network who guesses codes
// locks out only themselves. The common limit behind it is for somebody who has many addresses.
type limiter struct {
	mu        sync.Mutex
	now       func() time.Time
	everyone  *bucket
	addresses map[netip.Addr]*bucket
}

func newLimiter(now func() time.Time) *limiter {
	return &limiter{now: now, everyone: newBucket(everyoneBurst, everyoneRefill, now()), addresses: map[netip.Addr]*bucket{}}
}

// take spends one try, unless there is none left.
func (l *limiter) take(from netip.Addr) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	own := l.addresses[from]
	if own == nil {
		l.makeRoom(now)
		own = newBucket(loginBurst, loginRefill, now)
		l.addresses[from] = own
	}
	if !own.take(now) {
		return false
	}
	if !l.everyone.take(now) {
		own.giveBack()
		return false
	}
	return true
}

func (l *limiter) giveBack(from netip.Addr) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.everyone.giveBack()
	if own := l.addresses[from]; own != nil {
		own.giveBack()
	}
}

// makeRoom forgets the addresses that have all their tries again: it is the same as never having
// seen them. If that is not enough, it forgets the one that has been quiet for longest.
func (l *limiter) makeRoom(now time.Time) {
	if len(l.addresses) < maxAddresses {
		return
	}
	var quietest netip.Addr
	var since time.Time
	for address, own := range l.addresses {
		if own.full(now) {
			delete(l.addresses, address)
		} else if since.IsZero() || own.last.Before(since) {
			quietest, since = address, own.last
		}
	}
	if len(l.addresses) >= maxAddresses {
		delete(l.addresses, quietest)
	}
}

// addressOf is the other end of the connection. X-Forwarded-For is not looked at: anybody can
// write it, and there is no proxy in front of the panel.
func addressOf(r *http.Request) netip.Addr {
	from, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return netip.Addr{} // all the ones that cannot be read share the same tries
	}
	return from.Addr().Unmap().WithZone("")
}

// bucket is a token bucket. The limiter locks it.
type bucket struct {
	tokens float64
	max    float64
	refill time.Duration
	last   time.Time
}

func newBucket(size int, refill time.Duration, now time.Time) *bucket {
	return &bucket{tokens: float64(size), max: float64(size), refill: refill, last: now}
}

func (b *bucket) level(now time.Time) float64 {
	return min(b.max, b.tokens+max(0, float64(now.Sub(b.last))/float64(b.refill)))
}

func (b *bucket) full(now time.Time) bool { return b.level(now) >= b.max }

func (b *bucket) take(now time.Time) bool {
	b.tokens, b.last = b.level(now), now
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}

func (b *bucket) giveBack() { b.tokens = min(b.max, b.tokens+1) }
