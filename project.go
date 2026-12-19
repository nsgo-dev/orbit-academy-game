package main

import (
	_ "embed"

	"github.com/nsgo-dev/nsgo-game/pkg/project"
)

// gameYAML is the game's project file, which holds its settings: its name, id and version, its window, its input map, which binds the keyboard and game controllers to the game's actions, and its export presets. nsgo.yaml repeats some of them; after editing game.yaml, run go run github.com/nsgo-dev/nsgo-game/cmd/game project sync to update it.
//
//go:embed game.yaml
var gameYAML []byte

// Project is 星环学院's parsed project file: its name and window, the input map the keyboard, controllers and keycaps play through, and the sound buses.
var Project = project.MustParse(gameYAML)
