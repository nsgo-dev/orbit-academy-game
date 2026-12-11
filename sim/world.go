package sim

import (
	"fmt"
	"math"

	"github.com/nsgo-dev/game/pkg/loot"
	"github.com/nsgo-dev/game/pkg/random"
	"github.com/nsgo-dev/game/pkg/spatial"
	"github.com/nsgo-dev/game/pkg/spawn"
	"github.com/nsgo-dev/nsgo/core"
)

// Config creates a World.
type Config struct {
	// Seed makes the world: the same seed and the same inputs give the same world, bit for bit.
	Seed uint64
	// Data holds the tunables; nil uses DefaultData().
	Data *Data
	// AutoBots keeps Data.Bots.Target bots alive around the human, replacing those that die or fall behind. Off, bots come and go only through AddPlayer, AddBot and RemovePlayer.
	AutoBots bool
	// Chapter is the index in Data.Chapters of the chapter the world plays: its map, its tiers and roster, its timeline, its objectives and its final boss.
	Chapter int
}

// PlayerSpec describes a player to add.
type PlayerSpec struct {
	Name        string
	Skin        string
	Tint        int
	Bot         bool
	Personality int
	Pos         Vec
	// Weapons is the starting set; empty gives Data.Player.StartWeapon at StartLevel.
	Weapons []WeaponState
	// Boosts are the boost stacks the player starts with, each kept to its most.
	Boosts Boosts
	// Passives are the passive item stacks the player starts with, each kept to its most.
	Passives Passives
	// Meta is what the player's permanent upgrades add to it (Data.MetaBonus); the bots the world keeps get the human's.
	Meta MetaBonus
}

// HumanSpec returns the spec of the human hero with no upgrades, at the origin with its character's weapon: the first character's loadout with nothing bought (Data.LoadoutSpec), as tests and tools start a run.
func HumanSpec(name string) PlayerSpec {
	return PlayerSpec{Name: name, Skin: "hero", Personality: -1}
}

const (
	hitSlots      = 12
	playerKeyBit  = 1 << 31
	chunkPickupID = PickupID(1) << 63
)

type hitMark struct {
	key   uint32
	until int64
}

// weaponRuntime is the private state behind one WeaponState.
type weaponRuntime struct {
	phase    float64
	pulse    float64
	zapTicks int
	items    int
	pos      [MaxItems]Vec
	prev     [MaxItems]Vec
	cool     [MaxItems][hitSlots]hitMark
	// broken counts down, for each item a higher-level weapon shattered, the steps until it grows back; a broken item neither hits nor clashes.
	broken [MaxItems]int
	// evoTicks counts down the steps to an evolved weapon's next comet, tide wave or meteor; hold the steps left of a gravity wheel's hold, and grind those to its next grind.
	evoTicks int
	hold     int
	grind    int
}

type player struct {
	PlayerState
	rt         [MaxWeapons]weaponRuntime
	localTicks int
	removed    bool
	// mods are what the player's character and upgrades change in its rules (playerMods).
	mods mods
	// sigilNext is the tick the player's next volley of sigils falls on, 0 until the bombardment first reaches it.
	sigilNext int64
	// The evolved patterns' state (evolve.go): each pattern belongs to one weapon kind, so a player has at most one of each.
	comets  [MaxItems]cometState
	tide    tideState
	meteor  meteorState
	fields  [maxFields]fieldState
	nFields int
}

type monster struct {
	MonsterState
	mass         float64
	behavior     behavior
	ghost        bool
	alive        bool
	contactTicks int
	cooldown     int
	wanderTicks  int
	wander       Vec
	wobble       float64
	// extra marks a landmark's monster, an altar's wave or a vault's guard: it comes on top of the live cap and does not count against it, so a landmark someone else wakes takes nothing from the swarm around the human.
	extra bool
	// hunter marks an elite the linger sent: it drops no elite chest.
	hunter bool
	// splits counts the shares of its MonsterData.SplitAt the monster has split at; summonTicks counts down the steps to its next summoning (MonsterData.Summon).
	splits      int
	summonTicks int
}

type pickup struct {
	PickupState
	vel        Vec
	readyTick  int64
	expireTick int64
	chunk      ChunkKey
	chunkIdx   int8
	gone       bool
}

type item struct {
	ItemState
	owner int
}

type chunk struct {
	ChunkState
}

// World is the whole deterministic game state. It is not safe for concurrent use.
type World struct {
	data *Data
	// chapter is the index of the chapter the world plays, ch its data and cc its lookups.
	chapter int
	ch      *ChapterData
	cc      *chapterCompiled
	t       tuned
	seed    uint64
	tick    int64

	players  []player
	monsters []monster
	pickups  []pickup
	items    []item
	// regrowing are the shattered items growing back, for the view; effects the evolved patterns' effects on show.
	regrowing []ItemState
	effects   []EffectState
	chunks    []chunk

	chunkIndex map[ChunkKey]int32
	taken      map[ChunkKey]uint8

	events  []Event
	pending []Event

	nextPlayer  PlayerID
	nextMonster MonsterID
	nextPickup  uint64
	human       PlayerID
	autoBots    bool
	stepping    bool
	botQueue    []int64
	// eventNext indexes the next entry of Data's event schedule to fire; warnings are the bosses on their way.
	eventNext int
	warnings  []WarningState
	// hazards are the sigils on the ground (Data.Hazards.Sigils); climax is set once the timeline's climax has begun; linger tracks the human staying in one place.
	hazards []HazardState
	climax  bool
	linger  lingerState
	// finalSpawned is set once the run's length has passed and the final boss has appeared; won once it fell while the human stood.
	finalSpawned bool
	won          bool
	// landmarks are the landmarks of the loaded chunks, landmarkDone those lit or opened this run by their chunk, objNext the human's current objective and lmBuf a buffer for landmark searches.
	landmarks    []landmark
	landmarkDone map[ChunkKey]bool
	objNext      int
	lmBuf        []LandmarkState

	directors [MaxTiers]*spawn.Director
	// spawnBuf is reused by the active director's AppendStep every tick.
	spawnBuf  []spawn.Spawn
	spawnTier int

	viewOffset Vec

	aiRand     *random.Stream
	pickupRand *random.Stream
	offerRand  *random.Stream
	dropRand   *random.Stream
	botRand    *random.Stream
	eventRand  *random.Stream
	localRand  *random.Stream
	chunkRand  *random.Stream
	hazardRand *random.Stream

	lib         *loot.Library
	roller      *loot.Roller
	chunkRoller *loot.Roller
	dropBuf     []loot.Drop

	playerHash  *spatial.Hash[uint32]
	monsterHash *spatial.Hash[uint32]
	pickupHash  *spatial.Hash[uint32]
	itemHash    *spatial.Hash[uint32]
	buf         []uint32
	buf2        []uint32
}

// tuned holds data values converted to ticks and per-tick amounts.
type tuned struct {
	dt             float64
	rate           float64
	invuln         int
	hitFlash       int
	magnet         int
	hitCooldown    int64
	clash          int
	regrow         int
	contact        int
	earlyHold      int64
	earlyEnd       int64
	pickupReady    int64
	dropLife       int64
	runLength      int64
	localInterval  int
	botReplace     int64
	botInitial     int64
	botStagger     int64
	maxMonsterR    float64
	chunkSize      float64
	viewHalfW      float64
	viewHalfH      float64
	chaseRadius    float64
	despawnSq      float64
	keepSq         float64
	cellMonster    float32
	cellPlayer     float32
	cellPickup     float32
	cellItem       float32
	ticksPerMinute float64
	// The hazards' times in ticks, and anchorPull the share of the way the linger's anchor drifts towards the human each tick.
	sigilWarn   int64
	lingerStart int64
	hunterStart int64
	hunterAfter int64
	hunterEvery int64
	anchorPull  float64
	// trailEvery is the ticks between the samples of the human's trail, trailLen how many it keeps and trailReturn how many of the newest are too recent to count as a return.
	trailEvery  int64
	trailLen    int64
	trailReturn int64
}

// New creates a world. It validates cfg.Data first.
func New(cfg Config) (*World, error) {
	d := cfg.Data
	if d == nil {
		d = DefaultData()
	} else if err := d.Validate(); err != nil {
		return nil, err
	}
	if cfg.Chapter < 0 || cfg.Chapter >= len(d.Chapters) {
		return nil, fmt.Errorf("sim: chapter %d does not exist (the data has %d)", cfg.Chapter, len(d.Chapters))
	}
	rate := float64(d.World.TickRate)
	ticks := func(s float64) int { return int(math.Round(s * rate)) }
	w := &World{
		data:         d,
		chapter:      cfg.Chapter,
		ch:           &d.Chapters[cfg.Chapter],
		cc:           &d.c.chapters[cfg.Chapter],
		seed:         cfg.Seed,
		autoBots:     cfg.AutoBots,
		chunkIndex:   make(map[ChunkKey]int32, 512),
		taken:        make(map[ChunkKey]uint8, 256),
		events:       make([]Event, 0, 1024),
		pending:      make([]Event, 0, 64),
		players:      make([]player, 0, d.World.MaxPlayers),
		monsters:     make([]monster, 0, d.World.MaxMonsters),
		pickups:      make([]pickup, 0, d.World.MaxPickups),
		items:        make([]item, 0, d.World.MaxPlayers*MaxWeapons*MaxItems),
		regrowing:    make([]ItemState, 0, 16),
		effects:      make([]EffectState, 0, d.World.MaxPlayers*(3*MaxItems+1+maxFields)),
		chunks:       make([]chunk, 0, 512),
		botQueue:     make([]int64, 0, d.World.MaxPlayers),
		warnings:     make([]WarningState, 0, 4),
		hazards:      make([]HazardState, 0, d.c.hazardCap),
		landmarks:    make([]landmark, 0, 16),
		landmarkDone: make(map[ChunkKey]bool, 16),
		lmBuf:        make([]LandmarkState, 0, 128),
		dropBuf:      make([]loot.Drop, 0, 64),
		buf:          make([]uint32, 0, 512),
		buf2:         make([]uint32, 0, 512),
		nextPlayer:   1, nextMonster: 1, nextPickup: 1,
	}
	w.t = tuned{
		dt:             1 / rate,
		rate:           rate,
		invuln:         ticks(d.Player.InvulnSeconds),
		hitFlash:       ticks(d.Player.HitFlashSeconds),
		magnet:         ticks(d.Player.MagnetSeconds),
		hitCooldown:    int64(ticks(d.Combat.HitCooldown)),
		clash:          ticks(d.Combat.ClashReverseSeconds),
		regrow:         ticks(d.Combat.ShatterRegrowSeconds),
		contact:        ticks(d.Combat.ContactCooldown),
		earlyHold:      int64(ticks(d.Combat.EarlyContact.HoldSeconds)),
		earlyEnd:       int64(ticks(d.Combat.EarlyContact.HoldSeconds + d.Combat.EarlyContact.RampSeconds)),
		pickupReady:    int64(ticks(d.Pickups.ReadySeconds)),
		dropLife:       int64(ticks(d.Pickups.DropLifetime)),
		runLength:      int64(ticks(d.Run.LengthSeconds)),
		localInterval:  ticks(d.Spawning.Local.IntervalSeconds),
		botReplace:     int64(ticks(d.Bots.ReplaceSeconds)),
		botInitial:     int64(ticks(d.Bots.InitialSeconds)),
		botStagger:     int64(ticks(d.Bots.StaggerSeconds)),
		maxMonsterR:    d.c.maxMonsterR,
		chunkSize:      d.World.ChunkSize,
		viewHalfW:      d.World.CameraWidth / 2,
		viewHalfH:      d.World.CameraHeight / 2,
		despawnSq:      d.Combat.DespawnDistance * d.Combat.DespawnDistance,
		keepSq:         d.Bots.KeepRadius * d.Bots.KeepRadius,
		cellMonster:    64,
		cellPlayer:     512,
		cellPickup:     64,
		cellItem:       64,
		ticksPerMinute: 60 * rate,
		sigilWarn:      int64(ticks(d.Hazards.Sigils.WarnSeconds)),
		lingerStart:    int64(ticks(d.Hazards.Linger.StartSeconds)),
		hunterStart:    int64(ticks(d.Hazards.Linger.HunterStartSeconds)),
		hunterAfter:    int64(ticks(d.Hazards.Linger.HunterAfter)),
		hunterEvery:    int64(ticks(d.Hazards.Linger.HunterEvery)),
		anchorPull:     min(1, 1/(d.Hazards.Linger.AnchorSeconds*rate)),
		trailEvery:     max(1, int64(math.Round(rate))),
		trailLen:       int64(math.Round(d.Hazards.Linger.TrailSeconds)),
		trailReturn:    int64(math.Round(d.Hazards.Linger.ReturnSeconds)),
	}
	w.setView(d.World.CameraWidth/2, d.World.CameraHeight/2, Vec{})
	streams := random.NewStreams(cfg.Seed)
	w.aiRand = streams.Stream("ai")
	w.pickupRand = streams.Stream("pickup")
	w.offerRand = streams.Stream("offer")
	w.dropRand = streams.Stream("drop")
	w.botRand = streams.Stream("bots")
	w.eventRand = streams.Stream("events")
	w.localRand = streams.Stream("local")
	w.hazardRand = streams.Stream("hazards")
	w.chunkRand = random.New(0)
	lib, err := loot.New(&d.Loot)
	if err != nil {
		return nil, err
	}
	w.lib = lib
	w.roller = loot.NewRoller(lib, streams.Stream("loot"))
	w.chunkRoller = loot.NewRoller(lib, w.chunkRand)
	for ti := range w.ch.Tiers {
		w.directors[ti] = spawn.NewDirector(&w.ch.Tiers[ti].Spawn, streams.Stream(fmt.Sprintf("spawn-%d", ti)))
		w.directors[ti].SetMaxPerStep(d.Spawning.MaxPerTick)
	}
	w.playerHash = spatial.NewHash[uint32](w.t.cellPlayer)
	w.monsterHash = spatial.NewHash[uint32](w.t.cellMonster)
	w.pickupHash = spatial.NewHash[uint32](w.t.cellPickup)
	w.itemHash = spatial.NewHash[uint32](w.t.cellItem)
	if w.autoBots {
		for i := 0; i < d.Bots.Target; i++ {
			w.botQueue = append(w.botQueue, w.t.botInitial+int64(i)*w.t.botStagger)
		}
	}
	return w, nil
}

// MustNew is New for callers that pass valid data; it panics on error.
func MustNew(cfg Config) *World {
	w, err := New(cfg)
	if err != nil {
		panic(err)
	}
	return w
}

// Data returns the world's tunables. Treat it as read-only.
func (w *World) Data() *Data { return w.data }

// Chapter returns the index in Data.Chapters of the chapter the world plays.
func (w *World) Chapter() int { return w.chapter }

// FinalBoss returns the kind of the monster that ends the world's run: its chapter's final boss.
func (w *World) FinalBoss() MonsterKind { return w.cc.finalKind }

// Seed returns the world seed.
func (w *World) Seed() uint64 { return w.seed }

// Tick returns the number of completed steps.
func (w *World) Tick() int64 { return w.tick }

// Seconds returns the simulated time in seconds.
func (w *World) Seconds() float64 { return float64(w.tick) * w.t.dt }

// Human returns the human player the spawner and bots centre on: the first non-bot player added.
func (w *World) Human() (PlayerID, bool) { return w.human, w.human != 0 }

// Over reports whether the human has died, which ends the run.
func (w *World) Over() bool {
	if w.human == 0 {
		return false
	}
	p := w.playerByID(w.human)
	return p == nil || !p.Alive
}

// Won reports whether the final boss has fallen while the human stood, which wins the run. A won run stays won: no monster spawns any more and nothing can hurt the human.
func (w *World) Won() bool { return w.won }

// RunTicks returns the run's length in ticks (Data.Run.LengthSeconds): when it has passed, the spawns stop and the final boss appears.
func (w *World) RunTicks() int64 { return w.t.runLength }

// Events returns what happened during the last Step, including what AddPlayer, AddBot and RemovePlayer did between the previous Step and that one. Events of calls made since the last Step show up only after the next Step, so each event is returned by exactly one Step's Events. The slice is reused by the next Step; copy what you keep.
func (w *World) Events() []Event { return w.events }

// SetView tells the world the human's visible world rectangle. Call it every tick before Step, or at least whenever the camera's size changes. The world keeps the rectangle's size and its offset from the human, so monsters, bosses and the local spawns around far bots appear just outside a camera of that size, and monsters spawned there still chase. Until the first call the world assumes a camera of Data.World.CameraWidth x CameraHeight centred on the human. Empty or non-finite rectangles are ignored.
func (w *World) SetView(r Rect) {
	hw, hh := float64(0.5*(r.Max.X-r.Min.X)), float64(0.5*(r.Max.Y-r.Min.Y))
	c := r.Center()
	if !finite(hw) || !finite(hh) || !finite(c.X) || !finite(c.Y) || hw <= 0 || hh <= 0 {
		return
	}
	off := Vec{}
	if h := w.humanPlayer(); h != nil {
		off = c.Sub(h.Pos)
	}
	w.setView(hw, hh, off)
}

// setView stores the camera's half extents and offset from the human, and widens the chase radius so a monster spawned just outside such a camera always heads for the player.
func (w *World) setView(hw, hh float64, off Vec) {
	w.t.viewHalfW, w.t.viewHalfH = hw, hh
	w.viewOffset = off
	ring := math.Hypot(hw, hh) + w.data.c.maxRingMargin + off.Len() + w.t.maxMonsterR
	w.t.chaseRadius = max(w.data.Combat.ChaseRadius, ring)
}

// AddPlayer adds a player and returns its id. The first non-bot player becomes the human the world centres on. It returns 0 when the world already holds Data.World.MaxPlayers players.
func (w *World) AddPlayer(spec PlayerSpec) PlayerID {
	if len(w.players) >= cap(w.players) {
		return 0
	}
	d := w.data
	id := w.nextPlayer
	w.nextPlayer++
	p := player{PlayerState: PlayerState{
		ID:          id,
		Name:        spec.Name,
		Skin:        spec.Skin,
		Tint:        spec.Tint,
		Bot:         spec.Bot,
		Personality: spec.Personality,
		Pos:         spec.Pos,
		Prev:        spec.Pos,
		Facing:      Vec{0, 1},
		Radius:      d.Player.Radius,
		HP:          d.Player.MaxHP,
		MaxHP:       d.Player.MaxHP,
		Alive:       true,
		InvulnTicks: w.t.invuln,
		SpawnTick:   w.tick,
		Tier:        w.TierAt(spec.Pos),
		Meta:        spec.Meta,
	}}
	p.mods = w.playerMods(spec.Skin, spec.Meta)
	p.FurthestTier = p.Tier
	p.localTicks = w.t.localInterval
	for k := range p.Boosts {
		p.Boosts[k] = min(max(spec.Boosts[k], 0), d.Pickups.Boosts.Boost(BoostKind(k)).Max)
	}
	for k := range p.Passives {
		p.Passives[k] = min(max(spec.Passives[k], 0), d.Pickups.Passives.Passive(PassiveKind(k)).Max)
	}
	p.MaxHP = w.maxHP(&p)
	p.HP = p.MaxHP
	if len(spec.Weapons) == 0 {
		// A character starts with its own weapon, anyone else with the starter weapon.
		k, ok := d.Signature(spec.Skin)
		if !ok {
			k, _ = WeaponKindByID(d.Player.StartWeapon)
		}
		w.grantWeapon(&p, k, d.Player.StartLevel)
	}
	for _, ws := range spec.Weapons {
		if ws.Kind < NumWeaponKinds && p.Level(ws.Kind) == 0 && p.NumWeapons < d.Player.MaxWeapons {
			s := w.grantWeapon(&p, ws.Kind, ws.Level)
			// A weapon given evolved must stand at MaxLevel and have an evolution; it evolves without its catalyst, so tools and tests can set a scene up.
			if _, ok := d.Evolution(ws.Kind); ok && ws.Evolved && p.Weapons[s].Level == MaxLevel {
				p.Weapons[s].Evolved = true
				w.layoutWeapon(&p, s)
				w.updatePower(&p)
			}
		}
	}
	w.players = append(w.players, p)
	if !spec.Bot && w.human == 0 {
		w.human = id
	}
	w.emit(Event{Kind: EventSpawn, Target: PlayerRef(id), Pos: spec.Pos})
	w.rebuildPlayerHash()
	w.collectItems()
	w.rebuildItemHash()
	return id
}

// AddBot adds a bot at pos with a generated name, skin, personality and a weapon set worth about power levels, all drawn from the world's bot stream; power beyond a full set evolves its weapons.
func (w *World) AddBot(pos Vec, power int) PlayerID {
	return w.AddPlayer(w.botSpec(pos, power, MaxWeapons))
}

// RemovePlayer removes a player at once. It reports whether the player existed.
func (w *World) RemovePlayer(id PlayerID) bool {
	p := w.playerByID(id)
	if p == nil {
		return false
	}
	p.removed = true
	w.compactPlayers()
	if w.human == id {
		w.human = 0
		for i := range w.players {
			if !w.players[i].Bot {
				w.human = w.players[i].ID
				break
			}
		}
	}
	w.rebuildPlayerHash()
	w.collectItems()
	w.rebuildItemHash()
	w.collectEffects()
	return true
}

func (w *World) playerByID(id PlayerID) *player {
	for i := range w.players {
		if w.players[i].ID == id {
			return &w.players[i]
		}
	}
	return nil
}

func (w *World) playerIndex(id PlayerID) int {
	for i := range w.players {
		if w.players[i].ID == id {
			return i
		}
	}
	return -1
}

func (w *World) humanPlayer() *player {
	if w.human == 0 {
		return nil
	}
	p := w.playerByID(w.human)
	if p == nil || !p.Alive {
		return nil
	}
	return p
}

// emit records an event. Events emitted between steps wait in pending and belong to the next step.
func (w *World) emit(e Event) {
	if !w.stepping {
		e.Tick = w.tick + 1
		w.pending = append(w.pending, e)
		return
	}
	e.Tick = w.tick
	w.events = append(w.events, e)
}

// TierAt returns the danger tier at a position: floor(distance from origin / Data.World.TierDistance), capped at the chapter's last tier.
func (w *World) TierAt(p Vec) int {
	return min(int(math.Floor(p.Len()/w.data.World.TierDistance)), w.ch.MaxTier())
}

// Step advances the world by one tick given at most one input per player; players without an input stand still. Inputs for unknown players are ignored, and the last input for a player wins.
func (w *World) Step(inputs []PlayerInput) {
	w.stepping = true
	w.tick++
	w.carryEvents()
	w.savePrev()
	w.movePlayers(inputs)
	w.rebuildPlayerHash()
	w.separatePlayers()
	w.moveMonsters()
	w.rebuildMonsterHash()
	w.rebuildPlayerHash()
	w.advanceWeapons()
	w.collectItems()
	w.rebuildItemHash()
	w.weaponHits()
	w.clashes()
	w.zaps()
	w.updateEvolutions()
	w.contacts()
	w.updateSigils()
	w.updateLinger()
	w.updatePickups()
	w.updateChunks()
	w.spawnMonsters()
	w.despawnMonsters()
	w.updateBots()
	w.trackPlayers()
	w.updateLandmarks()
	w.updateObjectives()
	w.compact()
	w.rebuildPlayerHash()
	w.rebuildMonsterHash()
	w.rebuildPickupHash()
	w.collectItems()
	w.rebuildItemHash()
	w.collectEffects()
	w.stepping = false
}

// carryEvents drops the last step's events and moves in those emitted since.
func (w *World) carryEvents() {
	w.events = append(w.events[:0], w.pending...)
	w.pending = w.pending[:0]
}

func (w *World) savePrev() {
	for i := range w.players {
		p := &w.players[i]
		p.Prev = p.Pos
		if p.InvulnTicks > 0 {
			p.InvulnTicks--
		}
		if p.HitFlashTicks > 0 {
			p.HitFlashTicks--
		}
		if p.MagnetTicks > 0 {
			p.MagnetTicks--
		}
		if p.DashCooldown > 0 {
			p.DashCooldown--
		}
	}
	for i := range w.monsters {
		m := &w.monsters[i]
		m.Prev = m.Pos
		if m.HitFlashTicks > 0 {
			m.HitFlashTicks--
		}
		if m.contactTicks > 0 {
			m.contactTicks--
		}
	}
	for i := range w.pickups {
		w.pickups[i].Prev = w.pickups[i].Pos
	}
}

func (w *World) movePlayers(inputs []PlayerInput) {
	d := &w.data.Player
	dt := w.t.dt
	for i := range w.players {
		p := &w.players[i]
		if !p.Alive {
			continue
		}
		var in Input
		for _, pi := range inputs {
			if pi.Player == p.ID {
				in = pi.Input
			}
		}
		if !finite(in.MoveX) || !finite(in.MoveY) {
			in.MoveX, in.MoveY = 0, 0
		}
		m := Vec{clamp(in.MoveX, -1, 1), clamp(in.MoveY, -1, 1)}
		if l := m.LenSq(); l > 1 {
			m = m.Scale(1 / math.Sqrt(l))
		}
		if in.Choice != 0 {
			w.choose(p, in.Choice)
		}
		// Regeneration heals quietly every step; the HUD's health bar shows it.
		if regen := w.data.PassiveTotal(PassiveRegen, p.Passives[PassiveRegen]); regen > 0 {
			p.HP = min(p.MaxHP, p.HP+regen*dt)
		}
		if in.Dash && p.DashTicks == 0 && p.DashCooldown == 0 {
			w.startDash(p, m)
		}
		if p.DashTicks > 0 {
			// A dash sets the velocity outright, step by step along its eased speeds, so neither acceleration nor knockback bends it; on its last step it runs at about the walking speed, which walking or friction then takes over from.
			speeds := w.data.c.dashSpeeds
			p.Vel = p.DashDir.Scale(speeds[len(speeds)-p.DashTicks])
			p.Pos = p.Pos.AddScaled(p.Vel, dt)
			p.Facing = p.DashDir
			p.DashTicks--
			continue
		}
		speed := w.speed(p)
		target := m.Scale(speed)
		rate := d.Accel
		if m.LenSq() == 0 || p.Vel.LenSq() > speed*speed {
			rate = d.Friction
		}
		p.Vel = p.Vel.MoveTowards(target, rate*dt)
		p.Pos = p.Pos.AddScaled(p.Vel, dt)
		if m.LenSq() > 0 {
			p.Facing = m.Normalize()
		}
	}
}

// speed returns how fast p walks: player.speed raised by its swift passive, its character's trait and its upgrades, each a share of it.
func (w *World) speed(p *player) float64 {
	return w.data.Player.Speed * (1 + w.data.PassiveTotal(PassiveSwift, p.Passives[PassiveSwift]) + p.mods.speed)
}

// startDash starts p's dash along move, or the way p faces when move is zero, and its cooldown.
func (w *World) startDash(p *player, move Vec) {
	dir := move.Normalize()
	if dir.LenSq() == 0 {
		dir = p.Facing.Normalize()
	}
	if dir.LenSq() == 0 {
		dir = Vec{0, 1}
	}
	dash, _ := w.data.DashTicks()
	p.DashTicks, p.DashCooldown, p.DashDir = dash, dash+p.mods.dashCooldown, dir
	w.emit(Event{Kind: EventDash, Source: p.ID, Pos: p.Pos})
}

// separatePlayers pushes overlapping players apart softly.
func (w *World) separatePlayers() {
	push := w.data.Player.BodyPush
	if push == 0 {
		return
	}
	for i := range w.players {
		a := &w.players[i]
		if !a.Alive {
			continue
		}
		w.buf = w.playerHash.QueryCircle(point(a.Pos), float32(a.Radius*2), w.buf[:0])
		for _, j := range w.buf {
			if int(j) <= i {
				continue
			}
			b := &w.players[j]
			d := b.Pos.Sub(a.Pos)
			dist := d.Len()
			overlap := a.Radius + b.Radius - dist
			if overlap <= 0 {
				continue
			}
			n := Vec{1, 0}
			if dist > 0 {
				n = d.Scale(1 / dist)
			}
			a.Pos = a.Pos.AddScaled(n, -overlap*push/2)
			b.Pos = b.Pos.AddScaled(n, overlap*push/2)
		}
	}
}

// trackPlayers updates tiers and records.
func (w *World) trackPlayers() {
	for i := range w.players {
		p := &w.players[i]
		if !p.Alive {
			continue
		}
		p.Tier = w.TierAt(p.Pos)
		if p.Tier > p.FurthestTier {
			p.FurthestTier = p.Tier
		}
	}
}

func (w *World) compact() {
	n := 0
	for i := range w.monsters {
		if w.monsters[i].alive {
			if n != i {
				w.monsters[n] = w.monsters[i]
			}
			n++
		}
	}
	w.monsters = w.monsters[:n]
	n = 0
	for i := range w.pickups {
		if !w.pickups[i].gone {
			if n != i {
				w.pickups[n] = w.pickups[i]
			}
			n++
		}
	}
	w.pickups = w.pickups[:n]
	for i := range w.players {
		if w.players[i].Bot && !w.players[i].Alive {
			w.players[i].removed = true
		}
	}
	w.compactPlayers()
}

func (w *World) compactPlayers() {
	n := 0
	for i := range w.players {
		if !w.players[i].removed {
			if n != i {
				w.players[n] = w.players[i]
			}
			n++
		}
	}
	w.players = w.players[:n]
}

func point(v Vec) core.Point { return core.Point{X: core.Points(v.X), Y: core.Points(v.Y)} }

func circleBounds(c Vec, r float64) core.Bounds {
	return core.Bounds{
		Origin: core.Point{X: core.Points(c.X - r), Y: core.Points(c.Y - r)},
		Size:   core.Size{Width: core.Points(2 * r), Height: core.Points(2 * r)},
	}
}

// The rebuild functions below insert from the highest index down. game/pkg/spatial's Hash lists a cell's entries newest first as of game v0.5.4 (the game revision before it listed them oldest first), so inserting in reverse keeps each query's results in ascending index order within a cell, the order the sim's balance is tuned on.

func (w *World) rebuildPlayerHash() {
	w.playerHash.Clear()
	for i := len(w.players) - 1; i >= 0; i-- {
		p := &w.players[i]
		if p.Alive {
			w.playerHash.Insert(uint32(i), circleBounds(p.Pos, p.Radius))
		}
	}
}

func (w *World) rebuildMonsterHash() {
	w.monsterHash.Clear()
	for i := len(w.monsters) - 1; i >= 0; i-- {
		m := &w.monsters[i]
		if m.alive {
			w.monsterHash.Insert(uint32(i), circleBounds(m.Pos, m.Radius))
		}
	}
}

func (w *World) rebuildPickupHash() {
	w.pickupHash.Clear()
	for i := len(w.pickups) - 1; i >= 0; i-- {
		pk := &w.pickups[i]
		if !pk.gone {
			w.pickupHash.Insert(uint32(i), circleBounds(pk.Pos, pk.Radius))
		}
	}
}

func (w *World) rebuildItemHash() {
	w.itemHash.Clear()
	for i := len(w.items) - 1; i >= 0; i-- {
		it := &w.items[i]
		w.itemHash.Insert(uint32(i), circleBounds(it.Pos, it.Radius))
	}
}
