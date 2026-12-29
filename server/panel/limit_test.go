package main

import (
	"net/http/httptest"
	"net/netip"
	"testing"
	"time"
)

func addressNumber(n int) netip.Addr { return netip.AddrFrom4([4]byte{10, 0, byte(n >> 8), byte(n)}) }

func TestWrongCodesAreLimitedForEachAddress(t *testing.T) {
	auth, clock := newTestAuth(t, testCode)
	for range loginBurst * 3 {
		if got := auth.login(testCode, home); got != loginHouse {
			t.Fatalf("right codes must not use up tries, got %v", got)
		}
	}
	for i := range loginBurst {
		if got := auth.login("wrong", home); got != loginWrong {
			t.Fatalf("try %d = %v, want loginWrong", i, got)
		}
	}
	if got := auth.login("wrong", home); got != loginLimited {
		t.Errorf("after the burst = %v, want loginLimited", got)
	}
	if got := auth.login(testCode, home); got != loginLimited {
		t.Errorf("the right code must not be told apart while limited, got %v", got)
	}
	if got := auth.login(testCode, addressNumber(1)); got != loginHouse {
		t.Errorf("another address = %v, want loginHouse", got)
	}
	clock.advance(loginRefill)
	if got := auth.login(testCode, home); got != loginHouse {
		t.Errorf("after one refill = %v, want loginHouse", got)
	}
	clock.advance(24 * time.Hour)
	for range loginBurst {
		auth.login("wrong", home)
	}
	if got := auth.login("wrong", home); got != loginLimited {
		t.Error("a quiet day must not save up more than one burst")
	}
}

func TestOneAddressCannotEmptyTheCommonLimit(t *testing.T) {
	limit := newLimiter((&fakeClock{at: time.Unix(1_800_000_000, 0)}).now)
	for range everyoneBurst * 5 {
		limit.take(home)
	}
	if !limit.take(addressNumber(1)) {
		t.Error("one address left the others without tries")
	}
}

func TestManyAddressesTogetherAreLimitedToo(t *testing.T) {
	clock := &fakeClock{at: time.Unix(1_800_000_000, 0)}
	limit := newLimiter(clock.now)
	allowed := 0
	for i := range everyoneBurst * 2 {
		if limit.take(addressNumber(i)) {
			allowed++
		}
	}
	if allowed != everyoneBurst {
		t.Errorf("%d tries allowed, want %d", allowed, everyoneBurst)
	}
	clock.advance(everyoneRefill)
	if !limit.take(home) || limit.take(home) {
		t.Error("one more try has to come after each refill, and only one")
	}
}

func TestTheListOfAddressesDoesNotGrow(t *testing.T) {
	clock := &fakeClock{at: time.Unix(1_800_000_000, 0)}
	limit := newLimiter(clock.now)
	for range loginBurst {
		limit.take(home)
	}
	for i := range maxAddresses * 3 {
		clock.advance(time.Millisecond)
		limit.everyone.giveBack()
		limit.take(addressNumber(i))
	}
	if len(limit.addresses) > maxAddresses {
		t.Errorf("%d addresses", len(limit.addresses))
	}
	clock.advance(time.Hour)
	limit.take(netip.MustParseAddr("192.0.2.200"))
	if len(limit.addresses) != 1 {
		t.Errorf("%d addresses an hour later: the ones with all their tries have to be forgotten", len(limit.addresses))
	}
}

func TestTheAddressIsTheOneOfTheConnection(t *testing.T) {
	for remote, want := range map[string]string{"192.0.2.9:1000": "192.0.2.9", "[::ffff:192.0.2.9]:1": "192.0.2.9", "[fe80::1%en0]:1": "fe80::1", "broken": "invalid IP"} {
		request := httptest.NewRequest("GET", "/", nil)
		request.RemoteAddr = remote
		request.Header.Set("X-Forwarded-For", "192.0.2.50")
		request.Header.Set("Forwarded", "for=192.0.2.50")
		if got := addressOf(request).String(); got != want {
			t.Errorf("%q = %q, want %q", remote, got, want)
		}
	}
}
