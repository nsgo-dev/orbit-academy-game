//go:build !js && !wasip1

package server

import (
	"encoding/json"
	"math"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

// rpcCORS answers browsers from origins for the backend's own RPCs, which package backend serves without CORS (see the report on nsgo-dev/nsgo-game); the mounted account and leaderboard handlers answer for themselves, so other paths pass through untouched.
func rpcCORS(origins []string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin == "" || !strings.HasPrefix(r.URL.Path, "/v1/rpc/") || !slices.Contains(origins, origin) {
			next.ServeHTTP(w, r)
			return
		}
		h := w.Header()
		h.Add("Vary", "Origin")
		h.Set("Access-Control-Allow-Origin", origin)
		if r.Method == http.MethodOptions && r.Header.Get("Access-Control-Request-Method") != "" {
			h.Add("Vary", "Access-Control-Request-Method")
			h.Add("Vary", "Access-Control-Request-Headers")
			h.Set("Access-Control-Allow-Methods", http.MethodPost)
			h.Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
			h.Set("Access-Control-Max-Age", "600")
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// Limits caps each client address's requests, as the services ask of whatever serves them: they limit nothing themselves.
type Limits struct {
	// Off turns the caps off.
	Off bool
	// PerSecond and Burst cap every request of an address.
	PerSecond float64
	Burst     int
	// GuestsPerHour and GuestBurst cap the guest accounts an address creates.
	GuestsPerHour float64
	GuestBurst    int
}

// DefaultLimits lets a player browse the boards freely while keeping one address from creating accounts by the thousand.
var DefaultLimits = Limits{PerSecond: 10, Burst: 40, GuestsPerHour: 20, GuestBurst: 10}

// staleLimiter is how long an address's buckets are kept after its last request.
const staleLimiter = 10 * time.Minute

type limiter struct {
	limits Limits
	now    func() time.Time
	mu     sync.Mutex
	byAddr map[string]*buckets
	swept  time.Time
}

type buckets struct {
	all, guests *rate.Limiter
	seen        time.Time
}

func newLimiter(l Limits, now func() time.Time) *limiter {
	return &limiter{limits: l, now: now, byAddr: map[string]*buckets{}}
}

// wrap answers a request over its address's caps with 429 rate_limited and a Retry-After.
func (l *limiter) wrap(next http.Handler) http.Handler {
	if l.limits.Off {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Preflights are free: the request they clear is counted.
		if r.Method == http.MethodOptions {
			next.ServeHTTP(w, r)
			return
		}
		guest := r.Method == http.MethodPost && r.URL.Path == "/accounts/v1/guest"
		if wait, ok := l.allow(clientAddr(r), guest); !ok {
			w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(wait.Seconds()))))
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Cache-Control", "no-store")
			w.WriteHeader(http.StatusTooManyRequests)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "rate_limited"})
			return
		}
		next.ServeHTTP(w, r)
	})
}

// allow takes a token from addr's buckets, or reports how long until one is there.
func (l *limiter) allow(addr string, guest bool) (time.Duration, bool) {
	now := l.now()
	l.mu.Lock()
	defer l.mu.Unlock()
	if now.Sub(l.swept) > staleLimiter {
		for a, b := range l.byAddr {
			if now.Sub(b.seen) > staleLimiter {
				delete(l.byAddr, a)
			}
		}
		l.swept = now
	}
	b := l.byAddr[addr]
	if b == nil {
		b = &buckets{
			all:    rate.NewLimiter(rate.Limit(l.limits.PerSecond), l.limits.Burst),
			guests: rate.NewLimiter(rate.Limit(l.limits.GuestsPerHour/3600), l.limits.GuestBurst),
		}
		l.byAddr[addr] = b
	}
	b.seen = now
	for _, lim := range []*rate.Limiter{b.all, b.guests} {
		if lim == b.guests && !guest {
			continue
		}
		res := lim.ReserveN(now, 1)
		if !res.OK() {
			return time.Minute, false
		}
		if d := res.DelayFrom(now); d > 0 {
			res.CancelAt(now)
			return d, false
		}
	}
	return 0, true
}

// clientAddr is the address a request came from: the connection's, or, when the connection is from a proxy on this machine (Caddy), the last address the proxy added to X-Forwarded-For.
func clientAddr(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		if xff := r.Header.Values("X-Forwarded-For"); len(xff) > 0 {
			parts := strings.Split(xff[len(xff)-1], ",")
			if last := strings.TrimSpace(parts[len(parts)-1]); last != "" {
				return last
			}
		}
	}
	return host
}
