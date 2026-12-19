package sim

import (
	"math"
	"testing"

	"github.com/nsgo-dev/nsgo-game/pkg/spawn"
)

// noBossData is the default data with a human that cannot die and no boss, so every monster spawn comes from a director.
func noBossData(t *testing.T) *Data {
	t.Helper()
	d := DefaultData()
	d.Player.MaxHP = 1e9
	for i := range d.Chapters {
		d.Chapters[i].Timeline = nil
	}
	if err := d.Validate(); err != nil {
		t.Fatal(err)
	}
	return d
}

func TestTierEntrySpawnsGradually(t *testing.T) {
	d := noBossData(t)
	w := newWorld(t, d, 11, false)
	h := addAt(t, w, Vec{}, false, WeaponState{Kind: WeaponStar, Level: 8}, WeaponState{Kind: WeaponBubble, Level: 8})
	id := h.ID
	rate := d.World.TickRate
	most, mostTick, tiers := 0, int64(0), map[int]bool{}
	run := func(n int, in Input) {
		for i := 0; i < n; i++ {
			w.Step([]PlayerInput{{Player: id, Input: in}})
			if n := countEvents(w, EventSpawn, func(e Event) bool { return e.Target.Kind == RefMonster }); n > most {
				most, mostTick = n, w.Tick()
			}
			p, _ := w.View().Player(id)
			tiers[p.Tier] = true
		}
	}
	// Stand at the origin for four minutes, walk out into tier 1, then back into tier 0.
	run(4*60*rate, Input{})
	run(20*rate, Input{MoveX: 1})
	run(20*rate, Input{MoveX: -1})
	if !tiers[0] || !tiers[1] {
		t.Fatalf("setup: the human visited tiers %v", tiers)
	}
	if most > d.Spawning.MaxPerTick {
		t.Fatalf("%d monsters spawned in one tick (tick %d), want at most %d", most, mostTick, d.Spawning.MaxPerTick)
	}
}

func TestSetViewKeepsSpawnsOffScreen(t *testing.T) {
	for _, tc := range []struct {
		name string
		w, h float64
		look Vec
		set  bool
	}{
		{name: "default", w: 910, h: 420},
		{name: "ultrawide with look-ahead", w: 1214, h: 520, look: Vec{90, -30}, set: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := noBossData(t)
			w := newWorld(t, d, 7, false)
			id := addAt(t, w, Vec{}, false).ID
			w.playerByID(id).NumWeapons = 0
			w.collectItems()
			view := func() Rect {
				p, _ := w.View().Player(id)
				c := p.Pos.Add(tc.look)
				return Rect{Min: Vec{c.X - tc.w/2, c.Y - tc.h/2}, Max: Vec{c.X + tc.w/2, c.Y + tc.h/2}}
			}
			spawned := 0
			in := []PlayerInput{{Player: id, Input: Input{MoveX: 0.6, MoveY: 0.3}}}
			for n := 0; n < 40*d.World.TickRate; n++ {
				if tc.set {
					w.SetView(view())
				}
				r := view()
				w.Step(in)
				for _, e := range w.Events() {
					if e.Kind != EventSpawn || e.Target.Kind != RefMonster {
						continue
					}
					spawned++
					if e.Pos.X > r.Min.X && e.Pos.X < r.Max.X && e.Pos.Y > r.Min.Y && e.Pos.Y < r.Max.Y {
						t.Fatalf("tick %d: monster spawned at %v inside the camera %v", w.Tick(), e.Pos, r)
					}
				}
			}
			if spawned < 10 {
				t.Fatalf("only %d spawns", spawned)
			}
			// Monsters spawned just outside the camera still notice the player.
			ring := math.Hypot(tc.w/2, tc.h/2) + d.c.maxRingMargin + math.Hypot(tc.look.X, tc.look.Y)
			if w.t.chaseRadius < ring {
				t.Fatalf("chase radius %v below the spawn ring %v", w.t.chaseRadius, ring)
			}
		})
	}
}

func TestSetViewIgnoresEmptyRects(t *testing.T) {
	w := newWorld(t, quietData(t), 1, false)
	hw, hh := w.t.viewHalfW, w.t.viewHalfH
	w.SetView(Rect{})
	w.SetView(Rect{Min: Vec{10, 10}, Max: Vec{0, 20}})
	w.SetView(Rect{Max: Vec{math.NaN(), 5}})
	if w.t.viewHalfW != hw || w.t.viewHalfH != hh {
		t.Fatalf("view changed to %v x %v", w.t.viewHalfW, w.t.viewHalfH)
	}
}

func TestChecksumCoversHiddenState(t *testing.T) {
	d := DefaultData()
	mk := func() *World {
		w := newWorld(t, d, 9, true)
		w.AddPlayer(HumanSpec("me"))
		steps(w, 600)
		return w
	}
	base := mk().Checksum()
	if mk().Checksum() != base {
		t.Fatal("equal worlds hash differently")
	}
	for name, change := range map[string]func(w *World){
		"local stream":   func(w *World) { w.localRand.Uint64() },
		"event stream":   func(w *World) { w.eventRand.Uint64() },
		"event clock":    func(w *World) { w.eventNext++ },
		"warning":        func(w *World) { w.warnings = append(w.warnings, WarningState{Tick: 9}) },
		"elite":          func(w *World) { w.monsters[0].Elite = true },
		"aim":            func(w *World) { w.monsters[0].Aim = Vec{1, 0} },
		"director clock": func(w *World) { w.directors[2].Step(w.t.dt, w.viewRect(Vec{}), spawn.Vec2{}) },
		"taken pickups":  func(w *World) { w.taken[ChunkKey{X: 40, Y: -3}] |= 1 },
		"monster timer":  func(w *World) { w.monsters[0].cooldown++ },
		"player facing":  func(w *World) { w.players[0].Facing = Vec{1, 0} },
		"passives":       func(w *World) { w.players[0].Passives[PassiveGuard]++ },
		"rune shards":    func(w *World) { w.players[0].Shards++ },
		"view":           func(w *World) { w.SetView(Rect{Max: Vec{1000, 500}}) },
		"sigil":          func(w *World) { w.hazards = append(w.hazards, HazardState{Tick: 9}) },
		"sigil timer":    func(w *World) { w.players[0].sigilNext++ },
		"hazard stream":  func(w *World) { w.hazardRand.Uint64() },
		"linger":         func(w *World) { w.linger.secs += 0.5 },
		"linger anchor":  func(w *World) { w.linger.anchor.X++ },
		"hunter timer":   func(w *World) { w.linger.hunter++ },
		"hunter":         func(w *World) { w.monsters[0].hunter = true },
		"climax":         func(w *World) { w.climax = true },
		"boss scale":     func(w *World) { w.warnings = append(w.warnings, WarningState{hpScale: 2}) },
		"evolved":        func(w *World) { w.players[0].Weapons[0].Evolved = true },
		"pattern timer":  func(w *World) { w.players[0].rt[0].evoTicks++ },
		"vortex hold":    func(w *World) { w.players[0].rt[0].hold++ },
		"vortex grind":   func(w *World) { w.players[0].rt[0].grind++ },
		"comet":          func(w *World) { w.players[0].comets[1].active = true },
		"comet flight":   func(w *World) { c := &w.players[0].comets[1]; c.active, c.flown = true, 3 },
		"comet hits":     func(w *World) { c := &w.players[0].comets[1]; c.active, c.hits[0], c.n = true, 7, 1 },
		"tide":           func(w *World) { w.players[0].tide.start = 5 },
		"tide hits":      func(w *World) { td := &w.players[0].tide; td.hits[0], td.nHits = 7, 1 },
		"meteor":         func(w *World) { w.players[0].meteor.pos = Vec{3, 4} },
		"fields":         func(w *World) { w.players[0].addField(Vec{1, 2}, 3) },
		"chapter":        func(w *World) { w.chapter = 1 },
		"split count":    func(w *World) { w.monsters[0].splits++ },
		"summon timer":   func(w *World) { w.monsters[0].summonTicks++ },
	} {
		w := mk()
		change(w)
		if w.Checksum() == base {
			t.Errorf("checksum misses %s", name)
		}
	}
}

// TestFarBotsLeaveTheHumansCap stands an unarmed human at the origin with six unarmed bots far away, each soon surrounded by its full local spawn, and checks that the human's swarm fills its live cap as it does with no bots at all: the cap counts only the monsters spawned for the human.
func TestFarBotsLeaveTheHumansCap(t *testing.T) {
	d := noBossData(t)
	d.Landmarks.ClearRadius = 1e9
	if err := d.Validate(); err != nil {
		t.Fatal(err)
	}
	const bots = 6
	rate := d.World.TickRate
	// run returns, for each second of three minutes, how many monsters the human has of its own, and how many the bots have at the end.
	run := func(withBots bool) (human []int, local int) {
		w := newWorld(t, d, 7, false)
		h := addAt(t, w, Vec{}, false)
		h.NumWeapons = 0
		if withBots {
			r := d.Spawning.Local.Distance + 800
			for i := range bots {
				s, c := sincos(float64(i) * twoPi / bots)
				b := addAt(t, w, Vec{r * c, r * s}, true)
				b.NumWeapons = 0
				b.MaxHP, b.HP = 1e9, 1e9
			}
		}
		w.collectItems()
		for n := 1; n <= 180*rate; n++ {
			w.Step(nil)
			if n%rate != 0 {
				continue
			}
			own := 0
			for _, m := range w.monsters {
				if m.alive && m.Owner == h.ID {
					own++
				}
			}
			human = append(human, own)
		}
		for _, m := range w.monsters {
			if m.alive && m.Owner != h.ID {
				local++
			}
		}
		return human, local
	}
	alone, _ := run(false)
	crowded, local := run(true)
	if local < bots*d.Spawning.Local.Cap*3/4 {
		t.Fatalf("setup: the far bots have only %d monsters of their own, want about %d", local, bots*d.Spawning.Local.Cap)
	}
	for s := range alone {
		// The far bots' monsters take different IDs, so the human's swarm is not identical to the one alone, only as large.
		if crowded[s] < alone[s]-2 {
			t.Fatalf("at %d s the human has %d monsters of its own with %d far bots holding %d, %d with no bots", s+1, crowded[s], bots, local, alone[s])
		}
	}
	t.Logf("after 3 min the human has %d monsters of its own with the far bots (%d alone); the bots hold %d", crowded[len(crowded)-1], alone[len(alone)-1], local)
}
