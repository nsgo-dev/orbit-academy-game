package sim

import (
	"math"

	"github.com/nsgo-dev/nsgo-game/pkg/spawn"
)

// minutes returns the simulated time in minutes.
func (w *World) minutes() float64 { return float64(w.tick) / w.t.ticksPerMinute }

// growth returns the clock the swarm grows by, in minutes: match time through spawning.paceAfterSeconds, then spawning.pace times as fast.
func (w *World) growth() float64 {
	sp := &w.data.Spawning
	m, after := w.minutes(), sp.PaceAfterSeconds/60
	if m <= after {
		return m
	}
	return after + float64((m-after)*sp.Pace)
}

// rank is what a spawned monster is: one of the swarm, an elite variant or a boss.
type rank uint8

const (
	rankNormal rank = iota
	rankElite
	rankBoss
)

// spawnMonster creates a monster of kind k and rank r at pos for player owner, scaled for the tier at pos and the elapsed time, for an elite by Data.Events.Elite and, for the human's own, by how long the human has lingered. The climax leaves it as it is: spawnMonster is for the monsters the climax does not bring, a boss's split, a landmark's, the local spawns around far bots and the final boss. It returns false when the world is full.
func (w *World) spawnMonster(k MonsterKind, pos Vec, r rank, owner PlayerID) bool {
	return w.spawnScaled(k, pos, r, owner, 1, 1, false)
}

// spawnScaled is spawnMonster with the health and the mass multiplied by hpScale and massScale on top (a timeline boss's hpScale, a hunter elite's massScale) and, when climax is set, toughened by the climax once it has begun (spawning.climax): scaled as if in tier climax.minTier at least for the swarm and climax.eliteMinTier for an elite, and by climax.hpScale and damageScale on top, raised for each weapon the human holds evolved (climaxScale). climax is set for what the climax brings: the human's swarm, the timeline's events and the hunters.
func (w *World) spawnScaled(k MonsterKind, pos Vec, r rank, owner PlayerID, hpScale, massScale float64, climax bool) bool {
	if len(w.monsters) >= cap(w.monsters) {
		return false
	}
	md := &w.data.Monsters[k]
	tier := w.TierAt(pos)
	td := &w.ch.Tiers[tier]
	sp := &w.data.Spawning
	climax = climax && w.climax && k != w.cc.finalKind
	if climax {
		floor := tier
		switch r {
		case rankNormal:
			floor = sp.Climax.MinTier
		case rankElite:
			floor = sp.Climax.EliteMinTier
		}
		if tier < floor {
			td = &w.ch.Tiers[floor]
		}
	}
	mins := w.growth()
	tierHP, dmgScale, speedScale := td.HPScale, td.DamageScale, td.SpeedScale
	if k == w.cc.finalKind {
		// The final boss's data is its strength wherever and whenever it comes, so the hero faces the same colossus however far they went, and the power the HUD recommends for it holds.
		mins, tierHP, dmgScale, speedScale = 0, 1, 1, 1
	}
	hp := float64(md.HP*tierHP) * (1 + float64(sp.HPPerMinute*mins))
	dmg := float64(md.Damage*dmgScale) * (1 + float64(sp.DamagePerMinute*mins))
	radius, mass := md.Radius, md.Mass
	if r == rankElite {
		el := &w.data.Events.Elite
		hp *= el.HPScale
		dmg *= el.DamageScale
		radius *= el.SizeScale
		mass *= el.SizeScale
	}
	if climax {
		hp *= float64(w.ch.Climax.HPScale * w.climaxScale(sp.Climax.HPScale, sp.Climax.EvolvedHPScale))
		dmg *= float64(w.ch.Climax.DamageScale * w.climaxScale(sp.Climax.DamageScale, sp.Climax.EvolvedDamageScale))
	}
	if k != w.cc.finalKind {
		if f := w.linger.frac; f > 0 && owner != 0 && owner == w.human {
			ls := w.lingerScales(w.humanPlayer())
			hp *= 1 + float64(ls.hp*f)
			dmg *= 1 + float64(ls.damage*f)
		}
	}
	hp *= hpScale
	mass *= massScale
	id := w.nextMonster
	w.nextMonster++
	m := monster{
		MonsterState: MonsterState{
			ID: id, Kind: k, Tier: tier, Boss: r == rankBoss, Elite: r == rankElite,
			Pos: pos, Prev: pos, Radius: radius,
			HP: hp, MaxHP: hp, Damage: dmg, Speed: float64(md.Speed * speedScale),
			SpawnTick: w.tick, Owner: owner,
		},
		mass:     mass,
		behavior: w.data.c.behaviors[k],
		ghost:    md.Ghost,
		alive:    true,
		wobble:   float64(id%17) * 0.37,
	}
	if m.behavior == behaviorHop {
		m.ModeTicks = int(md.HopInterval*w.t.rate) / 2
	}
	if md.Summon != nil {
		m.summonTicks = w.summonTicks(md.Summon)
	}
	w.monsters = append(w.monsters, m)
	w.emit(Event{Kind: EventSpawn, Target: MonsterRef(id), Pos: pos, Monster: k, Boss: m.Boss, Elite: m.Elite})
	return true
}

// climaxScale returns a climax scale: base plus perEvolved for each weapon the human holds evolved, base without a human.
func (w *World) climaxScale(base, perEvolved float64) float64 {
	h := w.humanPlayer()
	if h == nil {
		return base
	}
	return base + float64(perEvolved*float64(h.EvolvedWeapons()))
}

// nearestPlayer returns the index of the alive player nearest to pos within radius.
func (w *World) nearestPlayer(pos Vec, radius float64) (int, bool) {
	w.buf2 = w.playerHash.QueryCircle(point(pos), float32(radius), w.buf2[:0])
	best, bi := radius*radius, -1
	for _, pj := range w.buf2 {
		p := &w.players[pj]
		if !p.Alive {
			continue
		}
		if d := pos.DistSq(p.Pos); d <= best {
			best, bi = d, int(pj)
		}
	}
	return bi, bi >= 0
}

// chaseTarget returns the index of the player monster m goes for: its owner while the owner is alive within the chase radius (the final boss at any distance), so the swarm spawned for a player comes for that player even past others, otherwise the nearest player within it.
func (w *World) chaseTarget(m *monster) (int, bool) {
	if m.Owner != 0 {
		if oi := w.playerIndex(m.Owner); oi >= 0 {
			// The final boss hunts its owner, the human, wherever they run: the run is won only by facing it.
			if o := &w.players[oi]; o.Alive && !o.removed && (m.Kind == w.cc.finalKind || m.Pos.DistSq(o.Pos) <= w.t.chaseRadius*w.t.chaseRadius) {
				return oi, true
			}
		}
	}
	return w.nearestPlayer(m.Pos, w.t.chaseRadius)
}

// moveMonsters runs every monster's behaviour, soft separation and movement.
func (w *World) moveMonsters() {
	dt := w.t.dt
	cb := &w.data.Combat
	for i := range w.monsters {
		m := &w.monsters[i]
		if !m.alive {
			continue
		}
		md := &w.data.Monsters[m.Kind]
		var dir Vec
		var dist float64
		ti, chasing := w.chaseTarget(m)
		m.Target = 0
		if chasing {
			m.Target = w.players[ti].ID
		}
		if chasing {
			d := w.players[ti].Pos.Sub(m.Pos)
			dist = d.Len()
			if dist > 0 {
				dir = d.Scale(1 / dist)
			}
		} else {
			m.wanderTicks--
			if m.wanderTicks <= 0 {
				x, y := w.aiRand.OnCircle()
				m.wander = Vec{x, y}
				m.wanderTicks = w.aiRand.IntRange(int(w.t.rate), int(3*w.t.rate))
			}
			dir = m.wander
		}
		speed := m.Speed
		if !chasing {
			speed = float64(speed * cb.WanderSpeed)
		}
		switch m.behavior {
		case behaviorChase:
			m.Vel = m.Vel.MoveTowards(dir.Scale(speed), float64(cb.MonsterAccel*dt))
		case behaviorDrift:
			m.wobble = wrapAngle(m.wobble + float64(md.WobbleSpeed*dt))
			s, _ := sincos(m.wobble)
			want := dir.Scale(speed).AddScaled(dir.Perp(), float64(md.Wobble*s))
			m.Vel = m.Vel.MoveTowards(want, float64(cb.MonsterAccel*dt))
		case behaviorHop:
			m.ModeTicks--
			if m.ModeTicks <= 0 {
				m.ModeTicks = max(1, int(md.HopInterval*w.t.rate))
				hop := md.HopSpeed
				if !chasing {
					hop = float64(hop * cb.WanderSpeed)
				}
				m.Vel = dir.Scale(float64(hop * m.Speed / md.Speed))
			} else {
				m.Vel = m.Vel.MoveTowards(Vec{}, float64(cb.MonsterFriction*dt))
			}
		case behaviorCharge:
			w.chargeStep(m, md, dir, dist, chasing, speed)
		}
		if !m.ghost {
			w.separate(i)
		}
		m.Pos = m.Pos.AddScaled(m.Vel, dt)
		if md.Summon != nil {
			w.summonStep(i, md.Summon)
		}
	}
}

// summonTicks is how many steps a summoning monster waits between its summons.
func (w *World) summonTicks(s *SummonData) int { return max(1, int(math.Round(s.Every*w.t.rate))) }

// summonStep counts down monster i's summoning and, when it comes due, calls its ring of monsters around it, turned a little further each time. The monster i stays where it is in w.monsters: the summoned are appended behind it.
func (w *World) summonStep(i int, s *SummonData) {
	m := &w.monsters[i]
	if m.summonTicks--; m.summonTicks > 0 {
		return
	}
	m.summonTicks = w.summonTicks(s)
	base := float64(float64(w.tick)*0.013) + float64(uint64(m.ID)%628)/100
	kind := MonsterKind(w.data.c.summonKinds[m.Kind])
	pos, owner := m.Pos, m.Owner
	w.ringSpawn([]MonsterKind{kind}, pos, base, s.Count, s.Radius, owner)
}

// splitAt splits monster mi, whose health was before ahead of the hit it just took, for each share of its SplitAt the hit took its health down to or past: each time SplitCount monsters of its SplitInto, scattered around it, as a monster without SplitAt splits as it falls.
func (w *World) splitAt(mi int, before float64) {
	at := w.data.Monsters[w.monsters[mi].Kind].SplitAt
	// Spawning appends to w.monsters, so look monster mi up again each time.
	for m := &w.monsters[mi]; m.splits < len(at) && m.HP <= float64(at[m.splits]*m.MaxHP) && before > 0; m = &w.monsters[mi] {
		m.splits++
		w.spawnSplit(m.Kind, m.ID, m.Pos, m.Owner, m.splits)
	}
}

// spawnSplit spawns what a monster of kind k, id, splits into at pos for owner, turned by turn so successive splits of one monster scatter differently.
func (w *World) spawnSplit(k MonsterKind, id MonsterID, pos Vec, owner PlayerID, turn int) {
	sk := w.data.c.splitKinds[k]
	n := w.data.Monsters[k].SplitCount
	for i := 0; i < n; i++ {
		off, _ := itemOffset(float64(id%7)+float64(turn)*0.7, i, n, w.data.Spawning.SplitScatter)
		w.spawnMonster(MonsterKind(sk), pos.Add(off), rankNormal, owner)
	}
}

// chargeStep walks, winds up, then dashes along the wind-up direction.
func (w *World) chargeStep(m *monster, md *MonsterData, dir Vec, dist float64, chasing bool, speed float64) {
	cb := &w.data.Combat
	dt := w.t.dt
	if m.cooldown > 0 {
		m.cooldown--
	}
	switch m.Mode {
	case ModeWalk:
		m.Vel = m.Vel.MoveTowards(dir.Scale(speed), float64(cb.MonsterAccel*dt))
		if chasing && dist <= md.ChargeRange && m.cooldown == 0 {
			m.Mode = ModeWindup
			m.ModeTicks = max(1, int(md.Windup*w.t.rate))
			m.Aim = dir
		}
	case ModeWindup:
		m.Vel = m.Vel.MoveTowards(Vec{}, float64(cb.MonsterFriction*dt))
		m.ModeTicks--
		if m.ModeTicks <= 0 {
			m.Mode = ModeCharge
			m.ModeTicks = max(1, int(md.ChargeSeconds*w.t.rate))
			m.Vel = m.Aim.Scale(float64(md.ChargeSpeed * m.Speed / md.Speed))
		}
	case ModeCharge:
		m.ModeTicks--
		if m.ModeTicks <= 0 {
			m.Mode = ModeWalk
			m.cooldown = max(1, int(md.ChargeCooldown*w.t.rate))
		}
	}
}

// separate pushes monster i out of its non-ghost neighbours, softly, so swarms look like a squishy crowd.
func (w *World) separate(i int) {
	m := &w.monsters[i]
	k := w.data.Combat.Separation
	w.buf2 = w.monsterHash.QueryCircle(point(m.Pos), float32(m.Radius), w.buf2[:0])
	n := 0
	for _, j := range w.buf2 {
		if int(j) == i {
			continue
		}
		o := &w.monsters[j]
		if !o.alive || o.ghost {
			continue
		}
		d := m.Pos.Sub(o.Pos)
		dist := d.Len()
		overlap := m.Radius + o.Radius - dist
		if overlap <= 0 {
			continue
		}
		dir := Vec{1, 0}
		if dist > 0 {
			dir = d.Scale(1 / dist)
		} else if m.ID < o.ID {
			dir = Vec{-1, 0}
		}
		m.Pos = m.Pos.AddScaled(dir, float64(overlap*k))
		n++
		if n >= w.data.Combat.MaxNeighbours {
			break
		}
	}
}

// contactScale is what monster contact damage is scaled by now: combat.earlyContact.scale for its first holdSeconds of the run, rising evenly to 1 over its rampSeconds.
func (w *World) contactScale() float64 {
	if w.tick >= w.t.earlyEnd {
		return 1
	}
	s := w.data.Combat.EarlyContact.Scale
	if w.tick <= w.t.earlyHold {
		return s
	}
	return s + (1-s)*float64(w.tick-w.t.earlyHold)/float64(w.t.earlyEnd-w.t.earlyHold)
}

// contacts lets monsters touching a player hurt it and keeps them out of the player's body.
func (w *World) contacts() {
	cb := &w.data.Combat
	for pi := range w.players {
		p := &w.players[pi]
		if !p.Alive {
			continue
		}
		w.buf = w.monsterHash.QueryCircle(point(p.Pos), float32(p.Radius), w.buf[:0])
		for _, mi := range w.buf {
			m := &w.monsters[mi]
			if !m.alive {
				continue
			}
			d := m.Pos.Sub(p.Pos)
			dist := d.Len()
			rr := p.Radius + m.Radius
			if dist >= rr {
				continue
			}
			n := Vec{0, 1}
			if dist > 0 {
				n = d.Scale(1 / dist)
			}
			m.Pos = p.Pos.AddScaled(n, rr)
			if m.contactTicks > 0 || p.InvulnTicks > 0 || !p.Alive || m.Damage <= 0 {
				continue
			}
			m.contactTicks = w.t.contact
			w.hitPlayer(pi, m.Damage*w.contactScale(), nil, 0, cb.ContactKnockback, m.Boss, m.Pos, m.ID)
		}
	}
}

// killMonster defeats monster mi: credit, loot and the boss split.
func (w *World) killMonster(mi int, src *player) {
	m := &w.monsters[mi]
	m.alive = false
	m.HP = 0
	pos, kind, boss, elite, id, owner, tier := m.Pos, m.Kind, m.Boss, m.Elite, m.ID, m.Owner, m.Tier
	if src != nil {
		src.Kills++
		// A human's timeline bosses and elites earn starlight at the run's end; the final boss is the clear's, and a hunter the linger sent earns nothing.
		switch {
		case src.Bot:
		case boss && kind != w.cc.finalKind:
			src.BossKills++
		case elite && !m.hunter:
			src.EliteKills++
		}
	}
	ev := Event{Kind: EventKill, Target: MonsterRef(id), Pos: pos, Monster: kind, Boss: boss, Elite: elite}
	if src != nil {
		ev.Source = src.ID
	}
	w.emit(ev)
	w.dropLoot(w.data.Monsters[kind].Loot, pos)
	if elite && !m.hunter {
		w.dropLoot(w.data.Events.Elite.Loot, pos)
	}
	if elite {
		w.guardFell(id, src)
		w.objectiveEvent(ObjectiveElite, tier, src)
	}
	if kind == w.cc.finalKind {
		w.winRun(id, pos, src)
	}
	// A monster with SplitAt has split as its health fell (splitAt); the others split as they fall.
	if w.data.c.splitKinds[kind] >= 0 && len(w.data.Monsters[kind].SplitAt) == 0 {
		w.spawnSplit(kind, id, pos, owner, 0)
	}
}

// winRun wins the run as the final boss (id) falls at pos while the human stands: it emits EventVictory and dispels every other monster, each with a kill no one is credited for, dropping nothing.
func (w *World) winRun(id MonsterID, pos Vec, src *player) {
	h := w.humanPlayer()
	if w.won || h == nil {
		return
	}
	w.won = true
	w.recordRank(w.playerIndex(h.ID))
	ev := Event{Kind: EventVictory, Target: PlayerRef(h.ID), Pos: pos, Monster: w.cc.finalKind, Boss: true}
	if src != nil {
		ev.Source = src.ID
	}
	w.emit(ev)
	for i := range w.monsters {
		m := &w.monsters[i]
		if !m.alive || m.ID == id {
			continue
		}
		m.alive = false
		m.HP = 0
		w.emit(Event{Kind: EventKill, Target: MonsterRef(m.ID), Pos: m.Pos, Monster: m.Kind, Boss: m.Boss, Elite: m.Elite})
	}
}

// liveCap returns the cap at the current time on the human's own monsters, those spawned around its camera and by the timeline (see humanMonsters).
func (w *World) liveCap() int {
	sp := &w.data.Spawning
	c := sp.CapStart + int(math.Floor(float64(sp.CapPerMinute*w.growth())))
	return min(c, w.capCeiling())
}

// capCeiling is the most the live cap rises to: spawning.capMax, and spawning.climax.capMax once the climax has begun.
func (w *World) capCeiling() int {
	if w.climax {
		return w.data.Spawning.Climax.CapMax
	}
	return w.data.Spawning.CapMax
}

// LiveCap returns the current cap on monsters spawned around the human.
func (w *World) LiveCap() int { return w.liveCap() }

// humanMonsters counts the alive monsters the live cap holds: those owned by the human h, landmark monsters aside. The local spawns around far bots have their own cap, spawning.local.cap, so bots far away take nothing from the swarm around the human.
func (w *World) humanMonsters(h *player) int {
	n := 0
	for i := range w.monsters {
		if m := &w.monsters[i]; m.alive && !m.extra && m.Owner == h.ID {
			n++
		}
	}
	return n
}

// viewRect returns a camera rectangle of the current view size centred on c.
func (w *World) viewRect(c Vec) spawn.Rect {
	return spawn.Rect{
		Min: spawn.Vec2{X: c.X - w.t.viewHalfW, Y: c.Y - w.t.viewHalfH},
		Max: spawn.Vec2{X: c.X + w.t.viewHalfW, Y: c.Y + w.t.viewHalfH},
	}
}

// enterTier makes tier t's director the active one. Only the active director is stepped, and its waves follow match time, so on entry its clock jumps to the current time and every spawn that came due while the human was elsewhere is skipped instead of arriving all at once.
func (w *World) enterTier(t int) {
	w.spawnTier = t
	e := float64(w.tick-1) * w.t.dt
	if e <= 0 {
		return
	}
	dir := w.directors[t]
	st := dir.State()
	st.Elapsed = e
	dir.SetState(st)
	dir.SkipDue()
}

// spawnMonsters runs the director of the human's tier, the event timeline and the local spawns around far bots until the run's length has passed; then every spawn stops, any boss still on its way is called off, and the final boss appears near the human, once.
func (w *World) spawnMonsters() {
	h := w.humanPlayer()
	if w.tick >= w.t.runLength {
		w.warnings = w.warnings[:0]
		if !w.finalSpawned && h != nil {
			centre := h.Pos.Add(w.viewOffset)
			p := spawn.RingPosition(w.eventRand, spawn.Vec2{X: centre.X, Y: centre.Y}, w.viewRect(centre), w.data.Events.RingMargin)
			// A world full of monsters tries again next tick.
			w.finalSpawned = w.spawnMonster(w.cc.finalKind, Vec{p.X, p.Y}, rankBoss, h.ID)
		}
		return
	}
	if h != nil {
		tier := w.TierAt(h.Pos)
		if tier != w.spawnTier {
			w.enterTier(tier)
		}
		centre := h.Pos.Add(w.viewOffset)
		view := w.viewRect(centre)
		target := spawn.Vec2{X: centre.X, Y: centre.Y}
		dir := w.directors[tier]
		// The cap rises with match time; the director's per-step limit (set in New) spreads a refill over several ticks while the rest stays due.
		limit, alive := w.liveCap(), w.humanMonsters(h)
		if limit < 1 {
			// SetMaxLive(0) restores the document's maxLive, so a closed cap is a cap of one that is already full.
			limit, alive = 1, max(alive, 1)
		}
		if alive >= limit {
			// A full swarm banks nothing: spawns that come due while it is full are dropped, so when room opens it goes to what the current waves send, not to a backlog of the earliest ones, and the mix keeps changing late in the run.
			dir.SkipDue()
		}
		dir.SetMaxLive(limit)
		dir.SetLive(alive)
		w.spawnBuf = dir.AppendStep(w.spawnBuf[:0], w.t.dt, w.spawnRect(centre), target)
		for _, s := range w.spawnBuf {
			k, ok := w.data.c.monsterIndex[s.Enemy]
			if ok {
				w.spawnScaled(k, Vec{s.Position.X, s.Position.Y}, rankNormal, h.ID, 1, 1, true)
			}
		}
		w.runTimeline(h, centre, view)
	}
	w.localSpawns(h)
}

// runTimeline fires the timeline's entries that have come due and lands the bosses whose warning has run out, around the human h whose camera, centred on centre, shows view.
func (w *World) runTimeline(h *player, centre Vec, view spawn.Rect) {
	c := w.cc
	target := spawn.Vec2{X: centre.X, Y: centre.Y}
	margin := w.data.Events.RingMargin
	for w.eventNext < len(c.schedule) {
		e := &c.timeline[c.schedule[w.eventNext]]
		if w.tick < int64(math.Round(e.fire*w.t.rate)) {
			break
		}
		w.eventNext++
		switch e.kind {
		case EventHorde:
			// The horde closes in from every side: a ring around the whole camera, at an angle of its own each time.
			r := math.Sqrt(float64(w.t.viewHalfW*w.t.viewHalfW)+float64(w.t.viewHalfH*w.t.viewHalfH)) + margin
			base := float64(w.eventRand.Float64() * twoPi)
			for i := range e.count {
				off, _ := itemOffset(base, i, e.count, r)
				w.spawnScaled(e.monster, centre.Add(off), rankNormal, h.ID, 1, 1, true)
			}
		case EventElite:
			for range e.count {
				p := spawn.RingPosition(w.eventRand, target, view, margin)
				w.spawnScaled(e.monster, Vec{p.X, p.Y}, rankElite, h.ID, 1, e.massScale, true)
			}
		case EventBoss:
			// The boss's place is chosen as its warning starts, so the rune on the ground there tells the truth.
			p := spawn.RingPosition(w.eventRand, target, view, margin)
			wn := WarningState{Monster: e.monster, Pos: Vec{p.X, p.Y}, Start: w.tick, Tick: w.tick + int64(math.Round(w.data.Events.WarnSeconds*w.t.rate)), hpScale: e.hpScale}
			w.warnings = append(w.warnings, wn)
			w.emit(Event{Kind: EventWarning, Target: PlayerRef(h.ID), Pos: wn.Pos, Monster: e.monster, Boss: true})
		case EventClimax:
			w.climax = true
			w.emit(Event{Kind: EventClimaxBegin, Target: PlayerRef(h.ID), Pos: h.Pos})
		case EventArmory:
			// Every student, bots included, plays by the same rules.
			for pi := range w.players {
				if p := &w.players[pi]; p.Alive && p.NumWeapons < e.count {
					w.armoryOffer(p)
				}
			}
		}
	}
	n := 0
	for _, wn := range w.warnings {
		// A world full of monsters keeps the warning and tries again next tick.
		if w.tick >= wn.Tick && w.spawnScaled(wn.Monster, wn.Pos, rankBoss, h.ID, wn.hpScale, 1, true) {
			continue
		}
		w.warnings[n] = wn
		n++
	}
	w.warnings = w.warnings[:n]
}

// localSpawns gives bots far from the human a light trickle of monsters of their own tier, up to spawning.local.cap around each. They never take the room in the world the human's swarm may still need: while the world could not also hold the human's monsters up to spawning.capMax, no bot gets a local spawn.
func (w *World) localSpawns(h *player) {
	l := &w.data.Spawning.Local
	if l.Cap == 0 {
		return
	}
	room := cap(w.monsters)
	if h != nil {
		room -= max(0, w.capCeiling()-w.humanMonsters(h))
	}
	for pi := range w.players {
		p := &w.players[pi]
		if !p.Alive || !p.Bot {
			continue
		}
		if h != nil && h.Pos.DistSq(p.Pos) < l.Distance*l.Distance {
			continue
		}
		p.localTicks--
		if p.localTicks > 0 {
			continue
		}
		p.localTicks = max(1, w.t.localInterval)
		w.buf = w.monsterHash.QueryCircle(point(p.Pos), float32(l.Radius), w.buf[:0])
		near := 0
		for _, mi := range w.buf {
			if w.monsters[mi].alive {
				near++
			}
		}
		if near >= l.Cap || len(w.monsters) >= room {
			continue
		}
		local := w.cc.tierLocal[w.TierAt(p.Pos)]
		k := local[w.localRand.Intn(len(local))]
		pos := spawn.RingPosition(w.localRand, spawn.Vec2{X: p.Pos.X, Y: p.Pos.Y}, w.viewRect(p.Pos), l.RingMargin)
		w.spawnMonster(k, Vec{pos.X, pos.Y}, rankNormal, p.ID)
	}
}

// despawnMonsters silently removes monsters far from every player, checking a slice of them each tick. The final boss stays: it is the run's end.
func (w *World) despawnMonsters() {
	every := int64(w.data.Spawning.DespawnCheckTicks)
	r := w.data.Combat.DespawnDistance
	for i := range w.monsters {
		m := &w.monsters[i]
		if !m.alive || m.Kind == w.cc.finalKind || (int64(m.ID)+w.tick)%every != 0 {
			continue
		}
		if _, ok := w.nearestPlayer(m.Pos, r); !ok {
			m.alive = false
		}
	}
}
