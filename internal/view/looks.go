package view

import (
	"math"
	"time"

	"github.com/nsgo-dev/orbit-academy-game/sim"
)

// trailLen is how many past steps an orbiting weapon's light trail spans.
const trailLen = 7

// actorLook is how one player or monster is drawn beyond what the world holds: its animation clock, whether it walks, and which way it faces.
type actorLook struct {
	t      time.Duration
	moving bool
	// right is whether it faces right, the way it last moved sideways; animated.mirrored turns that into whether its art is mirrored.
	right bool
	seen  int64
	// hp is a monster's health at the last step, hitTick the step of looks it last lost some, and chip the health its bar shows draining behind the real one.
	hp, chip float64
	hitTick  int64
	// kick is a monster's recoil from its last hit: the direction it was struck in, scaled by how hard, and how long ago, in seconds, which recoilTime ends.
	kick    sim.Vec
	kickAge float64
}

// recoilTime is how long a struck monster's sprite recoils and wobbles, in seconds.
const recoilTime = 0.18

// recoil returns how far a struck monster's sprite is pushed along its kick, in world units, and how much it stretches along that line (negative: squashes), from its look; zero once the recoil is over.
func (lk *actorLook) recoil() (push, stretch float64) {
	if lk == nil || lk.kickAge >= recoilTime {
		return 0, 0
	}
	u := lk.kickAge / recoilTime
	strength := lk.kick.Len()
	push = recoilPush * strength * (1 - u) * (1 - u)
	stretch = recoilStretch * strength * (1 - u) * math.Cos(u*3*math.Pi)
	return push, stretch
}

// A recoil's size for a hit of strength 1: how far the sprite is pushed, in world units, and its stretch along the hit.
const (
	recoilPush    = 5
	recoilStretch = 0.2
)

// strike starts a monster's recoil: it was struck in direction dir (a unit vector), hard for a heavy hit.
func (lk *actorLook) strike(dir sim.Vec, heavy bool) {
	strength := 1.0
	if heavy {
		strength = 1.6
	}
	lk.kick, lk.kickAge = dir.Scale(strength), 0
}

// itemKey names one orbiting weapon item across steps.
type itemKey struct {
	owner sim.PlayerID
	slot  int
	index int
}

// trail is an orbiting item's recent positions relative to its owner, newest first, so the light follows the orbit and not the owner's walk.
type trail struct {
	off  [trailLen]sim.Vec
	n    int
	kind sim.WeaponKind
	seen int64
	// smear is the bright slash along the trail's head as the item connects, from 1 on the hit down to 0 over smearTime.
	smear float64
}

// smearTime is how long a weapon's slash smear shows after it connects, in seconds.
const smearTime = 0.16

// arc is where a pickup was when a magnet started pulling it, so it can fly to the player along a curve.
type arc struct {
	from sim.Vec
	to   sim.PlayerID
	seen int64
}

// looks keeps the drawn state of every entity, keyed by id, dropping entries for entities gone from the world.
type looks struct {
	players  map[sim.PlayerID]*actorLook
	monsters map[sim.MonsterID]*actorLook
	trails   map[itemKey]*trail
	arcs     map[sim.PickupID]*arc
	tick     int64
}

func newLooks() *looks {
	return &looks{
		players:  map[sim.PlayerID]*actorLook{},
		monsters: map[sim.MonsterID]*actorLook{},
		trails:   map[itemKey]*trail{},
		arcs:     map[sim.PickupID]*arc{},
	}
}

// A monster's health bar: the chip of health just lost waits chipDelay steps after a hit, then drains at chipDrain of the monster's full health a second.
const (
	chipDelay = 18
	chipDrain = 1.5
)

// Speeds, in units a second, under which a body counts as standing.
const (
	walkSpeed  = 14
	turnFacing = 0.2
)

// update follows the world after one step of dt.
func (l *looks) update(v sim.View, dt time.Duration) {
	l.tick++
	speed := v.Data().Player.Speed
	for i := range v.PlayerCount() {
		p := v.PlayerAt(i)
		lk := l.players[p.ID]
		if lk == nil {
			lk = &actorLook{}
			l.players[p.ID] = lk
		}
		s := p.Vel.Len()
		lk.moving = s > walkSpeed
		pace := 1.0
		if lk.moving {
			// The walk keeps time with the feet: slower steps while speeding up or pushed.
			pace = min(max(s/speed, 0.6), 1.25)
		}
		lk.t += time.Duration(float64(dt) * pace)
		switch {
		case p.Facing.X > turnFacing:
			lk.right = true
		case p.Facing.X < -turnFacing:
			lk.right = false
		}
		lk.seen = l.tick
	}
	for i := range v.MonsterCount() {
		m := v.MonsterAt(i)
		lk := l.monsters[m.ID]
		if lk == nil {
			// Spread the clocks so a wave does not bob in step.
			lk = &actorLook{t: time.Duration(m.ID%16) * 97 * time.Millisecond, hp: m.HP, chip: m.HP, kickAge: recoilTime}
			l.monsters[m.ID] = lk
		}
		lk.t += dt
		lk.kickAge += dt.Seconds()
		if m.HP < lk.hp {
			lk.hitTick = l.tick
		}
		lk.hp = m.HP
		// The chip waits a moment after a hit, then drains to the health left.
		if l.tick-lk.hitTick > chipDelay {
			lk.chip = max(m.HP, lk.chip-m.MaxHP*chipDrain*dt.Seconds())
		}
		lk.chip = max(lk.chip, m.HP)
		switch {
		case m.Vel.X > walkSpeed:
			lk.right = true
		case m.Vel.X < -walkSpeed:
			lk.right = false
		}
		lk.seen = l.tick
	}
	for i := range v.ItemCount() {
		it := v.ItemAt(i)
		owner, ok := v.Player(it.Owner)
		if !ok {
			continue
		}
		k := itemKey{it.Owner, it.Slot, it.Index}
		tr := l.trails[k]
		if tr == nil || tr.kind != it.Kind {
			tr = &trail{kind: it.Kind}
			l.trails[k] = tr
		}
		copy(tr.off[1:], tr.off[:trailLen-1])
		tr.off[0] = it.Pos.Sub(owner.Pos)
		tr.n = min(tr.n+1, trailLen)
		tr.smear = max(0, tr.smear-dt.Seconds()/smearTime)
		tr.seen = l.tick
	}
	for i := range v.PickupCount() {
		pk := v.PickupAt(i)
		if pk.Attractor == 0 {
			continue
		}
		a := l.arcs[pk.ID]
		if a == nil || a.to != pk.Attractor {
			a = &arc{from: pk.Pos, to: pk.Attractor}
			l.arcs[pk.ID] = a
		}
		a.seen = l.tick
	}
	for id, lk := range l.players {
		if lk.seen != l.tick {
			delete(l.players, id)
		}
	}
	for id, lk := range l.monsters {
		if lk.seen != l.tick {
			delete(l.monsters, id)
		}
	}
	for k, tr := range l.trails {
		if tr.seen != l.tick {
			delete(l.trails, k)
		}
	}
	for id, a := range l.arcs {
		if a.seen != l.tick {
			delete(l.arcs, id)
		}
	}
}

// secondsDuration converts seconds to a Duration.
func secondsDuration(s float64) time.Duration { return time.Duration(s * float64(time.Second)) }
