package sim

import (
	"cmp"
	"math"
	"slices"

	"github.com/nsgo-dev/nsgo-game/pkg/random"
)

// hasher is FNV-1a over 64-bit words.
type hasher uint64

func (h *hasher) u(v uint64) {
	x := uint64(*h)
	for i := 0; i < 8; i++ {
		x ^= v & 0xff
		x *= 1099511628211
		v >>= 8
	}
	*h = hasher(x)
}

func (h *hasher) f(v float64) { h.u(math.Float64bits(v)) }

func (h *hasher) v(v Vec) {
	h.f(v.X)
	h.f(v.Y)
}

func (h *hasher) b(v bool) {
	if v {
		h.u(1)
	} else {
		h.u(0)
	}
}

func (h *hasher) stream(st random.State) {
	h.u(st.Seed)
	for _, x := range st.S {
		h.u(x)
	}
}

// Checksum hashes the whole gameplay state, bit for bit: every entity with its private timers, the hit cooldown marks, the taken chunk pickups, the bot queue, the camera size and offset from SetView, every random stream, each tier director's clock and counters and the loot pity counters. Two worlds with equal checksums after the same steps have not diverged; netplay can compare it across peers. Purely visual state the rules never read (hit flash) is included too, as it is cheap. It allocates, so call it every few ticks rather than inside hot loops.
func (w *World) Checksum() uint64 {
	h := hasher(14695981039346656037)
	// The chapter seeds the hash, so worlds of two chapters never compare equal.
	h.u(uint64(w.chapter))
	h.u(uint64(w.tick))
	h.u(uint64(w.nextPlayer))
	h.u(uint64(w.nextMonster))
	h.u(w.nextPickup)
	h.u(uint64(w.human))
	h.u(uint64(w.eventNext))
	h.u(uint64(len(w.warnings)))
	for _, wn := range w.warnings {
		h.u(uint64(wn.Monster))
		h.v(wn.Pos)
		h.u(uint64(wn.Start))
		h.u(uint64(wn.Tick))
		h.f(wn.hpScale)
	}
	h.u(uint64(len(w.hazards)))
	for _, hz := range w.hazards {
		h.v(hz.Pos)
		h.f(hz.Radius)
		h.u(uint64(hz.Start))
		h.u(uint64(hz.Tick))
		h.u(uint64(hz.Target))
		h.f(hz.Damage)
	}
	h.b(w.climax)
	h.v(w.linger.anchor)
	h.b(w.linger.anchored)
	h.f(w.linger.secs)
	h.f(w.linger.frac)
	h.u(uint64(w.linger.full))
	h.u(uint64(w.linger.hunter))
	for _, v := range w.linger.trail {
		h.v(v)
	}
	h.u(uint64(w.linger.trailN))
	h.b(w.finalSpawned)
	h.b(w.won)
	h.u(uint64(w.objNext))
	h.u(uint64(len(w.landmarks)))
	for i := range w.landmarks {
		l := &w.landmarks[i]
		h.u(uint64(uint32(l.Key.X))<<32 | uint64(uint32(l.Key.Y)))
		h.u(uint64(l.Kind)<<8 | uint64(l.Phase))
		h.u(uint64(l.Holder)<<32 | uint64(l.Guard))
		h.u(uint64(l.Held))
		h.u(uint64(l.away))
		h.b(l.Contested)
	}
	done := make([]ChunkKey, 0, len(w.landmarkDone))
	for k := range w.landmarkDone {
		done = append(done, k)
	}
	slices.SortFunc(done, compareKeys)
	for _, k := range done {
		h.u(uint64(uint32(k.X))<<32 | uint64(uint32(k.Y)))
	}
	h.u(uint64(w.spawnTier))
	h.f(w.t.viewHalfW)
	h.f(w.t.viewHalfH)
	h.v(w.viewOffset)
	h.u(uint64(len(w.botQueue)))
	for _, t := range w.botQueue {
		h.u(uint64(t))
	}
	for i := range w.players {
		p := &w.players[i]
		h.u(uint64(p.ID))
		h.v(p.Pos)
		h.v(p.Vel)
		h.v(p.Facing)
		h.f(p.HP)
		h.f(p.MaxHP)
		h.b(p.Alive)
		h.u(uint64(p.InvulnTicks))
		h.u(uint64(p.MagnetTicks))
		h.u(uint64(p.DashTicks))
		h.u(uint64(p.DashCooldown))
		h.v(p.DashDir)
		for _, n := range p.Boosts {
			h.u(uint64(n))
		}
		for _, n := range p.Passives {
			h.u(uint64(n))
		}
		h.u(uint64(p.Shards))
		h.u(uint64(p.Starlight))
		h.u(uint64(p.NumOffers))
		for _, o := range p.Offers[:p.NumOffers] {
			h.u(uint64(o.NumCards))
			for _, c := range o.CardList() {
				h.u(uint64(c.Kind)<<16 | uint64(c.Weapon)<<8 | uint64(c.Pickup))
			}
		}
		h.u(uint64(p.HitFlashTicks))
		h.u(uint64(p.Kills))
		h.u(uint64(p.Knockouts))
		h.u(uint64(p.BossKills)<<32 | uint64(p.EliteKills))
		h.f(p.Meta.MaxHP)
		h.f(p.Meta.Speed)
		h.f(p.Meta.Damage)
		h.f(p.Meta.PickupRadius)
		h.u(uint64(p.KilledBy.Kind)<<40 | uint64(p.KilledBy.Monster)<<32 | uint64(p.KilledBy.Player))
		h.u(uint64(p.Rank)<<32 | uint64(p.RankOf))
		h.u(uint64(p.localTicks))
		h.u(uint64(p.sigilNext))
		h.evolved(p)
		h.u(uint64(p.NumWeapons))
		for s := 0; s < p.NumWeapons; s++ {
			ws := p.Weapons[s]
			rt := &p.rt[s]
			h.u(uint64(ws.Kind)<<16 | uint64(ws.Level)<<8 | uint64(ws.ReverseTicks))
			h.b(ws.Evolved)
			h.f(rt.phase)
			h.f(rt.pulse)
			h.u(uint64(rt.zapTicks))
			h.u(uint64(rt.evoTicks))
			h.u(uint64(rt.hold)<<32 | uint64(rt.grind))
			for it := 0; it < rt.items; it++ {
				h.u(uint64(rt.broken[it]))
				for _, m := range rt.cool[it] {
					h.u(uint64(m.key))
					h.u(uint64(m.until))
				}
			}
		}
	}
	for i := range w.monsters {
		m := &w.monsters[i]
		h.u(uint64(m.ID))
		h.u(uint64(m.Kind))
		h.b(m.alive)
		h.b(m.Elite)
		h.b(m.extra)
		h.b(m.hunter)
		h.f(m.Radius)
		h.f(m.Damage)
		h.f(m.mass)
		h.v(m.Pos)
		h.v(m.Vel)
		h.f(m.HP)
		h.u(uint64(m.Mode))
		h.u(uint64(m.contactTicks))
		h.u(uint64(m.ModeTicks))
		h.u(uint64(m.cooldown))
		h.u(uint64(m.wanderTicks))
		h.v(m.wander)
		h.v(m.Aim)
		h.f(m.wobble)
		h.u(uint64(m.HitFlashTicks))
		h.u(uint64(m.Owner))
		h.u(uint64(m.Target))
		h.u(uint64(m.splits)<<32 | uint64(uint32(m.summonTicks)))
	}
	for i := range w.pickups {
		pk := &w.pickups[i]
		h.u(uint64(pk.ID))
		h.u(uint64(pk.Kind))
		h.u(uint64(pk.Weapon)<<8 | uint64(pk.Level))
		h.b(pk.gone)
		h.v(pk.Pos)
		h.v(pk.vel)
		h.u(uint64(pk.readyTick))
		h.u(uint64(pk.expireTick))
		h.u(uint64(pk.Attractor))
	}
	h.u(uint64(len(w.chunks)))
	for i := range w.chunks {
		h.u(uint64(uint32(w.chunks[i].Key.X))<<32 | uint64(uint32(w.chunks[i].Key.Y)))
	}
	keys := make([]ChunkKey, 0, len(w.taken))
	for k := range w.taken {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, compareKeys)
	for _, k := range keys {
		h.u(uint64(uint32(k.X))<<32 | uint64(uint32(k.Y)))
		h.u(uint64(w.taken[k]))
	}
	for _, s := range []*random.Stream{w.aiRand, w.pickupRand, w.offerRand, w.dropRand, w.botRand, w.eventRand, w.localRand, w.chunkRand, w.hazardRand, w.roller.Stream()} {
		h.stream(s.State())
	}
	for ti := range w.ch.Tiers {
		st := w.directors[ti].State()
		h.f(st.Elapsed)
		h.u(uint64(st.Live))
		for _, n := range st.Next {
			h.u(uint64(n))
		}
		h.stream(st.Random)
	}
	for _, t := range w.data.Loot.Tables {
		for _, pr := range t.Pity {
			n, _ := w.roller.Misses(t.Name, pr.Name)
			h.u(uint64(n))
		}
	}
	return uint64(h)
}

// evolved hashes p's evolved patterns: its comets in flight, tide wave, meteor and tempest fields.
func (h *hasher) evolved(p *player) {
	for i := range p.comets {
		c := &p.comets[i]
		h.b(c.active)
		if !c.active {
			continue
		}
		h.u(uint64(c.slot)<<32 | uint64(c.target))
		h.v(c.pos)
		h.v(c.prev)
		h.v(c.dir)
		h.v(c.turn)
		h.f(c.flown)
		h.u(uint64(c.back)<<32 | uint64(c.n))
		for _, k := range c.hits[:c.n] {
			h.u(uint64(k))
		}
	}
	td := &p.tide
	h.b(td.active)
	h.u(uint64(td.start))
	h.u(uint64(td.n))
	for _, v := range td.centres[:td.n] {
		h.v(v)
	}
	h.u(uint64(td.nHits))
	for _, k := range td.hits[:td.nHits] {
		h.u(uint64(k))
	}
	mt := &p.meteor
	h.b(mt.active)
	h.v(mt.pos)
	h.u(uint64(mt.start))
	h.u(uint64(mt.tick))
	h.u(uint64(p.nFields))
	for _, f := range p.fields[:p.nFields] {
		h.v(f.pos)
		h.u(uint64(f.start))
	}
}

// compareKeys orders chunk keys by X, then Y.
func compareKeys(a, b ChunkKey) int {
	if a.X != b.X {
		return cmp.Compare(a.X, b.X)
	}
	return cmp.Compare(a.Y, b.Y)
}
