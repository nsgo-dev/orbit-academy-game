//go:build !js && !wasip1

package server

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/nsgo-dev/nsgo-game/pkg/online/accounts"
)

// Profiles keeps the username each account shows in the rankings. An accounts.PublicDirectory normalizes, checks and claims the names; it lives in memory only, so Profiles writes every claim to a SQLite table and loads the table into a new directory as it opens. The directory has neither a store nor a way to drop a profile, so this is the game's own (see the report on nsgo-dev/nsgo-game: PublicDirectory has no persistence).
//
// The database is opened through database/sql with the "sqlite" driver, the pure-Go modernc.org/sqlite one, which the accounts and leaderboard SQLite stores this package imports register.
type Profiles struct {
	// mu orders the claims, so the directory and the table change together.
	mu  sync.Mutex
	dir *accounts.PublicDirectory
	db  *sql.DB
	now func() time.Time
	log *slog.Logger
}

const profilesSchema = `CREATE TABLE IF NOT EXISTS usernames (
	account TEXT PRIMARY KEY,
	username TEXT NOT NULL UNIQUE,
	updated_ms INTEGER NOT NULL
)`

// OpenProfiles opens (creating when missing) the usernames table in the SQLite database at path, ":memory:" for a private one, and loads it. cooldown is how long an account waits between two changes of its name.
func OpenProfiles(ctx context.Context, path string, cooldown time.Duration, now func() time.Time, log *slog.Logger) (*Profiles, error) {
	if path == "" || strings.ContainsAny(path, "?#") {
		return nil, fmt.Errorf("profiles: invalid database path %q", path)
	}
	dsn := path + "?_pragma=busy_timeout(5000)&_txlock=immediate"
	if path != ":memory:" {
		dsn += "&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)"
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("profiles: %w", err)
	}
	// One connection: an in-memory database exists per connection, and SQLite takes one writer at a time.
	db.SetMaxOpenConns(1)
	if _, err := db.ExecContext(ctx, profilesSchema); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("profiles: %w", err)
	}
	p := &Profiles{dir: accounts.NewPublicDirectory(), db: db, now: now, log: log}
	if err := p.load(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	p.dir.Now = now
	p.dir.UsernameCooldown = cooldown
	return p, nil
}

// load claims every stored name in the directory at the time it was claimed, so a cooldown runs on from the last change across restarts.
func (p *Profiles) load(ctx context.Context) error {
	rows, err := p.db.QueryContext(ctx, `SELECT account, username, updated_ms FROM usernames ORDER BY updated_ms`)
	if err != nil {
		return fmt.Errorf("profiles: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var account, name string
		var ms int64
		if err := rows.Scan(&account, &name, &ms); err != nil {
			return fmt.Errorf("profiles: %w", err)
		}
		at := time.UnixMilli(ms).UTC()
		p.dir.Now = func() time.Time { return at }
		if _, err := p.dir.Set(ctx, account, accounts.ProfileUpdate{Username: name}); err != nil {
			return fmt.Errorf("profiles: stored name %q of %s: %w", name, account, err)
		}
	}
	return rows.Err()
}

// Set gives the account the name, normalized as the directory does (NFKC, lowercase), and returns it: accounts.ErrInvalidUsername for one that is not 3 to 20 letters, digits, '_' or '-', accounts.ErrTaken for one another account holds, accounts.ErrUsernameCooldown within the cooldown of the account's last change.
func (p *Profiles) Set(ctx context.Context, account, name string) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	old, had, err := p.profile(ctx, account)
	if err != nil {
		return "", err
	}
	prof, err := p.dir.Set(ctx, account, accounts.ProfileUpdate{Username: name})
	if err != nil {
		return "", err
	}
	_, err = p.db.ExecContext(ctx, `INSERT INTO usernames (account, username, updated_ms) VALUES (?, ?, ?)
		ON CONFLICT(account) DO UPDATE SET username = excluded.username, updated_ms = excluded.updated_ms`,
		account, prof.Username, prof.Updated.UnixMilli())
	if err == nil {
		return prof.Username, nil
	}
	p.log.Error("profiles: save a name", "account", account, "err", err)
	// Put the old name back, at the time it was claimed, so the directory keeps what the table holds. An account that had none keeps the new claim until a restart: the directory cannot drop a profile.
	if had {
		p.dir.Now = func() time.Time { return old.Updated }
		_, _ = p.dir.Set(ctx, account, accounts.ProfileUpdate{Username: old.Username})
		p.dir.Now = p.now
	}
	return "", fmt.Errorf("profiles: save: %w", err)
}

// profile returns the account's profile in the directory and whether it has one.
func (p *Profiles) profile(ctx context.Context, account string) (accounts.PublicProfile, bool, error) {
	got, err := p.dir.Users(ctx, []string{account}, nil)
	if err != nil || len(got) == 0 {
		return accounts.PublicProfile{}, false, err
	}
	return got[0], true, nil
}

// Names returns the names of those of the accounts that have one.
func (p *Profiles) Names(ctx context.Context, ids []string) (map[string]string, error) {
	got, err := p.dir.Users(ctx, ids, nil)
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(got))
	for _, prof := range got {
		out[prof.AccountID] = prof.Username
	}
	return out, nil
}

// Close closes the database.
func (p *Profiles) Close() error { return p.db.Close() }
