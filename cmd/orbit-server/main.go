//go:build !js && !wasip1

// Command orbit-server runs Orbit Academy's online backend (package internal/server): guest accounts, usernames and the all-time and weekly leaderboards, in SQLite files under a data directory.
//
//	orbit-server genkey -accounts deploy/accounts.yaml -key /var/lib/orbit-server/key.pem -keyset /var/lib/orbit-server/keys.yaml
//	orbit-server serve  -accounts deploy/accounts.yaml -leaderboard deploy/leaderboard.yaml -key /var/lib/orbit-server/key.pem -keyset /var/lib/orbit-server/keys.yaml -data /var/lib/orbit-server -addr 127.0.0.1:8080 -metrics 127.0.0.1:9101
//
// genkey writes a new token signing key, readable by its owner only, and adds its public half to the key set file, keeping the keys already there; the key never leaves the machine that runs the server. serve runs the backend until SIGINT or SIGTERM, accepting the tokens of every key in -keyset too, so tokens signed before a rotation keep working. Rotating a key is genkey with a new -key file and a restart on it; remove the old key from the key set once its tokens have expired (the accounts configuration's tokenTTL).
//
// With -metrics, serve answers GET /healthz, GET /readyz (200 while every database answers a ping) and GET /metrics (requests by route and status, entries per board) on that address, a listener of its own. When the accounts or the leaderboard configuration has an admin: block (package admin), serve runs that service's admin listener on the block's address, for operators: the leaderboard's lets a moderator hide a cheating account's scores.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/nsgo-dev/nsgo-game/pkg/online/accounts"
	"github.com/nsgo-dev/nsgo-game/pkg/online/accounts/authtoken"
	"github.com/nsgo-dev/nsgo-game/pkg/online/admin"
	"github.com/nsgo-dev/nsgo-game/pkg/online/admin/console"
	"github.com/nsgo-dev/nsgo-game/pkg/online/leaderboard/selfhost"
	"github.com/nsgo-dev/nsgo-game/pkg/online/servicehealth"
	"github.com/nsgo-dev/orbit-academy-game/internal/server"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "orbit-server:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, stderr io.Writer) error {
	if len(args) == 0 {
		return errors.New("usage: orbit-server genkey|serve [flags]")
	}
	switch args[0] {
	case "genkey":
		return runGenkey(args[1:], stderr)
	case "serve":
		return runServe(ctx, args[1:], stderr)
	}
	return fmt.Errorf("unknown command %q: want genkey or serve", args[0])
}

func newFlags(name string, stderr io.Writer) *flag.FlagSet {
	fl := flag.NewFlagSet("orbit-server "+name, flag.ContinueOnError)
	fl.SetOutput(stderr)
	return fl
}

func runGenkey(args []string, stderr io.Writer) error {
	fl := newFlags("genkey", stderr)
	accountsPath := fl.String("accounts", "deploy/accounts.yaml", "the account service's configuration")
	keyPath := fl.String("key", "key.pem", "private key file to write; it must not exist")
	keySetPath := fl.String("keyset", "keys.yaml", "key set file to write or add the public key to")
	if err := fl.Parse(args); err != nil {
		return err
	}
	cfg, err := readAccounts(*accountsPath)
	if err != nil {
		return err
	}
	key, err := authtoken.GenerateKey(nil)
	if err != nil {
		return err
	}
	signer, err := authtoken.NewSigner(key, cfg.Issuer, cfg.Audience, time.Duration(cfg.TokenTTL))
	if err != nil {
		return err
	}
	ks := signer.KeySet()
	if old, err := os.ReadFile(*keySetPath); err == nil {
		existing, err := authtoken.ParseKeySet(old)
		if err != nil {
			return fmt.Errorf("%s: %w", *keySetPath, err)
		}
		if ks, err = existing.Merge(ks); err != nil {
			return fmt.Errorf("%s: %w", *keySetPath, err)
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	pemData, err := authtoken.MarshalPrivateKey(key)
	if err != nil {
		return err
	}
	ksData, err := ks.Marshal()
	if err != nil {
		return err
	}
	if err := writeNew(*keyPath, pemData, 0o600); err != nil {
		return err
	}
	if err := writeAtomic(*keySetPath, ksData, 0o644); err != nil {
		// Without its public half published the key is useless; remove it so genkey can run again with the same -key.
		_ = os.Remove(*keyPath)
		return err
	}
	fmt.Fprintf(stderr, "orbit-server: wrote %s and added key %s to %s\n", *keyPath, signer.KeySet().Keys[0].ID, *keySetPath)
	return nil
}

func runServe(ctx context.Context, args []string, stderr io.Writer) error {
	fl := newFlags("serve", stderr)
	accountsPath := fl.String("accounts", "deploy/accounts.yaml", "the account service's configuration")
	boardsPath := fl.String("leaderboard", "deploy/leaderboard.yaml", "the leaderboard service's configuration")
	keyPath := fl.String("key", "key.pem", "private signing key file, from genkey")
	keySetPath := fl.String("keyset", "", "key set file whose keys the services also accept, such as the one genkey keeps")
	dataDir := fl.String("data", "", "directory of the SQLite databases (accounts.db, leaderboard.db, profiles.db)")
	addr := fl.String("addr", "127.0.0.1:8080", "address the player-facing listener listens on")
	metricsAddr := fl.String("metrics", "", "address of the /healthz, /readyz and /metrics listener; empty serves none")
	cooldown := fl.Duration("rename-cooldown", server.DefaultRenameCooldown, "how long a player waits between two changes of their name")
	noLimits := fl.Bool("no-rate-limit", false, "serve without the per-address request caps, for a load test")
	if err := fl.Parse(args); err != nil {
		return err
	}
	if *dataDir == "" {
		return errors.New("serve needs -data, the directory the databases live in")
	}
	if err := os.MkdirAll(*dataDir, 0o700); err != nil {
		return err
	}
	accCfg, err := readAccounts(*accountsPath)
	if err != nil {
		return err
	}
	boardCfg, err := readBoards(*boardsPath)
	if err != nil {
		return err
	}
	pemData, err := os.ReadFile(*keyPath)
	if err != nil {
		return fmt.Errorf("%w (run orbit-server genkey first)", err)
	}
	key, err := authtoken.ParsePrivateKey(pemData)
	if err != nil {
		return fmt.Errorf("%s: %w", *keyPath, err)
	}
	var keySet *authtoken.KeySet
	if *keySetPath != "" {
		data, err := os.ReadFile(*keySetPath)
		if err != nil {
			return err
		}
		if keySet, err = authtoken.ParseKeySet(data); err != nil {
			return fmt.Errorf("%s: %w", *keySetPath, err)
		}
	}
	if *cooldown <= 0 {
		*cooldown = -1
	}
	limits := server.Limits{}
	if *noLimits {
		limits.Off = true
	}

	log := slog.New(slog.NewJSONHandler(stderr, nil))
	srv, err := server.New(ctx, server.Options{Accounts: accCfg, Leaderboard: boardCfg, Key: key, KeySet: keySet, DataDir: *dataDir, RenameCooldown: *cooldown, Limits: limits, Logger: log})
	if err != nil {
		return err
	}
	defer func() { _ = srv.Close() }()

	requests := new(servicehealth.Requests)
	health := newHealth(srv, requests, log)
	errorLog := slog.NewLogLogger(log.Handler(), slog.LevelWarn)
	var listeners []*admin.Listener
	defer func() {
		for _, l := range listeners {
			_ = l.Shutdown(context.Background())
		}
	}()
	adminTokens, err := authtoken.NewVerifierFor(srv.Accounts.KeySet(), authtoken.AdminAudience)
	if err != nil {
		return err
	}
	for _, a := range []struct {
		cfg     *admin.Config
		path    string
		service string
		routes  []admin.Route
	}{
		{accCfg.Admin, *accountsPath, "accounts", srv.Accounts.AdminRoutes()},
		{boardCfg.Admin, *boardsPath, "leaderboard", srv.Leaderboard.AdminRoutes()},
	} {
		if a.cfg == nil {
			continue
		}
		if a.cfg.Addr == *addr {
			return fmt.Errorf("%s: admin.addr %s is the player-facing -addr; give the admin listener an address of its own", a.path, *addr)
		}
		l, err := admin.Listen(ctx, *a.cfg, filepath.Dir(a.path), admin.ListenOptions{Service: a.service, Tokens: adminTokens, Routes: a.routes, Logger: log, Health: health, Console: console.Serve})
		if err != nil {
			return fmt.Errorf("%s: admin: %w", a.path, err)
		}
		listeners = append(listeners, l)
		log.Info("orbit-server: serving the admin listener", "service", a.service, "addr", a.cfg.Addr)
	}

	httpSrv := &http.Server{
		Handler:           requests.Wrap(srv.Handler()),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    16 << 10,
		ErrorLog:          errorLog,
	}
	ln, err := new(net.ListenConfig).Listen(ctx, "tcp", *addr)
	if err != nil {
		return err
	}
	errc := make(chan error, 2)
	var metrics *servicehealth.Server
	if *metricsAddr != "" {
		if metrics, err = servicehealth.Listen(ctx, *metricsAddr, health, errorLog); err != nil {
			_ = ln.Close()
			return fmt.Errorf("metrics: %w", err)
		}
		go func() { errc <- metrics.Serve() }()
		if !servicehealth.Loopback(*metricsAddr) {
			log.Warn("orbit-server: the metrics listener is reachable beyond localhost; keep it off the public proxy", "addr", *metricsAddr)
		}
	}
	go func() { errc <- httpSrv.Serve(ln) }()
	log.Info("orbit-server: serving", "addr", ln.Addr().String(), "key", srv.Accounts.KeySet().Keys[0].ID)

	var serveErr error
	adminErr := make(chan error, 1)
	for _, l := range listeners {
		go func() {
			if err, ok := <-l.Err(); ok && err != nil {
				adminErr <- err
			}
		}()
	}
	select {
	case serveErr = <-errc:
	case serveErr = <-adminErr:
	case <-ctx.Done():
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if metrics != nil {
		_ = metrics.Shutdown(shutdown)
	}
	err = httpSrv.Shutdown(shutdown)
	if serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
		return serveErr
	}
	return err
}

// newHealth returns the deployment endpoints: /readyz pings every database, and /metrics exports the player listener's requests and the entries of each board's current period.
func newHealth(srv *server.Server, requests *servicehealth.Requests, log *slog.Logger) *servicehealth.Health {
	h := servicehealth.New(srv.Ready)
	h.AddCollector(requests.Collect)
	h.AddCollector(func(ctx context.Context, w io.Writer) {
		fmt.Fprintf(w, "# HELP orbit_leaderboard_entries Accounts with a score in the board's current period.\n")
		fmt.Fprintf(w, "# TYPE orbit_leaderboard_entries gauge\n")
		for _, info := range srv.Leaderboard.Boards(ctx) {
			page, err := srv.Leaderboard.Top(ctx, info.Board.Name, "", 0, 1)
			if err != nil {
				log.Warn("orbit-server: metrics", "board", info.Board.Name, "err", err)
				continue
			}
			fmt.Fprintf(w, "orbit_leaderboard_entries{%s} %d\n", servicehealth.Label("board", info.Board.Name), page.Total)
		}
	})
	return h
}

func readAccounts(path string) (accounts.Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return accounts.Config{}, err
	}
	cfg, err := accounts.ParseConfig(data)
	if err != nil {
		return accounts.Config{}, fmt.Errorf("%s: %w", path, err)
	}
	return cfg, nil
}

func readBoards(path string) (selfhost.Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return selfhost.Config{}, err
	}
	cfg, err := selfhost.ParseConfig(data)
	if err != nil {
		return selfhost.Config{}, fmt.Errorf("%s: %w", path, err)
	}
	return cfg, nil
}

// writeAtomic replaces path with data through a temporary file in the same directory and a rename, so a reader sees the old file or the new one, never a partial one.
func writeAtomic(path string, data []byte, perm fs.FileMode) error {
	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Chmod(perm); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// writeNew writes a file that must not exist yet, so a key is never overwritten.
func writeNew(path string, data []byte, perm fs.FileMode) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}
