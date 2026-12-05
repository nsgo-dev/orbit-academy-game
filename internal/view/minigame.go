//go:build nsgominigame

package view

// miniGame reports whether the game is built as a WeChat or Douyin mini game. NSGo's core.Env has nothing that tells one apart at run time (Env.Simulated is true for mini programs and for a web build simulating another OS too), so this reads the nsgominigame build tag that nsgo build sets for its minigame_* targets. Swap it for the public API nsgo-dev/nsgo#2672 adds once it lands.
const miniGame = true
