package sim

import (
	"math"
	"slices"

	"github.com/nsgo-dev/nsgo-game/pkg/random"
)

// botSpec draws a bot's name, skin, tint, personality and a weapon set worth about power levels from the bot stream, evolving at most maxEvolved of its weapons. The bot plays by the rules the human does: its skin is never the human's, its set always holds its character's weapon, plays with its character's trait (by its skin) and gets the human's upgrades (MetaBonus).
func (w *World) botSpec(pos Vec, power, maxEvolved int) PlayerSpec {
	b := &w.data.Bots
	r := w.botRand
	var meta MetaBonus
	skins := b.Skins
	if h := w.playerByID(w.human); h != nil {
		meta = h.Meta
		if i := slices.Index(skins, h.Skin); i >= 0 && len(skins) > 1 {
			skins = slices.Delete(slices.Clone(skins), i, i+1)
		}
	}
	spec := PlayerSpec{
		Name:        w.freeName(),
		Skin:        skins[r.Intn(len(skins))],
		Tint:        r.Intn(b.Tints),
		Bot:         true,
		Personality: r.Intn(len(b.Personalities)),
		Pos:         pos,
		Meta:        meta,
	}
	maxW := min(int(NumWeaponKinds), w.data.Player.MaxWeapons)
	evolved := EvolvedLevel - MaxLevel
	power = max(power, 1)
	n := min(max(1+(power-1)/b.PowerPerWeapon, 1), maxW, power)
	var kinds [NumWeaponKinds]WeaponKind
	for i := range kinds {
		kinds[i] = WeaponKind(i)
	}
	random.Shuffle(r, kinds[:])
	// The set always holds the character's own weapon, as the human's does: when the draw left it out, it takes the first place. A set that drew it keeps the draw's order, so a bot's evolutions, which follow the set's order, do not always start from its signature weapon.
	if sig, ok := w.data.Signature(spec.Skin); ok {
		if i := slices.Index(kinds[:], sig); i >= n {
			kinds[0], kinds[i] = kinds[i], kinds[0]
		}
	}
	var set [MaxWeapons]WeaponState
	for i := 0; i < n; i++ {
		set[i] = WeaponState{Kind: kinds[i], Level: 1}
	}
	// A large PowerPerWeapon can leave fewer weapons than the power needs; the set cannot hold more than n*MaxLevel levels before it evolves.
	rem := min(power, n*MaxLevel) - n
	for ; rem > 0; rem-- {
		s := r.Intn(n)
		for set[s].Level >= MaxLevel {
			s = (s + 1) % n
		}
		set[s].Level++
	}
	// Power beyond a full set evolves its weapons, in the set's order and at most maxEvolved of them, each with the stacks of its catalyst its evolution needs, as a student who earned the evolution holds them.
	for s, extra, left := 0, power-n*MaxLevel, maxEvolved; s < n && extra >= evolved && left > 0; s++ {
		cat, need, ok := w.data.Catalyst(set[s].Kind)
		if !ok {
			continue
		}
		set[s].Evolved = true
		extra -= evolved
		left--
		if bk, ok := cat.Boost(); ok {
			spec.Boosts[bk] = max(spec.Boosts[bk], need)
		} else if pk, ok := cat.Passive(); ok {
			spec.Passives[pk] = max(spec.Passives[pk], need)
		}
	}
	spec.Weapons = set[:n]
	return spec
}

// freeName returns a generated name no living player uses, starting from a random point in the name pool.
func (w *World) freeName() string {
	names := w.data.c.names
	start := w.botRand.Intn(len(names))
	for i := 0; i < len(names); i++ {
		n := names[(start+i)%len(names)]
		used := false
		for pi := range w.players {
			if w.players[pi].Name == n && !w.players[pi].removed {
				used = true
				break
			}
		}
		if !used {
			return n
		}
	}
	return names[start]
}

// botPower returns the power of a new bot: the human's power ±jitter plus a bonus for the local tier.
func (w *World) botPower(humanPower, tier int) int {
	b := &w.data.Bots
	f := w.botRand.Range(1-b.PowerJitter, 1+b.PowerJitter)
	return int(math.Round(float64(float64(humanPower)*f))) + tier*b.TierPower
}

// updateBots keeps Data.Bots.Target bots around the human: bots left beyond KeepRadius are removed, and every missing bot is replaced after ReplaceSeconds by one spawned SpawnMin–SpawnMax from the human, outside the camera.
func (w *World) updateBots() {
	if !w.autoBots {
		return
	}
	b := &w.data.Bots
	h := w.humanPlayer()
	if h != nil {
		for i := range w.players {
			p := &w.players[i]
			if p.Bot && p.Alive && h.Pos.DistSq(p.Pos) > w.t.keepSq {
				p.removed = true
			}
		}
	}
	bots := 0
	for i := range w.players {
		p := &w.players[i]
		if p.Bot && p.Alive && !p.removed {
			bots++
		}
	}
	for bots+len(w.botQueue) < b.Target {
		w.queueBot(w.tick + w.t.botReplace)
	}
	if h == nil {
		return
	}
	for len(w.botQueue) > 0 && w.botQueue[0] <= w.tick && bots < b.Target {
		copy(w.botQueue, w.botQueue[1:])
		w.botQueue = w.botQueue[:len(w.botQueue)-1]
		x, y := w.botRand.OnCircle()
		dist := w.botRand.Range(b.SpawnMin, b.SpawnMax)
		pos := h.Pos.AddScaled(Vec{x, y}, dist)
		// A bot evolves no more weapons than the human holds evolved, so the students it meets keep to its stage of the run however its power rolls.
		spec := w.botSpec(pos, w.botPower(h.Power, w.TierAt(pos)), h.EvolvedWeapons())
		if w.AddPlayer(spec) == 0 {
			break
		}
		bots++
	}
}

// queueBot schedules a bot spawn at tick at, keeping the queue sorted so a replacement is not held up behind the staggered opening spawns.
func (w *World) queueBot(at int64) {
	i := len(w.botQueue)
	for i > 0 && w.botQueue[i-1] > at {
		i--
	}
	w.botQueue = append(w.botQueue, 0)
	copy(w.botQueue[i+1:], w.botQueue[i:])
	w.botQueue[i] = at
}
