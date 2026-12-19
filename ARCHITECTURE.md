# Orbit Academy architecture

Orbit Academy is a single-player arena survival game written in Go with [NSGo](https://github.com/nsgo-dev/nsgo) and its game layer [`nsgo-dev/nsgo-game`](https://github.com/nsgo-dev/nsgo-game). It has three layers: deterministic rules (`sim/`), AI players that read only what a player could see (`bot/`), and a view that owns input, drawing, sound and saves (`internal/view/`). A small online backend keeps the leaderboards. [DESIGN.md](DESIGN.md) is the design contract for rules, numbers, screens and resources.

## Code map

| Path | Responsibility |
| --- | --- |
| `sim/` | The game rules: one fixed 1/60 s tick from one input per player, chunks, landmarks, scores and meta progression |
| `sim/data.yaml`, `sim/chapters/` | Every tunable and each chapter's tiers, timeline and objectives, as versioned YAML |
| `bot/` | The AI students, deciding an input from a `sim.View` |
| `internal/view/` | The game loop, camera, drawing, effects, HUD and menus, sound, hints and saves |
| `internal/online/` | The client of the online backend: guest account, name, run submissions and board pages |
| `internal/server/`, `cmd/orbit-server/` | The online backend and its server binary |
| `deploy/` | The backend's configuration, systemd unit and Caddyfile |
| `main.go`, `project.go`, `files.go`, `server.go` | The entry point, the parsed `game.yaml`, the embedded data and the server URL |
| `ui/` | Screen layouts, string tables (one per language, English the source) and the touch controls |
| `resources/`, `assets/` | Art and audio, listed in DESIGN.md and credited in `resources/CREDITS.md` |
| `benchmarks/web-budget.json` | The WebAssembly size budget |

## Boundaries

- `sim/` imports only the game layer's headless packages and YAML, never NSGo UI, input, sound or the view. The same seed and inputs give the same world bit for bit, so the rules can later run on a server with only the input source changed.
- Bots decide from what their player could see, never from hidden state, and draw randomness from their own seeded stream.
- Balance numbers live in `sim/data.yaml` and the chapter files, not in code. Both are versioned, refuse unknown fields and round-trip canonically.
- `internal/view/` is one package because the loop, drawing and HUD share one game state; its only export is `Root`. It embeds nothing and reads its data from the `fs.FS` it is given.
- `ui/`, `resources/`, `assets/`, `game.yaml` and `nsgo.yaml` stay at the root, where the game and NSGo tools expect them. `go:embed` cannot reach a parent directory, so the root package embeds the data the view reads at start; images load from `resources/` at run time.
- `internal/online/` holds no NSGo state, so the view runs its calls off the engine goroutine.
- The web build leaves out the game layer's MCP tools to keep its WebAssembly small; drive the native build through MCP.
- Mini game builds (`minigame_wechat`) set the `nsgominigame` build tag, which the view reads to tell them apart.

## Core flows

**A run.** The view gathers keyboard, controller, mouse and touch input into one `sim.Input` for the human and asks each bot for its own. Before every step it tells the world the human's visible rectangle, steps the world, then turns the world's events into effects, sounds and haptics.

**Loading.** The title waits for a shared set of images before it offers a start. The chosen chapter's images load behind the title, and each set's images are released together.

**Online.** On first launch the game creates a guest account under a chosen name and keeps the session in the device's secure store. Finished runs go to a weekly and an all-time board; runs that could not be sent wait in the save for the next launch. `main.serverURL` (set with `-ldflags -X`) or `ORBIT_ACADEMY_SERVER` chooses the server. [docs/deploy-server.md](docs/deploy-server.md) deploys it.

## Data and state

- The profile (settings, best runs, progression) and the online slot are versioned slots of the game layer's `save` package.
- A slot written by a newer version is never overwritten, and an unreadable profile is set aside before starting afresh.
- The backend keeps accounts, boards and usernames in SQLite files in its data directory.

## Verification

- The tests run headless through `go tool nsgo test`. `sim/balance_test.go` and `bot/bot_test.go` play whole runs over many seeds and hold the game's feel to bands; DESIGN.md's Tests section lists what they cover.
- Runs take different paths on amd64 and arm64, so CI runs the tests on Linux and macOS.
- `TestRenderScreens` in `internal/view/` renders every screen on a phone, a tablet and a desktop into `.game/shots/` for review; set `SHOTS_TEXT=1` to also render text through the platform. The README screenshots come from it.
- `.github/workflows/ci.yml` checks and tests on Linux and macOS and compile-checks every other target.
- CI holds the web build to its budget and the WeChat mini game to WeChat's package limits.
- `.github/workflows/pages.yml` publishes the web build from `main` to GitHub Pages at orbit-academy.nsgo.games.
- Feel, art and sound still need a person to play the game.
