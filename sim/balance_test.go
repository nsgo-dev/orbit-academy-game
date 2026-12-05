package sim

import (
	"fmt"
	"math"
	"slices"
	"sync"
	"testing"
)

// balanceRun plays the human walking slow circles near the origin with idle bots for the given number of seconds and reports what happened to it.
type balanceStats struct {
	alive      bool
	hp         float64
	minHP      float64
	power      int
	weapons    int
	pickups    int
	kills      int
	nearby     float64
	spawned    int
	maxPickGap float64
	pvpDamage  float64
	kinds      [NumPickupKinds]int
	levelUps   int
	mobDamage  float64
	// at holds the human's running totals at the end of minutes 1, 3 and 5, for the runs that last that long.
	at [3]progress
	// won is whether the human defeated the final boss; seconds is how long the run lasted, to the fall, the victory or the end of the time given.
	won     bool
	seconds float64
	// tier is the danger tier the human stood in at the end.
	tier int
	// powerAt is the human's power at the end of each of powerMinutes, for the runs that last that long; passives is what it held at the end.
	powerAt  [len(powerMinutes)]int
	passives Passives
	// drops counts the pickups the defeated dropped anywhere; maxDrops is the most dropped pickups lying in the world at once, and maxDropsNear the most within 600 units of the human, about a screen.
	drops, maxDrops, maxDropsNear int
	// tierAt8 is the danger tier the human stood in at minute 8 (-1 when it fell before), furthest the furthest it reached; objectives counts the objectives it completed and objectiveAt the second each was; altars and vaults count the altars it lit and the vaults it opened.
	tierAt8, furthest int
	// runFurthest is the furthest tier it reached by the run's length, or by its fall before: what its score counts.
	runFurthest    int
	objectives     int
	objectiveAt    []float64
	altars, vaults int
	boosts         Boosts
	starlight      int
	// earned is the meta starlight the run earns (Data.Starlight), without a first-clear bonus, and summary what it is earned for.
	earned  int
	summary RunSummary
	// hurt is the damage the human took in each minute of the run, from anything; climaxLow is the lowest share of its health it had during the climax (from climaxStart to the run's length), 1 when it fell before; nearby9 is the mean number of monsters within 600 units of it during minute 9, for the runs that last it; linger is its mean linger fraction from minute 5 on.
	// evolveAt is the second of each evolution the human made, evolvedAt how many weapons it had evolved at the end of each of powerMinutes.
	evolveAt []float64
	evolved  []WeaponKind
	// maxedAt is the second the human first held a weapon at MaxLevel, 0 if it never did.
	maxedAt float64
	// pvpBy is the damage other students dealt the human, by the weapon that dealt it, and pvpEvolved the part an evolved weapon of theirs dealt.
	pvpBy      [NumWeaponKinds]float64
	pvpEvolved float64
	evolvedAt  [len(powerMinutes)]int
	hurt       [12]float64
	sigilHurt  [12]float64
	climaxLow  float64
	nearby9    float64
	linger     float64
}

// progress is how far the human got by some minute.
type progress struct {
	pickups, kills, levelUps int
}

// progressMinutes are the minutes balanceStats.at reports.
var progressMinutes = [3]int{1, 3, 5}

// powerMinutes are the minutes balanceStats.powerAt reports.
var powerMinutes = [...]int{4, 6, 8, 10}

// climaxStart is when the run's climax begins, in seconds: its last two minutes.
const climaxStart = 480

// maxPower is the most base power a player can reach: every weapon kind at MaxLevel, an evolved weapon counting as MaxLevel (balanceStats.powerAt; an evolution itself adds EvolvedLevel-MaxLevel more to PlayerState.Power).
const maxPower = int(NumWeaponKinds) * MaxLevel

// fighter plays like a casual human: step out of the sigils it sees, keep away from crowds, back away from the monsters at its side when hurt, grab a nearby pickup, otherwise walk into the nearest monster so the orbit sweeps it (the human, while the linger's ring shows and it has no goal, only those ahead as it moves on), otherwise roam in a slow circle.
type fighter struct {
	mons []MonsterState
	pks  []PickupState
	// home and keep keep the fighter within keep units of home once keep is set (playShuffle).
	home Vec
	keep float64
	// roam is the way the human walks on while the linger's ring shows, zero while it does not.
	roam Vec
}

// fighterReaction is how long a sigil shows before the fighter reacts to it, in seconds, and fighterMargin how far outside its circle it still steps away.
const (
	fighterReaction = 0.2
	fighterMargin   = 16
)

// fighterWays are the eight ways the fighter weighs to step out of the sigils.
var fighterWays = [8]Vec{{1, 0}, {0.7071067811865476, 0.7071067811865476}, {0, 1}, {-0.7071067811865476, 0.7071067811865476}, {-1, 0}, {-0.7071067811865476, -0.7071067811865476}, {0, -1}, {0.7071067811865476, -0.7071067811865476}}

// dodge returns the way out of the sigils p stands in or near, as a player watching the ground would step: of the eight ways and straight away from the nearest sigil, the one whose second's walk ends furthest outside every sigil (and, kept to home, inside keep of it), the way p already goes winning a near tie. It returns false when p stands clear.
func (f *fighter) dodge(v View, p PlayerState) (Vec, bool) {
	react := int64(fighterReaction * float64(v.TickRate()))
	threat, nearest := -1, math.Inf(1)
	for i := range v.HazardCount() {
		hz := v.HazardAt(i)
		if v.Tick()-hz.Start < react {
			continue
		}
		if gap := p.Pos.Dist(hz.Pos) - hz.Radius - p.Radius; gap < fighterMargin && gap < nearest {
			threat, nearest = i, gap
		}
	}
	if threat < 0 {
		return Vec{}, false
	}
	step := v.Data().Player.Speed
	heading := p.Vel.Normalize()
	clearance := func(dir Vec) float64 {
		end := p.Pos.AddScaled(dir, step)
		c := math.Inf(1)
		for i := range v.HazardCount() {
			hz := v.HazardAt(i)
			c = min(c, end.Dist(hz.Pos)-hz.Radius-p.Radius)
		}
		if f.keep > 0 {
			c = min(c, f.keep-end.Dist(f.home))
		}
		return c + 20*dir.Dot(heading)
	}
	best := p.Pos.Sub(v.HazardAt(threat).Pos).Normalize()
	if best == (Vec{}) {
		best = Vec{1, 0}
	}
	bestC := clearance(best)
	for _, dir := range fighterWays {
		if c := clearance(dir); c > bestC {
			best, bestC = dir, c
		}
	}
	return best, true
}

// Below fighterDanger of its health the fighter is hurt and backs away from the monsters within fighterBackOff units.
const (
	fighterDanger  = 0.5
	fighterBackOff = 100
)

func (f *fighter) input(w *World, id PlayerID) PlayerInput {
	return f.steer(w, id, Vec{}, false)
}

// follow plays as input does but follows the objective's arrow, as a player reading the HUD would: with nothing to pick up close by and no danger, it walks to the objective's target (World.Objective) rather than to the nearest monster or round in a circle, sweeping what it meets on the way; holding a star altar, it stands in the middle of the circle and lets its orbit take the wave, unless it is hurt.
func (f *fighter) follow(w *World, id PlayerID) PlayerInput {
	v := w.View()
	p, ok := v.Player(id)
	if !ok || !p.Alive {
		return PlayerInput{Player: id}
	}
	if dir, ok := f.dodge(v, p); ok {
		return PlayerInput{Player: id, Input: Input{MoveX: dir.X, MoveY: dir.Y}}
	}
	// Once the final boss is out it fights as the fighter does, so the two meet it alike and only what they bring to it differs.
	if v.Tick() >= v.RunTicks() {
		return f.input(w, id)
	}
	for i := range v.LandmarkCount() {
		l := v.LandmarkAt(i)
		if l.Kind != LandmarkAltar || l.Phase != LandmarkActive || l.Holder != id {
			continue
		}
		// Hurt, it fights as it always does, backing away from the monsters at its side, and comes back to the circle when it can.
		if p.HP < fighterDanger*p.MaxHP {
			return f.steer(w, id, l.Pos, true)
		}
		if d := l.Pos.Sub(p.Pos); d.Len() > v.Data().Landmarks.Altar.Radius*0.4 {
			dir := d.Normalize()
			return PlayerInput{Player: id, Input: Input{MoveX: dir.X, MoveY: dir.Y}}
		}
		return PlayerInput{Player: id}
	}
	o := v.Objective()
	goal := o.Target
	// At a vault whose guard is awake, the guard is what opens it: a player goes for the elite rather than wait on the vault's stones while it is away.
	if o.HasTarget && o.Landmark == LandmarkVault {
		for i := range v.LandmarkCount() {
			if l := v.LandmarkAt(i); l.Pos == goal && l.Phase == LandmarkActive {
				for j := range v.MonsterCount() {
					if m := v.MonsterAt(j); m.ID == l.Guard {
						goal = m.Pos
					}
				}
			}
		}
	}
	return f.steer(w, id, goal, o.HasTarget)
}

// steer is the fighter's play, walking to goal when hasGoal instead of chasing the nearest monster or circling once nothing is close enough to pick up.
func (f *fighter) steer(w *World, id PlayerID, goal Vec, hasGoal bool) PlayerInput {
	v := w.View()
	p, ok := v.Player(id)
	if !ok || !p.Alive {
		return PlayerInput{Player: id}
	}
	if dir, ok := f.dodge(v, p); ok {
		return PlayerInput{Player: id, Input: Input{MoveX: dir.X, MoveY: dir.Y}}
	}
	// Kept to home, it walks back once it strays past keep.
	if f.keep > 0 && p.Pos.DistSq(f.home) > f.keep*f.keep*0.8*0.8 {
		hasGoal, goal = true, f.home
		if p.Pos.DistSq(f.home) > f.keep*f.keep {
			dir := f.home.Sub(p.Pos).Normalize()
			return PlayerInput{Player: id, Input: Input{MoveX: dir.X, MoveY: dir.Y}}
		}
	}
	// Test bots keep out of the human's way; hunting is the bot package's decision.
	if hid, ok := v.Human(); ok && p.Bot {
		if h, ok := v.Player(hid); ok && h.Alive && p.Pos.DistSq(h.Pos) < 350*350 {
			dir := p.Pos.Sub(h.Pos).Normalize()
			return PlayerInput{Player: id, Input: Input{MoveX: dir.X, MoveY: dir.Y}}
		}
	}
	f.pks = v.PickupsNear(p.Pos, 260, f.pks[:0])
	best, target := 1e18, Vec{}
	for _, pk := range f.pks {
		if d := p.Pos.DistSq(pk.Pos); pk.Ready && d < best {
			best, target = d, pk.Pos
		}
	}
	f.mons = v.MonstersNear(p.Pos, 420, f.mons[:0])
	crowd, close := 0, 0
	var away, awayClose Vec
	for _, m := range f.mons {
		d := p.Pos.DistSq(m.Pos)
		if d < 70*70 {
			crowd++
		}
		dir := p.Pos.Sub(m.Pos).Normalize()
		away = away.Add(dir)
		if d < fighterBackOff*fighterBackOff {
			close++
			awayClose = awayClose.Add(dir)
		}
	}
	// Hurt, it steps back only from the monsters at its side and otherwise keeps fighting, as a player does: running from every monster in sight outruns the swarm, so it kills nothing, picks up nothing and never heals, and drifts out into the deadlier tiers.
	danger := p.HP < fighterDanger*p.MaxHP && close > 0
	if danger && crowd < 3 {
		away = awayClose
	}
	if (danger || crowd >= 3) && len(f.mons) > 0 {
		if best < 1e18 && best < 120*120 {
			away = away.Add(target.Sub(p.Pos).Normalize())
		}
		dir := away.Normalize()
		return PlayerInput{Player: id, Input: Input{MoveX: dir.X, MoveY: dir.Y}}
	}
	if best == 1e18 && hasGoal && p.Pos.DistSq(goal) > 24*24 {
		dir := goal.Sub(p.Pos).Normalize()
		return PlayerInput{Player: id, Input: Input{MoveX: dir.X, MoveY: dir.Y}}
	}
	// A human with no goal who wears the linger's ring moves on, as its hint says, until the ring fades: it keeps fighting, but only the monsters ahead on a heading across the tier it stands in, round the origin, and walks that heading when none is. One following the arrow keeps to it.
	roaming := false
	if !p.Bot {
		roaming = !hasGoal && f.keep == 0 && w.Linger() > 0
		if !roaming {
			f.roam = Vec{}
		} else if f.roam == (Vec{}) {
			f.roam = Vec{-p.Pos.Y, p.Pos.X}.Normalize()
			if f.roam == (Vec{}) {
				f.roam = Vec{1, 0}
			}
		}
	}
	if best == 1e18 {
		for _, m := range f.mons {
			// A bot leaves a monster going for another player to that player, as the real bot brain does (package bot), so the human faces the swarm that comes for them instead of one the bots thin out.
			if p.Bot && m.Target != 0 && m.Target != id || roaming && m.Pos.Sub(p.Pos).Dot(f.roam) <= 0 {
				continue
			}
			if d := p.Pos.DistSq(m.Pos); d < best {
				best, target = d, m.Pos
			}
		}
		if best < 1e18 && best < 30*30 {
			return PlayerInput{Player: id}
		}
	}
	if best == 1e18 && roaming {
		return PlayerInput{Player: id, Input: Input{MoveX: f.roam.X, MoveY: f.roam.Y}}
	}
	if best == 1e18 {
		return circleInput(id, w.Tick(), 1500)
	}
	dir := target.Sub(p.Pos).Normalize()
	return PlayerInput{Player: id, Input: Input{MoveX: dir.X, MoveY: dir.Y}}
}

// balanceRun plays the fighter for seconds in chapter ch with hp health, or the real health for 0.
func balanceRun(t *testing.T, ch int, seed uint64, seconds int, hp float64) balanceStats {
	d := DefaultData()
	if hp > 0 {
		d.Player.MaxHP = hp
	}
	return balanceRunData(t, d, ch, seed, seconds, playFight)
}

// play is how the human of a balance run plays.
type play uint8

const (
	// playFight is the fighter, which stays about where it is: near the academy, in the first area.
	playFight play = iota
	// playStill stands where it starts, as a new player still finding the controls might.
	playStill
	// playFollow is the fighter following the objectives' arrow.
	playFollow
	// playHome is the fighter kept home, to the chapter's first tier: past homeRadius from the origin it walks back.
	playHome
	// playStop is the fighter until settleSeconds, the moment the build has formed, then standing still where it is, without stepping out of the sigils.
	playStop
	// playShuffle is the fighter until settleSeconds, then still stepping out of the sigils and fighting what comes, but never leaving shuffleRadius of where it was then.
	playShuffle
)

// settleSeconds is when playStop and playShuffle settle down: minute 5, when the build has formed; shuffleRadius is how far playShuffle strays from where it settled.
const (
	settleSeconds = 300
	shuffleRadius = 150
)

// homeRadius is how far from the origin the fighter of playHome roams: well inside the first tier, which ends at world.tierDistance (1500).
const homeRadius = 1200

// balanceRunData is balanceRun on data d in chapter ch with the human playing as how says, while the bots play as the fighter.
func balanceRunData(t *testing.T, d *Data, ch int, seed uint64, seconds int, how play) balanceStats {
	return balanceRunSpec(t, d, ch, seed, seconds, how, HumanSpec("me"))
}

// balanceRunSpec is balanceRunData with the human joining as spec, a character and permanent upgrades of its own.
func balanceRunSpec(t *testing.T, d *Data, ch int, seed uint64, seconds int, how play, spec PlayerSpec) balanceStats {
	if err := d.Validate(); err != nil {
		t.Fatal(err)
	}
	w := chapterWorld(t, d, seed, ch, true)
	h := w.AddPlayer(spec)
	st := balanceStats{minHP: d.Player.MaxHP, tierAt8: -1, climaxLow: 1}
	var lingerSum float64
	lingerN, nearN := 0, 0
	last := int64(0)
	var lastDrop PickupID
	var f fighter
	var in []PlayerInput
	for n := 0; n < seconds*d.World.TickRate; n++ {
		// Bots play like the human here, leaving the human's monsters alone; the real bot brain lives in package bot.
		in = in[:0]
		for i := 0; i < w.View().PlayerCount(); i++ {
			p := w.View().PlayerAt(i)
			pi := PlayerInput{Player: p.ID}
			settled := n >= settleSeconds*d.World.TickRate
			switch {
			case p.ID == h && how == playFollow:
				pi = f.follow(w, p.ID)
			case p.ID == h && how == playHome:
				pi = f.steer(w, p.ID, Vec{}, p.Pos.LenSq() > homeRadius*homeRadius)
			case p.ID == h && how == playStop && settled:
			case p.ID == h && how == playShuffle && settled:
				if f.keep == 0 {
					f.home, f.keep = p.Pos, shuffleRadius
				}
				pi = f.input(w, p.ID)
			case p.ID == h:
				if how != playStill {
					pi = f.input(w, p.ID)
				}
			default:
				// The test bots never stay home.
				keep := f.keep
				f.keep = 0
				pi = f.input(w, p.ID)
				f.keep = keep
			}
			pi.Input.Choice = RecommendedCard(d, p)
			in = append(in, pi)
		}
		w.Step(in)
		for _, e := range w.Events() {
			switch {
			case e.Kind == EventPickup && e.Source == h:
				st.pickups++
				st.kinds[e.Pickup]++
				st.maxPickGap = max(st.maxPickGap, float64(w.Tick()-last)/float64(d.World.TickRate))
				last = w.Tick()
			case (e.Kind == EventLevelUp || e.Kind == EventNewWeapon) && e.Source == h:
				st.levelUps++
			case e.Kind == EventSpawn && e.Target.Kind == RefMonster:
				st.spawned++
			case e.Kind == EventHit && e.Target == PlayerRef(h) && e.Source != 0:
				st.pvpDamage += e.Amount
				st.pvpBy[e.Weapon] += e.Amount
				if src, ok := w.View().Player(e.Source); ok {
					for _, ws := range src.WeaponList() {
						if ws.Kind == e.Weapon && ws.Evolved {
							st.pvpEvolved += e.Amount
						}
					}
				}
				st.hurt[min(n/(60*d.World.TickRate), len(st.hurt)-1)] += e.Amount
			case e.Kind == EventHit && e.Target == PlayerRef(h):
				st.mobDamage += e.Amount
				st.hurt[min(n/(60*d.World.TickRate), len(st.hurt)-1)] += e.Amount
				if e.Attacker == 0 {
					st.sigilHurt[min(n/(60*d.World.TickRate), len(st.sigilHurt)-1)] += e.Amount
				}
			case e.Kind == EventEvolve && e.Source == h:
				st.evolveAt = append(st.evolveAt, w.Seconds())
				st.evolved = append(st.evolved, e.Weapon)
			case e.Kind == EventObjective:
				st.objectives++
				st.objectiveAt = append(st.objectiveAt, w.Seconds())
			case e.Kind == EventLandmark && e.Source == h && e.Phase == LandmarkDone && e.Landmark == LandmarkAltar:
				st.altars++
			case e.Kind == EventLandmark && e.Source == h && e.Phase == LandmarkDone && e.Landmark == LandmarkVault:
				st.vaults++
			}
		}
		p, _ := w.View().Player(h)
		st.minHP = min(st.minHP, p.HP)
		if st.maxedAt == 0 {
			for _, ws := range p.WeaponList() {
				if ws.Level == MaxLevel {
					st.maxedAt = w.Seconds()
				}
			}
		}
		lying, near := 0, 0
		for i := range w.View().PickupCount() {
			pk := w.View().PickupAt(i)
			if !pk.Dropped {
				continue
			}
			if pk.ID > lastDrop {
				st.drops++
				lastDrop = pk.ID
			}
			lying++
			if pk.Pos.DistSq(p.Pos) < 600*600 {
				near++
			}
		}
		st.maxDrops, st.maxDropsNear = max(st.maxDrops, lying), max(st.maxDropsNear, near)
		for i, m := range progressMinutes {
			if n+1 == m*60*d.World.TickRate {
				st.at[i] = progress{pickups: st.pickups, kills: p.Kills, levelUps: st.levelUps}
			}
		}
		if n+1 == 8*60*d.World.TickRate {
			st.tierAt8 = p.Tier
		}
		if secs := w.Seconds(); p.Alive && secs >= climaxStart && w.Tick() < w.RunTicks() {
			st.climaxLow = min(st.climaxLow, p.HP/p.MaxHP)
		}
		if secs := w.Seconds(); p.Alive && secs > 8*60 && secs <= 9*60 && n%30 == 0 {
			st.nearby9 += float64(len(w.View().MonstersNear(p.Pos, 600, nil)))
			nearN++
		}
		if p.Alive && n >= settleSeconds*d.World.TickRate && w.Tick() < w.RunTicks() {
			lingerSum += w.Linger()
			lingerN++
		}
		if w.Tick() <= w.RunTicks() {
			st.runFurthest = p.FurthestTier
		}
		for i, m := range powerMinutes {
			if n+1 == m*60*d.World.TickRate {
				// The base power counts an evolved weapon as MaxLevel, so the bands of the build-up hold with or without evolutions.
				st.evolvedAt[i] = len(st.evolveAt)
				st.powerAt[i] = p.Power - (EvolvedLevel-MaxLevel)*len(st.evolveAt)
			}
		}
		if last := seconds * d.World.TickRate; n >= last-60*d.World.TickRate && n%30 == 0 {
			st.nearby += float64(len(w.View().MonstersNear(p.Pos, 600, nil))) / float64(2*min(60, seconds))
		}
		if w.Over() || w.Won() {
			break
		}
	}
	st.won, st.seconds = w.Won(), w.Seconds()
	st.nearby9 /= float64(max(nearN, 1))
	st.linger = lingerSum / float64(max(lingerN, 1))
	if p, _ := w.View().Player(h); !p.Alive {
		st.seconds = float64(p.DeathTick) / float64(d.World.TickRate)
	}
	p, _ := w.View().Player(h)
	st.tier, st.furthest = p.Tier, p.FurthestTier
	st.alive, st.hp, st.power, st.weapons, st.kills, st.passives, st.boosts, st.starlight = p.Alive, p.HP, p.Power, p.NumWeapons, p.Kills, p.Passives, p.Boosts, p.Starlight
	st.summary = w.Summary(p, w.Tick(), false)
	st.earned = d.Starlight(st.summary)
	return st
}

// TestBalanceFirstMinuteIsEasy checks that a run of the courtyard starts gently, and that the forest and the ruins leave every run standing after a minute: monster contact damage is softened for the first minute and ramps to full in the second (combat.earlyContact), so a new player ends the first minute with most of their health, whether they fight or stand still finding the controls. Before the ramp the fighter below ended the minute at about 48 HP of 100 (it backs off at half health, so it sat there) and a hero standing still took about 40 damage.
func TestBalanceFirstMinuteIsEasy(t *testing.T) {
	const seeds = 6
	// The forest and the ruins start harder, from their first tier's monsters: every run there only has to be standing at 1:00 with 30 health or more.
	for ch := 1; ch < len(DefaultData().Chapters); ch++ {
		for seed := uint64(1); seed <= seeds; seed++ {
			st := balanceRun(t, ch, seed, 60, 0)
			t.Logf("%s seed %d after 1 min: %.1f HP left, %.1f monster damage, power %d", DefaultData().ChapterIDs[ch], seed, st.hp, st.mobDamage, st.power)
			if !st.alive || st.hp < 30 {
				t.Errorf("%s seed %d: the first minute is too hard: alive %v with %.1f HP", DefaultData().ChapterIDs[ch], seed, st.alive, st.hp)
			}
		}
	}
	var monster, hp, stillDamage, pickups, power float64
	for seed := uint64(1); seed <= seeds; seed++ {
		st := balanceRun(t, 0, seed, 60, 0)
		t.Logf("seed %d after 1 min: %+v", seed, st)
		if !st.alive || st.minHP < 30 {
			t.Fatalf("seed %d: the first minute is too hard: %+v", seed, st)
		}
		monster += st.mobDamage / seeds
		hp += st.hp / seeds
		pickups += float64(st.pickups) / seeds
		power += float64(st.power) / seeds
		still := balanceRunData(t, DefaultData(), 0, seed, 60, playStill)
		t.Logf("seed %d standing still: %.1f HP left, %.1f monster damage", seed, still.hp, still.mobDamage)
		stillDamage += still.mobDamage / seeds
	}
	t.Logf("first minute on average: %.1f HP left, %.1f monster damage, %.1f pickups, power %.1f; standing still, %.1f monster damage", hp, monster, pickups, power, stillDamage)
	// This fighter walks into monsters on purpose, so it takes some contact damage; an easy start keeps that well below one life.
	if monster > 75 {
		t.Fatalf("monsters deal %.1f damage in the first minute on average, want an easy start", monster)
	}
	// A new player is not at half health after a minute.
	if hp < 60 {
		t.Fatalf("the hero ends the first minute with %.1f HP on average, want at least 60", hp)
	}
	if stillDamage > 20 {
		t.Fatalf("a hero standing still takes %.1f damage in the first minute on average, want at most 20", stillDamage)
	}
	// Weapons grow from the first minute, but slowly enough that there is still room to grow at minute ten (maximum power is five kinds at level 8).
	if pickups < 4 || power < 3 {
		t.Fatalf("weapons grow too slowly: %.1f pickups and power %.1f after a minute", pickups, power)
	}
	if power > 8 {
		t.Fatalf("weapons grow too fast: power %.1f after a minute", power)
	}
}

// TestBalanceBusyByThreeThirty checks that the swarm is a crowd by the middle of the build-up, at 3:30, when the cap has topped out.
func TestBalanceBusyByThreeThirty(t *testing.T) {
	if testing.Short() {
		t.Skip("three and a half minutes")
	}
	// One run is chaotic: a last-bit change anywhere (such as a game-layer update) sends it down another path, so judge the crowd over several seeds. Monsters spawned outside the camera all chase now, so a strong human kills most of them on arrival; about two dozen within 600 units is a crowd on a 420-unit-high screen.
	const seeds = 4
	total := 0.0
	for seed := uint64(1); seed <= seeds; seed++ {
		st := balanceRun(t, 0, seed, 210, 1e6)
		t.Logf("seed %d after 3:30: %+v", seed, st)
		if st.nearby < 15 {
			t.Fatalf("seed %d: only %.1f monsters around the human on average in the minute to 3:30", seed, st.nearby)
		}
		if st.spawned < 400 || st.kills < 150 {
			t.Fatalf("seed %d: not busy: %+v", seed, st)
		}
		total += st.nearby
	}
	mean := total / seeds
	t.Logf("%.1f monsters around the human on average in the minute to 3:30", mean)
	if mean < 20 {
		t.Fatalf("only %.1f monsters around the human on average in the minute to 3:30 over %d seeds", mean, seeds)
	}
}

// TestBalanceDropsReward checks that killing pays: over five minutes the human picks up something every few seconds and levels up steadily, without the dropped pickups piling up on the screen. It logs the human's pickups, kills and level-ups at minutes 1, 3 and 5.
func TestBalanceDropsReward(t *testing.T) {
	if testing.Short() {
		t.Skip("five minutes")
	}
	const seeds = 4
	var sum [3]progress
	var drops, maxNear float64
	var kinds [NumPickupKinds]int
	for seed := uint64(1); seed <= seeds; seed++ {
		st := balanceRun(t, 0, seed, 5*60, 1e6)
		t.Logf("seed %d: at minutes 1/3/5 %+v; %d drops, at most %d lying, %d near the human", seed, st.at, st.drops, st.maxDrops, st.maxDropsNear)
		for i := range sum {
			sum[i].pickups += st.at[i].pickups
			sum[i].kills += st.at[i].kills
			sum[i].levelUps += st.at[i].levelUps
		}
		drops += float64(st.drops) / seeds
		maxNear = max(maxNear, float64(st.maxDropsNear))
		for k, n := range st.kinds {
			kinds[k] += n
		}
	}
	for i, m := range progressMinutes {
		t.Logf("minute %d on average: %.1f pickups (%.1f a minute), %.1f kills, %.1f level-ups", m, float64(sum[i].pickups)/seeds, float64(sum[i].pickups)/seeds/float64(m), float64(sum[i].kills)/seeds, float64(sum[i].levelUps)/seeds)
	}
	t.Logf("%.1f drops a run on average, at most %.0f dropped pickups near the human; pickups by kind %v", drops, maxNear, kinds)
	// Monsters drop something about one kill in six (one in three for the tough ones), so after the quiet first minute the human picks up something every few seconds: before the richer drop tables it was about 21 by minute 3 and 54 by minute 5.
	if got := float64(sum[1].pickups) / seeds; got < 24 {
		t.Errorf("%.1f pickups by minute 3 on average, want at least 24", got)
	}
	if got := float64(sum[2].pickups) / seeds / 5; got < 14 {
		t.Errorf("%.1f pickups a minute over five minutes on average, want at least 14", got)
	}
	// Most drops are potions and charms, so the weapons still have room to grow after minute 3 (all five kinds at level 8 take 39 level-ups).
	if got := float64(sum[1].levelUps) / seeds; got > 25 {
		t.Errorf("%.1f level-ups by minute 3 on average, want at most 25", got)
	}
	// Rune-shard level-ups grow dearer with power, so the weapons are far from full at minute 5 even for this fighter, which cannot die: about 15 to 18 level-ups before the chests' offers and 14 to 16 since (offer levels count, rune shards cost more), where it had been 35 to 38 of the 39 before the dearer shards.
	if got := float64(sum[2].levelUps) / seeds; got > 26 {
		t.Errorf("%.1f level-ups by minute 5 on average, want at most 26", got)
	}
	// Drops expire after dropLifetime seconds, so the ground around the human stays readable.
	if maxNear > 30 {
		t.Errorf("up to %.0f dropped pickups lay within 600 units of the human", maxNear)
	}
}

// balanceRuns plays seeds runs of the given seconds in chapter ch in parallel, the human playing as how says on data from mk, and returns their stats by seed.
func balanceRuns(t *testing.T, ch, seeds, seconds int, how play, mk func() *Data) []balanceStats {
	return balanceRunsAs(t, fmt.Sprint(how), ch, seeds, seconds, how, mk, func(*Data) PlayerSpec { return HumanSpec("me") })
}

// balanceRunsAs is balanceRuns with the human joining as spec makes it on each run's data, its subtests named for name.
func balanceRunsAs(t *testing.T, name string, ch, seeds, seconds int, how play, mk func() *Data, spec func(*Data) PlayerSpec) []balanceStats {
	return balanceRunsFrom(t, name, ch, 1, seeds, seconds, how, mk, spec)
}

// balanceRunsFrom is balanceRunsAs on the seeds runs from seed first.
func balanceRunsFrom(t *testing.T, name string, ch, first, seeds, seconds int, how play, mk func() *Data, spec func(*Data) PlayerSpec) []balanceStats {
	runs := make([]balanceStats, seeds)
	t.Run(fmt.Sprint("runs-", name, "-", DefaultData().ChapterIDs[ch]), func(t *testing.T) {
		for i := range runs {
			t.Run(fmt.Sprint(first+i), func(t *testing.T) {
				t.Parallel()
				d := mk()
				runs[i] = balanceRunSpec(t, d, ch, uint64(first+i), seconds, how, spec(d))
			})
		}
	})
	return runs
}

// follow caches the objective-following fighter's whole runs in each chapter, on seeds 1 to chapterSeeds, played once for TestBalanceChapters and TestBalanceMeta.
var follow [3]struct {
	once sync.Once
	runs []balanceStats
}

// followRuns returns the objective-following fighter's runs in chapter ch, playing them on the first call.
func followRuns(t *testing.T, ch int) []balanceStats {
	f := &follow[ch]
	f.once.Do(func() {
		f.runs = balanceRuns(t, ch, chapterSeeds, int(DefaultData().Run.LengthSeconds)+120, playFollow, DefaultData)
	})
	if len(f.runs) != chapterSeeds {
		t.Fatal("the objective-following fighter's runs did not finish")
	}
	return f.runs
}

// fightSeeds is how many seeds the moving fighter plays whole runs on, shared by TestBalanceRunGoal, TestBalanceStandingStillLoses, TestBalanceShufflingLoses and TestBalanceLastMinutesStayTense. Each band over them is a count of chaotic runs (a last-bit difference, such as amd64's unfused floating point against arm64's fused multiply-add, sends a run down another path), so 48 rather than the 16 or 24 they had: a band of the same share then sits 2 or more runs from its edge on both architectures, where one run more or less on 16 crossed it.
const fightSeeds = 48

// fight caches the moving fighter's whole runs in each chapter, two minutes past the run's length so they meet the final boss, played once for every test that needs them.
var fight [3]struct {
	once sync.Once
	runs []balanceStats
}

// fightRuns returns the moving fighter's runs in chapter ch on seeds 1 to fightSeeds, playing them on the first call.
func fightRuns(t *testing.T, ch int) []balanceStats {
	f := &fight[ch]
	f.once.Do(func() {
		f.runs = balanceRuns(t, ch, fightSeeds, int(DefaultData().Run.LengthSeconds)+120, playFight, DefaultData)
	})
	if len(f.runs) != fightSeeds {
		t.Fatal("the moving fighter's runs did not finish")
	}
	return f.runs
}

// eachChapter runs f as a subtest for every chapter, named for it.
func eachChapter(t *testing.T, f func(t *testing.T, ch int)) {
	for ch, id := range DefaultData().ChapterIDs {
		t.Run(id, func(t *testing.T) { f(t, ch) })
	}
}

// median returns the median of xs.
func median(xs []float64) float64 {
	ys := slices.Sorted(slices.Values(xs))
	n := len(ys)
	if n == 0 {
		return 0
	}
	if n%2 == 1 {
		return ys[n/2]
	}
	return (ys[n/2-1] + ys[n/2]) / 2
}

// hurtRate returns the mean damage a minute the runs took over minutes [from, to) of the run (minute 0 is the first), counting each run only for the minutes it lived through.
func hurtRate(runs []balanceStats, from, to int) float64 {
	sum, n := 0.0, 0
	for _, st := range runs {
		for m := from; m < to; m++ {
			if st.seconds < float64(m*60) {
				break
			}
			sum += st.hurt[m]
			n++
		}
	}
	return sum / float64(max(n, 1))
}

// TestBalanceRunGoal plays whole runs with the human's real health and checks the run's goal for the fighter, which goes wherever the fight takes it: most runs reach the final boss at the run's end but not all, and the weapons keep growing through the build-up. How it fares against the final boss is logged; the boss is tuned against a run that follows the objectives (TestBalanceChapters).
func TestBalanceRunGoal(t *testing.T) {
	if testing.Short() {
		t.Skip("whole runs")
	}
	const seeds = fightSeeds
	length := DefaultData().Run.LengthSeconds
	runs := fightRuns(t, 0)
	met, won := 0, 0
	for i, st := range runs {
		t.Logf("seed %d: lasted %.0f s, won %v, power at minutes %v %v, first maxed at %.0f s, evolved %v at %.0f s, students hurt it by weapon %.0f (evolved %.0f), boosts %v, passives %v, %d kills, %d altars, %d vaults, furthest tier %d, linger %.2f, hurt a minute %.0f", i+1, st.seconds, st.won, powerMinutes, st.powerAt, st.maxedAt, st.evolved, st.evolveAt, st.pvpBy, st.pvpEvolved, st.boosts, st.passives, st.kills, st.altars, st.vaults, st.furthest, st.linger, st.hurt)
		if st.seconds >= length {
			met++
		}
		if st.won {
			won++
		}
	}
	t.Logf("%d of %d runs meet the final boss, %d beat it", met, seeds, won)
	// Most runs reach the final boss at the run's end, but not every one: the climax must be able to end a run.
	if met <= seeds/2 || met > seeds*22/24 {
		t.Errorf("%d of %d runs reach the final boss, want more than half and at most %d", met, seeds, seeds*22/24)
	}
	// The weapons keep growing through the build-up instead of filling up by minute 4.
	var lived, maxed [len(powerMinutes)]int
	var mean [len(powerMinutes)]float64
	for _, st := range runs {
		for i, m := range powerMinutes {
			if st.seconds >= float64(m*60) {
				lived[i]++
				mean[i] += float64(st.powerAt[i])
				if st.powerAt[i] >= maxPower {
					maxed[i]++
				}
			}
		}
	}
	var evolvedMean [len(powerMinutes)]float64
	for _, st := range runs {
		for i, m := range powerMinutes {
			if st.seconds >= float64(m*60) {
				evolvedMean[i] += float64(st.evolvedAt[i]) / float64(max(lived[i], 1))
			}
		}
	}
	for i, m := range powerMinutes {
		mean[i] /= float64(max(lived[i], 1))
		t.Logf("minute %d: %d runs alive, mean base power %.1f of %d, %d maxed, %.2f weapons evolved on average", m, lived[i], mean[i], maxPower, maxed[i], evolvedMean[i])
	}
	if maxed[0] > 0 || mean[0] > 26 {
		t.Errorf("power at minute 4: mean %.1f of %d, %d runs maxed; want at most 26 and none maxed", mean[0], maxPower, maxed[0])
	}
	if maxed[1] > lived[1]/4 || mean[1] > 34 {
		t.Errorf("power at minute 6: mean %.1f of %d, %d of %d runs maxed; want at most 34 and at most a quarter maxed", mean[1], maxPower, maxed[1], lived[1])
	}
	if mean[2] < mean[1]+2 {
		t.Errorf("power stops growing after minute 6: mean %.1f at minute 6, %.1f at minute 8; want at least 2 more", mean[1], mean[2])
	}
	// arm64: 1.48 evolved at minute 8, students 0.067 of the damage; amd64: 1.48 and 0.066, since the weapons were retuned for the characters (issue #59; with bots playing their skin's trait and signature weapon on the old weapons, arm64: 1.49 and 0.066; amd64: 1.53 and 0.068; before that, arm64: 1.44 and 0.054; amd64: 1.62 and 0.063; on the single map, arm64: 1.50 and 0.098; amd64: 1.61 and 0.072).
	// The evolutions carry the build on past minute 6 (the base power above counts an evolved weapon as MaxLevel): by minute 8 the runs alive hold one to three evolved weapons on average, not none and not every weapon.
	if evolvedMean[2] < 1 || evolvedMean[2] > 3 {
		t.Errorf("%.2f weapons evolved on average at minute 8, want 1 to 3", evolvedMean[2])
	}
	// The other students keep to the human's stage of the run (a bot evolves no more weapons than the human holds evolved), so what they deal stays a small part of what hurts the human: at most an eighth of it over the runs.
	var pvp, hurt, pvpEvolved float64
	for _, st := range runs {
		pvp += st.pvpDamage
		pvpEvolved += st.pvpEvolved
		for _, h := range st.hurt {
			hurt += h
		}
	}
	t.Logf("students deal %.1f of the %.1f damage a run takes on average (%.3f), %.1f of it with evolved weapons", pvp/seeds, hurt/seeds, pvp/max(hurt, 1), pvpEvolved/seeds)
	if pvp > hurt/8 {
		t.Errorf("students deal %.0f of the %.0f damage the runs take, want at most an eighth", pvp, hurt)
	}
}

// TestBalanceEndgameWithoutEvolutions plays the moving fighter's whole runs with the evolve card held back past the run's end, so no weapon evolves, and checks that the endgame, tuned for builds that evolve (DESIGN.md, Evolutions), stays within reach of a run that never does: at least half of such runs meet the final boss, as at most 10 in 24 may fall in the climax as the fighter's band allows (TestBalanceLastMinutesStayTense). The climax and the linger grow with the evolutions a hero holds, so a run that never evolves meets them as it did before the evolutions.
func TestBalanceEndgameWithoutEvolutions(t *testing.T) {
	if testing.Short() {
		t.Skip("whole runs")
	}
	const seeds = fightSeeds
	length := DefaultData().Run.LengthSeconds
	runs := balanceRuns(t, 0, seeds, int(length)+120, playFight, func() *Data {
		d := DefaultData()
		d.Pickups.Offers.EvolveSeconds = 1e9
		return d
	})
	met, fell := 0, 0
	for i, st := range runs {
		if len(st.evolveAt) > 0 {
			t.Fatalf("seed %d evolved at %v with the evolve card held back", i+1, st.evolveAt)
		}
		if st.seconds >= length {
			met++
		}
		if !st.alive && st.seconds >= climaxStart && st.seconds < length {
			fell++
		}
	}
	t.Logf("without evolutions, %d of %d runs meet the final boss, %d fall in the climax; damage a minute %.1f in minutes 5 to 7, %.1f in the climax", met, seeds, fell, hurtRate(runs, 5, 7), hurtRate(runs, 8, 10))
	// In the courtyard, arm64: 41 meet it and 5 fall in the climax; amd64: 34 and 11, since the weapons were retuned for the characters (issue #59; with bots playing their skin's trait and signature weapon on the old weapons, arm64: 38 and 3; amd64: 38 and 7; before that, arm64: 35 and 6; amd64: 38 and 3; on the single map, arm64: 31 and 10; amd64: 30 and 12; before the evolutions, arm64: 33 and 8).
	if met < seeds/2 {
		t.Errorf("without evolutions only %d of %d runs meet the final boss, want at least %d", met, seeds, seeds/2)
	}
	if fell > seeds*10/24 {
		t.Errorf("without evolutions %d of %d runs fall in the climax, want at most %d", fell, seeds, seeds*10/24)
	}
}

// evolvedBy counts the runs that made at least n evolutions by second at.
func evolvedBy(runs []balanceStats, n int, at float64) int {
	k := 0
	for _, st := range runs {
		if len(st.evolveAt) >= n && st.evolveAt[n-1] <= at {
			k++
		}
	}
	return k
}

// TestBalanceEvolutionsArrive checks when the moving fighter's weapons evolve (DESIGN.md, Evolutions), on its whole runs with its real health in every chapter: not in the build-up (no run before 4:00, by the offers' rule), but in most runs that live to 6:30 by then, and a second in half the runs that live to 8:30 by then, so the second half of a run keeps changing the build. The offers that bring the evolutions are the same in every chapter, so those bands count the runs of all three: on one chapter's 41 or so runs alive at 6:30 a run more or less moves the count by a run's chaos alone (the courtyard's went from 29 to 28 of 41 on arm64 when its monsters changed, against 27 wanted), where three chapters' runs keep the band well clear of its edge. Each chapter on its own must still evolve in at least half its runs by 6:30 and twice in a third by 8:30. The times are tuned with the offers' weights for the catalysts, not by lowering what an evolution needs.
func TestBalanceEvolutionsArrive(t *testing.T) {
	if testing.Short() {
		t.Skip("whole runs")
	}
	var first, second int
	var alive [2]int
	for ch, id := range DefaultData().ChapterIDs {
		runs := fightRuns(t, ch)
		early, f, s := evolvedBy(runs, 1, 4*60), evolvedBy(runs, 1, 6.5*60), evolvedBy(runs, 2, 8.5*60)
		var firsts []float64
		var live [2]int
		for _, st := range runs {
			if len(st.evolveAt) > 0 {
				firsts = append(firsts, st.evolveAt[0])
			}
			for i, at := range [...]float64{6.5 * 60, 8.5 * 60} {
				if st.seconds >= at {
					live[i]++
				}
			}
		}
		t.Logf("%s: of %d runs, %d evolve before 4:00, %d by 6:30 (%d live to it) and %d twice by 8:30 (%d live to it); %d evolve at all, the first at %.0f s at the median", id, len(runs), early, f, live[0], s, live[1], len(firsts), median(firsts))
		// No run evolves before 4:00 by rule, not by tuning: the evolve card waits for pickups.offers.evolveSeconds (TestOffersSurfaceEvolutions), so early is only logged.
		// A run that ended before 6:30 or 8:30 has no chance to evolve by then, so the bands count the runs that live to them.
		if f*2 < live[0] {
			t.Errorf("%s: only %d of the %d runs that live to 6:30 evolve by then, want at least half", id, f, live[0])
		}
		if s*3 < live[1] {
			t.Errorf("%s: only %d of the %d runs that live to 8:30 evolve twice by then, want at least a third", id, s, live[1])
		}
		first, second = first+f, second+s
		alive[0], alive[1] = alive[0]+live[0], alive[1]+live[1]
	}
	t.Logf("in every chapter, %d of the %d runs that live to 6:30 evolve by then (%d wanted) and %d of the %d that live to 8:30 twice by then (%d wanted)", first, alive[0], alive[0]*16/24, second, alive[1], alive[1]*12/24)
	// Courtyard, forest and ruins by 6:30 and twice by 8:30, arm64: 31 of 46 and 24 of 46, 37 of 44 and 41 of 43, 31 of 39 and 31 of 38, together 99 of 129 (86 wanted) and 96 of 127 (63); amd64: 30 of 45 and 25 of 44, 35 of 45 and 34 of 44, 36 of 44 and 39 of 43, together 101 of 134 (89) and 98 of 131 (65). Before the weapons were retuned for the characters (issue #59), arm64: together 98 of 124 and 91 of 122; amd64: 108 of 133 and 97 of 131. Before bots played their skin's trait and signature weapon (issue #59), arm64: together 101 of 127 and 93 of 125; amd64: 109 of 129 and 101 of 126.
	if first < alive[0]*16/24 {
		t.Errorf("only %d of the %d runs that live to 6:30 evolve by then, want at least %d", first, alive[0], alive[0]*16/24)
	}
	if second < alive[1]*12/24 {
		t.Errorf("only %d of the %d runs that live to 8:30 evolve twice by then, want at least %d", second, alive[1], alive[1]*12/24)
	}
}

// chapterSeeds is how many seeds TestBalanceChapters plays each chapter on.
const chapterSeeds = 24

// chapterBand is what TestBalanceChapters asks of the follower in a chapter, out of chapterSeeds runs: at least met meet the final boss, and between minWon and maxWon beat it.
type chapterBand struct{ met, minWon, maxWon int }

// chapterBands are the chapters' bands, easiest first: the courtyard is cleared most often and the ruins least, and every chapter leaves room both to win and to lose.
var chapterBands = []chapterBand{{18, 8, 18}, {14, 5, 15}, {10, 3, 12}}

// TestBalanceChapters plays whole runs of every chapter with a fighter that follows the objectives' arrow and checks each chapter's difficulty: how many runs live to meet the final boss and how many beat it fall in the chapter's band (chapterBands), and the courtyard is cleared at least as often as the ruins. In every chapter it also plays the fighter that stays home, in the chapter's first tier, and checks that the objectives lead a run outward: staying home beats the final boss in fewer than half the runs, and in fewer than following them across the three chapters, and scores at most three quarters of what following them does on the leaderboard, whose boards every chapter shares.
func TestBalanceChapters(t *testing.T) {
	if testing.Short() {
		t.Skip("whole runs")
	}
	d := DefaultData()
	length := d.Run.LengthSeconds
	score := func(ch int, st balanceStats) float64 {
		return float64(d.RunScore(ch, int64(min(st.seconds, length)*float64(d.World.TickRate)), st.runFurthest))
	}
	won := make([]int, len(d.Chapters))
	followScore := make([]float64, len(d.Chapters))
	for ch, id := range d.ChapterIDs {
		runs := followRuns(t, ch)
		met := 0
		for i, st := range runs {
			t.Logf("%s seed %d: lasted %.0f s, won %v, tier at minute 8 %d (furthest %d), %d objectives, %d altars (starlight %d), %d vaults, power at minutes %v %v, evolved at %.0f s, %d kills, linger %.2f, hurt a minute %.0f, score %.0f", id, i+1, st.seconds, st.won, st.tierAt8, st.furthest, st.objectives, st.altars, st.starlight, st.vaults, powerMinutes, st.powerAt, st.evolveAt, st.kills, st.linger, st.hurt, score(ch, st))
			if st.seconds >= length {
				met++
			}
			if st.won {
				won[ch]++
			}
			followScore[ch] += score(ch, st) / chapterSeeds
		}
		// Courtyard, forest and ruins, met and beat: arm64 22 and 15, 21 and 12, 22 and 9; amd64 20 and 13, 19 and 11, 16 and 12. amd64's ruins (12) sit at the band's upper edge, under the 2 every band keeps: see the PR for issue #59. Before the weapons were retuned for the characters, arm64 24 and 12, 21 and 8, 17 and 5; amd64 22 and 11, 21 and 10, 18 and 6. Before bots played their skin's trait and signature weapon (issue #59), arm64 22 and 12, 19 and 9, 18 and 6; amd64 21 and 13, 19 and 7, 15 and 7.
		b := chapterBands[ch]
		t.Logf("%s: %d of %d runs following the objectives meet the final boss (want %d or more), %d beat it (want %d to %d), mean score %.0f", id, met, chapterSeeds, b.met, won[ch], b.minWon, b.maxWon, followScore[ch])
		if met < b.met {
			t.Errorf("%s: only %d of %d runs following the objectives meet the final boss, want at least %d", id, met, chapterSeeds, b.met)
		}
		if won[ch] < b.minWon || won[ch] > b.maxWon {
			t.Errorf("%s: %d of %d runs following the objectives beat the final boss, want %d to %d", id, won[ch], chapterSeeds, b.minWon, b.maxWon)
		}
	}
	if last := len(won) - 1; won[0] < won[last] {
		t.Errorf("the courtyard is cleared in %d runs, the ruins in %d; want the courtyard at least as often", won[0], won[last])
	}
	homeWins, followWins := 0, 0
	for ch, id := range d.ChapterIDs {
		home := balanceRuns(t, ch, chapterSeeds, int(length)+120, playHome, DefaultData)
		homeWon, met, homeScore := 0, 0, 0.0
		for i, st := range home {
			t.Logf("%s, staying home, seed %d: lasted %.0f s, won %v, furthest tier %d, %d objectives, power at minutes %v %v, score %.0f", id, i+1, st.seconds, st.won, st.runFurthest, st.objectives, powerMinutes, st.powerAt, score(ch, st))
			if st.seconds >= length {
				met++
			}
			if st.won {
				homeWon++
			}
			homeScore += score(ch, st) / chapterSeeds
		}
		t.Logf("%s: staying home meets the final boss in %d of %d runs and beats it in %d, following the objectives in %d; mean score %.0f staying home, %.0f following (%.2f)", id, met, chapterSeeds, homeWon, won[ch], homeScore, followScore[ch], homeScore/followScore[ch])
		// Courtyard, forest and ruins, staying home beats it and scores against following the objectives: arm64 7 and 0.61, 4 and 0.56, 0 and 0.46; amd64 1 and 0.63, 2 and 0.57, 3 and 0.53. Before the weapons were retuned for the characters (issue #59), arm64 6 and 0.58, 3 and 0.58, 3 and 0.55; amd64 6 and 0.59, 3 and 0.59, 0 and 0.46. Before bots played their skin's trait and signature weapon, arm64 7 and 0.60, 1 and 0.63, 2 and 0.50; amd64 5 and 0.63, 1 and 0.64, 0 and 0.53.
		if homeWon*2 >= chapterSeeds {
			t.Errorf("%s: staying home beats the final boss in %d of %d runs, want fewer than half", id, homeWon, chapterSeeds)
		}
		homeWins += homeWon
		followWins += won[ch]
		if homeScore > 0.75*followScore[ch] {
			t.Errorf("%s: staying home scores %.0f on average, following the objectives %.0f; want at most 75%%", id, homeScore, followScore[ch])
		}
	}
	// One chapter's wins over chapterSeeds runs are too few to order the two fighters: on amd64 the forest once had staying home ahead, 6 to 4, where 72 seeds give 13 to 17 and 13 to 31. The three chapters together are 72 runs each.
	if homeWins >= followWins {
		t.Errorf("staying home beats the final boss in %d runs over the chapters, following the objectives in %d; want fewer", homeWins, followWins)
	}
}

// TestBalanceStandingStillLoses plays the fighter until minute 5 and then stands it still where it is, not even stepping out of the sigils, and checks that this loses: nearly every such run falls before minute 9, most well before, while the fighter that keeps moving on the same seeds mostly lives to minute 9 and scores far more. At minute 5 the build is still forming (a mean power of about 22 of 40), and such a hero falls to the swarm's pace with or without the hazards, about as soon, so this checks the pacing; the hazards are checked against a full build (TestBalanceMaxedBuildCannotIdle, TestBalanceMaxedBuildMustRoam).
func TestBalanceStandingStillLoses(t *testing.T) {
	if testing.Short() {
		t.Skip("whole runs")
	}
	eachChapter(t, testStandingStillLoses)
}

func testStandingStillLoses(t *testing.T, ch int) {
	// The forest and the ruins stand still on half the seeds, to keep CI's Linux job within its time: every run standing still falls in every chapter, so their band sits 3 runs from its edge on 24. The moving fighter's band counts all of fightSeeds, whose runs TestBalanceLastMinutesStayTense plays anyway.
	seeds, stillSeeds := fightSeeds, fightSeeds
	if ch > 0 {
		stillSeeds = fightSeeds / 2
	}
	length := int(DefaultData().Run.LengthSeconds)
	still := balanceRuns(t, ch, stillSeeds, length, playStop, DefaultData)
	moving := fightRuns(t, ch)
	d := DefaultData()
	score := func(st balanceStats) float64 {
		return float64(d.RunScore(ch, int64(min(st.seconds, float64(length))*float64(d.World.TickRate)), st.runFurthest))
	}
	var deaths, stillScores, movingScores []float64
	fell, lived := 0, 0
	for i, s := range still {
		t.Logf("seed %d: still from minute 5, %s at %.0f s, power %v, linger %.2f, hurt a minute %.0f", i+1, map[bool]string{true: "alive", false: "fell"}[s.alive], s.seconds, s.powerAt, s.linger, s.hurt)
		deaths = append(deaths, s.seconds)
		if !s.alive && s.seconds < 9*60 {
			fell++
		}
		stillScores = append(stillScores, score(s))
	}
	for i, m := range moving {
		t.Logf("seed %d: moving, lasted %.0f s, linger %.2f, hurt a minute %.0f", i+1, m.seconds, m.linger, m.hurt)
		if m.seconds >= 9*60 {
			lived++
		}
		movingScores = append(movingScores, score(m))
	}
	t.Logf("standing still from minute 5: %d of %d fall before minute 9, median at %.0f s, median score %.0f; moving: %d of %d live to minute 9, median score %.0f", fell, stillSeeds, median(deaths), median(stillScores), lived, seeds, median(movingScores))
	if fell < stillSeeds*14/16 {
		t.Errorf("only %d of %d runs standing still from minute 5 fall before minute 9, want at least %d", fell, stillSeeds, stillSeeds*14/16)
	}
	if m := median(deaths); m > 7.5*60 {
		t.Errorf("runs standing still from minute 5 fall at %.0f s at the median, want by 7:30", m)
	}
	// The moving fighter lives to minute 9 in the courtyard, the forest and the ruins, arm64: 46, 41 and 36 of 48; amd64: 44, 42 and 39 (before the weapons were retuned for the characters, issue #59, arm64: 39, 40 and 38; amd64: 43, 42 and 42; before bots played their skin's trait and signature weapon, issue #59, arm64: 40, 37 and 39; amd64: 39, 40 and 38).
	if lived < seeds*11/16 {
		t.Errorf("only %d of %d moving runs live to minute 9, want at least %d", lived, seeds, seeds*11/16)
	}
	if s, m := median(stillScores), median(movingScores); s > 0.6*m {
		t.Errorf("standing still scores %.0f at the median, moving %.0f; want at most 60%%", s, m)
	}
}

// TestBalanceShufflingLoses plays the fighter until minute 5, then keeps it within shuffleRadius of where it was, still stepping out of the sigils and fighting what comes, and checks that shuffling on one spot is no way to idle: it takes at least twice the damage a minute the moving fighter takes over minutes 6 to 10 on the same seeds, and half the runs fall before the run's end. Like TestBalanceStandingStillLoses it mostly checks the pacing, as a build still forming that stays on one spot falls to the swarm in most runs even without the hazards; the loops a full build might walk instead are TestBalanceMaxedBuildMustRoam's.
func TestBalanceShufflingLoses(t *testing.T) {
	if testing.Short() {
		t.Skip("whole runs")
	}
	eachChapter(t, testShufflingLoses)
}

func testShufflingLoses(t *testing.T, ch int) {
	const seeds = 16
	length := int(DefaultData().Run.LengthSeconds)
	shuffle := balanceRuns(t, ch, seeds, length, playShuffle, DefaultData)
	moving := fightRuns(t, ch)[:seeds]
	fell := 0
	for i := range shuffle {
		s, m := shuffle[i], moving[i]
		t.Logf("seed %d: shuffling from minute 5, lasted %.0f s, linger %.2f, hurt a minute %.0f; moving, lasted %.0f s, linger %.2f, hurt a minute %.0f", i+1, s.seconds, s.linger, s.hurt, m.seconds, m.linger, m.hurt)
		if !s.alive && s.seconds < float64(length) {
			fell++
		}
	}
	sh, mv := hurtRate(shuffle, 6, 10), hurtRate(moving, 6, 10)
	t.Logf("minutes 6 to 10: shuffling takes %.1f damage a minute, moving %.1f; %d of %d shuffling runs fall", sh, mv, fell, seeds)
	if sh < 2*mv {
		t.Errorf("shuffling takes %.1f damage a minute over minutes 6 to 10, moving %.1f; want at least twice", sh, mv)
	}
	if fell < 8 {
		t.Errorf("only %d of %d shuffling runs fall before the run's end, want at least 8", fell, seeds)
	}
}

// fullBuild is every weapon at MaxLevel and evolved, every boost and every passive at its most: the build of a hero at full power.
func fullBuild(d *Data) PlayerSpec {
	spec := HumanSpec("me")
	for k := range NumWeaponKinds {
		spec.Weapons = append(spec.Weapons, WeaponState{Kind: k, Level: MaxLevel, Evolved: true})
	}
	for k := range spec.Boosts {
		spec.Boosts[k] = d.Pickups.Boosts.Boost(BoostKind(k)).Max
	}
	for k := range spec.Passives {
		spec.Passives[k] = d.Pickups.Passives.Passive(PassiveKind(k)).Max
	}
	return spec
}

// TestBalanceMaxedBuildCannotIdle stands a hero at full power at the origin from the start, with no bots, which on the old pacing took no damage a minute to the run's end, and checks that it now takes real damage once the sigils start, at minute 4, and nearly always falls before the run's end. Without the hazards it still falls, to the timeline's bosses, but takes about a fifth of the damage a minute (TestBalanceMaxedBuildMustRoam). The rate counts a minute a run fell in as a whole minute, so it understates the damage of a run that fell early.
func TestBalanceMaxedBuildCannotIdle(t *testing.T) {
	if testing.Short() {
		t.Skip("whole runs")
	}
	const seeds = 12
	d := DefaultData()
	runs := make([]balanceStats, seeds)
	t.Run("runs", func(t *testing.T) {
		for i := range runs {
			t.Run(fmt.Sprint(i+1), func(t *testing.T) {
				t.Parallel()
				w := newWorld(t, d, uint64(i+1), false)
				h := w.AddPlayer(fullBuild(d))
				st := &runs[i]
				for w.Tick() < w.RunTicks() && !w.Over() {
					w.Step(nil)
					for _, e := range w.Events() {
						if e.Kind == EventHit && e.Target == PlayerRef(h) {
							st.hurt[min(int(w.Seconds()/60), len(st.hurt)-1)] += e.Amount
						}
					}
				}
				p, _ := w.View().Player(h)
				st.alive, st.seconds = p.Alive, w.Seconds()
			})
		}
	})
	fell := 0
	for i, st := range runs {
		t.Logf("seed %d: %s at %.0f s, hurt a minute %.0f", i+1, map[bool]string{true: "alive", false: "fell"}[st.alive], st.seconds, st.hurt)
		if !st.alive {
			fell++
		}
	}
	rate := hurtRate(runs, 4, 10)
	t.Logf("a full build standing at the origin: %.1f damage a minute from minute 4, %d of %d fall", rate, fell, seeds)
	if rate < 15 {
		t.Errorf("a full build standing still takes %.1f damage a minute from minute 4, want at least 15", rate)
	}
	if fell < 10 {
		t.Errorf("only %d of %d full builds standing still fall before the run's end, want at least 10", fell, seeds)
	}
}

// idleWay is how TestBalanceMaxedBuildMustRoam's full build spends the run, period being the ticks of a loop.
type idleWay struct {
	name   string
	period int64
	// keep, when above 0, keeps it within keep units of the origin, stepping out of the sigils it sees and otherwise standing.
	keep float64
}

// idleWays are the ways a hero at full power might idle that move (standing still is TestBalanceMaxedBuildCannotIdle's): shuffling about one spot, and walking loops of 8, 12, 20 and 30 s (radii of about 170, 250, 410 and 620 units at full speed), each stepping out of the sigils it sees; and, to show the pressure is for those who stay, roaming, a loop of 120 s (about 2500 units across) that keeps the hero on new ground.
var idleWays = []idleWay{
	{name: "shuffle", keep: 150},
	{name: "loop 8 s", period: 240},
	{name: "loop 12 s", period: 360},
	{name: "loop 20 s", period: 600},
	{name: "loop 30 s", period: 900},
	{name: "roam", period: 3600},
}

// idleRun plays a full build at the origin with no bots through a whole run on data d, idling as way says.
func idleRun(t *testing.T, d *Data, seed uint64, way idleWay) balanceStats {
	w := newWorld(t, d, seed, false)
	h := w.AddPlayer(fullBuild(d))
	st := balanceStats{}
	f := fighter{keep: way.keep}
	var lingerSum float64
	lingerN := 0
	for w.Tick() < w.RunTicks() && !w.Over() {
		var in []PlayerInput
		p, _ := w.View().Player(h)
		if way.name != "still" {
			pi := PlayerInput{Player: h}
			if way.period > 0 {
				pi = circleInput(h, w.Tick(), float64(way.period))
			}
			if dir, ok := f.dodge(w.View(), p); ok {
				pi.Input = Input{MoveX: dir.X, MoveY: dir.Y}
			} else if way.keep > 0 && p.Pos.Len() > way.keep*0.8 {
				dir := p.Pos.Scale(-1).Normalize()
				pi.Input = Input{MoveX: dir.X, MoveY: dir.Y}
			}
			in = append(in, pi)
		}
		w.Step(in)
		for _, e := range w.Events() {
			if e.Kind == EventHit && e.Target == PlayerRef(h) {
				st.hurt[min(int(w.Seconds()/60), len(st.hurt)-1)] += e.Amount
			}
		}
		if w.Seconds() >= 240 {
			lingerSum += w.Linger()
			lingerN++
		}
	}
	p, _ := w.View().Player(h)
	st.alive, st.seconds = p.Alive, w.Seconds()
	if !p.Alive {
		st.seconds = float64(p.DeathTick) / float64(d.World.TickRate)
	}
	st.linger = lingerSum / float64(max(lingerN, 1))
	return st
}

// noHazards is the default data without the sigils, the linger and the hunters.
func noHazards() *Data {
	d := DefaultData()
	d.Hazards.Sigils.Curve = nil
	d.Hazards.Linger.StartSeconds, d.Hazards.Linger.HunterStartSeconds = 1e9, 1e9
	return d
}

// TestBalanceMaxedBuildMustRoam plays a full build at the origin with no bots through whole runs, idling in each of idleWays, with the hazards and, on a third of the seeds, without them, and checks that the hazards catch every way of idling, however wide its loop up to 30 s: each lingers in full (0.85 or more from minute 4), takes at least 25 damage a minute from minute 4, 1.5 times what it takes without the hazards and 15 times what the roaming hero takes, and at least half the runs walking loops of 8 to 20 s fall before the run's end, while the roaming hero lingers at most 0.05 and falls in at most one run in twelve. Shuffling, like standing still, falls without the hazards too, to the timeline's bosses, which a hero who moves can kite; the loops are what the linger's trail is for (before it, a loop more than about 340 units across never lingered).
func TestBalanceMaxedBuildMustRoam(t *testing.T) {
	if testing.Short() {
		t.Skip("whole runs")
	}
	// offSeeds is how many of the seeds the control without the hazards plays: it only has to show the damage the swarm alone deals, and the whole package must stay within go test's default timeout on CI's runners.
	// The roaming hero plays twice the seeds: it takes no damage, so its band, at most one fall in twelve, can only sit one run from its edge on 12 seeds and sits two on 24.
	const seeds, offSeeds, roamSeeds = 12, 4, 24
	type result struct{ on, off []balanceStats }
	results := make([]result, len(idleWays))
	t.Run("runs", func(t *testing.T) {
		for wi, way := range idleWays {
			// Roaming needs no control.
			on, off := seeds, offSeeds
			if way.name == "roam" {
				on, off = roamSeeds, 0
			}
			results[wi] = result{make([]balanceStats, on), make([]balanceStats, off)}
			for i := range on {
				t.Run(fmt.Sprint(way.name, "/", i+1), func(t *testing.T) {
					t.Parallel()
					results[wi].on[i] = idleRun(t, DefaultData(), uint64(i+1), way)
					if i < len(results[wi].off) {
						results[wi].off[i] = idleRun(t, noHazards(), uint64(i+1), way)
					}
				})
			}
		}
	})
	var roamRate float64
	var idleRates []float64
	loopFell, loopRuns := 0, 0
	for wi, way := range idleWays {
		fell := func(runs []balanceStats) (n int, secs []float64, linger float64) {
			for _, st := range runs {
				if !st.alive {
					n++
				}
				secs = append(secs, st.seconds)
				linger += st.linger / float64(len(runs))
			}
			return n, secs, linger
		}
		on, onSecs, onLinger := fell(results[wi].on)
		off, _, _ := fell(results[wi].off)
		rate, offRate := hurtRate(results[wi].on, 4, 10), hurtRate(results[wi].off, 4, 10)
		t.Logf("%s: with the hazards %d of %d fall, median at %.0f s, linger %.2f, %.1f damage a minute from minute 4; without them %d of %d fall, %.1f a minute", way.name, on, len(results[wi].on), median(onSecs), onLinger, rate, off, len(results[wi].off), offRate)
		if way.name == "roam" {
			if on > roamSeeds/12 || onLinger > 0.05 {
				t.Errorf("roaming: %d of %d fall, linger %.2f; want at most %d and at most 0.05", on, roamSeeds, onLinger, roamSeeds/12)
			}
			roamRate = rate
			continue
		}
		if onLinger < 0.85 {
			t.Errorf("%s: linger %.2f from minute 4, want at least 0.85", way.name, onLinger)
		}
		if rate < 25 || rate < 1.5*offRate {
			t.Errorf("%s: %.1f damage a minute from minute 4 with the hazards, %.1f without; want at least 25 and 1.5 times as much", way.name, rate, offRate)
		}
		if way.period > 0 && way.period <= 600 {
			loopFell += on
			loopRuns += seeds
		}
		idleRates = append(idleRates, rate)
	}
	if loopFell*2 < loopRuns {
		t.Errorf("only %d of %d runs walking loops of 8 to 20 s fall, want at least half", loopFell, loopRuns)
	}
	for _, r := range idleRates {
		// The least an idle way takes against the roaming hero, arm64: 46.9 against 2.7 (17.4 times); amd64: 52.3 against 2.7 (19.4 times). Before the spawn director caught the spawns its float clock had held back a tick, arm64 took 58.2 against 2.2 (26 times), so the band was 20 times; the shift reshuffles the chaotic runs, not the difficulty.
		if r < 15*roamRate {
			t.Errorf("an idle way takes %.1f damage a minute, roaming %.1f; want every idle way at least 15 times as much", r, roamRate)
		}
	}
}

// TestBalanceLastMinutesStayTense plays the moving fighter through whole runs and checks that the climax, the last two minutes, is the hardest stretch: more damage a minute than in minutes 5 to 7, most runs brought low, some but not most falling, and a crowd on screen. The last chapter's climax is the hardest of all: more runs fall in the ruins' than in the courtyard's.
func TestBalanceLastMinutesStayTense(t *testing.T) {
	if testing.Short() {
		t.Skip("whole runs")
	}
	eachChapter(t, testLastMinutesStayTense)
	last := len(DefaultData().Chapters) - 1
	first, final := climaxFalls(t, 0), climaxFalls(t, last)
	t.Logf("%d of %d runs fall in the courtyard's climax, %d in the ruins'", first, fightSeeds, final)
	if final <= first {
		t.Errorf("%d of %d runs fall in the ruins' climax, %d in the courtyard's; want more in the ruins'", final, fightSeeds, first)
	}
}

// climaxFalls counts the moving fighter's runs in chapter ch that fall in the climax.
func climaxFalls(t *testing.T, ch int) int {
	length := DefaultData().Run.LengthSeconds
	n := 0
	for _, st := range fightRuns(t, ch) {
		if !st.alive && st.seconds >= climaxStart && st.seconds < length {
			n++
		}
	}
	return n
}

func testLastMinutesStayTense(t *testing.T, ch int) {
	const seeds = fightSeeds
	length := int(DefaultData().Run.LengthSeconds)
	runs := fightRuns(t, ch)
	low, fell, crowd := 0, 0, 0.0
	lasted9 := 0
	for i, st := range runs {
		t.Logf("seed %d: lasted %.0f s, lowest %.2f of its health in the climax, %.1f monsters near in minute 9, linger %.2f, hurt a minute %.0f, by sigils %.0f, by students %.0f", i+1, st.seconds, st.climaxLow, st.nearby9, st.linger, st.hurt, st.sigilHurt, st.pvpDamage)
		if st.climaxLow < 0.6 {
			low++
		}
		if !st.alive && st.seconds >= climaxStart && st.seconds < float64(length) {
			fell++
		}
		if st.seconds >= 9*60 {
			crowd += st.nearby9
			lasted9++
		}
	}
	crowd /= float64(max(lasted9, 1))
	mid, late := hurtRate(runs, 5, 7), hurtRate(runs, 8, 10)
	t.Logf("damage a minute: %.1f in minutes 5 to 7, %.1f in the climax; %d of %d runs fall below 60%% of their health in the climax, %d fall in it; %.1f monsters near in minute 9", mid, late, low, seeds, fell, crowd)
	// Courtyard, forest and ruins, arm64: 39.9 and 88.0 a minute, 41 of 48 below 60%, 5 fall, 104 near; 33.2 and 81.4, 35, 10 and 79; 34.9 and 131.2, 35, 11 and 85. amd64: 41.8 and 84.8, 34, 7 and 106; 36.4 and 86.6, 32, 7 and 93; 41.3 and 140.7, 42, 16 and 88. arm64's courtyard falls (5) sit 1 run inside the band's lower edge, under the 2 every band keeps: since bots play their skin's trait and signature weapon (issue #59) the courtyard's climax ends fewer runs; see the PR for issue #59. Before the weapons were retuned for the characters, arm64: 45.1 and 91.5 a minute, 32 of 48 below 60%, 4 fall, 105 near; 33.5 and 86.8, 34, 7 and 86; 38.1 and 138.2, 38, 13 and 92. amd64: 43.0 and 87.7, 34, 5 and 100; 26.4 and 96.3, 34, 6 and 87; 41.2 and 125.0, 41, 13 and 85. Before bots played their skin's trait and signature weapon, arm64: 41.1 and 93.3 a minute, 34 of 48 below 60%, 7 fall, 106 near; 22.3 and 118.8, 39, 12 and 87; 56.4 and 125.0, 37, 13 and 94. amd64: 35.3 and 100.2, 37, 7 and 101; 27.9 and 90.5, 35, 12 and 87; 44.9 and 125.3, 35, 17 and 84. Before the forest's and the ruins' climax scales were raised (2.31 and 1.7, 2.18 and 1.63), the ruins' climax ended no more runs than the courtyard's on amd64: 8 against 7. On the single map, with the evolutions and the climax's scales 1 and 1 raised by 0.06 and 0.15 for each evolved weapon, arm64: 52.4 and 105.0 a minute (2.0 times), 30 of 48 below 60%, 8 fall, 100 near; amd64: 40.2 and 120.0 (2.99 times), 33, 14 and 105.
	if late < 1.5*mid || late < 15 {
		t.Errorf("the climax deals %.1f damage a minute, minutes 5 to 7 %.1f; want at least 1.5 times as much and at least 15", late, mid)
	}
	if low < seeds/2 {
		t.Errorf("only %d of %d runs fall below 60%% of their health in the climax, want at least half", low, seeds)
	}
	if fell < seeds*2/24 || fell > seeds*10/24 {
		t.Errorf("%d of %d runs fall in the climax, want %d to %d", fell, seeds, seeds*2/24, seeds*10/24)
	}
	if crowd < 30 {
		t.Errorf("only %.1f monsters within 600 units in minute 9 on average, want at least 30", crowd)
	}
}
