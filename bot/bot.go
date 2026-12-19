// Package bot drives AI players. A bot decides one sim.Input per tick from what its player could see within Data.Bots.VisionRadius, with a reaction delay, personality drives from sim/data.yaml and its own deterministic random stream. It reads the world only through sim.View.
package bot

import (
	"math"

	"github.com/nsgo-dev/nsgo-game/pkg/random"
	"github.com/nsgo-dev/orbit-academy-game/sim"
)

// Memory is one bot's state between ticks: its random stream, pending decisions, committed target and steering. The zero value is ready to use; a Memory belongs to one player and resets itself when used for another.
type Memory struct {
	id     sim.PlayerID
	rng    *random.Stream
	rate   float64
	delay  int64
	every  int64
	commit int64

	nextThink int64
	pending   []plan
	cur       plan

	target      targetKey
	commitUntil int64

	wander      sim.Vec
	wanderUntil int64
	strafe      float64
	strafeUntil int64
	dir         sim.Vec

	mons    []sim.MonsterState
	players []sim.PlayerState
	pickups []sim.PickupState
	marks   []sim.LandmarkState
	threats []threat
	cands   []candidate
	seen    int64
}

type mode uint8

const (
	modeIdle mode = iota
	modeWander
	modeSeek
	modeFight
)

// plan is one decision. It is made from a snapshot of the view and becomes active after the reaction delay; until the next plan replaces it, the bot steers towards the snapshot's target extrapolated with its velocity.
type plan struct {
	at    int64
	seen  int64
	mode  mode
	pos   sim.Vec
	vel   sim.Vec
	inner float64
	outer float64
	push  sim.Vec
	noise float64
	// dash makes the bot press its dash the first step the plan is active.
	dash bool
}

type targetKind uint8

const (
	targetNone targetKind = iota
	targetPickup
	targetMonster
	targetPlayer
	// targetLandmark is a star altar to light or hold, or a sealed vault to wake.
	targetLandmark
)

type targetKey struct {
	kind targetKind
	id   uint64
}

type candidate struct {
	key    targetKey
	score  float64
	pos    sim.Vec
	vel    sim.Vec
	radius float64
	// ttk is how long the bot's orbit takes to kill a monster candidate, in seconds.
	ttk float64
	// hold marks the altar the bot holds: it keeps moving about inside its circle until it is lit.
	hold bool
}

// threat is a player or monster the bot keeps clear of; targets inside its safe circle lose most of their appeal, and those around a player none.
type threat struct {
	pos    sim.Vec
	safe   float64
	player bool
}

// maxPending bounds the decisions waiting out the reaction delay; with three decisions per delay only four are ever pending.
const maxPending = 8

// maxExtrapolate caps how far ahead, in seconds, a plan's target is extrapolated.
const maxExtrapolate = 0.5

// Think returns the input for player id this tick. Call it once per tick before World.Step with the same Memory for the same player. A dead or missing player stands still.
func Think(v sim.View, id sim.PlayerID, mem *Memory) sim.Input {
	me, ok := v.Player(id)
	if !ok || !me.Alive {
		return sim.Input{}
	}
	d := v.Data()
	tick := v.Tick()
	if mem.rng == nil || mem.id != id {
		mem.init(v, d, id)
	}
	mem.seen = tick
	if tick >= mem.nextThink {
		mem.queue(mem.decide(v, d, &me, tick))
		mem.nextThink = tick + mem.every
	}
	mem.activate(tick)
	dir := mem.steer(d, &me, tick)
	dash := mem.cur.dash
	mem.cur.dash = false
	// A sigil underfoot comes before farming and hunting: the bot steps out of it at once. A hurt bot breaking away with a dash keeps its dash's way.
	if !(dash && me.HP < float64(d.Bots.LowHP*me.MaxHP)) {
		if out, ok := mem.dodge(v, &me, tick); ok {
			dir = out
			mem.dir = out
		}
	}
	return sim.Input{MoveX: dir.X, MoveY: dir.Y, Dash: dash, Choice: choose(d, &me)}
}

// dodgeMargin is how far outside a sigil's circle a bot still steps away from it.
const dodgeMargin = 20

// compass are the eight ways a bot weighs to step out of the sigils, written out so they are the same on every architecture.
var compass = [8]sim.Vec{{X: 1}, {X: 0.7071067811865476, Y: 0.7071067811865476}, {Y: 1}, {X: -0.7071067811865476, Y: 0.7071067811865476}, {X: -1}, {X: -0.7071067811865476, Y: -0.7071067811865476}, {Y: -1}, {X: 0.7071067811865476, Y: -0.7071067811865476}}

// dodge returns the way out of the sigils the bot has seen (those older than its reaction delay) when it stands in one of them or within dodgeMargin of its circle, and false when it stands clear: of the eight compass ways and straight away from the nearest sigil, the one whose step of about a second's walk ends furthest outside every sigil, the way it already heads winning a near tie.
func (m *Memory) dodge(v sim.View, me *sim.PlayerState, tick int64) (sim.Vec, bool) {
	threat := -1
	nearest := math.Inf(1)
	for i := range v.HazardCount() {
		hz := v.HazardAt(i)
		if tick-hz.Start < m.delay {
			continue
		}
		dist := me.Pos.Dist(hz.Pos)
		if gap := dist - hz.Radius - me.Radius; gap < dodgeMargin && gap < nearest {
			threat, nearest = i, gap
		}
	}
	if threat < 0 {
		return sim.Vec{}, false
	}
	step := v.Data().Player.Speed
	clearance := func(dir sim.Vec) float64 {
		end := me.Pos.AddScaled(dir, step)
		c := math.Inf(1)
		for i := range v.HazardCount() {
			hz := v.HazardAt(i)
			c = min(c, end.Dist(hz.Pos)-hz.Radius-me.Radius)
		}
		return float64(c + float64(20*dir.Dot(m.dir)))
	}
	best := awayFrom(me.Pos.Sub(v.HazardAt(threat).Pos), me.ID, 0)
	bestC := clearance(best)
	for _, dir := range compass {
		if c := clearance(dir); c > bestC {
			best, bestC = dir, c
		}
	}
	return best, true
}

// catalystPick is how much more a bot values a boost or passive card that is the catalyst its maxed weapon still lacks, and a pickup of it on the ground.
const catalystPick = 2

// choose returns the card a bot takes from the first offer waiting for it, 0 without one: an evolution always, else the card its personality's picks rate highest, a maxed weapon's missing catalyst by catalystPick more, the heal card by how hurt it is, the first on a tie. A bot chooses at once, without the reaction delay: a choice is a menu, not a move, and the world does not wait for bots.
func choose(d *sim.Data, me *sim.PlayerState) int {
	if me.NumOffers == 0 {
		return 0
	}
	pe := personality(&d.Bots, me.Personality)
	missing := 1 - me.HP/me.MaxHP
	best, choice := -1.0, 0
	for i, c := range me.Offers[0].CardList() {
		v := pe.Picks.Of(c.Kind)
		switch {
		case c.Kind == sim.OfferHeal:
			v = float64(2.5 * missing)
		case c.Kind == sim.OfferEvolve:
			// An evolution is always taken.
			v = math.Inf(1)
		default:
			// The catalyst a maxed weapon still lacks is worth more than any other card.
			if _, ok := d.CatalystFor(me, c, sim.MaxLevel); ok {
				v = float64(v * catalystPick)
			}
		}
		if v > best {
			best, choice = v, i+1
		}
	}
	return choice
}

// init resets the memory for player id. The stream is seeded from the id alone, so a bot's choices depend only on what it sees.
func (m *Memory) init(v sim.View, d *sim.Data, id sim.PlayerID) {
	b := &d.Bots
	*m = Memory{
		id:      id,
		rng:     random.New(uint64(id)).Fork("bot"),
		rate:    float64(v.TickRate()),
		mons:    m.mons[:0],
		players: m.players[:0],
		pickups: m.pickups[:0],
		threats: m.threats[:0],
		cands:   m.cands[:0],
		pending: m.pending[:0],
	}
	m.delay = int64(math.Round(float64(b.ReactionSeconds * m.rate)))
	m.every = max(1, m.delay/3)
	m.commit = max(1, int64(math.Round(float64(b.CommitSeconds*m.rate))))
	m.nextThink = v.Tick() + int64(m.rng.Intn(int(m.every)))
	if m.rng.Bool() {
		m.strafe = 1
	} else {
		m.strafe = -1
	}
}

func (m *Memory) queue(p plan) {
	if len(m.pending) >= maxPending {
		copy(m.pending, m.pending[1:])
		m.pending = m.pending[:len(m.pending)-1]
	}
	m.pending = append(m.pending, p)
}

// activate makes the newest plan whose reaction delay has passed the current one.
func (m *Memory) activate(tick int64) {
	n := 0
	for n < len(m.pending) && m.pending[n].at <= tick {
		m.cur = m.pending[n]
		n++
	}
	if n > 0 {
		copy(m.pending, m.pending[n:])
		m.pending = m.pending[:len(m.pending)-n]
	}
}

// decide scores what the bot sees and returns a plan that becomes active after the reaction delay.
func (m *Memory) decide(v sim.View, d *sim.Data, me *sim.PlayerState, tick int64) plan {
	b := &d.Bots
	pe := personality(b, me.Personality)
	hpFrac := me.HP / me.MaxHP
	low := hpFrac < b.LowHP
	myPow := Strength(d, me)
	myReach := Reach(d, me)
	dps := DamageRate(d, me)
	hunt := float64(pe.Hunter * ramp(v.Seconds(), b.HuntStartSeconds, b.HuntFullSeconds))
	if low {
		hunt = 0
	}
	farm, coward := pe.Farmer, pe.Coward
	vision := b.VisionRadius

	m.refreshWander(tick)
	if tick >= m.strafeUntil {
		if m.rng.Bool() {
			m.strafe = -m.strafe
		}
		m.strafeUntil = tick + int64(float64(m.rng.Range(1.5, 4)*m.rate))
	}

	var push sim.Vec
	// cornered is whether a hurt bot has a stronger player within a dash of reaching it.
	cornered := false
	m.cands = m.cands[:0]
	consider := func(c candidate) { m.cands = append(m.cands, c) }

	// Players: keep clear of stronger ones, hunt clearly weaker ones, and politely stay out of everyone else's orbit. Weapons of a higher level shatter those of a lower one, so a bot hunts no one whose top weapon outranks its own, presses harder on those it outranks, and keeps a wider berth from an orbit that would shatter its own.
	myTop := TopLevel(me)
	m.threats = m.threats[:0]
	m.players = v.PlayersNear(me.Pos, vision, m.players[:0])
	for i := range m.players {
		o := &m.players[i]
		if o.ID == me.ID {
			continue
		}
		off := me.Pos.Sub(o.Pos)
		dist := off.Len()
		away := awayFrom(off, me.ID, o.ID)
		theirs := Strength(d, o)
		theirReach := Reach(d, o)
		theirTop := TopLevel(o)
		// sep keeps both orbits off the other body: the bot's own orbit can reach further than theirs.
		sep := max(theirReach, myReach) + o.Radius + 30
		if theirTop > myTop {
			sep += outrankMargin
		}
		switch {
		case theirs > float64(myPow*b.FleeRatio) || (low && float64(theirs*b.HuntRatio) >= myPow):
			safe := theirReach + me.Radius + 40 + float64(coward*160)
			if o.Vel.Dot(off) <= 0 {
				// A stronger player who is not closing in is left alone: the bot keeps its own orbit, which can reach further than theirs, off them. One who chases it gets only the running distance, so a dash can still catch the bot.
				safe = max(safe, sep)
			}
			w := 0.6 + float64(2*coward)
			if low {
				safe += 160
				w += 2.5
				cornered = cornered || dist < theirReach+me.Radius+d.Player.Dash.Distance
			}
			m.threats = append(m.threats, threat{pos: o.Pos, safe: safe, player: true})
			push = push.AddScaled(away, float64(w*falloff(dist, safe)))
		case hunt > 0 && o.InvulnTicks == 0 && myPow > float64(theirs*b.HuntRatio) && theirTop <= myTop:
			score := float64(hunt*2.5) * (1 - theirs/myPow) / (1 + dist/300)
			if myTop > theirTop {
				score = float64(score * outrankedScore)
			}
			consider(candidate{key: targetKey{targetPlayer, uint64(o.ID)}, score: score, pos: o.Pos, vel: o.Vel, radius: o.Radius})
		default:
			m.threats = append(m.threats, threat{pos: o.Pos, safe: sep, player: true})
			push = push.AddScaled(away, float64(3*math.Sqrt(falloff(dist, sep))))
		}
	}

	// Monsters: farm the ones the orbit kills quickly, keep away from bosses that would take too long, and back off crowds when hurt.
	m.mons = v.MonstersNear(me.Pos, vision, m.mons[:0])
	for i := range m.mons {
		mo := &m.mons[i]
		off := me.Pos.Sub(mo.Pos)
		dist := off.Len()
		away := awayFrom(off, me.ID, sim.PlayerID(mo.ID))
		ttk := mo.HP / max(dps, 1e-6)
		if mo.Boss && ttk > 6 {
			safe := mo.Radius + me.Radius + 140
			m.threats = append(m.threats, threat{pos: mo.Pos, safe: safe})
			push = push.AddScaled(away, float64(1.5*falloff(dist, safe)))
			continue
		}
		if low {
			safe := mo.Radius + me.Radius + 160
			push = push.AddScaled(away, float64((1+coward)*falloff(dist, safe)))
		} else if touch := mo.Radius + me.Radius + 30; ttk > 1 {
			push = push.AddScaled(away, float64(float64((0.3+coward)*(1-hpFrac))*falloff(dist, touch)))
		}
		// A monster going for another player is that player's fight: the bot leaves it to them rather than steal it, so everyone, the human included, faces the swarm that comes for them. Its orbit still hits whatever walks into it.
		if mo.Target != 0 && mo.Target != me.ID {
			continue
		}
		score := float64((farm+0.2)*1.5) / (1 + ttk/2) / (1 + dist/250)
		if low && ttk > 0.5 {
			score = float64(score * 0.3)
		}
		consider(candidate{key: targetKey{targetMonster, uint64(mo.ID)}, score: score, pos: mo.Pos, vel: mo.Vel, radius: mo.Radius, ttk: ttk})
	}

	// Pickups: everyone wants them; farmers most, hearts more the lower the HP.
	m.pickups = v.PickupsNear(me.Pos, vision, m.pickups[:0])
	for i := range m.pickups {
		pk := &m.pickups[i]
		if pk.Attractor != 0 && pk.Attractor != me.ID {
			continue
		}
		val := pickupValue(d, me, pk, hpFrac)
		if low && pk.Kind != sim.PickupHeart {
			val = float64(val * 0.5)
		}
		dist := me.Pos.Dist(pk.Pos)
		score := float64((farm+0.35)*val) / (1 + dist/200)
		consider(candidate{key: targetKey{targetPickup, uint64(pk.ID)}, score: score, pos: pk.Pos})
	}

	// Landmarks: an altar not lit yet is worth an offer and a vault's guard a chest, as much as a chest lying about; a bot holding an altar stays in its circle until it is lit, unless it is hurt. An altar another player holds stands around that player, so the bot leaves it to them unless it hunts them.
	m.marks = v.LandmarksNear(me.Pos, vision, m.marks[:0])
	for i := range m.marks {
		l := &m.marks[i]
		if l.Phase == sim.LandmarkDone || low {
			continue
		}
		key := targetKey{targetLandmark, uint64(uint32(l.Key.X))<<32 | uint64(uint32(l.Key.Y))}
		dist := me.Pos.Dist(l.Pos)
		switch {
		case l.Kind == sim.LandmarkAltar && l.Phase == sim.LandmarkActive && l.Holder == me.ID:
			consider(candidate{key: key, score: holdScore, pos: l.Pos, hold: true})
		case l.Kind == sim.LandmarkAltar && l.Phase == sim.LandmarkIdle, l.Kind == sim.LandmarkVault && l.Phase == sim.LandmarkIdle:
			consider(candidate{key: key, score: float64((farm+0.35)*landmarkValue) / (1 + dist/200), pos: l.Pos})
		}
	}

	// Targets inside a monster threat's safe circle are mostly ignored, and those around another player not taken at all; scores get a little noise so equal choices vary.
	var best, kept candidate
	keptFound := false
	for _, c := range m.cands {
		c.score = float64(float64(c.score*m.danger(c.pos)) * (1 + m.rng.Range(-b.Noise, b.Noise)))
		if c.key == m.target {
			kept, keptFound = c, true
		}
		if c.score > best.score {
			best = c
		}
	}

	// Commit to the current target for a while unless something much better shows up.
	choice := best
	if keptFound && tick < m.commitUntil && best.score < float64(kept.score*1.5) {
		choice = kept
	}
	if choice.key != m.target {
		m.commitUntil = tick + m.commit
	}
	m.target = choice.key

	p := plan{at: tick + m.delay, seen: tick, push: push, noise: m.rng.Range(-b.Noise, b.Noise)}
	switch choice.key.kind {
	case targetPickup:
		p.mode, p.pos = modeSeek, choice.pos
	case targetMonster, targetPlayer:
		p.mode, p.pos, p.vel = modeFight, choice.pos, choice.vel
		p.inner, p.outer = fightBand(d, me, choice.radius)
	case targetLandmark:
		p.mode, p.pos = modeSeek, choice.pos
		if choice.hold {
			// Holding, it strafes round the altar's middle inside the circle, its orbit taking the wave.
			r := d.Landmarks.Altar.Radius
			p.mode, p.inner, p.outer = modeFight, float64(r*0.3), float64(r*0.7)
		}
	default:
		if push.LenSq() > 0.01 {
			p.mode = modeIdle
		} else {
			p.mode = modeWander
		}
	}
	if me.DashCooldown == 0 {
		p.dash = m.wantsDash(d, me, choice, &p, low, cornered)
	}
	return p
}

// A hunt on a player whose top weapon the bot outranks scores outrankedScore times as much, since the bot's orbit shatters theirs; an orbit that outranks the bot's is kept outrankMargin units further off than an even one.
const (
	outrankedScore = 1.5
	outrankMargin  = 60
)

// landmarkValue is what a landmark not done yet is worth to a bot, as a chest is; holdScore keeps a bot holding an altar in its circle against anything but a threat.
const (
	landmarkValue = 1.4
	holdScore     = 10
)

// A dash pays when it closes a gap a bot would otherwise walk for a while: the gap beyond the fight band, as a share of a dash's distance, from dashGapMin, below which walking does as well, to dashGapMax, past which the dash would not reach. A bot dashes onto a monster only when its orbit kills it within dashFarmTTK seconds.
const (
	dashGapMin  = 0.5
	dashGapMax  = 1.5
	dashFarmTTK = 1.2
)

// wantsDash decides whether the plan presses the dash: to close on a player the bot hunts, onto a monster it farms that dies quickly, and, only when hurt, to break away from a stronger player about to reach it. Every dash waits out the reaction delay with the plan, so a dash away comes late and a committed hunter can still catch a bot that runs.
func (m *Memory) wantsDash(d *sim.Data, me *sim.PlayerState, choice candidate, p *plan, low, cornered bool) bool {
	if low {
		return cornered
	}
	if p.mode != modeFight || m.danger(choice.pos) < 1 {
		return false
	}
	if choice.key.kind == targetMonster && choice.ttk > dashFarmTTK {
		return false
	}
	gap := float64(me.Pos.Dist(choice.pos)-p.outer) / d.Player.Dash.Distance
	return gap >= dashGapMin && gap <= dashGapMax
}

// danger returns the factor a target at pos keeps of its score: low inside a monster threat's safe circle, none around another player.
func (m *Memory) danger(pos sim.Vec) float64 {
	f := 1.0
	for _, t := range m.threats {
		if pos.DistSq(t.pos) < float64(t.safe*t.safe) {
			if t.player {
				// Another player's orbit, one the bot spares or one it keeps clear of: the bot never goes for what lies in it, so a monster or a drop next to that player does not draw its orbit over them.
				f = 0
			} else {
				f = min(f, 0.2)
			}
		}
	}
	return f
}

// refreshWander picks a new wander heading every few seconds, turning gradually from the old one.
func (m *Memory) refreshWander(tick int64) {
	if tick < m.wanderUntil && m.wander.LenSq() > 0 {
		return
	}
	x, y := m.rng.OnCircle()
	m.wander = m.wander.Scale(0.6).Add(sim.Vec{X: x, Y: y}).Normalize()
	if m.wander.LenSq() == 0 {
		m.wander = sim.Vec{X: x, Y: y}
	}
	m.wanderUntil = tick + int64(float64(m.rng.Range(2, 5)*m.rate))
}

// steer turns the active plan into a smoothed direction using the bot's current position.
func (m *Memory) steer(d *sim.Data, me *sim.PlayerState, tick int64) sim.Vec {
	p := &m.cur
	var want sim.Vec
	switch p.mode {
	case modeSeek, modeFight:
		age := min(float64(tick-p.seen)/m.rate, maxExtrapolate)
		aim := p.pos.AddScaled(p.vel, age)
		to := aim.Sub(me.Pos)
		dist := to.Len()
		n := to.Normalize()
		if p.mode == modeSeek {
			want = n
			break
		}
		side := n.Perp().Scale(m.strafe)
		switch {
		case dist > p.outer:
			want = n.AddScaled(side, 0.25)
		case dist < p.inner:
			want = n.Scale(-1).AddScaled(side, 0.5)
		default:
			mid := float64(0.5 * (p.inner + p.outer))
			half := max(float64(0.5*(p.outer-p.inner)), 1)
			want = side.AddScaled(n, float64(0.5*(dist-mid)/half))
		}
	case modeWander:
		want = m.wander
	}
	want = want.Add(p.push)
	if want.LenSq() < 0.0225 {
		if p.mode == modeIdle || p.mode == modeWander {
			want = m.wander
		} else {
			want = sim.Vec{}
		}
	}
	want = want.Normalize()
	want = want.AddScaled(want.Perp(), p.noise).Normalize()
	m.dir = m.dir.Lerp(want, d.Bots.Smoothing)
	if l := m.dir.LenSq(); l > 1 {
		m.dir = m.dir.Normalize()
	}
	return m.dir
}

// awayFrom returns the unit direction off, or a fixed per-pair direction when the two bodies sit on the same spot.
func awayFrom(off sim.Vec, a, b sim.PlayerID) sim.Vec {
	if off.LenSq() > 0 {
		return off.Normalize()
	}
	if a < b {
		return sim.Vec{X: 1}
	}
	return sim.Vec{X: -1}
}

// falloff is 1 at distance 0, falling linearly to 0 at r.
func falloff(dist, r float64) float64 {
	if r <= 0 || dist >= r {
		return 0
	}
	return (r - dist) / r
}

// ramp rises linearly from 0 at start to 1 at full.
func ramp(t, start, full float64) float64 {
	switch {
	case t >= full:
		return 1
	case t <= start:
		return 0
	}
	return (t - start) / (full - start)
}

func personality(b *sim.BotData, i int) sim.Personality {
	if i < 0 || i >= len(b.Personalities) {
		return sim.Personality{Farmer: 1}
	}
	return b.Personalities[i]
}

// fightBand returns the distance range from the bot at which a target of the given radius sits in the sweep of its strongest orbiting weapon.
func fightBand(d *sim.Data, me *sim.PlayerState, targetRadius float64) (inner, outer float64) {
	var best *sim.WeaponLevel
	bestRate := -1.0
	for _, w := range me.WeaponList() {
		lv := d.Stats(w, me.Boosts)
		if r := orbitRate(d, &lv); r > bestRate {
			best, bestRate = &lv, r
		}
	}
	minDist := me.Radius + targetRadius + 4
	if best == nil {
		return minDist, minDist + 40
	}
	half := best.Size + float64(0.5*targetRadius) + float64(0.5*best.Pulse)
	inner = max(best.Radius-half, minDist)
	outer = max(best.Radius+half, inner+8)
	return inner, outer
}

// orbitRate is the damage per second one weapon's orbiting items deal to a single target: each item passes the target speed/2π times a second, at most once per hit cooldown.
func orbitRate(d *sim.Data, lv *sim.WeaponLevel) float64 {
	passes := min(lv.Speed/(2*math.Pi), 1/d.Combat.HitCooldown)
	return float64(float64(float64(lv.Count)*passes) * lv.Damage)
}

// DamageRate estimates the damage per second a player deals to one target in reach: every orbit plus zap strikes, and an evolved weapon's pattern (sim.Data.EvolvedDPS).
func DamageRate(d *sim.Data, p *sim.PlayerState) float64 {
	total := 0.0
	for _, w := range p.WeaponList() {
		lv := d.Stats(w, p.Boosts)
		total += orbitRate(d, &lv)
		if lv.ZapInterval > 0 {
			total += float64(float64(lv.Count)*lv.ZapDamage) / lv.ZapInterval
		}
		if w.Evolved {
			total += d.EvolvedDPS(w.Kind, p.Boosts)
		}
	}
	return total
}

// Strength compares players: damage rate weighted by remaining health, so a hurt player counts for less.
func Strength(d *sim.Data, p *sim.PlayerState) float64 {
	frac := 0.0
	if p.MaxHP > 0 {
		frac = p.HP / p.MaxHP
	}
	return float64(DamageRate(d, p) * (0.5 + float64(0.5*frac)))
}

// TopLevel returns the level of p's highest-level weapon, or 0 without one: in a clash, a weapon of a higher level shatters the other's items.
func TopLevel(p *sim.PlayerState) int {
	top := 0
	for _, w := range p.WeaponList() {
		top = max(top, w.Level)
	}
	return top
}

// Reach returns how far from a player's centre its weapons can hit: the outermost orbit edge, or a zap cloud's strike range.
func Reach(d *sim.Data, p *sim.PlayerState) float64 {
	r := p.Radius
	for _, w := range p.WeaponList() {
		lv := d.Stats(w, p.Boosts)
		r = max(r, lv.Radius+lv.Pulse+lv.Size)
		if lv.ZapInterval > 0 {
			r = max(r, lv.Radius+lv.ZapRange)
		}
	}
	return r
}

// pickupValue rates a pickup for this player: new weapon kinds and upgrades are worth most, then boosts and passive items, hearts and candy-as-healing by missing HP.
func pickupValue(d *sim.Data, me *sim.PlayerState, pk *sim.PickupState, hpFrac float64) float64 {
	missing := 1 - hpFrac
	maxed := true
	for _, w := range me.WeaponList() {
		if w.Level < sim.MaxLevel {
			maxed = false
		}
	}
	free := me.NumWeapons < min(d.Player.MaxWeapons, int(sim.NumWeaponKinds))
	switch pk.Kind {
	case sim.PickupCandy:
		if maxed {
			return 0.2 + float64(1.5*missing)
		}
		return 1
	case sim.PickupBox:
		// A chest is a choice of three, so it always has something worth taking.
		return 1.4
	case sim.PickupWeapon:
		if me.Level(pk.Weapon) > 0 || free {
			return 1.4
		}
		return 1
	case sim.PickupHeart:
		return 0.15 + float64(2.5*missing)
	case sim.PickupMagnet:
		return 0.8
	}
	// The catalyst a maxed weapon still lacks is worth catalystPick more.
	catalyst := 1.0
	if _, ok := d.CatalystFor(me, sim.OfferCard{Kind: sim.OfferPassive, Pickup: pk.Kind}, sim.MaxLevel); ok {
		catalyst = catalystPick
	}
	if b, ok := pk.Kind.Boost(); ok {
		if me.Boosts[b] >= d.Pickups.Boosts.Boost(b).Max {
			return 0.2 + float64(1.5*missing)
		}
		return float64(1.3 * catalyst)
	}
	if k, ok := pk.Kind.Passive(); ok {
		if me.Passives[k] >= d.Pickups.Passives.Passive(k).Max {
			return 0.2 + float64(1.5*missing)
		}
		return float64(1.2 * catalyst)
	}
	return 0.5
}

// Pool keeps one Memory per living bot of a world and thinks for all of them.
type Pool struct {
	mems map[sim.PlayerID]*Memory
}

// NewPool returns an empty pool.
func NewPool() *Pool { return &Pool{mems: map[sim.PlayerID]*Memory{}} }

// Inputs appends one input per living bot player to dst, in the view's player order, and forgets bots that are gone.
func (p *Pool) Inputs(v sim.View, dst []sim.PlayerInput) []sim.PlayerInput {
	tick := v.Tick()
	for i := 0; i < v.PlayerCount(); i++ {
		ps := v.PlayerAt(i)
		if !ps.Bot || !ps.Alive {
			continue
		}
		mem := p.mems[ps.ID]
		if mem == nil {
			mem = &Memory{}
			p.mems[ps.ID] = mem
		}
		dst = append(dst, sim.PlayerInput{Player: ps.ID, Input: Think(v, ps.ID, mem)})
	}
	for id, mem := range p.mems {
		if mem.seen != tick {
			delete(p.mems, id)
		}
	}
	return dst
}

// Len returns the number of bots the pool remembers.
func (p *Pool) Len() int { return len(p.mems) }
