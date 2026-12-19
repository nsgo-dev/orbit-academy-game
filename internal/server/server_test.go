//go:build !js && !wasip1

package server

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo-game/pkg/online/accounts"
	"github.com/nsgo-dev/nsgo-game/pkg/online/accounts/authtoken"
	"github.com/nsgo-dev/nsgo-game/pkg/online/leaderboard/selfhost"
	"github.com/nsgo-dev/orbit-academy-game/sim"
)

// deployConfigs reads the configurations the deploy guide installs.
func deployConfigs(t testing.TB) (accounts.Config, selfhost.Config) {
	t.Helper()
	read := func(name string) []byte {
		data, err := os.ReadFile("../../deploy/" + name)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	acc, err := accounts.ParseConfig(read("accounts.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	lb, err := selfhost.ParseConfig(read("leaderboard.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	return acc, lb
}

func newServer(t testing.TB, opts Options) *Server {
	t.Helper()
	if opts.Accounts.Version == 0 {
		opts.Accounts, opts.Leaderboard = deployConfigs(t)
	}
	if opts.Key == nil {
		key, err := authtoken.GenerateKey(nil)
		if err != nil {
			t.Fatal(err)
		}
		opts.Key = key
	}
	s, err := New(context.Background(), opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

// TestBoardBoundsFollowTheSim checks each board's bounds against the sim's score: a run scores pointsPerSecond for each second it survives, up to the run's length, times its chapter's multiplier for the furthest danger tier it reached, so no run scores below 0 or above a full run in the last tier of the chapter that pays the most.
func TestBoardBoundsFollowTheSim(t *testing.T) {
	_, lb := deployConfigs(t)
	d := sim.DefaultData()
	full := int64(d.Run.LengthSeconds) * int64(d.World.TickRate)
	most := int64(d.MaxRunScore())
	for ch := range d.Chapters {
		// RunScore stops counting at the run's length and the last tier, so a longer survival or a tier past the last scores no more.
		top := d.Chapters[ch].MaxTier()
		if full, beyond := d.RunScore(ch, full, top), d.RunScore(ch, 10*full, top+3); beyond != full || int64(full) > most {
			t.Fatalf("chapter %d: a run past the end scores %d, a full run %d, the most any run scores %d", ch, beyond, full, most)
		}
	}
	if least := d.RunScore(0, 0, 0); least != 0 {
		t.Fatalf("a run that ends at once scores %d", least)
	}
	for _, name := range []string{BoardAllTime, BoardWeekly} {
		b, ok := lb.Board(name)
		if !ok {
			t.Fatalf("no board %s", name)
		}
		if b.Min == nil || *b.Min != 0 || b.Max == nil || *b.Max != most {
			t.Errorf("board %s accepts %v to %v; the sim scores 0 to %d", name, b.Min, b.Max, most)
		}
	}
}

func TestDeployConfigsCompose(t *testing.T) {
	acc, lb := deployConfigs(t)
	if err := checkConfigs(acc, lb); err != nil {
		t.Fatal(err)
	}
	other := acc
	other.AllowedOrigins = []string{"https://elsewhere.example"}
	if err := checkConfigs(other, lb); err == nil {
		t.Error("different origins were accepted")
	}
	other = acc
	other.Audiences = nil
	if err := checkConfigs(other, lb); err == nil {
		t.Error("an account service without the leaderboard audience was accepted")
	}
}

func TestNamesSurviveARestart(t *testing.T) {
	dir := t.TempDir()
	key, err := authtoken.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	s := newServer(t, Options{DataDir: dir, Key: key})
	if _, err := s.Profiles.Set(ctx, "a1", "Ada"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Profiles.Set(ctx, "b2", "ADA"); !errors.Is(err, accounts.ErrTaken) {
		t.Fatalf("a second Ada: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	s = newServer(t, Options{DataDir: dir, Key: key})
	names, err := s.Profiles.Names(ctx, []string{"a1", "b2"})
	if err != nil {
		t.Fatal(err)
	}
	if len(names) != 1 || names["a1"] != "ada" {
		t.Fatalf("names after a restart: %v", names)
	}
	// The cooldown runs on from the last change across the restart.
	if _, err := s.Profiles.Set(ctx, "a1", "grace"); !errors.Is(err, accounts.ErrUsernameCooldown) {
		t.Fatalf("a rename at once: %v", err)
	}
	if _, err := s.Profiles.Set(ctx, "b2", "ada"); !errors.Is(err, accounts.ErrTaken) {
		t.Fatalf("Ada was free again after the restart: %v", err)
	}
}

func TestRPCAnswersBrowsersFromTheGamesOrigin(t *testing.T) {
	s := newServer(t, Options{})
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()
	preflight := func(origin string) *http.Response {
		req, _ := http.NewRequest(http.MethodOptions, srv.URL+"/v1/rpc/profile.me", nil)
		req.Header.Set("Origin", origin)
		req.Header.Set("Access-Control-Request-Method", "POST")
		req.Header.Set("Access-Control-Request-Headers", "authorization,content-type")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp
	}
	resp := preflight("https://orbit-academy.nsgo.games")
	if resp.StatusCode != http.StatusNoContent || resp.Header.Get("Access-Control-Allow-Origin") != "https://orbit-academy.nsgo.games" || !strings.Contains(resp.Header.Get("Access-Control-Allow-Headers"), "Authorization") {
		t.Errorf("the game's preflight: %d %v", resp.StatusCode, resp.Header)
	}
	if resp := preflight("https://evil.example"); resp.Header.Get("Access-Control-Allow-Origin") != "" {
		t.Errorf("another origin was allowed: %v", resp.Header)
	}
	// The mounted services answer their own preflights.
	req, _ := http.NewRequest(http.MethodOptions, srv.URL+"/leaderboard/v1/boards", nil)
	req.Header.Set("Origin", "https://orbit-academy.nsgo.games")
	req.Header.Set("Access-Control-Request-Method", "GET")
	r2, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	r2.Body.Close()
	if r2.Header.Get("Access-Control-Allow-Origin") != "https://orbit-academy.nsgo.games" {
		t.Errorf("the leaderboard's preflight: %d %v", r2.StatusCode, r2.Header)
	}
}

func TestGuestsAreCappedPerAddress(t *testing.T) {
	s := newServer(t, Options{Limits: Limits{PerSecond: 100, Burst: 100, GuestsPerHour: 1, GuestBurst: 2}})
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()
	var codes []int
	for range 3 {
		resp, err := http.Post(srv.URL+"/accounts/v1/guest", "application/json", strings.NewReader("{}"))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		codes = append(codes, resp.StatusCode)
		if resp.StatusCode == http.StatusTooManyRequests && resp.Header.Get("Retry-After") == "" {
			t.Error("a capped request has no Retry-After")
		}
	}
	if codes[0] != http.StatusCreated || codes[1] != http.StatusCreated || codes[2] != http.StatusTooManyRequests {
		t.Fatalf("three guests from one address: %v", codes)
	}
}

func TestClientAddrTrustsOnlyTheLocalProxy(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.RemoteAddr = "127.0.0.1:5000"
	r.Header.Set("X-Forwarded-For", "10.0.0.1, 203.0.113.7")
	if got := clientAddr(r); got != "203.0.113.7" {
		t.Errorf("behind the proxy: %s", got)
	}
	r.RemoteAddr = "198.51.100.2:5000"
	if got := clientAddr(r); got != "198.51.100.2" {
		t.Errorf("a direct client that sends its own X-Forwarded-For: %s", got)
	}
}

func TestRenameCooldownCanBeTurnedOff(t *testing.T) {
	s := newServer(t, Options{RenameCooldown: -1, Now: func() time.Time { return time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC) }})
	ctx := context.Background()
	for _, n := range []string{"first", "second"} {
		if _, err := s.Profiles.Set(ctx, "a1", n); err != nil {
			t.Fatal(err)
		}
	}
}
