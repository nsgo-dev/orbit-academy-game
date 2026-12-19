// Package online is the game's side of the online leaderboard: a guest account on the backend (internal/server) that keeps the player's username, the scores the game submits and the boards it shows. It holds no NSGo state, so the view runs its calls on goroutines of its own and the tests drive it against an in-process server.
//
// Every call reports ErrOffline when the backend cannot be reached or fails, which the game shows as its offline state and retries later; ErrSignedOut when the backend no longer knows the device's session, which the game answers by asking for a name again.
package online

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// DefaultURL is the backend the released game talks to.
const DefaultURL = "https://api.orbit-academy.nsgo.games"

// The boards the game submits to and shows, as the backend's configuration names them.
const (
	BoardAllTime = "v2-all-time"
	BoardWeekly  = "v2-weekly"
)

// SessionKey is the secret store key the device's session is kept under.
const SessionKey = "orbitacademy.session"

// leaderboardAudience is the token audience the leaderboard service accepts.
const leaderboardAudience = "leaderboard"

// Errors the calls report; a call may wrap them.
var (
	// ErrOffline: the backend could not be reached, or it failed; try again later.
	ErrOffline = errors.New("online: the leaderboard server is unreachable")
	// ErrSignedOut: the device has no session, or the backend no longer accepts it.
	ErrSignedOut = errors.New("online: signed out")
	// ErrInvalidName: the name is not 3 to 20 letters, digits, '_' or '-'.
	ErrInvalidName = errors.New("online: invalid name")
	// ErrNameTaken: another player has the name.
	ErrNameTaken = errors.New("online: name taken")
	// ErrRenameCooldown: the player changed their name a short while ago.
	ErrRenameCooldown = errors.New("online: renamed too recently")
	// ErrRejected: the backend refused a submission for good, such as a score outside the board's bounds; retrying cannot help.
	ErrRejected = errors.New("online: rejected")
)

// Options configure a Client.
type Options struct {
	// URL is the backend's base URL, such as DefaultURL.
	URL string
	// Secrets keeps the device's session across launches; nil keeps it in memory only.
	Secrets SecretStore
	// HTTP sends the requests; nil uses a client with a 15-second timeout. The web build sends them with the browser's fetch instead and ignores it (send_js.go).
	HTTP *http.Client
}

// SecretStore keeps the device's session across launches: the shape of the game layer's liveops.SecretStore, which the view's store also satisfies.
type SecretStore interface {
	Get(key string) (string, bool)
	Set(key, value string) error
	Delete(key string) error
}

// Client is the device's guest account on the backend. Its methods block on the network: call them off the engine's goroutine. It is safe for concurrent use.
//
// It refreshes the session into tokens itself rather than through liveops.Account, which cannot create a guest and lives in a package whose other services (ads, purchases, analytics, cloud) add about 2.5 MiB to the WebAssembly the game ships (see the report on nsgo-dev/nsgo-game).
type Client struct {
	base    string
	http    *http.Client
	secrets SecretStore

	// mu orders the session's use: one refresh or guest sign-in runs at a time.
	mu sync.Mutex
	// loaded is set once the session has been read from the store; session is "" without one.
	loaded  bool
	session string
	account string
	// tokens are the session's tokens by audience: the game servers' ("") for the game's RPCs and the leaderboard's.
	tokens map[string]token
}

type token struct {
	value   string
	expires time.Time
}

// refreshMargin is how long before a token expires the client refreshes it.
const refreshMargin = 30 * time.Second

// New returns a client for opts. It reads nothing yet: HasSession and the calls read the saved session.
func New(opts Options) *Client {
	hc := opts.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 15 * time.Second}
	}
	return &Client{base: strings.TrimRight(opts.URL, "/"), http: hc, secrets: opts.Secrets, tokens: map[string]token{}}
}

// load reads the saved session the first time; c.mu is held.
func (c *Client) load() {
	if c.loaded {
		return
	}
	c.loaded = true
	if c.secrets != nil {
		c.session, _ = c.secrets.Get(SessionKey)
	}
}

// keep makes session the device's, in memory and in the store; a store that fails to keep it leaves it in memory for this launch. c.mu is held.
func (c *Client) keep(session string) {
	c.loaded, c.session, c.account = true, session, ""
	clear(c.tokens)
	if c.secrets != nil {
		_ = c.secrets.Set(SessionKey, session)
	}
}

// forget drops the session the backend refused; c.mu is held.
func (c *Client) forget() {
	c.session, c.account = "", ""
	clear(c.tokens)
	if c.secrets != nil {
		_ = c.secrets.Delete(SessionKey)
	}
}

// HasSession reports whether the device keeps a session. It reads the secret store, which may block.
func (c *Client) HasSession() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.load()
	return c.session != ""
}

// credentials is the account service's answer to a sign-in or a refresh.
type credentials struct {
	Account string    `json:"account"`
	Session string    `json:"session"`
	Token   string    `json:"token"`
	Expires time.Time `json:"expires"`
}

// token returns a token for audience, refreshing the session for one when the last is near its end: ErrSignedOut without a session or when the backend refuses it, which forgets it.
func (c *Client) token(ctx context.Context, audience string) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.load()
	if c.session == "" {
		return "", ErrSignedOut
	}
	if t, ok := c.tokens[audience]; ok && time.Until(t.expires) > refreshMargin {
		return t.value, nil
	}
	var creds credentials
	_, err := c.do(ctx, http.MethodPost, "/accounts/v1/refresh", "", map[string]string{"session": c.session, "audience": audience}, &creds)
	var status *statusError
	switch {
	case errors.As(err, &status) && status.status == http.StatusUnauthorized:
		c.forget()
		return "", ErrSignedOut
	case err != nil:
		return "", err
	case creds.Token == "":
		return "", fmt.Errorf("%w: the refresh returned no token", ErrOffline)
	}
	c.account = creds.Account
	c.tokens[audience] = token{creds.Token, creds.Expires}
	return creds.Token, nil
}

// Me is the signed-in account as the backend knows it.
type Me struct {
	Account string
	// Name is the account's username, "" before it picks one.
	Name string
}

// Restore signs in with the saved session and returns the account: ErrSignedOut without a session or when the backend refuses it.
func (c *Client) Restore(ctx context.Context) (Me, error) {
	var out struct{ Account, Name string }
	if err := c.rpc(ctx, "profile.me", struct{}{}, &out); err != nil {
		return Me{}, err
	}
	return Me{Account: out.Account, Name: out.Name}, nil
}

// EnsureGuest creates a guest account and keeps its session when the device has none.
func (c *Client) EnsureGuest(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.load()
	if c.session != "" {
		return nil
	}
	var creds credentials
	if _, err := c.do(ctx, http.MethodPost, "/accounts/v1/guest", "", struct{}{}, &creds); err != nil {
		return err
	}
	if creds.Session == "" {
		return fmt.Errorf("%w: the guest sign-in returned no session", ErrOffline)
	}
	c.keep(creds.Session)
	c.account = creds.Account
	return nil
}

// SetName gives the account the name, creating a guest account first when the device has none, and returns the name as the backend keeps it (lowercase). It reports ErrInvalidName, ErrNameTaken or ErrRenameCooldown when the backend refuses the name.
func (c *Client) SetName(ctx context.Context, name string) (string, error) {
	if err := c.EnsureGuest(ctx); err != nil {
		return "", err
	}
	var out struct{ Name string }
	if err := c.rpc(ctx, "profile.setName", map[string]string{"name": name}, &out); err != nil {
		return "", err
	}
	return out.Name, nil
}

// Run is one finished run as the boards keep it.
type Run struct {
	Score     int
	Ticks     int64
	Tier      int
	Kills     int
	Knockouts int
	Cleared   bool
	// Chapter is the id of the chapter the run played.
	Chapter string
	// Hero is the skin of the character the run played, and Upgrades the ranks of the shop's upgrades it brought, summed.
	Hero     string
	Upgrades int
	// Seed is the run's world seed; Version the game's version.
	Seed    uint64
	Version string
	// At is when the run ended.
	At time.Time
}

// runMetadata is what a submission carries beside the score, for operators judging a suspicious entry.
type runMetadata struct {
	Seed      string `json:"seed"`
	Ticks     int64  `json:"ticks"`
	Tier      int    `json:"tier"`
	Kills     int    `json:"kills"`
	Knockouts int    `json:"knockouts"`
	Cleared   bool   `json:"cleared,omitempty"`
	Chapter   string `json:"chapter,omitempty"`
	Hero      string `json:"hero,omitempty"`
	Upgrades  int    `json:"upgrades,omitempty"`
	Version   string `json:"version"`
	At        string `json:"at"`
}

// Placement is where a submitted run puts the player on one board.
type Placement struct {
	Board string
	// Rank is the player's rank on the board, with their best score on it, Best, among Total players; Improved says whether the run raised their best.
	Rank, Total int
	Best        int64
	Improved    bool
}

// WeekStart returns the start of the weekly board's period that t falls in: Monday 00:00 UTC.
func WeekStart(t time.Time) time.Time {
	t = t.UTC()
	day := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
	return day.AddDate(0, 0, -((int(day.Weekday()) + 6) % 7))
}

// Submit sends a run to the all-time board, and to the weekly board when it ended this week (a run retried after the week turned over counts for all time only). It returns the placements on the boards it reached. ErrRejected means the backend will never take the run.
func (c *Client) Submit(ctx context.Context, r Run, now time.Time) ([]Placement, error) {
	meta, err := json.Marshal(runMetadata{Seed: strconv.FormatUint(r.Seed, 16), Ticks: r.Ticks, Tier: r.Tier, Kills: r.Kills, Knockouts: r.Knockouts, Cleared: r.Cleared, Chapter: r.Chapter, Hero: r.Hero, Upgrades: r.Upgrades, Version: r.Version, At: r.At.UTC().Format(time.RFC3339)})
	if err != nil {
		return nil, err
	}
	boards := []string{BoardAllTime}
	if !r.At.Before(WeekStart(now)) {
		boards = append(boards, BoardWeekly)
	}
	var out []Placement
	for _, b := range boards {
		var res struct {
			Entry struct {
				Rank  int   `json:"rank"`
				Score int64 `json:"score"`
			} `json:"entry"`
			Total    int  `json:"total"`
			Improved bool `json:"improved"`
		}
		body := map[string]any{"score": r.Score, "metadata": json.RawMessage(meta)}
		if err := c.boardCall(ctx, http.MethodPost, "/v1/boards/"+b+"/scores", body, &res); err != nil {
			return out, err
		}
		out = append(out, Placement{Board: b, Rank: res.Entry.Rank, Total: res.Total, Best: res.Entry.Score, Improved: res.Improved})
	}
	return out, nil
}

// Entry is one row of a board.
type Entry struct {
	Rank    int
	Account string
	// Name is the player's username, "" for one the backend has none for.
	Name  string
	Score int64
	// Me marks the player's own row.
	Me bool
}

// Board is what the leaderboard view shows of a board's current period: its top, and the rows around the player's rank.
type Board struct {
	Name  string
	Total int
	Top   []Entry
	// Around holds the rows around the player's own, empty when the player has no score this period; Mine is their own row then.
	Around []Entry
	Mine   *Entry
}

type pageJSON struct {
	Total   int `json:"total"`
	Entries []struct {
		Rank    int    `json:"rank"`
		Account string `json:"account"`
		Score   int64  `json:"score"`
	} `json:"entries"`
}

// Board reads the top limit rows of a board's current period and the radius rows on each side of the player's, with every player's name.
func (c *Client) Board(ctx context.Context, board string, limit, radius int) (Board, error) {
	var top, around pageJSON
	q := url.Values{"limit": {strconv.Itoa(limit)}}
	if err := c.boardCall(ctx, http.MethodGet, "/v1/boards/"+board+"/top?"+q.Encode(), nil, &top); err != nil {
		return Board{}, err
	}
	q = url.Values{"radius": {strconv.Itoa(radius)}}
	err := c.boardCall(ctx, http.MethodGet, "/v1/boards/"+board+"/around?"+q.Encode(), nil, &around)
	var status *statusError
	switch {
	case errors.As(err, &status) && status.code == "not_ranked":
		around = pageJSON{}
	case err != nil:
		return Board{}, err
	}
	ids := map[string]bool{}
	for _, p := range []pageJSON{top, around} {
		for _, e := range p.Entries {
			ids[e.Account] = true
		}
	}
	names := map[string]string{}
	if len(ids) > 0 {
		list := make([]string, 0, len(ids))
		for id := range ids {
			list = append(list, id)
		}
		var out struct{ Names map[string]string }
		if err := c.rpc(ctx, "profile.names", map[string]any{"accounts": list}, &out); err != nil {
			return Board{}, err
		}
		names = out.Names
	}
	me := c.accountID()
	rows := func(p pageJSON) []Entry {
		out := make([]Entry, 0, len(p.Entries))
		for _, e := range p.Entries {
			out = append(out, Entry{Rank: e.Rank, Account: e.Account, Name: names[e.Account], Score: e.Score, Me: e.Account == me})
		}
		return out
	}
	b := Board{Name: board, Total: max(top.Total, around.Total), Top: rows(top), Around: rows(around)}
	for i := range b.Around {
		if b.Around[i].Me {
			b.Mine = &b.Around[i]
		}
	}
	return b, nil
}

// accountID returns the signed-in account's ID, "" before its first token.
func (c *Client) accountID() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.account
}

// rpc calls one of the backend's game RPCs with the game servers' token.
func (c *Client) rpc(ctx context.Context, name string, in, out any) error {
	tok, err := c.token(ctx, "")
	if err != nil {
		return err
	}
	_, err = c.do(ctx, http.MethodPost, "/v1/rpc/"+name, tok, in, out)
	return err
}

// boardCall calls the leaderboard service with its token.
func (c *Client) boardCall(ctx context.Context, method, path string, in, out any) error {
	tok, err := c.token(ctx, leaderboardAudience)
	if err != nil {
		return err
	}
	_, err = c.do(ctx, method, "/leaderboard"+path, tok, in, out)
	return err
}

// statusError is a service's JSON error answer, {"error": code}, or an RPC's plain-text one.
type statusError struct {
	status int
	code   string
}

func (e *statusError) Error() string { return fmt.Sprintf("online: %d %s", e.status, e.code) }

func (e *statusError) Unwrap() error {
	switch {
	// A token the service refuses, as after a key rotation, is the backend's trouble, not the session's: the session refreshes into a new token later.
	case e.status == http.StatusUnauthorized || e.status == http.StatusRequestTimeout || e.status == http.StatusTooManyRequests && e.code != "cooldown" || e.status >= 500:
		return ErrOffline
	case e.code == "invalid_username":
		return ErrInvalidName
	case e.code == "taken":
		return ErrNameTaken
	case e.code == "cooldown":
		return ErrRenameCooldown
	}
	return ErrRejected
}

// maxBody bounds an answer the client reads.
const maxBody = 1 << 20

// do sends one JSON request with an optional bearer token and decodes a 2xx answer into out. A transport failure is ErrOffline; an error answer is a *statusError.
func (c *Client) do(ctx context.Context, method, path, token string, in, out any) (int, error) {
	if c.base == "" {
		return 0, fmt.Errorf("%w: no server URL", ErrOffline)
	}
	var body []byte
	if in != nil {
		var err error
		if body, err = json.Marshal(in); err != nil {
			return 0, err
		}
	}
	status, data, err := c.send(ctx, method, c.base+path, token, body)
	if err != nil {
		if ctx.Err() != nil {
			return 0, ctx.Err()
		}
		return 0, fmt.Errorf("%w: %v", ErrOffline, err)
	}
	if status < 200 || status >= 300 {
		e := &statusError{status: status}
		var js struct{ Error string }
		if json.Unmarshal(data, &js) == nil && js.Error != "" {
			e.code = js.Error
		} else {
			e.code = strings.TrimSpace(string(data))
		}
		return status, e
	}
	if out != nil && len(bytes.TrimSpace(data)) > 0 {
		if err := json.Unmarshal(data, out); err != nil {
			return status, fmt.Errorf("%w: %v", ErrOffline, err)
		}
	}
	return status, nil
}
