package main

import (
	"embed"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/orbit-academy-game/internal/view"
)

// files holds the data the view reads as it starts: the HUD and menu screens and their strings, which game check also lays out at its reference sizes; the on-screen joystick, which floats to where the left thumb lands in the left part of the screen; the Aseprite JSON of every animated atlas, whose images stay in resources/ and load as "asset:" URIs, so the binary does not carry them twice; and a 64x36 blurred thumbnail of the title art, which the title shows from its first frame until the art has loaded. They stay at the project root, where the game tools look for them, and go:embed cannot reach them from internal/view, so the root embeds them and hands them over. The ground textures are not embedded either: the world's asset set reads them from resources/ (internal/view/loading.go).
//
//go:embed ui/*.screen.yaml ui/strings.*.yaml ui/controls.touch.yaml resources/ui/title_small.jpg resources/sprites/chars/*.json resources/sprites/monsters/*.json
var files embed.FS

// Root is the game's root NSGo component: the view, given the project file, the data above and the leaderboard's server.
func Root(cx *core.Scope) core.Node { return view.Root(cx, Project, files, ServerURL()) }
