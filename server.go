package main

import (
	"os"
	"strings"

	"github.com/nsgo-dev/orbit-academy-game/internal/online"
)

// serverURL is the online leaderboard's server (cmd/orbit-server). A build points the game at another one with -ldflags "-X main.serverURL=https://api.example.com", or plays without one with -ldflags "-X main.serverURL=".
var serverURL = online.DefaultURL

// ServerURL returns the leaderboard server the game talks to: serverURL, or where the environment can set it (a desktop, a phone under nsgo dev), ORBIT_ACADEMY_SERVER, which "off" empties, as for a local server during development.
func ServerURL() string {
	if v, ok := os.LookupEnv("ORBIT_ACADEMY_SERVER"); ok {
		v = strings.TrimSpace(v)
		if v == "off" {
			return ""
		}
		return v
	}
	return serverURL
}
