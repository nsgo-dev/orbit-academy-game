//go:build !js && !wasip1

// Package server is Orbit Academy's online backend: guest accounts (package accounts), the usernames players pick for the rankings, and two leaderboards (package leaderboard/selfhost), all-time and weekly, composed in one HTTP handler with package backend and kept in SQLite files under a data directory. Command orbit-server runs it; the game's tests run it in process.
//
// The handler serves:
//
//	/accounts/...          the account service (accounts.Service.Handler)
//	/leaderboard/...       the leaderboard service (selfhost.Service.Handler)
//	POST /v1/rpc/profile.setName  {"name"}        -> {"name"}, the name as the directory keeps it
//	POST /v1/rpc/profile.me       {}              -> {"account", "name"}, name absent without one
//	POST /v1/rpc/profile.names    {"accounts"}    -> {"names": {account: name}}
//
// The RPCs take the game servers' token (a sign-in's or a refresh's for the game audience) as "Authorization: Bearer <token>". profile.setName answers 400 invalid_username, 409 taken and 429 cooldown.
package server

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo-game/pkg/online/accounts"
	"github.com/nsgo-dev/nsgo-game/pkg/online/accounts/authtoken"
	accountsqlite "github.com/nsgo-dev/nsgo-game/pkg/online/accounts/sqlitestore"
	"github.com/nsgo-dev/nsgo-game/pkg/online/backend"
	"github.com/nsgo-dev/nsgo-game/pkg/online/leaderboard/selfhost"
	boardsqlite "github.com/nsgo-dev/nsgo-game/pkg/online/leaderboard/selfhost/sqlitestore"
)

// The boards the game submits to and shows.
const (
	BoardAllTime = "v2-all-time"
	BoardWeekly  = "v2-weekly"
)

// MaxNames is the most accounts one profile.names call looks up.
const MaxNames = 100

// DefaultRenameCooldown is how long a player waits between two changes of their name when Options.RenameCooldown is zero. Their first name is never held back.
const DefaultRenameCooldown = time.Hour

// Options are what New needs.
type Options struct {
	// Accounts and Leaderboard are the services' configurations (deploy/accounts.yaml and deploy/leaderboard.yaml). The account service must list the leaderboard's token audience among its audiences, and both must allow the same web origins.
	Accounts    accounts.Config
	Leaderboard selfhost.Config
	// Key signs the account service's tokens; KeySet holds older public keys it still accepts after a rotation, nil for none.
	Key    ed25519.PrivateKey
	KeySet *authtoken.KeySet
	// DataDir holds accounts.db, leaderboard.db and profiles.db; empty keeps everything in memory, as tests do.
	DataDir string
	// RenameCooldown is how long a player waits between two changes of their name; zero means DefaultRenameCooldown and a negative value none.
	RenameCooldown time.Duration
	// Limits caps the requests each client address makes; the zero value uses DefaultLimits, and Limits{Off: true} turns the caps off.
	Limits Limits
	// Logger receives the services' events; nil discards them.
	Logger *slog.Logger
	// Now is the clock; nil uses time.Now.
	Now func() time.Time
}

// Server is the composed backend. Close it to close its databases.
type Server struct {
	Accounts    *accounts.Service
	Leaderboard *selfhost.Service
	Profiles    *Profiles

	handler http.Handler
	closers []io.Closer
	ready   []func(context.Context) error
}

// New opens the stores and composes the services.
func New(ctx context.Context, opts Options) (_ *Server, err error) {
	if err := checkConfigs(opts.Accounts, opts.Leaderboard); err != nil {
		return nil, err
	}
	log := opts.Logger
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	s := &Server{}
	defer func() {
		if err != nil {
			_ = s.Close()
		}
	}()
	path := func(name string) string {
		if opts.DataDir == "" {
			return ":memory:"
		}
		return filepath.Join(opts.DataDir, name)
	}

	accStore, err := accountsqlite.Open(ctx, path("accounts.db"))
	if err != nil {
		return nil, fmt.Errorf("accounts store: %w", err)
	}
	s.closers = append(s.closers, accStore)
	s.ready = append(s.ready, accStore.DB().PingContext)
	s.Accounts, err = accounts.New(opts.Accounts, accounts.Options{Store: accStore, Key: opts.Key, KeySet: opts.KeySet, Logger: log, Now: now})
	if err != nil {
		return nil, err
	}

	boardStore, err := boardsqlite.Open(ctx, path("leaderboard.db"))
	if err != nil {
		return nil, fmt.Errorf("leaderboard store: %w", err)
	}
	s.closers = append(s.closers, boardStore)
	s.ready = append(s.ready, boardStore.DB().PingContext)
	boardTokens, err := authtoken.NewVerifierFor(s.Accounts.KeySet(), opts.Leaderboard.TokenAudience())
	if err != nil {
		return nil, err
	}
	boardTokens.Now = now
	s.Leaderboard, err = selfhost.New(ctx, opts.Leaderboard, selfhost.Options{Store: boardStore, Tokens: boardTokens, Logger: log, Now: now})
	if err != nil {
		return nil, err
	}

	cooldown := opts.RenameCooldown
	switch {
	case cooldown == 0:
		cooldown = DefaultRenameCooldown
	case cooldown < 0:
		cooldown = 0
	}
	s.Profiles, err = OpenProfiles(ctx, path("profiles.db"), cooldown, now, log)
	if err != nil {
		return nil, err
	}
	s.closers = append(s.closers, s.Profiles)
	s.ready = append(s.ready, s.Profiles.db.PingContext)

	b := backend.New(s.caller)
	if err := b.Mount("/accounts", s.Accounts.Handler()); err != nil {
		return nil, err
	}
	if err := b.Mount("/leaderboard", s.Leaderboard.Handler()); err != nil {
		return nil, err
	}
	for name, fn := range map[string]backend.RPCFunc{
		"profile.setName": s.setName,
		"profile.me":      s.me,
		"profile.names":   s.names,
	} {
		if err := b.RPC(name, fn); err != nil {
			return nil, err
		}
	}
	limits := opts.Limits
	if limits == (Limits{}) {
		limits = DefaultLimits
	}
	s.handler = newLimiter(limits, now).wrap(rpcCORS(opts.Accounts.AllowedOrigins, b))
	return s, nil
}

// checkConfigs refuses configurations the composition cannot serve: a leaderboard whose token audience the account service does not issue, the two boards the game uses missing or bounded oddly, or different web origins on the two services, since the backend's own RPCs follow the account service's.
func checkConfigs(acc accounts.Config, lb selfhost.Config) error {
	if err := acc.Validate(); err != nil {
		return err
	}
	if err := lb.Validate(); err != nil {
		return err
	}
	if aud := lb.TokenAudience(); !slices.Contains(acc.Audiences, aud) {
		return fmt.Errorf("server: the account service does not issue tokens for the leaderboard's audience %q: add it to audiences in the accounts configuration", aud)
	}
	for _, name := range []string{BoardAllTime, BoardWeekly} {
		b, ok := lb.Board(name)
		if !ok {
			return fmt.Errorf("server: the leaderboard configuration has no board %q, which the game submits to", name)
		}
		if b.Order != selfhost.Descending || b.Min == nil || b.Max == nil {
			return fmt.Errorf("server: board %q must rank descending with both min and max set", name)
		}
	}
	a, l := slices.Sorted(slices.Values(acc.AllowedOrigins)), slices.Sorted(slices.Values(lb.AllowedOrigins))
	if !slices.Equal(a, l) {
		return fmt.Errorf("server: the accounts and leaderboard configurations allow different web origins (%v and %v)", a, l)
	}
	return nil
}

// Handler serves the composed backend.
func (s *Server) Handler() http.Handler { return s.handler }

// Ready reports nil while every database answers a ping.
func (s *Server) Ready(ctx context.Context) error {
	for _, ping := range s.ready {
		if err := ping(ctx); err != nil {
			return err
		}
	}
	return nil
}

// Close closes the databases.
func (s *Server) Close() error {
	var errs []error
	for i := len(s.closers) - 1; i >= 0; i-- {
		errs = append(errs, s.closers[i].Close())
	}
	s.closers = nil
	return errors.Join(errs...)
}

// caller authenticates an RPC with the game servers' token the account service issued.
func (s *Server) caller(r *http.Request) (backend.Caller, error) {
	scheme, tok, ok := strings.Cut(r.Header.Get("Authorization"), " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return backend.Caller{}, errors.New("no bearer token")
	}
	claims, err := s.Accounts.Authenticate(strings.TrimSpace(tok))
	if err != nil {
		return backend.Caller{}, err
	}
	return backend.Caller{AccountID: claims.Subject}, nil
}

type setNameRequest struct {
	Name string `json:"name"`
}

type nameResponse struct {
	Account string `json:"account,omitempty"`
	Name    string `json:"name,omitempty"`
}

type namesRequest struct {
	Accounts []string `json:"accounts"`
}

type namesResponse struct {
	Names map[string]string `json:"names"`
}

// errBadRequest is the answer to a body the RPC cannot read.
var errBadRequest = backend.StatusError{Code: http.StatusBadRequest, Err: errors.New("bad_request")}

func decode(raw json.RawMessage, v any) error {
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return errBadRequest
	}
	return nil
}

func (s *Server) setName(ctx context.Context, c backend.Caller, raw json.RawMessage) (any, error) {
	var req setNameRequest
	if err := decode(raw, &req); err != nil {
		return nil, err
	}
	name, err := s.Profiles.Set(ctx, c.AccountID, req.Name)
	switch {
	case errors.Is(err, accounts.ErrInvalidUsername):
		return nil, backend.StatusError{Code: http.StatusBadRequest, Err: errors.New("invalid_username")}
	case errors.Is(err, accounts.ErrTaken):
		return nil, backend.StatusError{Code: http.StatusConflict, Err: errors.New("taken")}
	case errors.Is(err, accounts.ErrUsernameCooldown):
		return nil, backend.StatusError{Code: http.StatusTooManyRequests, Err: errors.New("cooldown")}
	case err != nil:
		return nil, err
	}
	return nameResponse{Name: name}, nil
}

func (s *Server) me(ctx context.Context, c backend.Caller, raw json.RawMessage) (any, error) {
	var req struct{}
	if err := decode(raw, &req); err != nil {
		return nil, err
	}
	names, err := s.Profiles.Names(ctx, []string{c.AccountID})
	if err != nil {
		return nil, err
	}
	return nameResponse{Account: c.AccountID, Name: names[c.AccountID]}, nil
}

func (s *Server) names(ctx context.Context, _ backend.Caller, raw json.RawMessage) (any, error) {
	var req namesRequest
	if err := decode(raw, &req); err != nil {
		return nil, err
	}
	if len(req.Accounts) > MaxNames {
		return nil, errBadRequest
	}
	names, err := s.Profiles.Names(ctx, req.Accounts)
	if err != nil {
		return nil, err
	}
	return namesResponse{Names: names}, nil
}
