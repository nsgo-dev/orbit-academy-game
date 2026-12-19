//go:build !js && !wasip1

package online

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo-game/pkg/online/accounts"
	"github.com/nsgo-dev/nsgo-game/pkg/online/accounts/authtoken"
	"github.com/nsgo-dev/nsgo-game/pkg/online/leaderboard/selfhost"
	"github.com/nsgo-dev/orbit-academy-game/internal/server"
)

// memSecrets is a device's secret store in memory.
type memSecrets struct {
	mu sync.Mutex
	m  map[string]string
}

func (s *memSecrets) Get(k string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.m[k]
	return v, ok
}

func (s *memSecrets) Set(k, v string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.m == nil {
		s.m = map[string]string{}
	}
	s.m[k] = v
	return nil
}

func (s *memSecrets) Delete(k string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.m, k)
	return nil
}

// startServer runs the backend in process with the deploy configurations and no request caps, and returns it with its URL.
func startServer(t *testing.T) (*server.Server, string) {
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
	key, err := authtoken.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	s, err := server.New(context.Background(), server.Options{Accounts: acc, Leaderboard: lb, Key: key, RenameCooldown: time.Hour, Limits: server.Limits{Off: true}})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(s.Handler())
	t.Cleanup(func() {
		srv.Close()
		_ = s.Close()
	})
	return s, srv.URL
}

func run(score int, at time.Time) Run {
	return Run{Score: score, Ticks: int64(score) * 6, Tier: 1, Kills: score / 10, Seed: 0xdeadbeef, Version: "0.1.0", At: at}
}

func TestFirstLaunchThenSilentSignIn(t *testing.T) {
	_, url := startServer(t)
	ctx := context.Background()
	secrets := &memSecrets{}
	c := New(Options{URL: url, Secrets: secrets})
	if c.HasSession() {
		t.Fatal("a fresh device has a session")
	}
	if _, err := c.Restore(ctx); !errors.Is(err, ErrSignedOut) {
		t.Fatalf("restoring without a session: %v", err)
	}
	name, err := c.SetName(ctx, "  Ada_Lovelace ")
	if err != nil {
		t.Fatal(err)
	}
	if name != "ada_lovelace" {
		t.Errorf("the name came back as %q", name)
	}
	if _, ok := secrets.Get(SessionKey); !ok {
		t.Fatal("the session was not kept on the device")
	}

	// The next launch signs in with the kept session, asking nothing.
	again := New(Options{URL: url, Secrets: secrets})
	if !again.HasSession() {
		t.Fatal("the next launch has no session")
	}
	me, err := again.Restore(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if me.Name != "ada_lovelace" || me.Account == "" {
		t.Errorf("signed in as %+v", me)
	}
}

func TestGuestWithoutANameCanReadTheBoards(t *testing.T) {
	_, url := startServer(t)
	ctx := context.Background()
	c := New(Options{URL: url, Secrets: &memSecrets{}})
	if err := c.EnsureGuest(ctx); err != nil {
		t.Fatal(err)
	}
	me, err := c.Restore(ctx)
	if err != nil || me.Name != "" {
		t.Fatalf("a guest: %+v %v", me, err)
	}
	b, err := c.Board(ctx, BoardWeekly, 8, 1)
	if err != nil {
		t.Fatal(err)
	}
	if b.Total != 0 || len(b.Top) != 0 || b.Mine != nil {
		t.Errorf("an empty board: %+v", b)
	}
}

func TestNameRules(t *testing.T) {
	_, url := startServer(t)
	ctx := context.Background()
	ada := New(Options{URL: url})
	grace := New(Options{URL: url})
	if _, err := ada.SetName(ctx, "x"); !errors.Is(err, ErrInvalidName) {
		t.Errorf("a one-letter name: %v", err)
	}
	if _, err := ada.SetName(ctx, "星环"); !errors.Is(err, ErrInvalidName) {
		t.Errorf("a name in Chinese: %v", err)
	}
	if _, err := ada.SetName(ctx, "ada"); err != nil {
		t.Fatal(err)
	}
	if _, err := grace.SetName(ctx, "ADA"); !errors.Is(err, ErrNameTaken) {
		t.Errorf("a name someone has: %v", err)
	}
	if _, err := ada.SetName(ctx, "ada2"); !errors.Is(err, ErrRenameCooldown) {
		t.Errorf("a rename at once: %v", err)
	}
}

func TestRunsRankOnBothBoards(t *testing.T) {
	_, url := startServer(t)
	ctx := context.Background()
	now := time.Now()
	players := map[string]int{"ada": 900, "grace": 4500, "linus": 3000, "ken": 120}
	clients := map[string]*Client{}
	for name, score := range players {
		c := New(Options{URL: url})
		if _, err := c.SetName(ctx, name); err != nil {
			t.Fatal(err)
		}
		if _, err := c.Submit(ctx, run(score, now), now); err != nil {
			t.Fatal(err)
		}
		clients[name] = c
	}
	ada := clients["ada"]
	// A better run moves Ada up; a worse one changes nothing.
	got, err := ada.Submit(ctx, run(3600, now), now)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Board != BoardAllTime || got[1].Board != BoardWeekly || got[0].Rank != 2 || got[0].Total != 4 || !got[0].Improved || got[0].Best != 3600 {
		t.Fatalf("placements: %+v", got)
	}
	got, err = ada.Submit(ctx, run(100, now), now)
	if err != nil || got[0].Improved || got[0].Best != 3600 {
		t.Fatalf("a worse run: %+v %v", got, err)
	}

	b, err := ada.Board(ctx, BoardWeekly, 2, 1)
	if err != nil {
		t.Fatal(err)
	}
	if b.Total != 4 || len(b.Top) != 2 || b.Top[0].Name != "grace" || b.Top[0].Score != 4500 || b.Top[1].Name != "ada" || !b.Top[1].Me {
		t.Fatalf("the top: %+v", b.Top)
	}
	if b.Mine == nil || b.Mine.Rank != 2 || b.Mine.Name != "ada" {
		t.Fatalf("Ada's own row: %+v", b.Mine)
	}
	if len(b.Around) != 3 || b.Around[0].Rank != 1 || b.Around[2].Name != "linus" {
		t.Fatalf("around Ada: %+v", b.Around)
	}
	ken, err := clients["ken"].Board(ctx, BoardAllTime, 2, 1)
	if err != nil {
		t.Fatal(err)
	}
	if ken.Mine == nil || ken.Mine.Rank != 4 || len(ken.Around) != 3 || ken.Around[0].Rank != 2 {
		t.Fatalf("around the last: %+v", ken)
	}
}

func TestARunFromLastWeekCountsForAllTimeOnly(t *testing.T) {
	_, url := startServer(t)
	ctx := context.Background()
	c := New(Options{URL: url})
	if _, err := c.SetName(ctx, "late"); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	got, err := c.Submit(ctx, run(500, WeekStart(now).Add(-time.Hour)), now)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Board != BoardAllTime {
		t.Fatalf("placements: %+v", got)
	}
	b, err := c.Board(ctx, BoardWeekly, 5, 1)
	if err != nil || b.Total != 0 {
		t.Fatalf("the weekly board: %+v %v", b, err)
	}
}

func TestScoresOutsideTheBoundsAreRejected(t *testing.T) {
	_, url := startServer(t)
	ctx := context.Background()
	c := New(Options{URL: url})
	if _, err := c.SetName(ctx, "cheater"); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for _, score := range []int{24001, -1, 1 << 40} {
		if _, err := c.Submit(ctx, run(score, now), now); !errors.Is(err, ErrRejected) {
			t.Errorf("score %d: %v", score, err)
		}
	}
	if _, err := c.Submit(ctx, run(24000, now), now); err != nil {
		t.Errorf("a perfect run: %v", err)
	}
}

func TestOfflineIsReportedAsOffline(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close()
	ctx := context.Background()
	secrets := &memSecrets{}
	c := New(Options{URL: url, Secrets: secrets, HTTP: &http.Client{Timeout: 2 * time.Second}})
	if _, err := c.SetName(ctx, "ada"); !errors.Is(err, ErrOffline) {
		t.Errorf("naming offline: %v", err)
	}
	// A device with a session it cannot refresh keeps the session.
	_ = secrets.Set(SessionKey, "kept")
	c = New(Options{URL: url, Secrets: secrets, HTTP: &http.Client{Timeout: 2 * time.Second}})
	if _, err := c.Restore(ctx); !errors.Is(err, ErrOffline) {
		t.Errorf("signing in offline: %v", err)
	}
	if _, err := c.Submit(ctx, run(10, time.Now()), time.Now()); !errors.Is(err, ErrOffline) {
		t.Errorf("submitting offline: %v", err)
	}
	if _, err := c.Board(ctx, BoardAllTime, 5, 1); !errors.Is(err, ErrOffline) {
		t.Errorf("reading a board offline: %v", err)
	}
	if v, ok := secrets.Get(SessionKey); !ok || v != "kept" {
		t.Error("going offline dropped the session")
	}
	// A server error is the backend out of reach too.
	broken := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "down", http.StatusBadGateway) }))
	defer broken.Close()
	if _, err := New(Options{URL: broken.URL}).SetName(ctx, "ada"); !errors.Is(err, ErrOffline) {
		t.Errorf("naming against a broken proxy: %v", err)
	}
}

func TestADeletedAccountSignsTheDeviceOut(t *testing.T) {
	s, url := startServer(t)
	ctx := context.Background()
	secrets := &memSecrets{}
	c := New(Options{URL: url, Secrets: secrets})
	if _, err := c.SetName(ctx, "gone"); err != nil {
		t.Fatal(err)
	}
	me, err := c.Restore(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Accounts.DeleteAccount(ctx, me.Account); err != nil {
		t.Fatal(err)
	}
	next := New(Options{URL: url, Secrets: secrets})
	if _, err := next.Restore(ctx); !errors.Is(err, ErrSignedOut) {
		t.Fatalf("restoring a deleted account: %v", err)
	}
	if _, ok := secrets.Get(SessionKey); ok {
		t.Error("the refused session is still kept")
	}
	if next.HasSession() {
		t.Error("the client still has a session")
	}
}

func TestWeekStartIsMondayUTC(t *testing.T) {
	for in, want := range map[string]string{
		"2026-12-02T15:04:05Z":      "2026-11-30T00:00:00Z",
		"2026-11-30T00:00:00Z":      "2026-11-30T00:00:00Z",
		"2026-12-06T23:59:59Z":      "2026-11-30T00:00:00Z",
		"2026-12-07T08:30:00+09:00": "2026-11-30T00:00:00Z",
	} {
		at, _ := time.Parse(time.RFC3339, in)
		if got := WeekStart(at).Format(time.RFC3339); got != want {
			t.Errorf("WeekStart(%s) = %s, want %s", in, got, want)
		}
	}
}
