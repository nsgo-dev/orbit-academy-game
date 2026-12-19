# Orbit Academy

A top-down arena survival game in Go on NSGo and its game layer. Read [ARCHITECTURE.md](ARCHITECTURE.md) before coding, and the matching section of [DESIGN.md](DESIGN.md) before changing rules, screens or resources.

## Principles

- Keep authored files as plain text. Project and game data use versioned YAML with unknown fields refused.
- `game.yaml` owns the project name, ID and version. After editing it, run `go tool game project sync` to update `nsgo.yaml`.
- Keep DESIGN.md in step with the code; tests read its Resources section, so list every new file in `resources/` and `assets/` there.
- The game layer's guides are at https://nsgo.games (https://nsgo.games/llms.txt lists every page), and each format's JSON Schema is under https://nsgo.games/schemas/. Read the matching guide before changing a format.

## Verification

- Run checks through the toolchain: `go tool nsgo check`, `go tool nsgo test` and `go tool game check`. Do not substitute `go vet` or `go test`.
- Run `go tool game generate` for generated assets, and `go tool game doctor` before building or releasing.
- Run `go tool game mcp install` once to register the editor's and the running game's MCP servers. The game's tools appear under `go tool nsgo dev -automation`; the web build leaves them out, so drive the native build.

## Documentation

- Update a document only when a fact its reader needs changes, and repair documents you touch instead of only appending.
- Write only what code and comments cannot show: purpose, boundaries and reasons, not names, fields, defaults or step-by-step behavior.
- Keep each document within its budget (README 16 KiB, ARCHITECTURE.md 12 KiB, AGENTS.md 4 KiB); check its size after editing.
- Keep `README.md` and its translations under `docs/readme/` equivalent; everything else, including code comments, is English.
- Record user-visible outcomes as one-sentence bullets (≤120 characters) crediting each pull request's author, such as `(#12 by @alice)`, in a kebab-case fragment under `changelog.d/` headed by its Keep a Changelog type, never directly in `CHANGELOG.md`.
- At release time, rewrite `CHANGELOG.md` from `changelog.d/` as one flat, scannable release section.
- Track planned work and gaps in GitHub Issues, not roadmap files.
- Keep documentation on the code branch and reconcile it during merges.
