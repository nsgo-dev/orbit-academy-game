<h1 align="center">星环学院 Orbit Academy</h1>

<p align="center">
  <strong>English</strong> |
  <a href="docs/readme/README.zh-CN.md">简体中文</a> |
  <a href="docs/readme/README.zh-TW.md">繁體中文</a> |
  <a href="docs/readme/README.ja.md">日本語</a>
</p>

<p align="center">
  <a href="https://github.com/nsgo-dev/orbit-academy-game/actions/workflows/ci.yml"><img alt="CI" src="https://github.com/nsgo-dev/orbit-academy-game/actions/workflows/ci.yml/badge.svg"></a>
  <a href="https://github.com/nsgo-dev/orbit-academy-game/actions/workflows/pages.yml"><img alt="Pages" src="https://github.com/nsgo-dev/orbit-academy-game/actions/workflows/pages.yml/badge.svg"></a>
  <a href="LICENSE"><img alt="Code: MIT" src="https://img.shields.io/badge/code-MIT-blue"></a>
  <a href="LICENSE-ASSETS.md"><img alt="Assets: CC BY 4.0" src="https://img.shields.io/badge/assets-CC%20BY%204.0-lightgrey"></a>
</p>

<p align="center">
  <a href="https://nsgo.dev"><img alt="Website" src="https://img.shields.io/badge/Website-nsgo.dev-0969da"></a>
  <a href="https://nsgo.dev/sponsors/"><img alt="Sponsors" src="https://img.shields.io/badge/Sponsors-nsgo.dev-ea4aaa?logo=githubsponsors&logoColor=white"></a>
</p>

<p align="center">
  A top-down arena survival game in an anime magic academy. Your weapons orbit you on their own while you walk and dash through endless swarms; survive ten minutes, then face the final boss.
</p>

<p align="center">
  <img src="docs/screenshots/title-desktop.jpg" alt="Title screen">
</p>

<p align="center">
  <img src="docs/screenshots/fight-desktop.jpg" alt="A fight in the academy courtyard" width="49%">
  <img src="docs/screenshots/final-desktop.jpg" alt="The eclipse colossus arrives" width="49%">
</p>

## Features

- **Orbiting weapons.** Five weapon kinds circle you and hit whatever they touch; each has eight levels and evolves with its catalyst.
- **Pickups and chests.** Rune shards level your weapons, and chests offer a choice of a new weapon, a level, a boost or a passive item.
- **Three chapters.** The academy courtyard, the enchanted forest and the crystal ruins each have their own map, monsters and final boss.
- **Objectives.** An arrow leads you outward to light star altars, open sealed vaults and defeat elites, building up for the final boss.
- **Rival students.** About eight AI students roam the same map by the same rules; weapons clash, and a dash breaks a guard.
- **Progress between runs.** Every run earns starlight for permanent upgrades and for unlocking four more playable students.
- **Online leaderboards.** A weekly and an all-time board rank your runs; the game plays on offline and sends runs later.

### Weapons

| | Weapon | How it fights |
| --- | --- | --- |
| <img src="resources/sprites/weapons/star.png" width="36" alt=""> | 星刃 star blades | Small blades on a close, fast orbit; the starter |
| <img src="resources/sprites/weapons/bubble.png" width="36" alt=""> | 奥术法球 arcane orbs | Big orbs on a wide, slow orbit; low damage, strong knockback |
| <img src="resources/sprites/weapons/yoyo.png" width="36" alt=""> | 回旋轮 chakrams | An orbit that pulses in and out, sweeping a ring band |
| <img src="resources/sprites/weapons/lolly.png" width="36" alt=""> | 魔导书 grimoires | Heavy books on a mid orbit; slow, high damage |
| <img src="resources/sprites/weapons/zap.png" width="36" alt=""> | 雷晶 storm crystals | Crystals that zap the nearest enemy and chain to more |

## Play

Play in the browser at <https://orbit-academy.nsgo.games>, built from `main` on every push. Desktop and mobile builds come from the same code; there are no released packages yet.

The game speaks 16 languages. It follows the system or browser language on first launch, and Settings → Language changes it.

## Controls

| | Keyboard | Game controller | Touch | Mouse |
| --- | --- | --- | --- | --- |
| Walk | WASD or arrow keys | Left stick or D-pad | Floating joystick in the left part of the screen | Hold the left button |
| Dash | Space or Shift | South | Dash button, bottom right | Right button |
| Pause | Esc or P | Start | Pause button, top right | Pause button, top right |
| Choose a reward | 1–3, or arrows and Enter | D-pad, South | Tap a card | Click a card |
| Menus | Arrows, Enter or Space, Backspace | D-pad, South, East | Tap | Click |

## Development

You need Go 1.27 (see `go.mod`). NSGo and the game tools are Go tools of this module, so `go tool nsgo` works right after cloning. Platform SDKs are only needed for their targets, such as Xcode for macOS and iOS or the Android SDK for Android.

```sh
go tool nsgo dev                      # run with hot reload on this desktop
go tool nsgo dev -target web          # or in the browser, or another target
go tool nsgo build -target web        # a web build in dist/
go tool nsgo check                    # vet
go tool nsgo test ./...               # the rules, the bots and the view, headless
go tool game check                    # screens, atlases and file references
```

Read [ARCHITECTURE.md](ARCHITECTURE.md) for the code layout and [DESIGN.md](DESIGN.md) for the design contract, which tests hold the code to. [AGENTS.md](AGENTS.md) has the working rules, and [docs/deploy-server.md](docs/deploy-server.md) deploys the leaderboard server. Plans and bugs are tracked in [GitHub Issues](https://github.com/nsgo-dev/orbit-academy-game/issues).

## License

The code is MIT ([LICENSE](LICENSE)). The art, animation, music and sound effects in `resources/` and `assets/` are CC BY 4.0 ([LICENSE-ASSETS.md](LICENSE-ASSETS.md)); they were generated with AI models and post-processed, and `resources/CREDITS.md` records how each was made.
