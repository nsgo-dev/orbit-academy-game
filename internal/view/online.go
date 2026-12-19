package view

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo-game/pkg/gameui"
	"github.com/nsgo-dev/nsgo-game/pkg/l10n"
	"github.com/nsgo-dev/nsgo-game/pkg/save"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/orbit-academy-game/internal/online"
)

const (
	// onlineSlot is the save slot that remembers the online side between launches: whether the player was asked for a name, the name, and the runs still to submit.
	onlineSlot = "online"
	// onlineVersion is the version of onlineSave's saved form; bump it and register a save.Migration in newOnlineView when the form or the meaning of its runs changes.
	onlineVersion = 3
	// maxPending is how many unsubmitted runs the game keeps for the next launch; older ones go first.
	maxPending = 10
	// boardShown is how many rows the leaderboard view has, and boardRadius how many rows it shows on each side of the player's own when they rank below them.
	boardShown  = 8
	boardRadius = 1
	// onlineTimeout bounds one online operation.
	onlineTimeout = 30 * time.Second
)

// onlineSave is what the game keeps of the online side in its storage. The session itself is a secret and lives in the device's secure store (deviceSecrets).
type onlineSave struct {
	// Prompted is set once the player has been asked for a name, so later launches do not ask again.
	Prompted bool `json:"prompted,omitempty"`
	// Name is the player's name as the server last confirmed it, shown while the server cannot be reached.
	Name string `json:"name,omitempty"`
	// Pending are finished runs not yet submitted, oldest first.
	Pending []pendingRun `json:"pending,omitempty"`
}

// pendingRun is a finished run waiting to be submitted.
type pendingRun struct {
	Score     int       `json:"score"`
	Ticks     int64     `json:"ticks"`
	Tier      int       `json:"tier"`
	Kills     int       `json:"kills"`
	Knockouts int       `json:"knockouts,omitempty"`
	Cleared   bool      `json:"cleared,omitempty"`
	Seed      uint64    `json:"seed,string"`
	At        time.Time `json:"at"`
	// Chapter is the id of the chapter the run played; version 3 added it.
	Chapter string `json:"chapter"`
	// Hero is the skin of the character the run played and Upgrades the ranks of the shop's upgrades it brought, summed; a run saved before them played the hero with none.
	Hero     string `json:"hero,omitempty"`
	Upgrades int    `json:"upgrades,omitempty"`
}

func (p pendingRun) run(version string) online.Run {
	return online.Run{Score: p.Score, Ticks: p.Ticks, Tier: p.Tier, Kills: p.Kills, Knockouts: p.Knockouts, Cleared: p.Cleared, Chapter: p.Chapter, Hero: p.Hero, Upgrades: p.Upgrades, Seed: p.Seed, Version: version, At: p.At}
}

// boardState is how far a leaderboard view's board has loaded.
type boardState uint8

const (
	boardIdle boardState = iota
	boardLoading
	boardLoaded
	boardOffline
)

// The leaderboard view's tabs, in their order on screen.
var boardTabs = [2]string{online.BoardWeekly, online.BoardAllTime}

// resultState is what the result screen says about the run's submission.
type resultState uint8

const (
	resultNone resultState = iota
	resultNoName
	resultSending
	resultPlaced
	resultOffline
	resultRejected
)

// onlineView is the game's online side: the player's name, the first-launch name prompt, the leaderboard view and the result screen's submission. Its fields belong to the engine goroutine; the client's calls run on goroutines of their own and hand their results back with Scope.Post.
type onlineView struct {
	// client is nil when the game has no server to talk to.
	client  *online.Client
	version string
	store   *save.Store
	data    onlineSave
	// readOnly is set when the stored online state is from a newer version of the game: the game plays on without writing over it.
	readOnly bool
	// account and name are the account the server signed in this launch and its name, account "" until it has; offline is set while the server cannot be reached.
	account string
	name    string
	offline bool
	// inflight counts the operations under way, for the tests.
	inflight int
	flushing bool

	prompt struct {
		open, rename, busy, focused bool
		// err is the string key of what went wrong, "" for nothing.
		err string
	}
	text      *core.Signal[string]
	shown     *core.Signal[bool]
	fieldBox  *core.Signal[core.Bounds]
	lastField core.Bounds

	board struct {
		open  bool
		tab   int
		state [len(boardTabs)]boardState
		data  [len(boardTabs)]online.Board
		rows  [boardShown]boardRow
	}

	result struct {
		state resultState
		// at identifies the run the result shows, weekly and allTime its ranks.
		at              time.Time
		weekly, allTime int
	}
}

// boardRow is one row the leaderboard view draws.
type boardRow struct {
	used, gap, me bool
	rank          int
	account, name string
	score         int64
}

// newOnlineView returns the online side for a server at url, or one that stays offline when url is empty.
func newOnlineView(cx *core.Scope, url, version string) *onlineView {
	o := &onlineView{
		version:  version,
		store:    save.NewStore(save.StorageBackend(cx.Storage(), profilePrefix), save.WithVersion(onlineVersion), save.WithMigration(1, migrateOnline1), save.WithMigration(2, migrateOnline2)),
		text:     core.NewSignal(cx, ""),
		shown:    core.NewSignal(cx, false),
		fieldBox: core.NewSignal(cx, core.Bounds{}),
	}
	if url != "" {
		o.client = online.New(online.Options{URL: url, Secrets: &deviceSecrets{cx: cx, secrets: cx.Secrets(), storage: cx.Storage()}})
	}
	switch err := o.store.Load(onlineSlot, &o.data); {
	case err == nil, errors.Is(err, save.ErrNotFound):
	case errors.Is(err, save.ErrFutureVersion), errors.Is(err, save.ErrMissingMigration):
		log.Printf("orbitacademy: the online state is from another version of the game; playing on without it and leaving it untouched: %v", err)
		// The newer game asked for the name already: this one does not ask again over it.
		o.data, o.readOnly = onlineSave{Prompted: true}, true
	default:
		log.Printf("orbitacademy: the online state is unreadable, starting afresh: %v", err)
		o.data = onlineSave{}
	}
	o.name = o.data.Name
	return o
}

// migrateOnline1 upgrades a version 1 online state to version 2. Version 1's pending runs were runs of fifteen minutes, which the ten-minute boards (sim data version 2) would rank against runs they cannot be compared with, or refuse: they are dropped. The name and whether the player was asked for one carry over.
func migrateOnline1(data json.RawMessage) (json.RawMessage, error) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	delete(m, "pending")
	return json.Marshal(m)
}

// migrateOnline2 upgrades a version 2 online state to version 3, whose pending runs say which chapter they played. Version 2's were runs of the single map before the chapters, whose scores the boards rank alongside the first chapter's: they count as the courtyard's. The name and whether the player was asked for one carry over.
func migrateOnline2(data json.RawMessage) (json.RawMessage, error) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	raw, ok := m["pending"]
	if !ok {
		return data, nil
	}
	var pending []map[string]json.RawMessage
	if err := json.Unmarshal(raw, &pending); err != nil {
		return nil, err
	}
	// A null entry, which only hand-edited or damaged storage holds, is no run: it is dropped rather than failing the whole state, name and all.
	runs := make([]map[string]json.RawMessage, 0, len(pending))
	for _, p := range pending {
		if p == nil {
			continue
		}
		if _, ok := p["chapter"]; !ok {
			p["chapter"] = json.RawMessage(`"courtyard"`)
		}
		runs = append(runs, p)
	}
	out, err := json.Marshal(runs)
	if err != nil {
		return nil, err
	}
	m["pending"] = out
	return json.Marshal(m)
}

// saveOnline writes the online state, logging a failure: the game plays on without it. A state from a newer version of the game is never written over.
func (g *orbitGame) saveOnline() {
	if g.online.readOnly {
		return
	}
	if err := g.online.store.Save(onlineSlot, g.online.data); err != nil {
		log.Printf("orbitacademy: saving the online state: %v", err)
	}
}

// goOnline runs work off the engine goroutine and the function it returns back on it.
func (g *orbitGame) goOnline(work func(ctx context.Context) func()) {
	g.online.inflight++
	cx := g.cx
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), onlineTimeout)
		defer cancel()
		apply := work(ctx)
		cx.Post(func() {
			g.online.inflight--
			apply()
		})
	}()
}

// startOnline asks a new player for a name and signs in: silently with the session the device keeps, or as a new guest on the first launch.
func (g *orbitGame) startOnline() {
	o := g.online
	if o.client == nil {
		return
	}
	if !o.data.Prompted {
		g.openPrompt(false)
	}
	c := o.client
	g.goOnline(func(ctx context.Context) func() {
		if !c.HasSession() {
			if err := c.EnsureGuest(ctx); err != nil {
				return func() { g.signedIn(online.Me{}, err) }
			}
		}
		me, err := c.Restore(ctx)
		return func() { g.signedIn(me, err) }
	})
}

// signedIn takes the outcome of a sign-in: the account and its name, the server out of reach, or a session it refused.
func (g *orbitGame) signedIn(me online.Me, err error) {
	o := g.online
	switch {
	case err == nil:
		o.account, o.name, o.offline = me.Account, me.Name, false
		if o.data.Name != me.Name || me.Name != "" && !o.data.Prompted {
			o.data.Name = me.Name
			// An account that already has a name, as after a reinstall that kept the keychain, needs no prompt.
			o.data.Prompted = o.data.Prompted || me.Name != ""
			g.saveOnline()
		}
		if me.Name != "" && o.prompt.open && !o.prompt.rename && !o.prompt.busy {
			g.closePrompt()
		}
		g.flushPending()
	case errors.Is(err, online.ErrSignedOut):
		// The server no longer knows the account, as when an operator deleted it: the player starts over as a new one, asked for a name on the next launch.
		o.account, o.name, o.offline = "", "", false
		if o.data.Name != "" || o.data.Prompted {
			o.data.Name, o.data.Prompted = "", false
			g.saveOnline()
		}
	default:
		o.offline = true
		log.Printf("orbitacademy: signing in: %v", err)
	}
	g.syncOnlineText()
}

// --- the name prompt ---

// openPrompt shows the name prompt: on the first launch to pick a name, or from the settings to change it.
func (g *orbitGame) openPrompt(rename bool) {
	o := g.online
	o.prompt.open, o.prompt.rename, o.prompt.busy, o.prompt.err = true, rename, false, ""
	text := ""
	if rename {
		text = o.name
	}
	o.text.Set(text)
	o.shown.Set(true)
	g.syncOnlineText()
	g.ui.name.Root.ClearFocus()
	g.clearInput()
}

// closePrompt hides the name prompt; skipping the first launch's counts as having asked.
func (g *orbitGame) closePrompt() {
	o := g.online
	if !o.prompt.open {
		return
	}
	o.prompt.open, o.prompt.focused = false, false
	o.shown.Set(false)
	if !o.data.Prompted {
		o.data.Prompted = true
		g.saveOnline()
	}
	g.syncOnlineText()
	g.clearInput()
}

// nameRule is the server's username rule (accounts.PublicDirectory) after it lowercases the name: 3 to 20 letters, digits, '_' or '-'.
var nameRule = regexp.MustCompile(`^[a-z0-9_-]{3,20}$`)

// submitName sends the typed name to the server, after the checks the game can make itself.
func (g *orbitGame) submitName() {
	o := g.online
	if !o.prompt.open || o.prompt.busy {
		return
	}
	name := strings.ToLower(strings.TrimSpace(o.text.GetUntracked()))
	if !nameRule.MatchString(name) {
		o.prompt.err = "name.invalid"
		g.syncOnlineText()
		return
	}
	if o.client == nil {
		o.prompt.err = "name.offline"
		g.syncOnlineText()
		return
	}
	if o.prompt.rename && name == o.name {
		g.closePrompt()
		return
	}
	o.prompt.busy, o.prompt.err = true, ""
	g.syncOnlineText()
	c := o.client
	g.goOnline(func(ctx context.Context) func() {
		got, err := c.SetName(ctx, name)
		var me online.Me
		if err == nil {
			me, err = c.Restore(ctx)
		}
		return func() { g.named(got, me, err) }
	})
}

// named takes the server's answer to a name.
func (g *orbitGame) named(name string, me online.Me, err error) {
	o := g.online
	o.prompt.busy = false
	switch {
	case err == nil:
		o.account, o.name, o.offline = me.Account, name, false
		o.data.Name, o.data.Prompted = name, true
		g.saveOnline()
		g.closePrompt()
		g.flushPending()
		if o.board.open {
			g.loadBoards()
		}
	case errors.Is(err, online.ErrInvalidName):
		o.prompt.err = "name.invalid"
	case errors.Is(err, online.ErrNameTaken):
		o.prompt.err = "name.taken"
	case errors.Is(err, online.ErrRenameCooldown):
		o.prompt.err = "name.cooldown"
	default:
		o.prompt.err = "name.offline"
		log.Printf("orbitacademy: setting the name: %v", err)
	}
	g.syncOnlineText()
}

// --- the leaderboard view ---

// openBoard shows the leaderboard view from the title, on the weekly board.
func (g *orbitGame) openBoard() {
	o := g.online
	o.board.open, o.board.tab = true, 0
	g.ui.board.Root.ClearFocus()
	g.clearInput()
	g.loadBoards()
}

func (g *orbitGame) closeBoard() {
	g.online.board.open = false
	g.ui.title.Root.ClearFocus()
	g.clearInput()
}

// selectTab shows one of the boards.
func (g *orbitGame) selectTab(i int) {
	o := g.online
	o.board.tab = i
	if o.board.state[i] == boardOffline || o.board.state[i] == boardIdle {
		g.loadBoard(i)
	}
	g.syncOnlineText()
}

// loadBoards reads both boards afresh.
func (g *orbitGame) loadBoards() {
	for i := range boardTabs {
		g.loadBoard(i)
	}
}

// loadBoard reads one board, signing in as a guest first on a device that could not sign in at launch.
func (g *orbitGame) loadBoard(i int) {
	o := g.online
	if o.client == nil {
		o.board.state[i] = boardOffline
		g.syncOnlineText()
		return
	}
	if o.board.state[i] == boardLoading {
		return
	}
	o.board.state[i] = boardLoading
	g.syncOnlineText()
	c, name := o.client, boardTabs[i]
	g.goOnline(func(ctx context.Context) func() {
		if err := c.EnsureGuest(ctx); err != nil {
			return func() { g.boardLoaded(i, online.Board{}, err) }
		}
		b, err := c.Board(ctx, name, boardShown, boardRadius)
		return func() { g.boardLoaded(i, b, err) }
	})
}

func (g *orbitGame) boardLoaded(i int, b online.Board, err error) {
	o := g.online
	if err != nil {
		o.board.state[i] = boardOffline
		log.Printf("orbitacademy: reading the %s board: %v", boardTabs[i], err)
	} else {
		o.board.state[i], o.board.data[i] = boardLoaded, b
		o.offline = false
	}
	g.syncOnlineText()
}

// boardRowsOf lays a board out in the view's rows: its top, or, when the player ranks below what the rows hold, the top's first rows, a gap and the rows around the player's.
func boardRowsOf(b online.Board, n int) []boardRow {
	row := func(e online.Entry) boardRow {
		return boardRow{used: true, me: e.Me, rank: e.Rank, account: e.Account, name: e.Name, score: e.Score}
	}
	var out []boardRow
	if b.Mine == nil || b.Mine.Rank <= n {
		for _, e := range b.Top[:min(n, len(b.Top))] {
			out = append(out, row(e))
		}
		return out
	}
	keep := n - 1 - len(b.Around)
	for _, e := range b.Top[:min(keep, len(b.Top))] {
		out = append(out, row(e))
	}
	if len(b.Around) > 0 && (len(out) == 0 || b.Around[0].Rank > out[len(out)-1].rank+1) {
		out = append(out, boardRow{used: true, gap: true})
	}
	for _, e := range b.Around {
		if len(out) > 0 && !out[len(out)-1].gap && e.Rank <= out[len(out)-1].rank {
			continue
		}
		out = append(out, row(e))
	}
	return out[:min(n, len(out))]
}

// rowName is how a row names its player: their name, or for one without, "学员" and the start of their account.
func (g *orbitGame) rowName(name, account string) string {
	if name != "" {
		return name
	}
	return g.ui.t("board.player", l10n.Param("id", account[:min(4, len(account))]))
}

// --- submitting runs ---

// recordOnline queues the run that just ended for the boards and starts sending it, or says on the result why it is not sent.
func (g *orbitGame) recordOnline(s score, seed uint64, at time.Time) {
	o := g.online
	o.result.state, o.result.at = resultNone, at
	if o.client == nil {
		g.syncOnlineText()
		return
	}
	if o.name == "" {
		o.result.state = resultNoName
		g.syncOnlineText()
		return
	}
	o.data.Pending = append(o.data.Pending, pendingRun{Score: s.Points, Ticks: s.Ticks, Tier: s.Tier, Kills: s.Kills, Knockouts: s.Knockouts, Cleared: s.Cleared, Chapter: s.Chapter, Hero: s.Hero, Upgrades: g.data.UpgradePower(g.prof.Upgrades), Seed: seed, At: at})
	if n := len(o.data.Pending); n > maxPending {
		o.data.Pending = slices.Delete(o.data.Pending, 0, n-maxPending)
	}
	g.saveOnline()
	o.result.state = resultSending
	g.syncOnlineText()
	g.flushPending()
}

// flushPending submits the runs waiting to be sent, oldest first, until the server cannot be reached; a run the server refuses for good is dropped.
func (g *orbitGame) flushPending() {
	o := g.online
	if o.client == nil || o.flushing || len(o.data.Pending) == 0 || o.name == "" {
		if o.result.state == resultSending && len(o.data.Pending) == 0 {
			o.result.state = resultNone
		}
		return
	}
	o.flushing = true
	runs := slices.Clone(o.data.Pending)
	c, version := o.client, o.version
	g.goOnline(func(ctx context.Context) func() {
		type outcome struct {
			at         time.Time
			placements []online.Placement
			err        error
		}
		var done []outcome
		var stop error
		for _, r := range runs {
			pl, err := c.Submit(ctx, r.run(version), time.Now())
			if err != nil && !errors.Is(err, online.ErrRejected) {
				stop = err
				break
			}
			done = append(done, outcome{r.At, pl, err})
		}
		return func() {
			o.flushing = false
			for _, d := range done {
				o.data.Pending = slices.DeleteFunc(o.data.Pending, func(p pendingRun) bool { return p.At.Equal(d.at) })
				if !d.at.Equal(o.result.at) {
					continue
				}
				if d.err != nil {
					o.result.state = resultRejected
					continue
				}
				o.result.state = resultPlaced
				o.result.weekly, o.result.allTime = 0, 0
				for _, p := range d.placements {
					if p.Board == online.BoardWeekly {
						o.result.weekly = p.Rank
					} else {
						o.result.allTime = p.Rank
					}
				}
			}
			if len(done) > 0 {
				g.saveOnline()
				// The boards changed under the view.
				for i := range boardTabs {
					if o.board.state[i] == boardLoaded {
						o.board.state[i] = boardIdle
					}
				}
			}
			if stop != nil {
				o.offline = true
				log.Printf("orbitacademy: submitting runs, %d left for later: %v", len(o.data.Pending), stop)
				if o.result.state == resultSending {
					o.result.state = resultOffline
				}
			}
			g.syncOnlineText()
			// A run that ended while these were sent goes next.
			if stop == nil && slices.ContainsFunc(o.data.Pending, func(p pendingRun) bool {
				return !slices.ContainsFunc(runs, func(r pendingRun) bool { return r.At.Equal(p.At) })
			}) {
				g.flushPending()
			}
		}
	})
}

// --- the screens' text ---

// syncOnlineText writes the online side into the screens: the name in the settings, the prompt's text and buttons, the leaderboard view's rows and status, and the result's line.
func (g *orbitGame) syncOnlineText() {
	o, ui := g.online, g.ui
	// The settings name the player, or offer to pick a name; without a server there is nothing to name.
	for _, m := range ui.layouts("settings") {
		if b := button(m, "name"); b != nil {
			b.Hidden = o.client == nil
			if o.name != "" {
				b.Text = ui.t("settings.name", l10n.Param("name", o.name))
			} else {
				b.Text = ui.t("settings.noName")
			}
		}
	}

	title := "name.title"
	skip := "name.skip"
	if o.prompt.rename {
		title, skip = "name.renameTitle", "name.cancel"
	}
	label(ui.name, "name_title").Text = ui.t(title)
	button(ui.name, "name_skip").Text = ui.t(skip)
	ok := button(ui.name, "name_ok")
	ok.Text = ui.t("name.ok")
	if o.prompt.busy {
		ok.Text = ui.t("name.saving")
	}
	errLabel := label(ui.name, "name_error")
	errLabel.Hidden = o.prompt.err == ""
	if o.prompt.err != "" {
		errLabel.Text = ui.t(o.prompt.err)
	}

	g.syncBoardText()

	// Both result cards say it, the wide and the tall.
	text := ""
	switch o.result.state {
	case resultNoName:
		text = ui.t("result.online.noName")
	case resultSending:
		text = ui.t("result.online.sending")
	case resultOffline:
		text = ui.t("result.online.offline")
	case resultRejected:
		text = ui.t("result.online.rejected")
	case resultPlaced:
		if o.result.weekly > 0 {
			text = ui.t("result.online.placed", l10n.Param("weekly", ui.num(o.result.weekly)), l10n.Param("allTime", ui.num(o.result.allTime)))
		} else {
			text = ui.t("result.online.placedAllTime", l10n.Param("allTime", ui.num(o.result.allTime)))
		}
	}
	g.setResultText("result_online", text)
	g.hideResult("result_online", o.result.state == resultNone)
}

// syncBoardText fills the leaderboard view's rows and status line for the board on show, on both its layouts.
func (g *orbitGame) syncBoardText() {
	o, ui := g.online, g.ui
	i := o.board.tab
	for _, m := range ui.layouts("board") {
		for j, id := range boardTabs {
			b := button(m, tabID(id))
			b.TextColor = colorWhite
			if j == i {
				b.TextColor = colorInk
			}
		}
	}
	var rows []boardRow
	status := ""
	b := o.board.data[i]
	switch o.board.state[i] {
	case boardIdle, boardLoading:
		status = ui.t("board.loading")
	case boardOffline:
		status = ui.t("board.offline")
	case boardLoaded:
		rows = boardRowsOf(b, boardShown)
		switch {
		case len(rows) == 0:
			status = ui.t("board.empty")
		case b.Mine != nil:
			status = ui.t("board.mine", l10n.Param("rank", ui.num(b.Mine.Rank)), l10n.Param("total", ui.num(b.Total)))
		case o.name == "":
			status = ui.t("board.noName")
		default:
			status = ui.t("board.unranked", l10n.Param("total", ui.num(b.Total)))
		}
	}
	for j := range boardShown {
		r := boardRow{}
		if j < len(rows) {
			r = rows[j]
			if !r.gap {
				r.name = g.rowName(r.name, r.account)
			}
		}
		o.board.rows[j] = r
		text, set := "", r.gap || r.me || r.used
		switch {
		case r.gap:
			text = ui.t("board.gap")
		case r.me:
			text = ui.t("board.rowMe", l10n.Param("rank", ui.num(r.rank)), l10n.Param("name", r.name), l10n.Param("score", ui.num(int(r.score))))
		case r.used:
			text = ui.t("board.row", l10n.Param("rank", ui.num(r.rank)), l10n.Param("name", r.name), l10n.Param("score", ui.num(int(r.score))))
		}
		for _, m := range ui.layouts("board") {
			l := label(m, boardRowID(j))
			l.Hidden = !r.used
			if set {
				l.Text = text
			}
		}
	}
	for _, m := range ui.layouts("board") {
		label(m, "board_status").Text = status
		button(m, "board_join").Hidden = o.client == nil || o.name != ""
		button(m, "board_retry").Hidden = o.board.state[i] != boardOffline || o.client == nil
	}
}

func tabID(board string) string {
	if board == online.BoardWeekly {
		return "board_weekly"
	}
	return "board_alltime"
}

func boardRowID(i int) string { return "board_row_" + string(rune('1'+i)) }

// colorInk is the dark text on a gold button.
var colorInk = core.RGB(0x14213d)

// styleOnline gives the leaderboard view's tabs and rows their looks on both its layouts, which the screen format cannot say: the tab on show filled gold, and each row's rank, name and score in columns, the player's own in gold on a gold wash. The stacked layout's status line, too narrow for the longest statuses on one line, takes two.
func (g *orbitGame) styleOnline() {
	for _, m := range g.ui.layouts("board") {
		g.styleBoard(m)
	}
	status := label(g.ui.byName["board_tall"], "board_status")
	status.TextDrawer = drawLines
}

// drawLines draws a label's text centred in its box, over two lines where one is too narrow for it (splitLine), each line shrunk to fit should it still be too wide.
func drawLines(d *core.Drawing, p gameui.TextDrawParams) { drawWrapped(d, p, 2) }

// drawThreeLines is drawLines over as many as three lines.
func drawThreeLines(d *core.Drawing, p gameui.TextDrawParams) { drawWrapped(d, p, 3) }

// wrapLines breaks text into at most n lines, each break where splitLine makes it, so every line but the last fits width where it can.
func wrapLines(text string, width float32, n int, measure func(string) float32) []string {
	var lines []string
	for len(lines) < n-1 {
		parts := splitLine(text, width, measure)
		if len(parts) == 1 {
			break
		}
		lines, text = append(lines, parts[0]), parts[1]
	}
	return append(lines, text)
}

// drawWrapped draws a label's text centred in its box over at most n lines (wrapLines), each line shrunk to fit should it still be too wide.
func drawWrapped(d *core.Drawing, p gameui.TextDrawParams, n int) {
	b := p.Bounds
	w := float32(b.Size.Width)
	lines := wrapLines(p.Text, w, n, func(text string) float32 { return d.MeasureText(text, p.Font) })
	font := p.Font
	for _, l := range lines {
		font = fitFont(d, l, font, w)
	}
	d.SetFillColor(p.Color).SetTextAlign(core.TextAlignCenter).SetTextBaseline(core.BaselineMiddle)
	lh := float32(font.Size) * 1.25
	x, y := float32(b.Origin.X)+w/2, float32(b.Origin.Y)+float32(b.Size.Height)/2-lh*float32(len(lines)-1)/2
	for _, l := range lines {
		d.FillText(l, x, y, font)
		y += lh
	}
}

// styleBoard gives one layout of the leaderboard view, m, the looks styleOnline describes.
func (g *orbitGame) styleBoard(m *gameui.BuiltScreen) {
	for i, id := range boardTabs {
		b := button(m, tabID(id))
		bg, r := b.Background, b.CornerRadius
		b.FrameDrawer = func(d *core.Drawing, bounds core.Bounds, st gameui.WidgetState) {
			fill := bg
			if g.online.board.tab == i {
				fill = colorGold
			}
			if st.Hovered || st.Pressed {
				fill = mix(fill, colorWhite, 0.12)
			}
			drawPanel(d, bounds, fill, r)
		}
	}
	for j := range boardShown {
		l := label(m, boardRowID(j))
		l.DrawBackground = func(d *core.Drawing, b core.Bounds) {
			if r := g.online.board.rows[j]; r.me {
				d.SetFillColor(colorGold.Faded(0.16)).BeginPath().RoundRect(float32(b.Origin.X), float32(b.Origin.Y), float32(b.Size.Width), float32(b.Size.Height), 6).Fill()
			}
		}
		l.TextDrawer = func(d *core.Drawing, p gameui.TextDrawParams) {
			r := g.online.board.rows[j]
			b := p.Bounds
			x, y, w := float32(b.Origin.X), float32(b.Origin.Y)+float32(b.Size.Height)/2, float32(b.Size.Width)
			d.SetTextBaseline(core.BaselineMiddle)
			if r.gap {
				d.SetFillColor(core.RGB(0xc7d0e8)).SetTextAlign(core.TextAlignCenter).FillText("···", x+w/2, y, p.Font)
				return
			}
			c := p.Color
			if r.me {
				c = colorGold
			}
			bold := p.Font
			bold.Weight = core.FontWeightBold
			d.SetFillColor(c)
			d.SetTextAlign(core.TextAlignEnd).FillText(g.ui.num(r.rank)+".", x+40, y, bold)
			d.SetTextAlign(core.TextAlignStart).FillText(r.name, x+52, y, p.Font)
			d.SetTextAlign(core.TextAlignEnd).FillText(g.ui.num(int(r.score)), x+w-10, y, bold)
		}
	}
}

// --- the name field ---

// nameField is the text field the name prompt types into: a native field laid over the prompt's field box, which the canvas draws, shown while the prompt is open.
func (g *orbitGame) nameField() core.Node {
	o := g.online
	return core.Show{
		When: o.shown.Get,
		Then: func(cx *core.Scope) core.Node {
			return core.Input{
				TestID:         "name-input",
				Label:          g.ui.t("name.field"),
				Value:          o.text.Get,
				MaxLength:      20,
				AutoFocus:      true,
				AutoCapitalize: core.AutoCapitalizeNone,
				NoAutoCorrect:  true,
				AutoComplete:   core.AutoCompleteUsername,
				ReturnKeyType:  core.ReturnKeyDone,
				OnChange: func(s string) {
					o.text.Set(s)
					if o.prompt.err != "" {
						o.prompt.err = ""
						g.syncOnlineText()
					}
				},
				OnSubmit: func(string) { g.submitName() },
				OnFocus:  func() { o.prompt.focused = true },
				OnBlur:   func() { o.prompt.focused = false },
				StyleFunc: func() core.Style {
					b := o.fieldBox.Get()
					return core.Style{
						Position: core.Absolute,
						Left:     core.Pt(b.Origin.X),
						Top:      core.Pt(b.Origin.Y),
						Width:    core.Pt(b.Size.Width),
						Height:   core.Pt(b.Size.Height),
						Padding:  core.Symmetric(0, 12),
						Color:    colorWhite,
						FontSize: 17,
					}
				},
			}
		},
	}
}

// drawNameField draws the prompt's field box under the native field: the placeholder while it is empty, as the field itself draws none, so a render of the canvas shows it too; and it moves the field to where the box was laid out.
func (g *orbitGame) drawNameField(d *core.Drawing) {
	o := g.online
	w := g.ui.name.Widget("name_field")
	if w == nil {
		return
	}
	b := w.Bounds()
	if b != o.lastField {
		o.lastField = b
		g.cx.Post(func() { o.fieldBox.Set(b) })
	}
	x, y, bw, bh := float32(b.Origin.X), float32(b.Origin.Y), float32(b.Size.Width), float32(b.Size.Height)
	edge := colorGoldDeep
	if o.prompt.focused {
		edge = colorGold
	}
	d.SetStrokeColor(edge).SetLineWidth(1.5).BeginPath().RoundRect(x+0.75, y+0.75, bw-1.5, bh-1.5, 9).Stroke()
	if o.text.GetUntracked() == "" {
		d.SetFillColor(core.RGB(0x8f9bbd)).SetTextAlign(core.TextAlignStart).SetTextBaseline(core.BaselineMiddle)
		d.FillText(g.ui.t("name.placeholder"), x+12, y+bh/2, core.Font{Size: 17})
	}
}

// onlineNodes marks for screen readers what the canvas's nodes cannot say by themselves: the board tab on show, and the status lines that change while the player looks.
func (g *orbitGame) onlineNodes(d *core.Drawing, start int) {
	for i := start; i < len(d.Nodes); i++ {
		n := &d.Nodes[i]
		switch n.ID {
		case "board_weekly":
			n.Selected = g.online.board.tab == 0
		case "board_alltime":
			n.Selected = g.online.board.tab == 1
		case "board_status", "result_online":
			n.Live = core.LiveRegionPolite
			n.Busy = n.ID == "board_status" && g.online.board.state[g.online.board.tab] == boardLoading
		case "name_error":
			n.Live = core.LiveRegionAssertive
		}
	}
}

// deviceSecrets keeps the session in the device's secure store (core.Secrets). Where the platform has none, as on the web or a Linux desktop without a Secret Service, it keeps it in the app's storage instead: a guest's session is its only way back to its name and scores, and the web has nowhere safer. Storage belongs to the engine goroutine, so those calls hop onto it.
type deviceSecrets struct {
	cx      *core.Scope
	secrets core.Secrets
	storage core.Storage
}

const sessionStorageKey = "orbitacademy.online.session"

func (d *deviceSecrets) plain() bool { return runtime.GOOS == "js" }

func (d *deviceSecrets) Get(key string) (string, bool) {
	if !d.plain() {
		v, ok, err := d.secrets.Get(key)
		if err == nil {
			return v, ok
		}
		if !errors.Is(err, core.ErrSecretsUnavailable) {
			log.Printf("orbitacademy: reading the session: %v", err)
			return "", false
		}
	}
	type kept struct {
		v  string
		ok bool
	}
	got, ok := onEngine(d.cx, func() kept {
		v, ok := d.storage.GetItem(sessionStorageKey)
		return kept{v, ok}
	})
	return got.v, ok && got.ok
}

func (d *deviceSecrets) Set(key, value string) error {
	if !d.plain() {
		err := d.secrets.Set(key, value)
		if !errors.Is(err, core.ErrSecretsUnavailable) {
			return err
		}
	}
	err, ok := onEngine(d.cx, func() error { return d.storage.SetItem(sessionStorageKey, value) })
	if !ok {
		return errors.New("orbitacademy: the app closed before the session was kept")
	}
	return err
}

func (d *deviceSecrets) Delete(key string) error {
	if !d.plain() {
		err := d.secrets.Delete(key)
		if !errors.Is(err, core.ErrSecretsUnavailable) {
			return err
		}
	}
	onEngine(d.cx, func() struct{} {
		d.storage.RemoveItem(sessionStorageKey)
		return struct{}{}
	})
	return nil
}

// onEngine runs fn on the engine goroutine of cx and returns what it returns, or false after a few seconds without an answer, as when the app is closing.
func onEngine[T any](cx *core.Scope, fn func() T) (T, bool) {
	ch := make(chan T, 1)
	cx.Post(func() { ch <- fn() })
	select {
	case v := <-ch:
		return v, true
	case <-time.After(5 * time.Second):
		var zero T
		return zero, false
	}
}
