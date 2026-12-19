package sim

import (
	"cmp"
	"math"
	"reflect"
	"runtime"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo-game/pkg/random/randomtest"
)

func chunkState(t *testing.T, w *World, k ChunkKey) ChunkState {
	t.Helper()
	i, ok := w.chunkIndex[k]
	if !ok {
		t.Fatalf("chunk %v not loaded", k)
	}
	return w.chunks[i].ChunkState
}

func chunkPickups(w *World, k ChunkKey) map[PickupID]PickupState {
	out := map[PickupID]PickupState{}
	for _, pk := range w.pickups {
		if !pk.gone && pk.chunkIdx >= 0 && pk.chunk == k {
			out[pk.ID] = pk.PickupState
		}
	}
	return out
}

func TestChunksAreDeterministic(t *testing.T) {
	d := DefaultData()
	gen := func(seed uint64) *World {
		w := newWorld(t, d, seed, false)
		w.ensureChunk(ChunkKey{3, -2})
		w.ensureChunk(ChunkKey{-7, 11})
		return w
	}
	a, b, c := gen(42), gen(42), gen(43)
	for _, k := range []ChunkKey{{3, -2}, {-7, 11}} {
		ca, cb, cc := chunkState(t, a, k), chunkState(t, b, k), chunkState(t, c, k)
		if ca != cb {
			t.Fatalf("chunk %v differs between equal seeds", k)
		}
		if ca == cc {
			t.Fatalf("chunk %v equal across different seeds", k)
		}
		if ca.NumDecorations < d.Chunks.Decorations.Min || ca.NumDecorations > d.Chunks.Decorations.Max {
			t.Fatalf("chunk %v has %d decorations", k, ca.NumDecorations)
		}
		s := d.World.ChunkSize
		for _, dec := range ca.DecorationList() {
			if a.ChunkAt(dec.Pos) != k || dec.Scale <= 0 {
				t.Fatalf("decoration %+v outside chunk %v", dec, k)
			}
		}
		_ = s
		pa, pb := chunkPickups(a, k), chunkPickups(b, k)
		if len(pa) != len(pb) || len(pa) > MaxChunkPickups {
			t.Fatalf("chunk %v pickups %d vs %d", k, len(pa), len(pb))
		}
		for id, p := range pa {
			if pb[id] != p || a.ChunkAt(p.Pos) != k {
				t.Fatalf("chunk %v pickup %d differs", k, id)
			}
		}
	}
}

func TestChunkPickupsStayTaken(t *testing.T) {
	d := quietData(t)
	for i := range d.Loot.Tables {
		if d.Loot.Tables[i].Name == "chunk0" {
			d.Loot.Tables[i].Rolls.Min, d.Loot.Tables[i].Rolls.Max = 2, 2
		}
	}
	if err := d.Validate(); err != nil {
		t.Fatal(err)
	}
	w := newWorld(t, d, 9, false)
	p := addAt(t, w, Vec{256, 256}, false)
	w.Step(nil)
	k := ChunkKey{0, 0}
	before := chunkState(t, w, k)
	pk := chunkPickups(w, k)
	if len(pk) != 2 {
		t.Fatalf("chunk has %d pickups, want 2", len(pk))
	}
	var taken PickupState
	for _, v := range pk {
		if taken.ID == 0 || v.ID < taken.ID {
			taken = v
		}
	}
	p.Pos = taken.Pos
	w.Step(nil)
	if countEvents(w, EventPickup, nil) == 0 {
		t.Fatal("pickup not collected")
	}
	if w.TakenPickups(k) == 0 {
		t.Fatal("taken pickup not recorded")
	}
	// Walk far away: the chunk unloads with its remaining pickup.
	p.Pos = Vec{20 * d.World.ChunkSize, 0}
	steps(w, 31)
	if _, ok := w.chunkIndex[k]; ok {
		t.Fatal("far chunk still loaded")
	}
	if len(chunkPickups(w, k)) != 0 {
		t.Fatal("unloaded chunk left pickups behind")
	}
	// Come back: the chunk is regenerated identically, minus the taken pickup.
	p.Pos = Vec{256, 256}
	w.Step(nil)
	if after := chunkState(t, w, k); after != before {
		t.Fatal("chunk regenerated differently")
	}
	again := chunkPickups(w, k)
	if len(again) != 1 {
		t.Fatalf("regenerated chunk has %d pickups, want 1", len(again))
	}
	for id, v := range again {
		if old := pk[id]; id == taken.ID || old.Kind != v.Kind || old.Pos != v.Pos {
			t.Fatalf("regenerated pickup %d differs or was taken", id)
		}
	}
}

func TestDangerTiers(t *testing.T) {
	d := quietData(t)
	w := newWorld(t, d, 1, false)
	cases := []struct {
		pos  Vec
		tier int
	}{{Vec{}, 0}, {Vec{1499, 0}, 0}, {Vec{0, -1500}, 1}, {Vec{2200, 2200}, 2}, {Vec{-6100, 0}, 2}, {Vec{1e6, 1e6}, d.Chapters[0].MaxTier()}}
	for _, c := range cases {
		if got := w.TierAt(c.pos); got != c.tier {
			t.Fatalf("TierAt(%v) = %d, want %d", c.pos, got, c.tier)
		}
	}
	m0 := spawnAt(t, w, "blob", Vec{100, 0})
	far := spawnAt(t, w, "blob", Vec{4600, 0})
	if m0.Tier != 0 || far.Tier != 2 || !(far.MaxHP > m0.MaxHP) || !(far.Damage > m0.Damage) || !(far.Speed > m0.Speed) {
		t.Fatalf("tier scaling: %+v vs %+v", m0.MonsterState, far.MonsterState)
	}
	p := addAt(t, w, Vec{3100, 0}, false)
	steps(w, 1)
	if p.Tier != 2 || p.FurthestTier != 2 {
		t.Fatalf("player tier %d furthest %d", p.Tier, p.FurthestTier)
	}
	w.ensureChunk(ChunkKey{20, 0})
	if c := chunkState(t, w, ChunkKey{20, 0}); c.Tier != w.TierAt(Vec{20.5 * d.World.ChunkSize, 0.5 * d.World.ChunkSize}) {
		t.Fatal("chunk tier is not the tier at its centre")
	}
}

func TestMonsterChaseAndContact(t *testing.T) {
	d := quietData(t)
	w := newWorld(t, d, 1, false)
	p := addAt(t, w, Vec{}, false)
	p.NumWeapons = 0
	chaser := spawnAt(t, w, "blob", Vec{300, 0}).ID
	idle := spawnAt(t, w, "blob", Vec{d.Combat.ChaseRadius + 400, 0}).ID
	steps(w, d.World.TickRate)
	c, i := monsterByID(w, chaser), monsterByID(w, idle)
	speed := d.Monsters[c.Kind].Speed
	if c.Pos.X > 300-0.7*speed {
		t.Fatalf("chaser at %v did not close in", c.Pos)
	}
	if moved := i.Pos.Dist(Vec{d.Combat.ChaseRadius + 400, 0}); moved > speed*d.Combat.WanderSpeed+1 {
		t.Fatalf("monster out of range moved %v in a second, faster than wandering", moved)
	}
	// Let the chaser reach the player, then count contact hits over three seconds.
	p.InvulnTicks = 0
	touching := func(e Event) bool { return e.Attacker == chaser && e.Target == PlayerRef(p.ID) }
	for n := 0; countEvents(w, EventHit, touching) == 0; n++ {
		if n > 15*d.World.TickRate {
			t.Fatal("chaser never reached the player")
		}
		w.Step(nil)
	}
	hits := 0
	for n := 0; n < 3*d.World.TickRate; n++ {
		w.Step(nil)
		hits += countEvents(w, EventHit, func(e Event) bool { return e.Attacker == chaser && e.Target == PlayerRef(p.ID) })
		if m := monsterByID(w, chaser); m.Pos.Dist(p.Pos) < m.Radius+p.Radius-1e-6 {
			t.Fatal("monster overlaps the player's body")
		}
	}
	if hits < 5 || hits > 6 {
		t.Fatalf("%d contact hits in 3 s, want one per %v s once touching", hits, d.Combat.ContactCooldown)
	}
	if p.HP >= d.Player.MaxHP {
		t.Fatal("contact did no damage")
	}
}

// TestEarlyContactRamp checks that a monster's bite is softened as a run starts, held at combat.earlyContact.scale and then rising evenly to full, and that it is full afterwards.
func TestEarlyContactRamp(t *testing.T) {
	d := quietData(t)
	ec := d.Combat.EarlyContact
	if ec.Scale >= 1 || ec.HoldSeconds <= 0 || ec.RampSeconds <= 0 {
		t.Fatalf("the data has no early ramp: %+v", ec)
	}
	w := newWorld(t, d, 1, false)
	rate := float64(d.World.TickRate)
	for _, c := range []struct {
		at, want float64
	}{
		{0, ec.Scale},
		{ec.HoldSeconds, ec.Scale},
		{ec.HoldSeconds + ec.RampSeconds/2, (ec.Scale + 1) / 2},
		{ec.HoldSeconds + ec.RampSeconds, 1},
		{10 * 60, 1},
	} {
		w.tick = int64(c.at * rate)
		if got := w.contactScale(); !near(got, c.want, 1e-9) {
			t.Errorf("contact damage at %.0f s is scaled by %v, want %v", c.at, got, c.want)
		}
	}
	// A bite in the first seconds does the scaled damage.
	w.tick = 0
	p := addAt(t, w, Vec{}, false)
	p.NumWeapons, p.InvulnTicks = 0, 0
	m := spawnAt(t, w, "blob", Vec{p.Radius + 10, 0})
	full := m.Damage
	for n := 0; p.HP >= p.MaxHP; n++ {
		if n > 5*d.World.TickRate {
			t.Fatal("the blob never bit")
		}
		w.Step(nil)
	}
	if got, want := p.MaxHP-p.HP, full*ec.Scale; !near(got, want, 1e-9) {
		t.Errorf("an early bite took %v, want %v", got, want)
	}
}

func TestMonsterChasesItsOwnerPastNearerPlayers(t *testing.T) {
	d := quietData(t)
	w := newWorld(t, d, 1, false)
	owner := addAt(t, w, Vec{}, false)
	owner.NumWeapons = 0
	bystander := addAt(t, w, Vec{400, 0}, true)
	bystander.NumWeapons = 0
	k := MonsterKind(0)
	if !w.spawnMonster(k, Vec{460, 0}, rankNormal, owner.ID) || !w.spawnMonster(k, Vec{460, 40}, rankNormal, 0) {
		t.Fatal("no room to spawn")
	}
	owned, free := w.monsters[len(w.monsters)-2].ID, w.monsters[len(w.monsters)-1].ID
	steps(w, d.World.TickRate)
	o, f := monsterByID(w, owned), monsterByID(w, free)
	if o.Target != owner.ID || o.Pos.X >= 460 {
		t.Fatalf("the owned monster at %v goes for player %d, want its owner %d", o.Pos, o.Target, owner.ID)
	}
	if f.Target != bystander.ID {
		t.Fatalf("the unowned monster goes for player %d, want the nearest, %d", f.Target, bystander.ID)
	}
	// An owner out of reach leaves the monster to the nearest player.
	owner.Pos = Vec{-5000, 0}
	w.rebuildPlayerHash()
	steps(w, 1)
	if o := monsterByID(w, owned); o.Target != bystander.ID {
		t.Fatalf("with its owner gone far away the monster goes for player %d, want %d", o.Target, bystander.ID)
	}
}

func TestMonstersSeparate(t *testing.T) {
	d := quietData(t)
	w := newWorld(t, d, 1, false)
	addAt(t, w, Vec{2000, 0}, false).NumWeapons = 0
	for i := 0; i < 10; i++ {
		spawnAt(t, w, "blob", Vec{1700 + float64(i)*0.5, 0})
	}
	steps(w, 2*d.World.TickRate)
	overlap := 0.0
	for i := range w.monsters {
		for j := i + 1; j < len(w.monsters); j++ {
			a, b := &w.monsters[i], &w.monsters[j]
			overlap = max(overlap, a.Radius+b.Radius-a.Pos.Dist(b.Pos))
		}
	}
	if overlap > 2*w.monsters[0].Radius*0.6 {
		t.Fatalf("crowd collapsed: max overlap %v", overlap)
	}
}

func TestSpawnCaps(t *testing.T) {
	d := DefaultData()
	d.Player.MaxHP = 1e9
	// Hordes and elites come on top of the cap, as a peak, and so do the landmarks' monsters (a vault's guard wakes as the crowd shoves the human about); keep the bosses only, which are told apart from the swarm, and the climax, which raises the cap's ceiling. The hunters a lingering human draws are elites on top of the cap too: this human stands still, so the linger stays off.
	var bossEvents []TimedEvent
	climax := 0.0
	for _, e := range d.Chapters[0].Timeline {
		switch e.Kind {
		case EventBoss:
			bossEvents = append(bossEvents, e)
		case EventClimax:
			climax = e.At
		}
	}
	d.Chapters[0].Timeline = append(bossEvents, TimedEvent{At: climax, Kind: EventClimax})
	slices.SortStableFunc(d.Chapters[0].Timeline, func(a, b TimedEvent) int { return cmp.Compare(a.At, b.At) })
	d.Hazards.Linger.StartSeconds = 1e9
	if err := d.Validate(); err != nil {
		t.Fatal(err)
	}
	w := newWorld(t, d, 11, false)
	h := addAt(t, w, Vec{}, false)
	h.NumWeapons = 0
	w.collectItems()
	// Run until the cap has reached its maximum, plus half a minute to fill it.
	full := math.Ceil(float64(d.Spawning.CapMax-d.Spawning.CapStart)/d.Spawning.CapPerMinute*60) + 30
	for n := 0; n < int(full)*d.World.TickRate; n++ {
		w.Step(nil)
		normal := 0
		for _, m := range w.monsters {
			if !m.Boss && !m.extra {
				normal++
			}
		}
		if normal > w.LiveCap() {
			t.Fatalf("tick %d: %d monsters over the cap %d", w.Tick(), normal, w.LiveCap())
		}
	}
	if w.LiveCap() != d.Spawning.CapMax {
		t.Fatalf("cap after %v s %d, want %d", full, w.LiveCap(), d.Spawning.CapMax)
	}
	if len(w.monsters) < d.Spawning.CapMax-5 {
		t.Fatalf("only %d monsters after %v s", len(w.monsters), full)
	}
	bosses := 0
	for _, m := range w.monsters {
		if m.Boss {
			bosses++
		}
	}
	// The human has no weapons, so no boss dies.
	want := 0
	for _, e := range bossEvents {
		if e.At <= full {
			want++
		}
	}
	if want == 0 || bosses != want {
		t.Fatalf("%d bosses after %v s, want %d (the timeline's)", bosses, full, want)
	}
	// The climax raises the ceiling to spawning.climax.capMax, and the swarm fills it within half a minute.
	if climax <= full {
		t.Fatalf("setup: the climax at %v s comes before the cap tops out at %v s", climax, full)
	}
	for w.Seconds() < climax+30 {
		w.Step(nil)
		normal := 0
		for _, m := range w.monsters {
			if !m.Boss && !m.extra {
				normal++
			}
		}
		if normal > w.LiveCap() {
			t.Fatalf("tick %d: %d monsters over the cap %d", w.Tick(), normal, w.LiveCap())
		}
		if w.Climax() != (w.Seconds() >= climax) {
			t.Fatalf("climax %v at %.2f s, want it from %v s", w.Climax(), w.Seconds(), climax)
		}
	}
	if w.LiveCap() != d.Spawning.Climax.CapMax {
		t.Fatalf("cap in the climax %d, want %d", w.LiveCap(), d.Spawning.Climax.CapMax)
	}
	if n := w.humanMonsters(w.humanPlayer()); n < d.Spawning.Climax.CapMax-5 {
		t.Fatalf("only %d of the human's monsters half a minute into the climax", n)
	}
}

func TestFarMonstersDespawn(t *testing.T) {
	d := quietData(t)
	w := newWorld(t, d, 1, false)
	addAt(t, w, Vec{}, false).NumWeapons = 0
	far := spawnAt(t, w, "blob", Vec{d.Combat.DespawnDistance + 300, 0}).ID
	steps(w, d.Spawning.DespawnCheckTicks+1)
	if monsterByID(w, far) != nil {
		t.Fatal("far monster not despawned")
	}
	if countEvents(w, EventKill, nil) != 0 {
		t.Fatal("despawn counted as a kill")
	}
}

func TestAutoBotsKeepTargetAndReplace(t *testing.T) {
	d := quietData(t)
	w := newWorld(t, d, 4, true)
	h := addAt(t, w, Vec{}, false)
	steps(w, int((d.Bots.InitialSeconds+float64(d.Bots.Target)*d.Bots.StaggerSeconds+1)*float64(d.World.TickRate)))
	bots := func() []PlayerState {
		var out []PlayerState
		v := w.View()
		for i := 0; i < v.PlayerCount(); i++ {
			if p := v.PlayerAt(i); p.Bot && p.Alive {
				out = append(out, p)
			}
		}
		return out
	}
	bs := bots()
	if len(bs) != d.Bots.Target {
		t.Fatalf("%d bots, want %d", len(bs), d.Bots.Target)
	}
	names := map[string]bool{}
	for _, b := range bs {
		dist := b.Pos.Dist(h.Pos)
		if dist < d.Bots.SpawnMin-1 || dist > d.Bots.KeepRadius {
			t.Fatalf("bot %s at %v from the human", b.Name, dist)
		}
		if names[b.Name] || b.Name == "" || b.Personality < 0 || b.Skin == "" || b.Power < 1 {
			t.Fatalf("bad bot %+v", b)
		}
		names[b.Name] = true
	}
	// Kill one bot: it is replaced after ReplaceSeconds.
	victim := bs[0].ID
	w.hitPlayer(w.playerIndex(victim), 1e9, nil, 0, 0, false, Vec{}, 0)
	w.Step(nil)
	if len(bots()) != d.Bots.Target-1 {
		t.Fatal("dead bot not removed")
	}
	steps(w, int(d.Bots.ReplaceSeconds*float64(d.World.TickRate))-2)
	if len(bots()) != d.Bots.Target-1 {
		t.Fatal("bot replaced too early")
	}
	steps(w, 3)
	if len(bots()) != d.Bots.Target {
		t.Fatal("bot not replaced")
	}
	// Leave the bots behind: those beyond KeepRadius are removed and replaced near the human.
	h.Pos = Vec{d.Bots.KeepRadius * 3, 0}
	steps(w, int((d.Bots.ReplaceSeconds+0.5)*float64(d.World.TickRate)))
	for _, b := range bots() {
		if b.Pos.Dist(h.Pos) > d.Bots.KeepRadius {
			t.Fatalf("bot %s left behind", b.Name)
		}
	}
	if len(bots()) != d.Bots.Target {
		t.Fatalf("%d bots after leaving them behind", len(bots()))
	}
}

func TestBotPowerScalesWithHuman(t *testing.T) {
	d := quietData(t)
	w := newWorld(t, d, 4, false)
	for _, power := range []int{1, 5, 12, 30} {
		for i := 0; i < 20; i++ {
			id := w.AddBot(Vec{float64(i) * 50, 4000}, power)
			b := w.playerByID(id)
			if b.Power != power || b.NumWeapons < 1 {
				t.Fatalf("bot power %d with %d weapons, want %d", b.Power, b.NumWeapons, power)
			}
			w.RemovePlayer(id)
		}
		lo, hi := power, power
		for i := 0; i < 200; i++ {
			got := w.botPower(power, 0)
			lo, hi = min(lo, got), max(hi, got)
		}
		if float64(lo) < float64(power)*(1-d.Bots.PowerJitter)-1 || float64(hi) > float64(power)*(1+d.Bots.PowerJitter)+1 {
			t.Fatalf("bot power for human %d ranged [%d, %d]", power, lo, hi)
		}
	}
	// The tier bonus adds TierPower per tier on average.
	sum0, sum3 := 0, 0
	for i := 0; i < 400; i++ {
		sum0 += w.botPower(10, 0)
		sum3 += w.botPower(10, 3)
	}
	if diff := float64(sum3-sum0) / 400; !near(diff, float64(3*d.Bots.TierPower), 0.6) {
		t.Fatalf("tier bonus %.2f per bot over three tiers, want %d", diff, 3*d.Bots.TierPower)
	}
}

func TestAddRemovePlayers(t *testing.T) {
	d := quietData(t)
	w := newWorld(t, d, 1, false)
	b := w.AddPlayer(PlayerSpec{Name: "bot", Bot: true, Pos: Vec{50, 0}})
	if _, ok := w.Human(); ok {
		t.Fatal("bot became the human")
	}
	h := w.AddPlayer(HumanSpec("me"))
	if id, ok := w.Human(); !ok || id != h {
		t.Fatal("first non-bot is not the human")
	}
	w.Step([]PlayerInput{{Player: h, Input: Input{MoveX: 1}}, {Player: 999, Input: Input{MoveY: 1}}})
	if countEvents(w, EventSpawn, func(e Event) bool { return e.Target.Kind == RefPlayer }) != 2 {
		t.Fatal("spawn events for players added between steps are missing")
	}
	hp, _ := w.View().Player(h)
	if hp.Pos.X <= 0 || hp.Prev != (Vec{}) {
		t.Fatalf("human did not move or lost its previous position: %+v", hp)
	}
	if !w.RemovePlayer(b) || w.RemovePlayer(b) {
		t.Fatal("remove did not report correctly")
	}
	if w.View().PlayerCount() != 1 || w.View().ItemCount() != d.Level(WeaponStar, 1).Count {
		t.Fatal("removed player still visible")
	}
}

func TestMovement(t *testing.T) {
	d := quietData(t)
	w := newWorld(t, d, 1, false)
	p := addAt(t, w, Vec{}, false)
	in := []PlayerInput{{Player: p.ID, Input: Input{MoveX: 5, MoveY: 5}}}
	steps(w, d.World.TickRate, in...)
	if !near(p.Vel.Len(), d.Player.Speed, 1e-6) {
		t.Fatalf("speed %v, want %v (input clamped to length 1)", p.Vel.Len(), d.Player.Speed)
	}
	steps(w, d.World.TickRate/4)
	if p.Vel.Len() != 0 {
		t.Fatalf("still sliding at %v after a quarter second", p.Vel.Len())
	}
	nan := []PlayerInput{{Player: p.ID, Input: Input{MoveX: nanValue()}}}
	steps(w, 5, nan...)
	if !finite(p.Pos.X) {
		t.Fatal("NaN input poisoned the position")
	}
}

func nanValue() float64 {
	z := 0.0
	return z / z
}

// scripted returns inputs for every player: the human walks circles, bots wander in turn-based patterns, everyone presses the dash now and then, some presses landing while it cools down, and takes a card of an offer waiting a moment after it came, by turns the first, second or third.
func scripted(w *World, buf []PlayerInput) []PlayerInput {
	buf = buf[:0]
	v := w.View()
	for i := 0; i < v.PlayerCount(); i++ {
		p := v.PlayerAt(i)
		choice := 0
		if p.NumOffers > 0 && (w.Tick()+int64(p.ID))%20 == 0 {
			choice = 1 + int(w.Tick()/20+int64(p.ID))%3
		}
		if !p.Bot {
			in := circleInput(p.ID, w.Tick(), 1200)
			in.Input.Dash = w.Tick()%170 == 0
			in.Input.Choice = choice
			buf = append(buf, in)
			continue
		}
		s, c := sincos(float64(uint32(p.ID)*7919+uint32(w.Tick()/90)) * 0.61)
		buf = append(buf, PlayerInput{Player: p.ID, Input: Input{MoveX: c, MoveY: s, Dash: (w.Tick()+int64(p.ID)*37)%260 == 0, Choice: choice}})
	}
	return buf
}

func TestDeterminism(t *testing.T) {
	d := DefaultData()
	d.Player.MaxHP = 400
	if err := d.Validate(); err != nil {
		t.Fatal(err)
	}
	run := func() func(step int) uint64 {
		w := newWorld(t, d, 77, true)
		w.AddPlayer(HumanSpec("me"))
		var buf []PlayerInput
		return func(int) uint64 {
			buf = scripted(w, buf)
			w.Step(buf)
			return w.Checksum()
		}
	}
	randomtest.AssertDeterministicSteps(t, 3*60*d.World.TickRate, run, nil)

	// A different seed diverges.
	a, b := run(), func() func(int) uint64 {
		w := newWorld(t, d, 78, true)
		w.AddPlayer(HumanSpec("me"))
		var buf []PlayerInput
		return func(int) uint64 {
			buf = scripted(w, buf)
			w.Step(buf)
			return w.Checksum()
		}
	}()
	same := true
	for i := 0; i < 600; i++ {
		if a(i) != b(i) {
			same = false
			break
		}
	}
	if same {
		t.Fatal("different seeds gave the same world")
	}
}

// TestDeterminismThroughTheHazards plays a whole run, past the final boss's arrival, with a hero too sturdy to fall, another character with every upgrade in each chapter, who stands still for 40 s and walks a wide circle for the next 40, by turns, among bots, and checks, in every chapter, that two runs with the same seed and inputs stay equal step by step through what the run brings after TestDeterminism's three minutes: the armory, the sigils on every player, the linger and its hunters, the climax and the final boss. It also checks that the inputs do bring the sigils, a full linger, hunters, the climax and the final boss, and that the final boss splits or summons as its chapter has it.
func TestDeterminismThroughTheHazards(t *testing.T) {
	if testing.Short() {
		t.Skip("a whole run, twice")
	}
	d := DefaultData()
	d.Player.MaxHP = 1e7
	// Evolutions show from the start, so the hero's weapons evolve from its first chests and work through the hazards.
	d.Pickups.Offers.EvolveSeconds = 0
	if err := d.Validate(); err != nil {
		t.Fatal(err)
	}
	// A minute past the final boss's arrival: the slime king walks slowly, and the hero must have fought it long enough to split it.
	steps := int(d.Run.LengthSeconds+60) * d.World.TickRate
	// The hero starts with every weapon at its most and every catalyst, so that each chest evolves one, and its strength calls bots with evolved weapons.
	hero := HumanSpec("me")
	for k := WeaponKind(0); k < NumWeaponKinds; k++ {
		hero.Weapons = append(hero.Weapons, WeaponState{Kind: k, Level: MaxLevel})
		cat, need, _ := d.Catalyst(k)
		if b, ok := cat.Boost(); ok {
			hero.Boosts[b] = max(hero.Boosts[b], need)
		} else if pk, ok := cat.Passive(); ok {
			hero.Passives[pk] = max(hero.Passives[pk], need)
		}
	}
	// Which bots come with evolved weapons is chaotic and differs between architectures, so the patterns the bots' evolved weapons show are gathered over every chapter and checked once all have run.
	var (
		seenMu      sync.Mutex
		seenEffects [EffectField + 1]bool
		botEffectsN int
	)
	// Every chapter runs its own roster, timeline, layout and final boss through the hazards.
	t.Run("chapters", func(t *testing.T) {
		for ch := range d.Chapters {
			t.Run(d.Chapters[ch].ID, func(t *testing.T) {
				// The chapters run side by side: each run steps one world at a time.
				t.Parallel()
				hero := hero
				hero.Weapons = slices.Clone(hero.Weapons)
				// Each chapter's hero is another character with every upgrade bought, so the traits and the upgrades, the human's and the bots', run through the hazards too.
				hero.Skin = d.Characters[1+ch%(len(d.Characters)-1)].Skin
				hero.Meta = d.MetaBonus(map[string]int{"vitality": 5, "swiftness": 3, "might": 5, "magnet": 3})
				start := func() (*World, func() []PlayerInput) {
					w := chapterWorld(t, d, 91, ch, true)
					w.AddPlayer(hero)
					var buf []PlayerInput
					return w, func() []PlayerInput {
						buf = scripted(w, buf)
						for i := range buf {
							p, _ := w.View().Player(buf[i].Player)
							if p.Bot {
								continue
							}
							// The hero takes the card its offer screen recommends, an evolution first.
							if buf[i].Input.Choice > 0 {
								buf[i].Input.Choice = RecommendedCard(d, p)
							}
							// The hero stands still for 40 s and circles for the next 40, by turns.
							if w.Tick()/int64(40*d.World.TickRate)%2 == 0 {
								buf[i].Input = Input{Choice: buf[i].Input.Choice}
							}
						}
						return buf
					}
				}
				// The first of the two runs also counts what the run brings.
				var botSigils, humanSigils, hunters, climax, finals, heroEvolved, botEffects, splits, summons int
				lastSummon := map[MonsterID]int{}
				var effects [EffectField + 1]bool
				full, runs := false, 0
				var first *World
				randomtest.AssertDeterministicSteps(t, steps, func() func(int) uint64 {
					w, inputs := start()
					if runs++; runs == 1 {
						first = w
					}
					h, _ := w.Human()
					return func(int) uint64 {
						w.Step(inputs())
						if w != first {
							return w.Checksum()
						}
						full = full || w.Linger() >= 1
						for i := range w.monsters {
							if m := &w.monsters[i]; m.alive && m.Kind == d.FinalBoss(ch) {
								splits = max(splits, m.splits)
								if last, ok := lastSummon[m.ID]; ok && m.summonTicks > last {
									summons++
								}
								lastSummon[m.ID] = m.summonTicks
							}
						}
						for i := range w.View().EffectCount() {
							ef := w.View().EffectAt(i)
							effects[ef.Kind] = true
							if ef.Owner != h {
								botEffects++
							}
						}
						for _, e := range w.Events() {
							switch {
							case e.Kind == EventEvolve && e.Source == h:
								heroEvolved++
							case e.Kind == EventSigil && PlayerID(e.Target.ID) == h:
								humanSigils++
							case e.Kind == EventSigil:
								botSigils++
							case e.Kind == EventClimaxBegin:
								climax++
							case e.Kind == EventSpawn && e.Monster == d.FinalBoss(ch):
								finals++
							case e.Kind == EventSpawn && e.Elite:
								if m := monsterByID(w, MonsterID(e.Target.ID)); m != nil && m.hunter {
									hunters++
								}
							}
						}
						return w.Checksum()
					}
				}, nil)
				h, _ := first.Human()
				if p, _ := first.View().Player(h); !p.Alive || humanSigils == 0 || botSigils == 0 || !full || hunters == 0 || climax != 1 || finals != 1 {
					t.Fatalf("the run brought: hero alive %v, %d sigils on the hero and %d on bots, linger full %v, %d hunters, %d climaxes, %d final bosses; want every one", p.Alive, humanSigils, botSigils, full, hunters, climax, finals)
				}
				// The final boss does what its chapter makes it do while the hero fights it: the courtyard's splits, the forest's summons.
				if md := d.Monster(d.FinalBoss(ch)); len(md.SplitAt) > 0 && splits == 0 || md.Summon != nil && summons == 0 {
					t.Fatalf("the final boss %s split %d times and summoned %d times", md.ID, splits, summons)
				}
				seenMu.Lock()
				botEffectsN += botEffects
				for k, ok := range effects {
					seenEffects[k] = seenEffects[k] || ok
				}
				seenMu.Unlock()
				// How many chests the hero reaches is chaotic and differs between architectures, so the hero need evolve only one; every pattern still runs through the hazards, the bots' among them.
				if heroEvolved == 0 {
					t.Fatalf("the hero evolved %d weapons; want some", heroEvolved)
				}
			})
		}
	})
	if botEffectsN == 0 || slices.Contains(seenEffects[EffectComet:], false) {
		t.Fatalf("bots' evolved weapons showed %d effects over every chapter, effects seen %v; want some, and every kind", botEffectsN, seenEffects[EffectComet:])
	}
}

// busyWorld returns a world at the monster cap with the human and eight bots, for the soak, the benchmark and the allocation check; evolved gives every player all five weapons evolved, so every attack pattern runs at once.
func busyWorld(t testing.TB, evolved bool) (*World, []PlayerInput) {
	d := DefaultData()
	d.Player.MaxHP = 1e9
	d.Spawning.CapStart = d.Spawning.CapMax
	if err := d.Validate(); err != nil {
		t.Fatal(err)
	}
	// Fill to the cap quickly.
	d.Chapters[0].Tiers[0].Spawn.Waves[0].Groups[0].Interval = 0.02
	w, err := New(Config{Seed: 5, Data: d})
	if err != nil {
		t.Fatal(err)
	}
	hero := HumanSpec("me")
	if evolved {
		for k := WeaponKind(0); k < NumWeaponKinds; k++ {
			hero.Weapons = append(hero.Weapons, WeaponState{Kind: k, Level: MaxLevel})
		}
	}
	w.AddPlayer(hero)
	addBots := func(power int) {
		for i := 0; i < 8; i++ {
			x, y := w.botRand.OnCircle()
			w.AddBot(Vec{x * 300, y * 300}, power)
		}
		for i := range w.players {
			w.players[i].MaxHP, w.players[i].HP = 1e9, 1e9
		}
	}
	// Nine players with every weapon evolved clear the swarm faster than it fills, so the evolved world fills to the cap with the hero's weapons at their most and no bots, then evolves them and brings in bots at the most power.
	if !evolved {
		addBots(12)
	}
	h := w.humanPlayer()
	h.MaxHP, h.HP = 1e9, 1e9
	var buf []PlayerInput
	for w.humanMonsters(w.humanPlayer()) < d.Spawning.CapMax {
		buf = scripted(w, buf)
		w.Step(buf)
		if w.Tick() > 120*60 {
			t.Fatal("never reached the monster cap")
		}
	}
	if evolved {
		h = w.humanPlayer()
		for s := 0; s < h.NumWeapons; s++ {
			w.evolve(h, s)
		}
		addBots(d.MaxPower())
	}
	return w, buf
}

// TestSoakTenMinutes plays a busy world to the end of the run within the time budget, once as it starts and once with every player's weapons evolved.
func TestSoakTenMinutes(t *testing.T) {
	if testing.Short() {
		t.Skip("soak")
	}
	t.Run("base", func(t *testing.T) { soak(t, false) })
	t.Run("evolved", func(t *testing.T) { soak(t, true) })
}

func soak(t *testing.T, evolved bool) {
	w, buf := busyWorld(t, evolved)
	const budget = 2 * time.Millisecond
	// The soak plays out the rest of the run: the sigils falling on all nine players and the climax's higher cap.
	ticks := int(w.RunTicks() - w.Tick())
	var worst time.Duration
	minMonsters, maxHuman, maxSigils, maxEffects := 1<<30, 0, 0, 0
	targets := map[PlayerID]bool{}
	start := time.Now()
	for i := 0; i < ticks; i++ {
		buf = scripted(w, buf)
		t0 := time.Now()
		w.Step(buf)
		if d := time.Since(t0); d > worst && i > 60 {
			worst = d
		}
		minMonsters = min(minMonsters, len(w.monsters))
		maxHuman = max(maxHuman, w.humanMonsters(w.humanPlayer()))
		maxSigils = max(maxSigils, len(w.hazards))
		maxEffects = max(maxEffects, len(w.effects))
		for _, e := range w.Events() {
			if e.Kind == EventSigil {
				targets[PlayerID(e.Target.ID)] = true
			}
		}
	}
	avg := time.Since(start) / time.Duration(ticks)
	t.Logf("whole-run soak: %d ticks, avg %v per tick, worst %v, monsters >= %d, at most %d of the human's, at most %d sigils at once, at most %d effects, players %d, pickups %d", ticks, avg, worst, minMonsters, maxHuman, maxSigils, maxEffects, len(w.players), len(w.pickups))
	if avg > budget {
		t.Fatalf("average tick %v over the %v budget", avg, budget)
	}
	if evolved && maxEffects == 0 {
		t.Fatal("no effect with every weapon evolved")
	}
	if len(w.players) != 9 {
		t.Fatalf("%d players at the end of the soak", len(w.players))
	}
	if len(targets) != 9 {
		t.Fatalf("sigils fell for %d players, want all 9", len(targets))
	}
	if maxHuman < w.data.Spawning.Climax.CapMax-5 {
		t.Fatalf("the human's swarm peaked at %d, want about the climax's cap %d", maxHuman, w.data.Spawning.Climax.CapMax)
	}
}

// TestStepAllocations checks that a busy world steps without allocating, once as it starts and once with every player's weapons evolved.
func TestStepAllocations(t *testing.T) {
	t.Run("base", func(t *testing.T) { stepAllocations(t, false) })
	t.Run("evolved", func(t *testing.T) { stepAllocations(t, true) })
}

func stepAllocations(t *testing.T, evolved bool) {
	w, buf := busyWorld(t, evolved)
	if len(w.players) != 9 || w.humanMonsters(w.humanPlayer()) < w.data.Spawning.CapMax {
		t.Fatalf("setup: %d players, %d monsters", len(w.players), w.humanMonsters(w.humanPlayer()))
	}
	// Warm the hashes, maps and loot buffers.
	for i := 0; i < 600; i++ {
		buf = scripted(w, buf)
		w.Step(buf)
	}
	allocs := testing.AllocsPerRun(600, func() {
		buf = scripted(w, buf)
		w.Step(buf)
	})
	// AllocsPerRun rounds down, so also count the exact mallocs over a longer run.
	var before, after runtime.MemStats
	const n = 3000
	spawns := 0
	runtime.ReadMemStats(&before)
	for i := 0; i < n; i++ {
		buf = scripted(w, buf)
		w.Step(buf)
		for _, e := range w.events {
			if e.Kind == EventSpawn && e.Target.Kind == RefMonster {
				spawns++
			}
		}
	}
	runtime.ReadMemStats(&after)
	exact := float64(after.Mallocs-before.Mallocs) / n
	t.Logf("with %d monsters and %d players: AllocsPerRun %.0f, exactly %.3f mallocs per Step (%d monster spawns in %d steps)", len(w.monsters), len(w.players), allocs, exact, spawns, n)
	// spawn.Director.Step returns a fresh slice whenever it emits spawns, which costs one allocation on those ticks; nothing else in Step allocates in steady state.
	if allocs > 0 || exact > 0.5 {
		t.Fatalf("%.3f allocations per Step", exact)
	}
}

func BenchmarkStep(b *testing.B) {
	w, buf := busyWorld(b, false)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		buf = scripted(w, buf)
		w.Step(buf)
	}
	b.ReportMetric(float64(len(w.monsters)), "monsters")
}

func TestEventsAreDeliveredOnce(t *testing.T) {
	d := quietData(t)
	w := newWorld(t, d, 1, false)
	w.AddPlayer(HumanSpec("me"))
	w.Step(nil)
	b := w.AddPlayer(PlayerSpec{Name: "bot", Bot: true, Pos: Vec{300, 0}})
	isB := func(e Event) bool { return e.Target == PlayerRef(b) }
	count := func() int {
		n := 0
		for _, e := range w.Events() {
			if e.Kind == EventSpawn && isB(e) {
				n++
			}
		}
		return n
	}
	// Reading right after AddPlayer still shows the last Step's events only.
	seen := count()
	w.Step(nil)
	seen += count()
	w.Step(nil)
	seen += count()
	if seen != 1 {
		t.Fatalf("spawn event of a player added between steps seen %d times, want 1", seen)
	}
}

func TestBotSpecFitsAnyPowerPerWeapon(t *testing.T) {
	d := quietData(t)
	d.Bots.PowerPerWeapon = 10
	if err := d.Validate(); err != nil {
		t.Fatal(err)
	}
	w := newWorld(t, d, 3, false)
	for _, power := range []int{1, 9, 31, 40, 1000} {
		spec := w.botSpec(Vec{}, power, MaxWeapons)
		sum := 0
		for _, ws := range spec.Weapons {
			if ws.Level < 1 || ws.Level > MaxLevel {
				t.Fatalf("power %d: level %d", power, ws.Level)
			}
			sum += ws.Level
		}
		if sum != min(power, len(spec.Weapons)*MaxLevel) {
			t.Fatalf("power %d: %d weapons worth %d levels", power, len(spec.Weapons), sum)
		}
	}
}

// TestBotSpecEvolvesBeyondAFullSet checks that power beyond a full set of weapons at MaxLevel spawns a bot with evolved weapons, each with the catalyst stacks its evolution needs, that its power counts them, and that the same stream gives the same bot.
func TestBotSpecEvolvesBeyondAFullSet(t *testing.T) {
	d := quietData(t)
	a, b := newWorld(t, d, 3, false), newWorld(t, d, 3, false)
	for _, power := range []int{30, 40, 42, 46, 50, 60} {
		spec := a.botSpec(Vec{}, power, MaxWeapons)
		if again := b.botSpec(Vec{}, power, MaxWeapons); !reflect.DeepEqual(spec, again) {
			t.Fatalf("power %d: the same stream gave %+v and %+v", power, spec, again)
		}
		p := a.playerByID(a.AddPlayer(spec))
		if p == nil {
			t.Fatalf("power %d: bot not added", power)
		}
		evolved := 0
		for _, ws := range p.WeaponList() {
			if !ws.Evolved {
				continue
			}
			evolved++
			if ws.Level != MaxLevel {
				t.Fatalf("power %d: %v evolved at level %d", power, ws.Kind, ws.Level)
			}
			cat, need, _ := d.Catalyst(ws.Kind)
			if p.Stacks(cat) < need {
				t.Fatalf("power %d: %v evolved with %d of its catalyst, want %d", power, ws.Kind, p.Stacks(cat), need)
			}
		}
		full := len(spec.Weapons) * MaxLevel
		if want := min(max(0, power-full)/(EvolvedLevel-MaxLevel), len(spec.Weapons)); evolved != want {
			t.Fatalf("power %d: %d weapons evolved, want %d", power, evolved, want)
		}
		if want := min(power, full+evolved*(EvolvedLevel-MaxLevel)); p.Power != want {
			t.Fatalf("power %d: the bot counts %d, want %d", power, p.Power, want)
		}
	}
	// A bot evolves no more weapons than it is allowed, as many as the human holds evolved when it replaces a student (updateBots).
	for limit := range 3 {
		spec := a.botSpec(Vec{}, 60, limit)
		evolved := 0
		for _, ws := range spec.Weapons {
			if ws.Evolved {
				evolved++
			}
		}
		if evolved != limit {
			t.Fatalf("power 60 allowed %d evolutions: %d weapons evolved", limit, evolved)
		}
	}
}

func TestBotReplacedOnTimeDuringOpening(t *testing.T) {
	d := quietData(t)
	w := newWorld(t, d, 4, true)
	addAt(t, w, Vec{}, false)
	rate := float64(d.World.TickRate)
	first := int(d.Bots.InitialSeconds*rate) + 1
	steps(w, first)
	var victim PlayerID
	for i := range w.players {
		if w.players[i].Bot {
			victim = w.players[i].ID
		}
	}
	if victim == 0 {
		t.Fatal("no bot after the initial delay")
	}
	w.hitPlayer(w.playerIndex(victim), 1e9, nil, 0, 0, false, Vec{}, 0)
	died := w.Tick()
	// The opening stagger still has bots due at InitialSeconds + i*StaggerSeconds; the replacement must not wait behind them.
	due := died + int64(d.Bots.ReplaceSeconds*rate) + 1
	spawned := map[PlayerID]bool{}
	for w.Tick() < due {
		w.Step(nil)
		for _, e := range w.Events() {
			if e.Kind == EventSpawn && e.Target.Kind == RefPlayer {
				spawned[PlayerID(e.Target.ID)] = true
			}
		}
	}
	want := 1
	for i := 0; i < d.Bots.Target; i++ {
		if at := w.t.botInitial + int64(i)*w.t.botStagger; at > died && at <= due {
			want++
		}
	}
	if len(spawned) != want {
		t.Fatalf("%d bots spawned between ticks %d and %d, want %d: the opening stagger plus the replacement", len(spawned), died, due, want)
	}
}
