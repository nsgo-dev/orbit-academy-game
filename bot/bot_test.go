package bot

import (
	"math"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo-game/pkg/loot"
	"github.com/nsgo-dev/orbit-academy-game/sim"
)

// quietData returns the default data with no monster spawns and no landmarks; pickups also go when noPickups is set, so a test controls every entity.
func quietData(t testing.TB, noPickups bool) *sim.Data {
	t.Helper()
	d := sim.DefaultData()
	d.Spawning.CapStart, d.Spawning.CapMax = 0, 0
	d.Spawning.Local.Cap = 0
	for i := range d.Chapters {
		d.Chapters[i].Timeline = nil
	}
	d.Hazards.Sigils.Curve = nil
	d.Hazards.Linger.StartSeconds = 1e9
	// No landmark stands near enough to matter: an altar's wave or a vault's guard would add monsters the test does not control.
	d.Landmarks.ClearRadius = 1e9
	if noPickups {
		for i := range d.Loot.Tables {
			if strings.HasPrefix(d.Loot.Tables[i].Name, "chunk") {
				d.Loot.Tables[i].Rolls = loot.Exactly(0)
			}
		}
	}
	if err := d.Validate(); err != nil {
		t.Fatal(err)
	}
	return d
}

func newWorld(t testing.TB, d *sim.Data, seed uint64, autoBots bool) *sim.World {
	t.Helper()
	w, err := sim.New(sim.Config{Seed: seed, Data: d, AutoBots: autoBots})
	if err != nil {
		t.Fatal(err)
	}
	return w
}

func add(t testing.TB, w *sim.World, spec sim.PlayerSpec) sim.PlayerID {
	t.Helper()
	if spec.Skin == "" {
		spec.Skin = "frog"
	}
	id := w.AddPlayer(spec)
	if id == 0 {
		t.Fatal("world full")
	}
	return id
}

func player(t testing.TB, w *sim.World, id sim.PlayerID) sim.PlayerState {
	t.Helper()
	p, ok := w.View().Player(id)
	if !ok {
		t.Fatalf("player %d missing", id)
	}
	return p
}

func weapon(id string, level int) sim.WeaponState {
	k, ok := sim.WeaponKindByID(id)
	if !ok {
		panic("no weapon " + id)
	}
	return sim.WeaponState{Kind: k, Level: level}
}

func personalityIndex(t testing.TB, d *sim.Data, id string) int {
	t.Helper()
	for i, p := range d.Bots.Personalities {
		if p.ID == id {
			return i
		}
	}
	t.Fatalf("no personality %s", id)
	return -1
}

func TestBotCollectsNearbyPickup(t *testing.T) {
	d := quietData(t, false)
	for seed := uint64(1); seed <= 4; seed++ {
		w := newWorld(t, d, seed, false)
		start := sim.Vec{X: 700, Y: 300}
		id := add(t, w, sim.PlayerSpec{Name: "b", Bot: true, Personality: personalityIndex(t, d, "sweet"), Pos: start, Weapons: []sim.WeaponState{weapon("star", 1)}})
		w.Step(nil)
		pks := w.View().PickupsNear(start, 300, nil)
		if len(pks) == 0 {
			continue
		}
		var mem Memory
		got := false
		for n := 0; n < 10*d.World.TickRate && !got; n++ {
			w.Step([]sim.PlayerInput{{Player: id, Input: Think(w.View(), id, &mem)}})
			for _, e := range w.Events() {
				if e.Kind == sim.EventPickup && e.Source == id {
					got = true
				}
			}
		}
		if !got {
			t.Fatalf("seed %d: the bot did not collect any of %d pickups within 300 units in 10 s", seed, len(pks))
		}
		return
	}
	t.Fatal("no seed put a pickup near the bot")
}

func TestBotFleesMuchStrongerPlayerAtLowHP(t *testing.T) {
	d := quietData(t, true)
	ring := d.Level(sim.WeaponStar, 8).Radius
	for pi, pe := range d.Bots.Personalities {
		w := newWorld(t, d, 7, false)
		strong := add(t, w, sim.PlayerSpec{Name: "strong", Skin: "hero", Weapons: []sim.WeaponState{weapon("star", 8), weapon("lolly", 6)}})
		weak := add(t, w, sim.PlayerSpec{Name: "weak", Bot: true, Personality: pi, Pos: sim.Vec{X: 120}, Weapons: []sim.WeaponState{weapon("star", 1)}})
		// Walk the weak bot into the strong player's orbit until it is badly hurt.
		for n := 0; ; n++ {
			p := player(t, w, weak)
			if !p.Alive {
				t.Fatalf("%s: died before reaching low HP", pe.ID)
			}
			if p.HP < 0.3*p.MaxHP {
				break
			}
			if n > 30*d.World.TickRate {
				t.Fatalf("%s: never got hurt: %+v", pe.ID, p)
			}
			// Stop on the strong player's star ring: walking on into the middle would leave the bot inside every orbit, where no blade reaches.
			s := player(t, w, strong)
			var in sim.Input
			if off := s.Pos.Sub(p.Pos); off.Len() > ring {
				dir := off.Normalize()
				in = sim.Input{MoveX: dir.X, MoveY: dir.Y}
			}
			w.Step([]sim.PlayerInput{{Player: weak, Input: in}})
		}
		s := player(t, w, strong)
		before := player(t, w, weak).Pos.Dist(s.Pos)
		var mem Memory
		// A hurt bot this close to a much stronger player dashes away, but no sooner than its reaction delay allows.
		firstDash := -1
		delay := int(math.Round(d.Bots.ReactionSeconds * float64(d.World.TickRate)))
		for n := 0; n < 4*d.World.TickRate; n++ {
			w.Step([]sim.PlayerInput{{Player: weak, Input: Think(w.View(), weak, &mem)}})
			for _, e := range w.Events() {
				if e.Kind == sim.EventDash && e.Source == weak && firstDash < 0 {
					firstDash = n
				}
			}
		}
		p := player(t, w, weak)
		after := p.Pos.Dist(player(t, w, strong).Pos)
		t.Logf("%s: distance %.0f -> %.0f, HP %.0f, alive %v, first dash at step %d", pe.ID, before, after, p.HP, p.Alive, firstDash)
		if firstDash < delay {
			t.Fatalf("%s: the hurt bot dashed at step %d, want a dash away after its %d-step reaction delay", pe.ID, firstDash, delay)
		}
		if !p.Alive {
			t.Fatalf("%s: died instead of fleeing", pe.ID)
		}
		if after < before+150 || after < Reach(d, &s)+p.Radius+100 {
			t.Fatalf("%s: did not flee: distance %.0f -> %.0f (strong reach %.0f)", pe.ID, before, after, Reach(d, &s))
		}
	}
}

// chase puts a strong bold bot 350 units from a weak player standing still and reports the closest it came and whether it hit the weak player within the given seconds.
func chase(t *testing.T, d *sim.Data, seconds int) (closest float64, hits int) {
	t.Helper()
	return chaseWith(t, d, seconds, weapon("star", 1))
}

// hunterWeapons are the strong bot's weapons in a chase: their top level is 6.
var hunterWeapons = []sim.WeaponState{weapon("star", 6), weapon("lolly", 5)}

// chaseWith is chase with the weak player holding the given weapons.
func chaseWith(t *testing.T, d *sim.Data, seconds int, weak ...sim.WeaponState) (closest float64, hits int) {
	t.Helper()
	w := newWorld(t, d, 3, false)
	weakID := add(t, w, sim.PlayerSpec{Name: "weak", Skin: "hero", Weapons: weak})
	hunter := add(t, w, sim.PlayerSpec{Name: "hunter", Bot: true, Personality: personalityIndex(t, d, "bold"), Pos: sim.Vec{X: 350}, Weapons: hunterWeapons})
	var mem Memory
	closest = math.Inf(1)
	for n := 0; n < seconds*d.World.TickRate; n++ {
		w.Step([]sim.PlayerInput{{Player: hunter, Input: Think(w.View(), hunter, &mem)}})
		for _, e := range w.Events() {
			if e.Kind == sim.EventHit && e.Source == hunter && e.Target == sim.PlayerRef(weakID) {
				hits++
			}
		}
		closest = min(closest, player(t, w, hunter).Pos.Dist(player(t, w, weakID).Pos))
	}
	return closest, hits
}

func TestBotChasesWeakerPlayer(t *testing.T) {
	d := quietData(t, true)
	d.Bots.HuntStartSeconds, d.Bots.HuntFullSeconds = 0, 0
	closest, hits := chase(t, d, 8)
	if hits == 0 || closest > 120 {
		t.Fatalf("the bot did not hunt a much weaker player: closest %.0f, %d hits", closest, hits)
	}
}

// A weaker player whose top weapon outranks the bot's would shatter the bot's orbit, so the bot does not hunt them and keeps clear of their orbit.
func TestBotDoesNotHuntAPlayerWhoseWeaponOutranksIt(t *testing.T) {
	d := quietData(t, true)
	d.Bots.HuntStartSeconds, d.Bots.HuntFullSeconds = 0, 0
	weak := []sim.WeaponState{weapon("lolly", 7)}
	me := sim.PlayerState{Weapons: [sim.MaxWeapons]sim.WeaponState{hunterWeapons[0], hunterWeapons[1]}, NumWeapons: 2, HP: 1, MaxHP: 1}
	them := sim.PlayerState{Weapons: [sim.MaxWeapons]sim.WeaponState{weak[0]}, NumWeapons: 1, HP: 1, MaxHP: 1}
	if Strength(d, &me) <= float64(Strength(d, &them)*d.Bots.HuntRatio) || TopLevel(&them) <= TopLevel(&me) {
		t.Fatalf("the weak player must be weak enough to hunt (%.1f against %.1f) and outrank the bot (Lv%d against Lv%d)", Strength(d, &them), Strength(d, &me), TopLevel(&them), TopLevel(&me))
	}
	closest, hits := chaseWith(t, d, 8, weak...)
	if hits > 0 || closest < Reach(d, &them)+Reach(d, &me) {
		t.Fatalf("the bot went for a player whose weapon outranks its own: closest %.0f, %d hits", closest, hits)
	}
}

func TestBotSparesWeakerPlayerEarly(t *testing.T) {
	d := quietData(t, true)
	closest, hits := chase(t, d, 8)
	if hits > 0 || closest < 100 {
		t.Fatalf("the bot hunted during the opening grace: closest %.0f, %d hits", closest, hits)
	}
}

func TestBotsAreDeterministic(t *testing.T) {
	run := func() []uint64 {
		w := newWorld(t, sim.DefaultData(), 11, true)
		h := add(t, w, sim.HumanSpec("me"))
		pool := NewPool()
		var sums []uint64
		var in []sim.PlayerInput
		for n := 0; n < 40*60; n++ {
			in = append(pool.Inputs(w.View(), in[:0]), wanderInput(w.View(), h))
			w.Step(in)
			if n%60 == 0 {
				sums = append(sums, w.Checksum())
			}
		}
		return sums
	}
	a, b := run(), run()
	for i := range a {
		if a[i] != b[i] {
			t.Fatalf("runs diverge at second %d", i)
		}
	}
}

// wanderInput walks the human along a slow, wobbly loop that stays within about 900 units of the origin, stepping away from other players and from monsters about to touch it, like a cautious player who does not chase anything.
func wanderInput(v sim.View, id sim.PlayerID) sim.PlayerInput {
	p, ok := v.Player(id)
	if !ok || !p.Alive {
		return sim.PlayerInput{Player: id}
	}
	a := float64(v.Tick()) / 900
	dir := sim.Vec{X: math.Cos(a) + 0.4*math.Cos(3.1*a), Y: math.Sin(a) + 0.4*math.Sin(2.3*a)}.Normalize()
	if p.Pos.Len() > 900 {
		dir = dir.Add(p.Pos.Normalize().Scale(-1.5))
	}
	for _, o := range v.PlayersNear(p.Pos, 320, nil) {
		if o.ID != id {
			dir = dir.Add(p.Pos.Sub(o.Pos).Normalize().Scale(2))
		}
	}
	for _, m := range v.MonstersNear(p.Pos, 70, nil) {
		dir = dir.Add(p.Pos.Sub(m.Pos).Normalize())
	}
	dir = dir.Normalize()
	return sim.PlayerInput{Player: id, Input: sim.Input{MoveX: dir.X, MoveY: dir.Y}}
}

type matchStats struct {
	seconds      float64
	botKills     int
	botPickups   int
	botVsBotHits int
	botVsBotKill int
	pvpOnHuman   float64
	humanKiller  sim.PlayerID
	humanDied    bool
	bots         int
	stuck        []string
	// botDashes counts the bots' dashes.
	botDashes int
	// botOffers counts the offers bots got from chests, and mostWaiting is the most offers any bot had waiting after a step.
	botOffers, mostWaiting int
}

// match runs a world with auto bots driven by a Pool for the given seconds. The human follows human(v) and the run stops early when it dies.
func match(t *testing.T, d *sim.Data, seed uint64, seconds int, human func(v sim.View, id sim.PlayerID) sim.PlayerInput) matchStats {
	t.Helper()
	w := newWorld(t, d, seed, true)
	h := add(t, w, sim.HumanSpec("me"))
	pool := NewPool()
	var st matchStats
	rate := d.World.TickRate
	// Positions sampled once a second per bot, for the stuck check.
	trail := map[sim.PlayerID][]sim.Vec{}
	seenBots := map[sim.PlayerID]bool{}
	var in []sim.PlayerInput
	for n := 0; n < seconds*rate; n++ {
		v := w.View()
		for i := 0; i < v.PlayerCount(); i++ {
			if p := v.PlayerAt(i); p.Bot {
				seenBots[p.ID] = true
			}
		}
		in = append(pool.Inputs(v, in[:0]), human(v, h))
		w.Step(in)
		for _, e := range w.Events() {
			fromBot := seenBots[e.Source]
			tgtBot := e.Target.Kind == sim.RefPlayer && seenBots[sim.PlayerID(e.Target.ID)]
			switch {
			case e.Kind == sim.EventKill && fromBot && e.Target.Kind == sim.RefMonster:
				st.botKills++
			case e.Kind == sim.EventPickup && fromBot:
				st.botPickups++
			case e.Kind == sim.EventHit && fromBot && tgtBot:
				st.botVsBotHits++
			case e.Kind == sim.EventKill && fromBot && tgtBot:
				st.botVsBotKill++
			case e.Kind == sim.EventHit && fromBot && e.Target == sim.PlayerRef(h):
				st.pvpOnHuman += e.Amount
			case e.Kind == sim.EventDeath && e.Target == sim.PlayerRef(h):
				st.humanDied, st.humanKiller = true, e.Source
			case e.Kind == sim.EventDash && fromBot:
				st.botDashes++
			case e.Kind == sim.EventOffer && fromBot:
				st.botOffers++
			}
		}
		for i := 0; i < v.PlayerCount(); i++ {
			if p := v.PlayerAt(i); p.Bot {
				st.mostWaiting = max(st.mostWaiting, p.NumOffers)
			}
		}
		if n%rate == 0 {
			alive := map[sim.PlayerID]bool{}
			for i := 0; i < v.PlayerCount(); i++ {
				p := v.PlayerAt(i)
				if !p.Bot || !p.Alive {
					continue
				}
				alive[p.ID] = true
				tr := append(trail[p.ID], p.Pos)
				trail[p.ID] = tr
				// A bot is stuck when it stayed within 40 units of where it was 10 s ago for the whole window.
				if len(tr) > 10 {
					win := tr[len(tr)-11:]
					far := 0.0
					for _, q := range win {
						far = max(far, q.Dist(win[0]))
					}
					if far < 40 {
						st.stuck = append(st.stuck, p.Name)
						trail[p.ID] = nil
					}
				}
			}
			for id := range trail {
				if !alive[id] {
					delete(trail, id)
				}
			}
		}
		if w.Over() {
			break
		}
	}
	st.seconds = w.Seconds()
	st.bots = len(seenBots)
	return st
}

func TestMatchOfEightBotsFiveMinutes(t *testing.T) {
	if testing.Short() {
		t.Skip("five simulated minutes")
	}
	// Nobody can die here, like sim's five-minute balance run: the match is about how bots behave over time, and a scripted human that does not fight would not live five minutes in a busy world. Low-HP flight and deaths are covered by the other tests.
	d := sim.DefaultData()
	d.Player.MaxHP = 1e6
	if err := d.Validate(); err != nil {
		t.Fatal(err)
	}
	for seed := uint64(1); seed <= 2; seed++ {
		st := match(t, d, seed, 5*60, wanderInput)
		t.Logf("seed %d: %+v", seed, st)
		if st.seconds < 5*60 {
			t.Fatalf("seed %d: the scripted human died at %.0f s; the match must run 5 minutes", seed, st.seconds)
		}
		if len(st.stuck) > 0 {
			t.Fatalf("seed %d: bots stuck in place: %v", seed, st.stuck)
		}
		if st.bots < d.Bots.Target {
			t.Fatalf("seed %d: only %d bots ever played", seed, st.bots)
		}
		if st.botKills < 200 {
			t.Fatalf("seed %d: bots killed only %d monsters", seed, st.botKills)
		}
		if st.botPickups < 60 {
			t.Fatalf("seed %d: bots picked up only %d items", seed, st.botPickups)
		}
		if st.botVsBotHits == 0 {
			t.Fatalf("seed %d: bots never fought each other", seed)
		}
		if st.botDashes == 0 {
			t.Fatalf("seed %d: bots never dashed", seed)
		}
		// Bots open chests and choose at once: an offer waits a step at most, two only when two chests open in one step.
		if st.botOffers == 0 || st.mostWaiting > 2 {
			t.Fatalf("seed %d: bots got %d offers and let up to %d wait", seed, st.botOffers, st.mostWaiting)
		}
	}
}

func TestBotsSpareStandingHumanInFirstMinute(t *testing.T) {
	d := sim.DefaultData()
	still := func(v sim.View, id sim.PlayerID) sim.PlayerInput { return sim.PlayerInput{Player: id} }
	for seed := uint64(1); seed <= 6; seed++ {
		st := match(t, d, seed, 60, still)
		t.Logf("seed %d: %+v", seed, st)
		if st.humanDied && st.humanKiller != 0 {
			t.Fatalf("seed %d: a bot killed the human standing at the origin at %.0f s", seed, st.seconds)
		}
		if st.pvpOnHuman > 25 {
			t.Fatalf("seed %d: bots dealt %.0f damage to the human in the first minute", seed, st.pvpOnHuman)
		}
	}
}

func TestPoolForgetsGoneBots(t *testing.T) {
	d := quietData(t, true)
	w := newWorld(t, d, 1, false)
	a := add(t, w, sim.PlayerSpec{Name: "a", Bot: true, Pos: sim.Vec{X: 0}, Weapons: []sim.WeaponState{weapon("star", 1)}})
	add(t, w, sim.PlayerSpec{Name: "b", Bot: true, Pos: sim.Vec{X: 900}, Weapons: []sim.WeaponState{weapon("star", 1)}})
	pool := NewPool()
	in := pool.Inputs(w.View(), nil)
	if len(in) != 2 || pool.Len() != 2 {
		t.Fatalf("want two inputs and memories, got %d and %d", len(in), pool.Len())
	}
	w.RemovePlayer(a)
	w.Step(in)
	if in = pool.Inputs(w.View(), in[:0]); len(in) != 1 || pool.Len() != 1 {
		t.Fatalf("removed bot still driven: %d inputs, %d memories", len(in), pool.Len())
	}
}

func TestThinkIsBoundedAndQuiet(t *testing.T) {
	d := quietData(t, true)
	w := newWorld(t, d, 1, false)
	id := add(t, w, sim.PlayerSpec{Name: "a", Bot: true, Weapons: []sim.WeaponState{weapon("star", 1)}})
	var mem Memory
	for n := 0; n < 600; n++ {
		in := Think(w.View(), id, &mem)
		if math.IsNaN(in.MoveX) || math.IsNaN(in.MoveY) || in.MoveX*in.MoveX+in.MoveY*in.MoveY > 1+1e-9 {
			t.Fatalf("tick %d: bad input %+v", n, in)
		}
		w.Step([]sim.PlayerInput{{Player: id, Input: in}})
	}
	if p := player(t, w, id); p.Pos.Len() < 100 {
		t.Fatalf("an idle bot should wander, it is %.0f units from its spawn", p.Pos.Len())
	}
	if in := Think(w.View(), 999, &mem); in != (sim.Input{}) {
		t.Fatalf("a missing player should stand still, got %+v", in)
	}
}

// TestHeroFacesSwarmWithBots stands the human still at the origin with the eight auto bots about and checks that the swarm spawned around the camera still reaches it in minute two: bots leave monsters that are going for someone else, so they no longer clear the hero's swarm before it arrives. It also checks that the bots keep fighting.
func TestHeroFacesSwarmWithBots(t *testing.T) {
	d := sim.DefaultData()
	d.Player.MaxHP = 1e6
	if err := d.Validate(); err != nil {
		t.Fatal(err)
	}
	// One seed is chaotic: what the bots open, choose and where they wander changes how many of the human's monsters they kill or draw away, so one seed can fall well below the mean. Judge the mean, and each seed only against the failure this guards against.
	const seeds = 8
	var mean float64
	for seed := uint64(1); seed <= seeds; seed++ {
		w := newWorld(t, d, seed, true)
		h := add(t, w, sim.HumanSpec("me"))
		pool := NewPool()
		var in []sim.PlayerInput
		var near []sim.MonsterState
		sum, samples, peak, botKills := 0, 0, 0, 0
		for n := 0; n < 120*d.World.TickRate; n++ {
			in = append(pool.Inputs(w.View(), in[:0]), sim.PlayerInput{Player: h})
			w.Step(in)
			for _, e := range w.Events() {
				if e.Kind == sim.EventKill && e.Target.Kind == sim.RefMonster && e.Source != 0 && e.Source != h {
					botKills++
				}
			}
			if n >= 60*d.World.TickRate && n%d.World.TickRate == 0 {
				p := player(t, w, h)
				near = w.View().MonstersNear(p.Pos, 300, near[:0])
				sum += len(near)
				samples++
				peak = max(peak, len(near))
			}
		}
		m := float64(sum) / float64(samples)
		t.Logf("seed %d: %.1f monsters within 300 units on average in minute two, at most %d; bots killed %d", seed, m, peak, botKills)
		// Without the bots an idle hero has about seven to eleven monsters this close in minute two; when bots farmed everything in sight it had one to four, and never a crowd of ten.
		if m < 4 || peak < 10 {
			t.Errorf("seed %d: only %.1f monsters near the idle hero on average in minute two (at most %d)", seed, m, peak)
		}
		if botKills < 100 {
			t.Errorf("seed %d: bots killed only %d monsters in two minutes", seed, botKills)
		}
		mean += m / seeds
	}
	t.Logf("%.1f monsters within 300 units of the idle hero on average in minute two", mean)
	if mean < 6.5 {
		t.Errorf("only %.1f monsters near the idle hero on average in minute two over %d seeds, want at least 6.5", mean, seeds)
	}
}

// pursuit is how a chase between a strong human and a weaker bot that runs from it went, in seconds from when the bot started running, -1 for what did not happen.
type pursuit struct {
	// ran is false when the bot never ran from the human out of its reach.
	ran bool
	// reached is when the human's orbit first reached the bot, the bot within the human's reach; hit is when one of the human's weapons first hit it.
	reached, hit float64
	// humanDashes and botDashes count the dashes each made in the chase.
	humanDashes, botDashes int
}

// pursue puts a weak bot of the given personality 280 units from a strong human, who walks straight at it until the bot runs, out of the human's reach. From there the human chases it for up to limit seconds, walking straight at it and, when dash is set, dashing whenever the dash is ready and the bot is out of reach, as a player does who commits to the chase. The approach is the same with or without the dash, so both chases start from the same moment.
func pursue(t *testing.T, d *sim.Data, seed uint64, personality int, dash bool, limit float64) pursuit {
	t.Helper()
	w := newWorld(t, d, seed, false)
	human := add(t, w, sim.PlayerSpec{Name: "me", Skin: "hero", Weapons: []sim.WeaponState{weapon("star", 5), weapon("bubble", 3)}})
	// The bot starts off to one side, differently for each seed, so the chases differ.
	a := float64(seed) * 0.9
	start := sim.Vec{X: 280 * math.Cos(a), Y: 280 * math.Sin(a)}
	prey := add(t, w, sim.PlayerSpec{Name: "prey", Bot: true, Personality: personality, Pos: start, Weapons: []sim.WeaponState{weapon("star", 2)}})
	var mem Memory
	rate := float64(d.World.TickRate)
	res := pursuit{reached: -1, hit: -1}
	var chase int
	for n := 1; n <= int(30*rate); n++ {
		h, b := player(t, w, human), player(t, w, prey)
		off := b.Pos.Sub(h.Pos)
		dir := off.Normalize()
		out := off.Len() > Reach(d, &h)+b.Radius
		// The bot runs once the plan it acts on, past its reaction delay, steers it away from the human hard enough to override its wandering.
		if !res.ran && out && mem.cur.mode == modeIdle && mem.cur.push.LenSq() >= 0.0225 {
			res.ran = true
		}
		in := sim.Input{MoveX: dir.X, MoveY: dir.Y, Dash: dash && res.ran && h.DashCooldown == 0 && out}
		w.Step([]sim.PlayerInput{{Player: human, Input: in}, {Player: prey, Input: Think(w.View(), prey, &mem)}})
		if !res.ran {
			continue
		}
		chase++
		now := float64(chase) / rate
		if h, b = player(t, w, human), player(t, w, prey); res.reached < 0 && h.Pos.Dist(b.Pos) < Reach(d, &h)+b.Radius {
			res.reached = now
		}
		for _, e := range w.Events() {
			switch {
			case e.Kind == sim.EventDash && e.Source == human:
				res.humanDashes++
			case e.Kind == sim.EventDash && e.Source == prey:
				res.botDashes++
			case e.Kind == sim.EventHit && e.Source == human && e.Target == sim.PlayerRef(prey) && res.hit < 0:
				res.hit = now
			}
		}
		if now >= limit || res.hit >= 0 {
			break
		}
	}
	return res
}

// TestDashCatchesFleeingBot: a weaker bot runs from a stronger human at the same walking speed, and its weapons bounce the human's off, so a human who only walks seldom lands a hit on it soon, while one who dashes, breaking its guard, mostly does within a moment. A bot at full health does not dash away; only a hurt one does.
func TestDashCatchesFleeingBot(t *testing.T) {
	d := quietData(t, true)
	// soon is "within a few seconds"; limit is how long a chase may go on.
	const soon, limit = 3.0, 6
	var n, walkSoon, walkHit, dashSoon, dashHit int
	var walkSum, dashSum float64
	for pi, pe := range d.Bots.Personalities {
		for seed := uint64(1); seed <= 15; seed++ {
			walk := pursue(t, d, seed, pi, false, limit)
			run := pursue(t, d, seed, pi, true, limit)
			t.Logf("%s seed %d: walking hit the bot after %.2f s, dashing after %.2f s and %d dashes (-1: not within %d s)", pe.ID, seed, walk.hit, run.hit, run.humanDashes, limit)
			if !walk.ran || !run.ran {
				t.Fatalf("%s seed %d: the bot never ran from the human", pe.ID, seed)
			}
			if walk.botDashes+run.botDashes > 0 {
				t.Errorf("%s seed %d: a bot at full health dashed away", pe.ID, seed)
			}
			n++
			if walk.hit >= 0 {
				walkHit++
				walkSum += walk.hit
				if walk.hit <= soon {
					walkSoon++
				}
			}
			if run.hit >= 0 {
				dashHit++
				dashSum += run.hit
				if run.hit <= soon {
					dashSoon++
				}
			}
		}
	}
	t.Logf("of %d chases, walking hit the bot within %.1f s in %d and within %d s in %d (mean %.2f s); dashing within %.1f s in %d and within %d s in %d (mean %.2f s)", n, soon, walkSoon, limit, walkHit, walkSum/float64(max(walkHit, 1)), soon, dashSoon, limit, dashHit, dashSum/float64(max(dashHit, 1)))
	if dashSoon*5 < n*3 {
		t.Errorf("dashing caught the running bot within %.1f s in only %d of %d chases, want three in five", soon, dashSoon, n)
	}
	if dashHit*6 < n*5 {
		t.Errorf("dashing caught the running bot within %d s in only %d of %d chases, want five in six", limit, dashHit, n)
	}
	if walkSoon*6 > n {
		t.Errorf("walking caught the running bot within %.1f s in %d of %d chases, want at most one in six", soon, walkSoon, n)
	}
}

// Bots want a passive item like an upgrade until they hold its most stacks; past that it is only worth its heal.
func TestPassiveValue(t *testing.T) {
	d := sim.DefaultData()
	me := sim.PlayerState{HP: 100, MaxHP: 100}
	pk := sim.PickupState{Kind: sim.PickupGuard}
	fresh := pickupValue(d, &me, &pk, 1)
	me.Passives[sim.PassiveGuard] = d.Pickups.Passives.Guard.Max
	full := pickupValue(d, &me, &pk, 1)
	heart := pickupValue(d, &me, &sim.PickupState{Kind: sim.PickupHeart}, 1)
	if fresh <= 1 || full >= fresh || full < heart {
		t.Fatalf("guard worth %.2f fresh and %.2f at its most (a potion at full health %.2f); want an upgrade's worth, then about a heal's", fresh, full, heart)
	}
}

// A bot takes a card of its offer at once, the one its personality picks rate highest, and the heal card when hurt.
func TestBotChoosesOffer(t *testing.T) {
	d := sim.DefaultData()
	offer := sim.Offer{NumCards: 3, Cards: [sim.OfferCards]sim.OfferCard{
		{Kind: sim.OfferPassive, Pickup: sim.PickupVigor},
		{Kind: sim.OfferWeapon, Weapon: sim.WeaponZap},
		{Kind: sim.OfferHeal},
	}}
	me := sim.PlayerState{HP: 100, MaxHP: 100, NumOffers: 1}
	me.Offers[0] = offer
	if got := choose(d, &sim.PlayerState{HP: 100, MaxHP: 100}); got != 0 {
		t.Fatalf("choice %d without an offer", got)
	}
	me.Personality = personalityIndex(t, d, "greedy")
	if got := choose(d, &me); got != 2 {
		t.Fatalf("a greedy bot took card %d, want the new weapon", got)
	}
	me.Personality = personalityIndex(t, d, "shy")
	if got := choose(d, &me); got != 1 {
		t.Fatalf("a shy bot took card %d, want the passive item", got)
	}
	me.HP = 20
	if got := choose(d, &me); got != 3 {
		t.Fatalf("a hurt bot took card %d, want the heal", got)
	}
}

// TestBotEvolvesAndValuesCatalysts checks that a bot always takes an evolution, and that a bot with a weapon at MaxLevel takes the catalyst it lacks over the card it would take otherwise.
func TestBotEvolvesAndValuesCatalysts(t *testing.T) {
	d := sim.DefaultData()
	cat, _, ok := d.Catalyst(sim.WeaponStar)
	if !ok {
		t.Fatal("the star does not evolve")
	}
	kind := sim.OfferPassive
	if _, boost := cat.Boost(); boost {
		kind = sim.OfferBoost
	}
	me := sim.PlayerState{HP: 100, MaxHP: 100, NumOffers: 1, NumWeapons: 1}
	me.Weapons[0] = sim.WeaponState{Kind: sim.WeaponStar, Level: sim.MaxLevel}
	me.Offers[0] = sim.Offer{NumCards: 3, Cards: [sim.OfferCards]sim.OfferCard{
		{Kind: sim.OfferWeapon, Weapon: sim.WeaponZap},
		{Kind: sim.OfferBoost, Pickup: sim.PickupMight},
		{Kind: sim.OfferEvolve, Weapon: sim.WeaponStar},
	}}
	for i := range d.Bots.Personalities {
		me.Personality = i
		if got := choose(d, &me); got != 3 {
			t.Fatalf("personality %d took card %d, want the evolution", i, got)
		}
	}
	me.Personality = personalityIndex(t, d, "bold")
	me.Offers[0] = sim.Offer{NumCards: 2, Cards: [sim.OfferCards]sim.OfferCard{
		{Kind: sim.OfferBoost, Pickup: sim.PickupMight},
		{Kind: kind, Pickup: cat},
	}}
	if cat == sim.PickupMight {
		t.Fatal("the star's catalyst is the boost the test offers beside it")
	}
	if got := choose(d, &me); got != 2 {
		t.Fatalf("a bold bot with a star at its most took card %d, want its catalyst", got)
	}
	me.Weapons[0].Level = sim.MaxLevel - 1
	if got := choose(d, &me); got != 1 {
		t.Fatalf("a bold bot with a star below its most took card %d, want the boost", got)
	}
}

// TestBotLightsAnAltar checks that bots contest the landmarks: a bot near a star altar walks into it, holds it through its wave, moving about inside the circle, and lights it.
func TestBotLightsAnAltar(t *testing.T) {
	d := quietData(t, true)
	d.Landmarks.ClearRadius = sim.DefaultData().Landmarks.ClearRadius
	if err := d.Validate(); err != nil {
		t.Fatal(err)
	}
	w := newWorld(t, d, 3, false)
	var altar sim.LandmarkState
	best := math.Inf(1)
	for _, l := range w.View().LandmarksNear(sim.Vec{}, 6000, nil) {
		if l.Kind == sim.LandmarkAltar && l.Pos.Len() < best {
			altar, best = l, l.Pos.Len()
		}
	}
	if math.IsInf(best, 1) {
		t.Fatal("no altar near the origin")
	}
	id := add(t, w, sim.PlayerSpec{Name: "b", Bot: true, Personality: personalityIndex(t, d, "sweet"), Pos: altar.Pos.Add(sim.Vec{X: 260}), Weapons: []sim.WeaponState{weapon("star", 8), weapon("bubble", 6)}})
	var mem Memory
	lit := false
	moved := 0.0
	var last sim.Vec
	for n := 0; n < 40*d.World.TickRate && !lit; n++ {
		w.Step([]sim.PlayerInput{{Player: id, Input: Think(w.View(), id, &mem)}})
		for _, e := range w.Events() {
			if e.Kind == sim.EventLandmark && e.Phase == sim.LandmarkDone && e.Source == id {
				lit = true
			}
		}
		if p := player(t, w, id); p.Pos.Dist(altar.Pos) < d.Landmarks.Altar.Radius {
			moved += p.Pos.Dist(last)
			last = p.Pos
		} else {
			last = p.Pos
		}
	}
	if !lit {
		t.Fatalf("the bot did not light the altar 260 units away within 40 s")
	}
	w.Step([]sim.PlayerInput{{Player: id, Input: Think(w.View(), id, &mem)}})
	w.Step([]sim.PlayerInput{{Player: id, Input: Think(w.View(), id, &mem)}})
	if p := player(t, w, id); p.Starlight != 1 || p.NumOffers != 0 {
		t.Fatalf("after lighting the altar the bot has %d starlight and %d offers waiting, want 1 and none", p.Starlight, p.NumOffers)
	}
	if moved < 200 {
		t.Fatalf("the bot moved %.0f units inside the circle while it held it, want it moving about", moved)
	}
}

// TestBotsStepOutOfSigils lets a full volley of sigils fall on a bot going about its business (on it, ahead of it and scattered: walking on would take it into the one ahead), ten times over with different students, places and seeds, and checks it steps clear of all three before they burst in at least nine.
func TestBotsStepOutOfSigils(t *testing.T) {
	const setups = 10
	escaped := 0
	for i := range setups {
		d := quietData(t, false)
		d.Hazards.Sigils = sim.DefaultData().Hazards.Sigils
		d.Hazards.Sigils.StartSeconds = 2
		// A bot's first volley falls a seeded part of an interval after the bombardment begins.
		d.Hazards.Sigils.Curve = []sim.SigilStep{{At: 2, Interval: 3, Count: sim.MaxVolley}}
		if err := d.Validate(); err != nil {
			t.Fatal(err)
		}
		w := newWorld(t, d, uint64(i+1), false)
		x, y := math.Cos(float64(i)), math.Sin(float64(i))
		id := add(t, w, sim.PlayerSpec{Name: "b", Bot: true, Personality: i % len(d.Bots.Personalities), Pos: sim.Vec{X: 400 * x, Y: 400 * y}, Weapons: []sim.WeaponState{weapon("star", 1+i%4)}})
		mem := &Memory{}
		hit, fell, burst := false, false, false
		for !burst && w.Tick() < 8*int64(d.World.TickRate) {
			w.Step([]sim.PlayerInput{{Player: id, Input: Think(w.View(), id, mem)}})
			for _, e := range w.View().Events() {
				switch {
				case e.Kind == sim.EventSigil:
					fell = true
				case e.Kind == sim.EventBurst:
					burst = true
				case e.Kind == sim.EventHit && e.Target == sim.PlayerRef(id) && e.Source == 0 && e.Attacker == 0:
					hit = true
				}
			}
		}
		if !fell || !burst {
			t.Fatalf("setup %d: no sigil fell and burst", i)
		}
		if !hit {
			escaped++
		}
	}
	if escaped < setups-1 {
		t.Fatalf("bots stepped out of %d of %d sigils, want at least %d", escaped, setups, setups-1)
	}
}
