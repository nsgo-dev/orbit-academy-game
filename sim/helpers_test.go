package sim

import (
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo-game/pkg/loot"
)

// quietData returns the default data with no monster spawns, no landmarks and no chunk pickups, so a test controls every entity.
func quietData(t testing.TB) *Data {
	t.Helper()
	d := DefaultData()
	d.Spawning.CapStart, d.Spawning.CapMax = 0, 0
	d.Spawning.Local.Cap = 0
	for i := range d.Chapters {
		d.Chapters[i].Timeline = nil
	}
	d.Hazards.Sigils.Curve = nil
	d.Hazards.Linger.StartSeconds = 1e9
	// No landmark stands near enough to matter: an altar's wave or a vault's guard would add monsters the test does not control.
	d.Landmarks.ClearRadius = 1e9
	for i := range d.Loot.Tables {
		if strings.HasPrefix(d.Loot.Tables[i].Name, "chunk") {
			d.Loot.Tables[i].Rolls = loot.Exactly(0)
		}
	}
	if err := d.Validate(); err != nil {
		t.Fatal(err)
	}
	return d
}

func newWorld(t testing.TB, d *Data, seed uint64, autoBots bool) *World {
	t.Helper()
	w, err := New(Config{Seed: seed, Data: d, AutoBots: autoBots})
	if err != nil {
		t.Fatal(err)
	}
	return w
}

// addAt adds a non-bot player at pos with the given weapons and no spawn protection.
func addAt(t testing.TB, w *World, pos Vec, bot bool, weapons ...WeaponState) *player {
	t.Helper()
	id := w.AddPlayer(PlayerSpec{Name: "p", Skin: "hero", Bot: bot, Pos: pos, Weapons: weapons})
	if id == 0 {
		t.Fatal("world full")
	}
	p := w.playerByID(id)
	p.InvulnTicks = 0
	return p
}

func steps(w *World, n int, inputs ...PlayerInput) {
	for i := 0; i < n; i++ {
		w.Step(inputs)
	}
}

// countEvents counts the matching events of the last Step and those emitted since by internal calls the test made between steps.
func countEvents(w *World, kind EventKind, match func(Event) bool) int {
	n := 0
	for _, e := range append(w.Events()[:len(w.Events()):len(w.Events())], w.pending...) {
		if e.Kind == kind && (match == nil || match(e)) {
			n++
		}
	}
	return n
}

// spawnAt adds a monster of the given id at pos and returns its index.
func spawnAt(t testing.TB, w *World, id string, pos Vec) *monster {
	t.Helper()
	k, ok := w.data.MonsterKindByID(id)
	if !ok {
		t.Fatalf("no monster %s", id)
	}
	if !w.spawnMonster(k, pos, rankNormal, 0) {
		t.Fatal("monsters full")
	}
	w.rebuildMonsterHash()
	return &w.monsters[len(w.monsters)-1]
}

func monsterByID(w *World, id MonsterID) *monster {
	for i := range w.monsters {
		if w.monsters[i].ID == id {
			return &w.monsters[i]
		}
	}
	return nil
}

// circleInput walks a slow circle of the given period in ticks.
func circleInput(id PlayerID, tick int64, period float64) PlayerInput {
	s, c := sincos(float64(tick) * twoPi / period)
	return PlayerInput{Player: id, Input: Input{MoveX: -s, MoveY: c}}
}

const eps = 1e-9

func near(a, b, tol float64) bool { return a-b <= tol && b-a <= tol }
