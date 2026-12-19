//go:build !js && !wasip1

package view

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo-game/pkg/l10n"
	"github.com/nsgo-dev/nsgo-game/pkg/online/accounts"
	"github.com/nsgo-dev/nsgo-game/pkg/online/accounts/authtoken"
	"github.com/nsgo-dev/nsgo-game/pkg/online/leaderboard/selfhost"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/nsgo-dev/orbit-academy-game/internal/online"
	"github.com/nsgo-dev/orbit-academy-game/internal/server"
)

// testServer is the online backend in process, with the deploy configurations, behind a switch that makes it answer 503 as a proxy does when the backend is down.
type testServer struct {
	*server.Server
	url  string
	down atomic.Bool
}

func startTestServer(t *testing.T) *testServer {
	t.Helper()
	read := func(name string) []byte {
		data, err := os.ReadFile(projectDir + "/deploy/" + name)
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
	s, err := server.New(context.Background(), server.Options{Accounts: acc, Leaderboard: lb, Key: key, RenameCooldown: -1, Limits: server.Limits{Off: true}})
	if err != nil {
		t.Fatal(err)
	}
	ts := &testServer{Server: s}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if ts.down.Load() {
			http.Error(w, "backend down", http.StatusServiceUnavailable)
			return
		}
		s.Handler().ServeHTTP(w, r)
	}))
	ts.url = srv.URL
	t.Cleanup(func() {
		srv.Close()
		_ = s.Close()
	})
	return ts
}

// seed puts players with names and scores on both boards, straight into the services.
func (ts *testServer) seed(t *testing.T, scores map[string]int64) {
	t.Helper()
	ctx := context.Background()
	for name, score := range scores {
		c, err := ts.Accounts.CreateGuest(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := ts.Profiles.Set(ctx, c.AccountID, name); err != nil {
			t.Fatal(err)
		}
		for _, b := range []string{server.BoardAllTime, server.BoardWeekly} {
			if _, err := ts.Leaderboard.Submit(ctx, selfhost.Submission{Board: b, Account: c.AccountID, Score: score}); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// waitOnline waits, for a few real seconds at most, until the game's online calls have answered and their answers have run.
func waitOnline(t testing.TB, app *nsgotest.App, g *orbitGame) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		var n int
		app.Post(func() { n = g.online.inflight })
		app.Settle()
		if n == 0 {
			app.Advance(stepTime)
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d online calls still under way", n)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// session returns the session the game keeps in the device's secure store.
func session(t testing.TB, app *nsgotest.App, g *orbitGame) string {
	t.Helper()
	var v string
	var ok bool
	var err error
	app.Post(func() { v, ok, err = g.cx.Secrets().Get(online.SessionKey) })
	app.Settle()
	if err != nil || !ok || v == "" {
		t.Fatalf("no session kept: %v", err)
	}
	return v
}

// finishShortRun plays a few seconds of a run and ends it there, as the hero falling would.
func finishShortRun(app *nsgotest.App, g *orbitGame) {
	g.startRun()
	app.Advance(3 * time.Second)
	g.finishRun()
	app.Advance(stepTime)
}

func TestFirstLaunchAsksForANameAndLaterLaunchesDoNot(t *testing.T) {
	ts := startTestServer(t)
	ts.seed(t, map[string]int64{"comet": 9000, "nova": 20})
	app, g := startGameWith(t, desktopDev, ts.url)
	if g.activeMenu() != g.ui.name || !app.Exists("name-input") {
		t.Fatal("the first launch does not ask for a name")
	}
	waitOnline(t, app, g)
	if g.online.account == "" {
		t.Fatal("the first launch made no guest account")
	}
	// A name the server would refuse is caught at once.
	app.Type("name-input", "x")
	tap(t, app, g.ui.name, "name_ok")
	if g.online.prompt.err != "name.invalid" || label(g.ui.name, "name_error").Hidden {
		t.Fatalf("a one-letter name: error %q", g.online.prompt.err)
	}
	// A name someone has is refused by the server.
	app.Clear("name-input")
	app.Type("name-input", "Comet")
	tap(t, app, g.ui.name, "name_ok")
	waitOnline(t, app, g)
	if g.online.prompt.err != "name.taken" || !g.online.prompt.open {
		t.Fatalf("a taken name: error %q", g.online.prompt.err)
	}
	app.Clear("name-input")
	app.Type("name-input", "Star_Mage\n")
	waitOnline(t, app, g)
	if g.online.prompt.open || g.online.name != "star_mage" || !g.online.data.Prompted {
		t.Fatalf("naming: prompt open %v, name %q", g.online.prompt.open, g.online.name)
	}
	if app.Exists("name-input") {
		t.Error("the name field stays after the prompt closed")
	}

	// A finished run goes to both boards, and the result says where it placed.
	finishShortRun(app, g)
	waitOnline(t, app, g)
	if g.online.result.state != resultPlaced || g.online.result.weekly != 2 || g.online.result.allTime != 2 {
		t.Fatalf("the result's submission: %+v", g.online.result)
	}
	want := g.ui.t("result.online.placed", l10n.Param("weekly", 2), l10n.Param("allTime", 2))
	if l := label(g.ui.result, "result_online"); l.Hidden || l.Text != want {
		t.Errorf("the result reads %q, want %q", l.Text, want)
	}
	if len(g.online.data.Pending) != 0 {
		t.Errorf("%d runs still pending", len(g.online.data.Pending))
	}

	// The next launch signs in silently with the kept session.
	app2, g2 := startGameWith(t, desktopDev, ts.url, nsgotest.Storage(keep(app)), nsgotest.Secrets(map[string]string{online.SessionKey: session(t, app, g)}))
	if g2.online.prompt.open {
		t.Fatal("the second launch asks for a name again")
	}
	waitOnline(t, app2, g2)
	if g2.online.name != "star_mage" || g2.online.account != g.online.account {
		t.Fatalf("signed in as %q (%s), want star_mage (%s)", g2.online.name, g2.online.account, g.online.account)
	}

	// The leaderboard view shows both boards with the player's rank.
	tap(t, app2, g2.ui.title, "title_board")
	waitOnline(t, app2, g2)
	if g2.activeMenu() != g2.ui.board || g2.online.board.state[0] != boardLoaded {
		t.Fatalf("the leaderboard view: state %v", g2.online.board.state)
	}
	rows := g2.online.board.rows
	if rows[0].name != "comet" || !rows[1].me || rows[1].name != "star_mage" || rows[2].name != "nova" || rows[3].used {
		t.Fatalf("the weekly rows: %+v", rows[:4])
	}
	if got, want := label(g2.ui.board, "board_status").Text, g2.ui.t("board.mine", l10n.Param("rank", 2), l10n.Param("total", 3)); got != want {
		t.Errorf("the status reads %q, want %q", got, want)
	}
	nodes := canvasNodes(t, app2)
	if n := nodeByID(nodes, "board_weekly"); n == nil || !n.Selected {
		t.Error("the weekly tab is not marked selected for screen readers")
	}
	if n, want := nodeByID(nodes, "board_row_2"), g2.ui.t("board.rowMe", l10n.Param("rank", "2"), l10n.Param("name", "star_mage"), l10n.Param("score", g2.ui.num(int(rows[1].score)))); n == nil || !strings.Contains(n.Label, want) {
		t.Errorf("the player's row reads %+v", n)
	}
	tap(t, app2, g2.ui.board, "board_alltime")
	waitOnline(t, app2, g2)
	if g2.online.board.tab != 1 || g2.online.board.data[1].Mine == nil || g2.online.board.data[1].Mine.Rank != 2 {
		t.Fatalf("the all-time board: %+v", g2.online.board.data[1])
	}
	tap(t, app2, g2.ui.board, "board_back")
	if g2.activeMenu() != g2.ui.title {
		t.Fatal("back did not leave the leaderboard view")
	}

	// The name changes from the settings.
	tap(t, app2, g2.ui.title, "title_settings")
	if b := button(g2.ui.settings, "name"); b.Hidden || !strings.Contains(b.Text, "star_mage") {
		t.Fatalf("the settings' name button: %+v", b)
	}
	tap(t, app2, g2.ui.settings, "name")
	if !g2.online.prompt.rename || g2.online.text.GetUntracked() != "star_mage" {
		t.Fatal("the rename prompt does not start from the name")
	}
	app2.Clear("name-input")
	app2.Type("name-input", "moon_mage\n")
	waitOnline(t, app2, g2)
	if g2.online.name != "moon_mage" || g2.online.prompt.open || g2.activeMenu() != g2.ui.settings {
		t.Fatalf("renaming: name %q, menu %v", g2.online.name, g2.activeMenu() == g2.ui.settings)
	}
}

func TestOfflinePlaysOnAndRetriesOnTheNextLaunch(t *testing.T) {
	ts := startTestServer(t)
	ts.down.Store(true)
	app, g := startGameWith(t, phone, ts.url)
	waitOnline(t, app, g)
	if !g.online.offline {
		t.Fatal("an unreachable server is not offline")
	}
	app.Type("name-input", "comet")
	tap(t, app, g.ui.name, "name_ok")
	waitOnline(t, app, g)
	if g.online.prompt.err != "name.offline" {
		t.Fatalf("naming offline: error %q", g.online.prompt.err)
	}
	tap(t, app, g.ui.name, "name_skip")
	if g.online.prompt.open || !g.online.data.Prompted {
		t.Fatal("skipping did not close the prompt for good")
	}
	// The game plays, and the result says nothing can be submitted without a name.
	finishShortRun(app, g)
	if g.screen != screenResult || g.online.result.state != resultNoName {
		t.Fatalf("a run offline without a name: screen %d, result %d", g.screen, g.online.result.state)
	}
	g.showTitle()
	tap(t, app, g.ui.title, "title_board")
	waitOnline(t, app, g)
	if g.online.board.state[0] != boardOffline || label(g.ui.board, "board_status").Text != g.ui.t("board.offline") || button(g.ui.board, "board_retry").Hidden {
		t.Fatalf("the offline leaderboard: state %v, status %q", g.online.board.state, label(g.ui.board, "board_status").Text)
	}

	// Back online, the player joins from the leaderboard view.
	ts.down.Store(false)
	tap(t, app, g.ui.board, "board_join")
	app.Type("name-input", "comet\n")
	waitOnline(t, app, g)
	if g.online.name != "comet" || g.online.board.state[0] != boardLoaded {
		t.Fatalf("joining: name %q, board %v", g.online.name, g.online.board.state)
	}
	tap(t, app, g.ui.board, "board_back")

	// A run that ends while the server is down waits for the next launch.
	ts.down.Store(true)
	finishShortRun(app, g)
	waitOnline(t, app, g)
	if g.online.result.state != resultOffline || len(g.online.data.Pending) != 1 {
		t.Fatalf("a run offline: result %d, %d pending", g.online.result.state, len(g.online.data.Pending))
	}
	if l := label(g.ui.result, "result_online"); l.Text != g.ui.t("result.online.offline") {
		t.Errorf("the result reads %q", l.Text)
	}
	pending := g.online.data.Pending[0]

	ts.down.Store(false)
	app2, g2 := startGameWith(t, phone, ts.url, nsgotest.Storage(keep(app)), nsgotest.Secrets(map[string]string{online.SessionKey: session(t, app, g)}))
	waitOnline(t, app2, g2)
	waitOnline(t, app2, g2)
	if len(g2.online.data.Pending) != 0 {
		t.Fatalf("%d runs still pending after the next launch", len(g2.online.data.Pending))
	}
	page, err := ts.Leaderboard.Top(context.Background(), server.BoardAllTime, "", 0, 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Entries) != 1 || page.Entries[0].Score != int64(pending.Score) {
		t.Fatalf("the board after the retry: %+v", page.Entries)
	}
}

func TestARunOutsideTheBoundsIsDroppedNotRetried(t *testing.T) {
	ts := startTestServer(t)
	app, g := startGameWith(t, tablet, ts.url)
	waitOnline(t, app, g)
	app.Type("name-input", "cheater\n")
	waitOnline(t, app, g)
	g.startRun()
	app.Advance(time.Second)
	g.finishRun()
	// A score no run can reach, as a tampered client would send.
	g.online.data.Pending = nil
	g.recordOnline(score{Points: 99999, Ticks: 60}, 7, time.Now().UTC())
	waitOnline(t, app, g)
	if g.online.result.state != resultRejected || len(g.online.data.Pending) != 0 {
		t.Fatalf("an impossible score: result %d, %d pending", g.online.result.state, len(g.online.data.Pending))
	}
	page, err := ts.Leaderboard.Top(context.Background(), server.BoardAllTime, "", 0, 5)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range page.Entries {
		if e.Score > 24000 {
			t.Fatalf("the board took %d", e.Score)
		}
	}
}

// onlineKey is the storage key of the online slot.
const onlineKey = profilePrefix + ".slot." + onlineSlot

// TestStalePendingRunsAreDroppedNotRetried keeps a run the boards refuse waiting, as a fifteen-minute run's score left from before the boards' bounds fell would be, and ends a new run: the refused run is dropped, so it never blocks the queue, and the new run is placed.
func TestStalePendingRunsAreDroppedNotRetried(t *testing.T) {
	ts := startTestServer(t)
	app, g := startGameWith(t, tablet, ts.url)
	waitOnline(t, app, g)
	app.Type("name-input", "comet\n")
	waitOnline(t, app, g)
	g.startRun()
	app.Advance(time.Second)
	g.finishRun()
	waitOnline(t, app, g)
	now := time.Now().UTC()
	g.online.data.Pending = []pendingRun{{Score: 30000, Ticks: 54000, Tier: 5, Kills: 900, Seed: 3, At: now.Add(-time.Hour)}}
	g.recordOnline(score{Points: 120, Ticks: 720}, 7, now)
	waitOnline(t, app, g)
	waitOnline(t, app, g)
	if g.online.result.state != resultPlaced || len(g.online.data.Pending) != 0 {
		t.Fatalf("result %d, %d pending", g.online.result.state, len(g.online.data.Pending))
	}
	page, err := ts.Leaderboard.Top(context.Background(), server.BoardAllTime, "", 0, 5)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range page.Entries {
		if e.Score > 24000 {
			t.Fatalf("the board took %d", e.Score)
		}
	}
	if strings.Contains(keep(app)[onlineKey], "30000") {
		t.Errorf("the refused run is still saved: %s", keep(app)[onlineKey])
	}
}

// TestOnlineStateMigratesFromVersion1 loads the online state version 1 of the game wrote, from the fifteen-minute runs: the name and the prompt carry over, the runs still waiting are dropped rather than sent to the ten-minute boards, and the next save writes version 3.
func TestOnlineStateMigratesFromVersion1(t *testing.T) {
	ts := startTestServer(t)
	v1 := `{"version":1,"data":{"prompted":true,"name":"comet","pending":[{"score":30000,"ticks":54000,"tier":5,"kills":900,"seed":"3","at":"2026-11-01T10:00:00Z"}]}}`
	app, g := startGameWith(t, phone, ts.url, nsgotest.Storage(map[string]string{onlineKey: v1}))
	waitOnline(t, app, g)
	if g.online.readOnly || !g.online.data.Prompted || g.online.prompt.open || len(g.online.data.Pending) != 0 {
		t.Fatalf("the migrated online state: %+v, read-only %v, prompt open %v", g.online.data, g.online.readOnly, g.online.prompt.open)
	}
	finishShortRun(app, g)
	waitOnline(t, app, g)
	saved := keep(app)[onlineKey]
	if !strings.Contains(saved, `"version":3`) || strings.Contains(saved, "30000") {
		t.Fatalf("the next save wrote %s", saved)
	}
	page, err := ts.Leaderboard.Top(context.Background(), server.BoardAllTime, "", 0, 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Entries) != 0 {
		t.Fatalf("the old run reached the board: %+v", page.Entries)
	}
}

// TestFutureOnlineStateIsNeverOverwritten loads an online state a newer version of the game wrote: the game plays on without it, asks for no name, and a finished run leaves the stored state as it was.
func TestFutureOnlineStateIsNeverOverwritten(t *testing.T) {
	ts := startTestServer(t)
	future := `{"version":99,"data":{"prompted":true,"name":"comet","pending":[{"score":5,"ticks":60,"tier":0,"kills":1,"seed":"3","at":"2027-01-01T10:00:00Z"}],"newField":"kept"}}`
	app, g := startGameWith(t, phone, ts.url, nsgotest.Storage(map[string]string{onlineKey: future}))
	waitOnline(t, app, g)
	if !g.online.readOnly || g.online.prompt.open || len(g.online.data.Pending) != 0 {
		t.Fatalf("a future online state: read-only %v, prompt open %v, %+v", g.online.readOnly, g.online.prompt.open, g.online.data)
	}
	finishShortRun(app, g)
	waitOnline(t, app, g)
	if got := keep(app)[onlineKey]; got != future {
		t.Fatalf("the future online state was overwritten with %s", got)
	}
}

func TestWithoutAServerNothingIsAsked(t *testing.T) {
	app, g := startGame(t, phone)
	if g.online.prompt.open || app.Exists("name-input") {
		t.Fatal("a game without a server asks for a name")
	}
	tap(t, app, g.ui.title, "title_settings")
	if !button(g.ui.settings, "name").Hidden {
		t.Error("the settings offer a name without a server")
	}
	tap(t, app, g.ui.settings, "settings_back")
	tap(t, app, g.ui.title, "title_board")
	if g.online.board.state[0] != boardOffline || !button(g.ui.board, "board_retry").Hidden {
		t.Fatalf("the leaderboard without a server: %v", g.online.board.state)
	}
	finishShortRun(app, g)
	if !label(g.ui.result, "result_online").Hidden {
		t.Error("the result talks about a leaderboard there is none of")
	}
}

func TestBoardRowsShowTheTopAndThePlayer(t *testing.T) {
	entry := func(rank int, me bool) online.Entry {
		return online.Entry{Rank: rank, Account: fmt.Sprint("a", rank), Name: fmt.Sprint("p", rank), Score: int64(1000 - rank), Me: me}
	}
	var top []online.Entry
	for r := 1; r <= 8; r++ {
		top = append(top, entry(r, r == 3))
	}
	b := online.Board{Top: top, Mine: &top[2]}
	if rows := boardRowsOf(b, 8); len(rows) != 8 || !rows[2].me || rows[7].rank != 8 {
		t.Errorf("a player in the top: %+v", rows)
	}
	for i := range top {
		top[i].Me = false
	}
	around := []online.Entry{entry(19, false), entry(20, true), entry(21, false)}
	b = online.Board{Top: top, Around: around, Mine: &around[1]}
	rows := boardRowsOf(b, 8)
	if len(rows) != 8 || rows[3].rank != 4 || !rows[4].gap || rows[5].rank != 19 || !rows[6].me || rows[7].rank != 21 {
		t.Errorf("a player far down: %+v", rows)
	}
	// Just below the rows, the top gives way to the rows around the player.
	around = []online.Entry{entry(8, false), entry(9, true), entry(10, false)}
	b = online.Board{Top: top, Around: around, Mine: &around[1]}
	rows = boardRowsOf(b, 8)
	if len(rows) != 8 || rows[3].rank != 4 || !rows[4].gap || rows[5].rank != 8 || !rows[6].me || rows[7].rank != 10 {
		t.Errorf("a player just below the rows: %+v", rows)
	}
}

// TestRenderScreensOnline renders the online side on each device and on a phone held upright into .game/shots for review: the first launch's name prompt, the prompt refusing a taken name, the title and the settings once named, the weekly leaderboard with the player below its top, the leaderboard offline, and a result placed on both boards.
func TestRenderScreensOnline(t *testing.T) {
	for _, dev := range append(devices[:len(devices):len(devices)], upright) {
		t.Run(dev.name, func(t *testing.T) {
			ts := startTestServer(t)
			scores := map[string]int64{"comet": 9120, "nova": 7480, "aurora": 6210, "pixel_witch": 5530, "rune_fox": 4400, "luna": 3900, "orbit_cat": 3150, "sparkle": 2600, "mage_42": 1980, "zephyr": 1240, "kiwi": 860, "bolt": 420, "ember": 12}
			ts.seed(t, scores)
			app, g := startGameWith(t, dev, ts.url, nsgotest.TextEngine(nsgotest.PlatformTextEngine()))
			waitOnline(t, app, g)
			app.Advance(700 * time.Millisecond)
			shoot(t, app, g, dev, "online_name")

			app.Type("name-input", "comet")
			tap(t, app, g.ui.name, "name_ok")
			waitOnline(t, app, g)
			app.Clear("name-input")
			shoot(t, app, g, dev, "online_name_taken")

			app.Type("name-input", "star_mage\n")
			waitOnline(t, app, g)
			shoot(t, app, g, dev, "online_title")

			g.openSettings()
			app.Advance(stepTime)
			shoot(t, app, g, dev, "online_settings")
			g.closeSettings()

			finishShortRun(app, g)
			waitOnline(t, app, g)
			settleResult(app)
			shoot(t, app, g, dev, "online_result")

			g.showTitle()
			g.openBoard()
			waitOnline(t, app, g)
			shoot(t, app, g, dev, "online_board")
			g.selectTab(1)
			waitOnline(t, app, g)
			shoot(t, app, g, dev, "online_board_alltime")

			ts.down.Store(true)
			g.loadBoards()
			waitOnline(t, app, g)
			shoot(t, app, g, dev, "online_board_offline")
		})
	}
}

// TestRenderOnlineLocales renders the online leaderboard's screens in a few languages, those of SHOTS_LOCALES (comma-separated) or by default English, Japanese, German and Thai, against a server in process: the name prompt of the first launch, the settings with the player's name to change, the result with where the run placed and the leaderboard view with the player below its top, on a phone, a tablet and a desktop, into PNGs under .game/shots/<locale>/ for review.
func TestRenderOnlineLocales(t *testing.T) {
	locales := []string{"en", "ja", "de", "th"}
	if env := os.Getenv("SHOTS_LOCALES"); env != "" {
		locales = strings.Split(env, ",")
	}
	players := map[string]int64{}
	for i, name := range []string{"comet", "nova", "luna_x", "orbit7", "starfall", "rune_kid", "pixel", "zephyr", "ember", "frost_owl", "kira", "maple"} {
		players[name] = int64(23000 - 1700*i)
	}
	for _, loc := range locales {
		if _, ok := languageOf(loc); !ok {
			t.Fatalf("the game does not speak %q", loc)
		}
		for _, dev := range devices {
			t.Run(loc+"/"+dev.name, func(t *testing.T) {
				ts := startTestServer(t)
				ts.seed(t, players)
				app, g := startGameWith(t, dev, ts.url, nsgotest.TextEngine(nsgotest.PlatformTextEngine()), nsgotest.Environment(core.Environment{SafeArea: dev.safe, Locale: loc}))
				waitOnline(t, app, g)
				app.Advance(700 * time.Millisecond)
				if !g.online.prompt.open {
					t.Fatal("the first launch does not ask for a name")
				}
				shoot(t, app, g, dev, loc+"/name")
				app.Type("name-input", "star_mage\n")
				waitOnline(t, app, g)
				if g.online.name != "star_mage" {
					t.Fatalf("named %q", g.online.name)
				}
				g.openSettings()
				app.Advance(stepTime)
				shoot(t, app, g, dev, loc+"/settings_name")
				g.closeSettings()
				finishShortRun(app, g)
				waitOnline(t, app, g)
				settleResult(app)
				if g.online.result.state != resultPlaced {
					t.Fatalf("the result's submission: %+v", g.online.result)
				}
				shoot(t, app, g, dev, loc+"/result_online")
				g.showTitle()
				g.openBoard()
				waitOnline(t, app, g)
				shoot(t, app, g, dev, loc+"/board")
			})
		}
	}
}

// TestOnlineStateMigratesFromVersion2 migrates the online state version 2 of the game wrote, before the chapters: its runs still waiting count as the courtyard's, a run that already says its chapter keeps it, a null entry of damaged storage is dropped, and the name carries over. Loaded by the game, such a state plays on and the next save writes version 3.
func TestOnlineStateMigratesFromVersion2(t *testing.T) {
	v2 := `{"prompted":true,"name":"comet","pending":[{"score":3000,"ticks":6000,"tier":1,"kills":90,"seed":"3","at":"2026-11-01T10:00:00Z"},{"score":10,"ticks":60,"tier":0,"kills":1,"seed":"4","at":"2026-11-01T10:00:00Z","chapter":"forest"}]}`
	raw, err := migrateOnline2(json.RawMessage(v2))
	if err != nil {
		t.Fatal(err)
	}
	var got onlineSave
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if !got.Prompted || got.Name != "comet" || len(got.Pending) != 2 || got.Pending[0].Chapter != "courtyard" || got.Pending[0].Score != 3000 || got.Pending[1].Chapter != "forest" {
		t.Fatalf("the migrated online state is %+v", got)
	}
	if raw, err := migrateOnline2(json.RawMessage(`{"prompted":true}`)); err != nil || string(raw) != `{"prompted":true}` {
		t.Errorf("a state with no runs waiting migrated to %s, %v", raw, err)
	}
	// Damaged storage holding a null run loses that entry only, not the name or the other runs.
	raw, err = migrateOnline2(json.RawMessage(`{"prompted":true,"name":"comet","pending":[null,{"score":5,"ticks":60,"tier":0,"kills":1,"seed":"5","at":"2026-11-01T10:00:00Z"}]}`))
	got = onlineSave{}
	if err != nil || json.Unmarshal(raw, &got) != nil || got.Name != "comet" || len(got.Pending) != 1 || got.Pending[0].Chapter != "courtyard" {
		t.Errorf("a state with a null run waiting migrated to %s, %v", raw, err)
	}

	ts := startTestServer(t)
	app, g := startGameWith(t, phone, ts.url, nsgotest.Storage(map[string]string{onlineKey: `{"version":2,"data":{"prompted":true,"name":"comet"}}`}))
	waitOnline(t, app, g)
	if g.online.readOnly || !g.online.data.Prompted {
		t.Fatalf("the loaded online state: %+v, read-only %v", g.online.data, g.online.readOnly)
	}
	finishShortRun(app, g)
	waitOnline(t, app, g)
	if saved := keep(app)[onlineKey]; !strings.Contains(saved, `"version":3`) {
		t.Fatalf("the next save wrote %s", saved)
	}
}
