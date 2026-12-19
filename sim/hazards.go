package sim

import (
	"math"

	"github.com/nsgo-dev/nsgo-game/pkg/spawn"
)

// The hazards make standing still a losing plan once a build has formed: the sigils fall on every player and must be stepped out of, and a human who stays in one place makes the swarm angrier and draws hunters (Data.Hazards).

// lingerState is how long the human has stayed in one place (Data.Hazards.Linger).
type lingerState struct {
	// anchor is the place the human lingers at, drifting towards it; anchored is set once it has been placed.
	anchor   Vec
	anchored bool
	// secs is the linger time in seconds, at most fullSeconds; frac its fraction from graceSeconds to fullSeconds.
	secs, frac float64
	// full counts the steps frac has been 1; hunter counts down the steps to the next hunter while it is.
	full, hunter int64
	// trail holds where the human was once a second, the sample n at trail[n % trailLen]; trailN counts the samples taken.
	trail  [MaxTrail]Vec
	trailN int64
}

// returns reports whether pos lies within radius of a sample of the trail at least trailReturn samples old.
func (ls *lingerState) returns(pos Vec, radius float64, trailLen, trailReturn int64) bool {
	for n := max(0, ls.trailN-trailLen); n < ls.trailN-trailReturn; n++ {
		if pos.DistSq(ls.trail[n%trailLen]) <= radius*radius {
			return true
		}
	}
	return false
}

// sigilStep returns the step of the sigils' curve in force now, and false before the first.
func (w *World) sigilStep() (SigilStep, bool) {
	curve := w.data.Hazards.Sigils.Curve
	now := w.Seconds()
	for i := len(curve) - 1; i >= 0; i-- {
		if now >= curve[i].At {
			return curve[i], true
		}
	}
	return SigilStep{}, false
}

// updateSigils bursts the sigils whose warning has run out and lets a volley fall on every live player whose turn it is. The human's first volley falls as the curve's first step begins, a bot's a seeded part of an interval after the bot first meets the bombardment, so the volleys of a crowd do not all land at once. Once the run's length has passed, or the run is won, no sigil falls and those on the ground fade.
func (w *World) updateSigils() {
	if w.tick >= w.t.runLength || w.won {
		w.hazards = w.hazards[:0]
		return
	}
	n := 0
	for _, hz := range w.hazards {
		if w.tick >= hz.Tick {
			w.burst(hz)
			continue
		}
		w.hazards[n] = hz
		n++
	}
	w.hazards = w.hazards[:n]
	step, ok := w.sigilStep()
	if !ok {
		return
	}
	interval := max(1, int64(math.Round(float64(step.Interval*w.t.rate))))
	for pi := range w.players {
		p := &w.players[pi]
		if !p.Alive {
			continue
		}
		if p.sigilNext == 0 {
			p.sigilNext = w.tick
			if p.ID != w.human {
				p.sigilNext += 1 + int64(w.hazardRand.Intn(int(interval)))
			}
		}
		if w.tick < p.sigilNext {
			continue
		}
		p.sigilNext = w.tick + interval
		w.volley(p, step.Count)
	}
}

// volley lets count sigils fall for player p: on it, where its velocity takes it in leadSeconds, and at a seeded spot within scatter of it. The storage is sized from the curve so that it never fills (compileHazards); should it, it grows rather than turn a sigil away.
func (w *World) volley(p *player, count int) {
	sg := &w.data.Hazards.Sigils
	mins := max(0, w.minutes()-sg.StartSeconds/60)
	dmg := float64(sg.Damage * (1 + float64(sg.DamagePerMinute*mins)))
	for i := range count {
		pos := p.Pos
		switch i {
		case 1:
			pos = p.Pos.AddScaled(p.Vel, sg.LeadSeconds)
		case 2:
			x, y := w.hazardRand.OnCircle()
			pos = p.Pos.AddScaled(Vec{x, y}, float64(sg.Scatter*math.Sqrt(w.hazardRand.Float64())))
		}
		hz := HazardState{Pos: pos, Radius: sg.Radius, Start: w.tick, Tick: w.tick + w.t.sigilWarn, Target: p.ID, Damage: dmg}
		w.hazards = append(w.hazards, hz)
		w.emit(Event{Kind: EventSigil, Target: PlayerRef(p.ID), Pos: pos})
	}
}

// burst sets off sigil hz: every live player whose body reaches within its radius, whoever it fell for, takes its damage (the human more the longer it lingers), unless spawn protection covers it. Monsters are not hurt.
func (w *World) burst(hz HazardState) {
	sg := &w.data.Hazards.Sigils
	w.emit(Event{Kind: EventBurst, Target: PlayerRef(hz.Target), Pos: hz.Pos})
	w.buf = w.playerHash.QueryCircle(point(hz.Pos), float32(hz.Radius), w.buf[:0])
	for _, pj := range w.buf {
		p := &w.players[pj]
		rr := hz.Radius + p.Radius
		if !p.Alive || p.InvulnTicks > 0 || p.Pos.DistSq(hz.Pos) > rr*rr {
			continue
		}
		dmg := hz.Damage
		if p.ID == w.human {
			dmg = float64(dmg * (1 + float64(w.lingerScales(p).sigil*w.linger.frac)))
		}
		w.hitPlayer(int(pj), dmg, nil, 0, sg.Knockback, true, hz.Pos, 0)
		// A fall to a sigil names it, so the result says what felled the hero.
		if !p.Alive {
			p.KilledBy = Killer{Kind: RefSigil}
		}
	}
}

// updateLinger tracks how long the human stays in one place, near the drifting anchor or back over its own trail, and sends the hunters (Data.Hazards.Linger). It rests before the linger's start, once the run's length has passed and once the run is won.
func (w *World) updateLinger() {
	l := &w.data.Hazards.Linger
	ls := &w.linger
	h := w.humanPlayer()
	if h == nil || w.tick < w.t.lingerStart || w.tick >= w.t.runLength || w.won {
		ls.frac, ls.full, ls.hunter = 0, 0, 0
		return
	}
	if !ls.anchored {
		ls.anchor, ls.anchored = h.Pos, true
	}
	ls.anchor = ls.anchor.Lerp(h.Pos, w.t.anchorPull)
	if (w.tick-w.t.lingerStart)%w.t.trailEvery == 0 {
		ls.trail[ls.trailN%w.t.trailLen] = h.Pos
		ls.trailN++
	}
	dt := w.t.dt
	switch {
	case w.onLandmark(h):
		// An altar is held and a vault's guard fought on purpose, and they are the pressure there.
	case h.Pos.DistSq(ls.anchor) <= l.Radius*l.Radius, ls.returns(h.Pos, l.Radius, w.t.trailLen, w.t.trailReturn):
		// Staying near the anchor, or walking round in a loop back over its own trail, is staying in one place.
		ls.secs = min(ls.secs+dt, l.FullSeconds)
	default:
		ls.secs = max(0, ls.secs-float64(l.Decay*dt))
	}
	ls.frac = clamp((ls.secs-l.GraceSeconds)/(l.FullSeconds-l.GraceSeconds), 0, 1)
	if ls.frac < 1 {
		ls.full, ls.hunter = 0, 0
		return
	}
	ls.full++
	if w.tick < w.t.hunterStart || ls.full < w.t.hunterAfter {
		return
	}
	if ls.hunter > 0 {
		ls.hunter--
		return
	}
	centre := h.Pos.Add(w.viewOffset)
	p := spawn.RingPosition(w.hazardRand, spawn.Vec2{X: centre.X, Y: centre.Y}, w.spawnRect(centre), w.data.Events.RingMargin)
	// A world full of monsters tries again next step.
	if w.spawnScaled(w.data.c.hunterKind, Vec{p.X, p.Y}, rankElite, h.ID, 1, l.HunterMassScale, true) {
		w.monsters[len(w.monsters)-1].hunter = true
		ls.hunter = w.lingerScales(h).hunterEvery - 1
	}
}

// lingerScale is the linger's pressure on a human (LingerData): the health, damage and sigil scales at a full linger, and the ticks between hunters.
type lingerScale struct {
	hp, damage, sigil float64
	hunterEvery       int64
}

// lingerScales returns the linger's pressure on human h, which grows with each weapon it holds evolved.
func (w *World) lingerScales(h *player) lingerScale {
	l := &w.data.Hazards.Linger
	if h == nil {
		return lingerScale{l.HPScale, l.DamageScale, l.SigilDamageScale, w.t.hunterEvery}
	}
	n := float64(h.EvolvedWeapons())
	ls := lingerScale{
		hp:     l.HPScale + float64(l.EvolvedHPScale*n),
		damage: l.DamageScale + float64(l.EvolvedDamageScale*n),
		sigil:  l.SigilDamageScale + float64(l.EvolvedSigilDamageScale*n),
	}
	ls.hunterEvery = max(1, int64(math.Round(float64(w.t.rate*l.HunterEvery)/(1+float64(l.EvolvedHunterRate*n)))))
	return ls
}

// onLandmark reports whether player p holds a star altar or fights the guard it woke at a vault, within the vault's wake radius twice over.
func (w *World) onLandmark(p *player) bool {
	reach := 2 * w.data.Landmarks.Vault.WakeRadius
	for i := range w.landmarks {
		l := &w.landmarks[i]
		if l.Phase != LandmarkActive {
			continue
		}
		if l.Kind == LandmarkAltar && l.Holder == p.ID {
			return true
		}
		if l.Kind != LandmarkVault || p.Pos.DistSq(l.Pos) > reach*reach {
			continue
		}
		for j := range w.monsters {
			if m := &w.monsters[j]; m.ID == l.Guard && m.alive && m.Owner == p.ID {
				return true
			}
		}
	}
	return false
}

// spawnRect returns the rectangle the swarm spawns around, centred on centre: the camera, drawn in by the linger's ringPull while the human lingers, so the swarm arrives sooner and in bursts.
func (w *World) spawnRect(centre Vec) spawn.Rect {
	k := 1 - float64(w.data.Hazards.Linger.RingPull*w.linger.frac)
	hw, hh := float64(w.t.viewHalfW*k), float64(w.t.viewHalfH*k)
	return spawn.Rect{
		Min: spawn.Vec2{X: centre.X - hw, Y: centre.Y - hh},
		Max: spawn.Vec2{X: centre.X + hw, Y: centre.Y + hh},
	}
}

// Linger returns the human's linger fraction, from 0 while it keeps moving on to new ground to 1 once it has stayed in one place, or circled back over its own trail, for Data.Hazards.Linger.FullSeconds.
func (w *World) Linger() float64 { return w.linger.frac }

// Climax reports whether the run's climax (EventClimaxBegin) has begun.
func (w *World) Climax() bool { return w.climax }
