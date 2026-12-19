package sim

import (
	"bytes"
	"cmp"
	"embed"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/nsgo-dev/nsgo-game/pkg/loot"
	"github.com/nsgo-dev/nsgo-game/pkg/spawn"
	"go.yaml.in/yaml/v3"
)

// DataVersion is the only accepted version of sim/data.yaml.
const DataVersion = 5

// Fixed array sizes. Data values are validated against them so the world can keep every entity in flat, pre-sized storage.
const (
	// MaxWeapons is the number of weapon slots a player has storage for.
	MaxWeapons = 6
	// MaxLevel is the highest weapon level.
	MaxLevel = 8
	// MaxItems is the most orbiting items one weapon can have.
	MaxItems = 8
	// OfferCards is how many cards an offer holds; MaxOffers is the most offers a player can have waiting.
	OfferCards = 3
	MaxOffers  = 4
	// MaxZapTargets is the most targets one zap can hit, the first target included.
	MaxZapTargets = 5
	// MaxDecorations is the most decorations one chunk can hold.
	MaxDecorations = 16
	// MaxChunkPickups is the most pickups one chunk can generate.
	MaxChunkPickups = 8
	// MaxTiers is the number of danger tiers a chapter can have storage for.
	MaxTiers = 8
	// EvolvedLevel is the level an evolved weapon counts as in a player's power (PlayerState.Power): two above MaxLevel.
	EvolvedLevel = 10
	// MaxPierce is the most targets one comet can pierce in a flight.
	MaxPierce = 8
)

//go:embed data.yaml
var embeddedData []byte

//go:embed chapters/*.yaml
var embeddedChapters embed.FS

// EmbeddedData returns the raw bytes of the embedded sim/data.yaml.
func EmbeddedData() []byte { return bytes.Clone(embeddedData) }

// EmbeddedChapter returns the raw bytes of the embedded sim/chapters/<id>.yaml.
func EmbeddedChapter(id string) ([]byte, error) {
	b, err := embeddedChapters.ReadFile("chapters/" + id + ".yaml")
	if err != nil {
		return nil, fmt.Errorf("sim: chapter %q: %w", id, err)
	}
	return b, nil
}

// DefaultData parses the embedded sim/data.yaml and the chapters it names. Each call returns a fresh copy the caller may modify before passing it to New.
func DefaultData() *Data {
	d, err := ParseData(embeddedData)
	if err != nil {
		panic(fmt.Sprintf("sim: embedded data is invalid: %v", err))
	}
	return d
}

// Data holds every tunable of the game rules. It is read-only once a World uses it.
type Data struct {
	Version int          `yaml:"version"`
	World   WorldData    `yaml:"world"`
	Player  PlayerData   `yaml:"player"`
	Combat  CombatData   `yaml:"combat"`
	Weapons []WeaponData `yaml:"weapons"`
	// Evolutions are the weapons' evolved forms: a weapon at MaxLevel whose player holds its catalyst can evolve into one, which keeps its slot and level and adds a new attack pattern (DESIGN.md, Evolutions).
	Evolutions []EvolutionData `yaml:"evolutions"`
	Monsters   []MonsterData   `yaml:"monsters"`
	Events     EventsData      `yaml:"events"`
	Run        RunData         `yaml:"run"`
	// Landmarks are the star altars and sealed vaults chunk generation places.
	Landmarks LandmarkData `yaml:"landmarks"`
	Spawning  SpawnData    `yaml:"spawning"`
	// Hazards are the threats that make standing still a losing plan once a build has formed: the sigils that fall on every player and the linger pressure on a human who stays in one place.
	Hazards HazardData `yaml:"hazards"`
	Pickups PickupData `yaml:"pickups"`
	Chunks  ChunkData  `yaml:"chunks"`
	Bots    BotData    `yaml:"bots"`
	// Characters are the playable students by skin, the free first one first: each one's starting weapon, trait and unlock cost. A bot plays by the entry of its skin (DESIGN.md, Characters).
	Characters []CharacterData `yaml:"characters"`
	// Meta is the progression that carries over between runs: the starlight a run earns and the shop's upgrades.
	Meta  MetaData      `yaml:"meta"`
	Loot  loot.Document `yaml:"loot"`
	Score ScoreData     `yaml:"score"`
	// ChapterIDs name the chapters in the order they unlock, each read from sim/chapters/<id>.yaml into Chapters (DESIGN.md, Chapters).
	ChapterIDs []string `yaml:"chapters,flow"`
	// Chapters are the chapters ChapterIDs name, in their order: each its own map, roster, timeline, objectives and final boss. A World plays one (Config.Chapter).
	Chapters []ChapterData `yaml:"-"`

	c *compiled
}

// ScoreData sets how a run is scored: every whole second survived, up to the run's length, is worth PointsPerSecond, multiplied by the chapter's factor for the furthest danger tier reached (ChapterData.ScoreMultipliers).
type ScoreData struct {
	PointsPerSecond int `yaml:"pointsPerSecond"`
}

// WorldData sizes the endless map and the camera the spawner places monsters around. A chapter's danger tiers are rings TierDistance wide around the origin, the last one reaching out for ever.
type WorldData struct {
	TickRate     int     `yaml:"tickRate"`
	ChunkSize    float64 `yaml:"chunkSize"`
	LoadRadius   int     `yaml:"loadRadius"`
	KeepRadius   int     `yaml:"keepRadius"`
	TierDistance float64 `yaml:"tierDistance"`
	CameraWidth  float64 `yaml:"cameraWidth"`
	CameraHeight float64 `yaml:"cameraHeight"`
	MaxPlayers   int     `yaml:"maxPlayers"`
	MaxMonsters  int     `yaml:"maxMonsters"`
	MaxPickups   int     `yaml:"maxPickups"`
}

// PlayerData tunes every player's body and movement.
type PlayerData struct {
	Radius          float64 `yaml:"radius"`
	MaxHP           float64 `yaml:"maxHP"`
	Speed           float64 `yaml:"speed"`
	Accel           float64 `yaml:"accel"`
	Friction        float64 `yaml:"friction"`
	InvulnSeconds   float64 `yaml:"invulnSeconds"`
	HitFlashSeconds float64 `yaml:"hitFlashSeconds"`
	MaxWeapons      int     `yaml:"maxWeapons"`
	StartWeapon     string  `yaml:"startWeapon"`
	StartLevel      int     `yaml:"startLevel"`
	PickupRadius    float64 `yaml:"pickupRadius"`
	MagnetRadius    float64 `yaml:"magnetRadius"`
	MagnetSeconds   float64 `yaml:"magnetSeconds"`
	BodyPush        float64 `yaml:"bodyPush"`
	// Dash is every player's active skill.
	Dash DashData `yaml:"dash"`
}

// DashData tunes the dash: a burst of Distance units over Seconds in the direction the player moves, or faces when standing, starting fast and easing out to walking speed, then Cooldown seconds after it ends before the next one. For GuardBreak seconds from its start the dasher's weapons cut through other players' weapons instead of clashing with them, so a dash can carry an orbit through the guard of a rival that keeps away.
type DashData struct {
	Distance   float64 `yaml:"distance"`
	Seconds    float64 `yaml:"seconds"`
	Cooldown   float64 `yaml:"cooldown"`
	GuardBreak float64 `yaml:"guardBreak"`
}

// CombatData tunes hits, clashes and monster contact.
type CombatData struct {
	HitCooldown         float64 `yaml:"hitCooldown"`
	PvPDamageScale      float64 `yaml:"pvpDamageScale"`
	PvPKnockbackScale   float64 `yaml:"pvpKnockbackScale"`
	ClashReverseSeconds float64 `yaml:"clashReverseSeconds"`
	ClashKnockback      float64 `yaml:"clashKnockback"`
	// ShatterRegrowSeconds is how long a weapon item another player's higher-level weapon shattered takes to grow back.
	ShatterRegrowSeconds float64 `yaml:"shatterRegrowSeconds"`
	ContactCooldown      float64 `yaml:"contactCooldown"`
	ContactKnockback     float64 `yaml:"contactKnockback"`
	MonsterAccel         float64 `yaml:"monsterAccel"`
	MonsterFriction      float64 `yaml:"monsterFriction"`
	// ChaseRadius is how far monsters notice players. The world widens it to just beyond the spawn ring of the current camera, so monsters spawned outside the camera always come in.
	ChaseRadius     float64 `yaml:"chaseRadius"`
	WanderSpeed     float64 `yaml:"wanderSpeed"`
	Separation      float64 `yaml:"separation"`
	MaxNeighbours   int     `yaml:"maxNeighbours"`
	DespawnDistance float64 `yaml:"despawnDistance"`
	// EarlyContact softens monster contact damage as a run starts, so a new player learns to move and grow their weapons before the swarm bites in full.
	EarlyContact EarlyContactData `yaml:"earlyContact"`
}

// EarlyContactData is the ramp of monster contact damage at a run's start: contact damage is scaled by Scale for the first HoldSeconds of the run, then rises evenly to full over the next RampSeconds.
type EarlyContactData struct {
	Scale       float64 `yaml:"scale"`
	HoldSeconds float64 `yaml:"holdSeconds"`
	RampSeconds float64 `yaml:"rampSeconds"`
}

// WeaponData is one weapon kind with its level table, level 1 first. The view names it in the player's language by its ID.
type WeaponData struct {
	ID     string        `yaml:"id"`
	Levels []WeaponLevel `yaml:"levels"`
}

// WeaponLevel is one row of a weapon's level table. Pulse fields drive the yoyo's in-and-out orbit; zap fields drive the cloud's lightning; Shake marks heavy hits.
type WeaponLevel struct {
	Count       int     `yaml:"count"`
	Damage      float64 `yaml:"damage"`
	Radius      float64 `yaml:"radius"`
	Speed       float64 `yaml:"speed"`
	Size        float64 `yaml:"size"`
	Knockback   float64 `yaml:"knockback"`
	Pulse       float64 `yaml:"pulse,omitempty"`
	PulseSpeed  float64 `yaml:"pulseSpeed,omitempty"`
	ZapInterval float64 `yaml:"zapInterval,omitempty"`
	ZapRange    float64 `yaml:"zapRange,omitempty"`
	ZapDamage   float64 `yaml:"zapDamage,omitempty"`
	ZapChain    int     `yaml:"zapChain,omitempty"`
	ChainRange  float64 `yaml:"chainRange,omitempty"`
	Shake       bool    `yaml:"shake,omitempty"`
}

type weaponLevelYAML WeaponLevel

// MarshalYAML writes a level row in flow style so a level table reads as one line per level.
func (l WeaponLevel) MarshalYAML() (any, error) {
	var n yaml.Node
	if err := n.Encode(weaponLevelYAML(l)); err != nil {
		return nil, err
	}
	n.Style = yaml.FlowStyle
	return &n, nil
}

// EvolutionData is one weapon's evolved form. A player's weapon From at MaxLevel evolves into it once the player holds Need stacks of Catalyst, a passive item (vigor, swift, guard, regen) or a boost (damage, speed, reach, count): the weapon keeps its slot and level, its orbit uses Base instead of its last level row (with the player's boosts, as every level row does), and it gains Pattern. The view names it in the player's language by its ID.
type EvolutionData struct {
	ID       string      `yaml:"id"`
	From     string      `yaml:"from"`
	Catalyst string      `yaml:"catalyst"`
	Need     int         `yaml:"need"`
	Base     WeaponLevel `yaml:"base"`
	Pattern  PatternData `yaml:"pattern"`
}

// Evolution patterns: what an evolved weapon does beside its orbit.
const (
	// PatternComet: every Interval seconds the item nearest the nearest monster between MinRange (or the orbit's sweep, when further) and Range of the player detaches and flies straight at it at Speed, hitting each target it passes once for DamageScale times the weapon's damage, up to Pierce targets, then flies back to its place in the orbit over ReturnSeconds once it has flown Range or pierced its last.
	PatternComet = "comet"
	// PatternTide: every Interval seconds each item sends out a ring that grows from nothing to Radius around where it was over ExpandSeconds, dealing Damage once to each target a wave reaches, with Knockback as if the target weighed no more than MassCap.
	PatternTide = "tide"
	// PatternVortex: at the outer end of its pulse the weapon holds still for HoldSeconds, pulling the monsters within Radius of each item that are not bosses towards it at Pull units a second and dealing the weapon's damage to every monster within GrindRadius of an item every Every seconds.
	PatternVortex = "vortex"
	// PatternMeteor: every Interval seconds a meteor marks the monster with the most health within Range of the player and lands where it stood TelegraphSeconds later, dealing Damage with Knockback to every monster within Radius; it spares students.
	PatternMeteor = "meteor"
	// PatternTempest: every zap strike leaves a static field of Radius where it struck for FieldSeconds, dealing Damage to every monster in it every Every seconds.
	PatternTempest = "tempest"
)

// patternKinds lists the patterns in the order of their PatternKind.
var patternKinds = [...]string{PatternComet, PatternTide, PatternVortex, PatternMeteor, PatternTempest}

// PatternKind is an evolution's pattern as a number, in the order of patternKinds.
type PatternKind uint8

// Pattern kinds.
const (
	KindComet PatternKind = iota
	KindTide
	KindVortex
	KindMeteor
	KindTempest
	NumPatternKinds
)

// PatternData tunes an evolution's attack pattern. Kind names it (PatternComet and the others), and each kind reads only its own fields; the times are seconds and the distances world units.
type PatternData struct {
	Kind             string  `yaml:"kind"`
	Interval         float64 `yaml:"interval,omitempty"`
	MinRange         float64 `yaml:"minRange,omitempty"`
	Range            float64 `yaml:"range,omitempty"`
	Speed            float64 `yaml:"speed,omitempty"`
	Pierce           int     `yaml:"pierce,omitempty"`
	DamageScale      float64 `yaml:"damageScale,omitempty"`
	ReturnSeconds    float64 `yaml:"returnSeconds,omitempty"`
	Radius           float64 `yaml:"radius,omitempty"`
	ExpandSeconds    float64 `yaml:"expandSeconds,omitempty"`
	Damage           float64 `yaml:"damage,omitempty"`
	Knockback        float64 `yaml:"knockback,omitempty"`
	MassCap          float64 `yaml:"massCap,omitempty"`
	HoldSeconds      float64 `yaml:"holdSeconds,omitempty"`
	Pull             float64 `yaml:"pull,omitempty"`
	GrindRadius      float64 `yaml:"grindRadius,omitempty"`
	Every            float64 `yaml:"every,omitempty"`
	TelegraphSeconds float64 `yaml:"telegraphSeconds,omitempty"`
	FieldSeconds     float64 `yaml:"fieldSeconds,omitempty"`
}

// Monster behaviours.
const (
	BehaviorChase  = "chase"
	BehaviorHop    = "hop"
	BehaviorCharge = "charge"
	BehaviorDrift  = "drift"
)

// MonsterData is one monster kind at danger tier 0. The view names it in the player's language by its ID.
type MonsterData struct {
	ID             string  `yaml:"id"`
	Behavior       string  `yaml:"behavior"`
	Radius         float64 `yaml:"radius"`
	HP             float64 `yaml:"hp"`
	Speed          float64 `yaml:"speed"`
	Damage         float64 `yaml:"damage"`
	Mass           float64 `yaml:"mass"`
	Loot           string  `yaml:"loot"`
	Ghost          bool    `yaml:"ghost,omitempty"`
	HopInterval    float64 `yaml:"hopInterval,omitempty"`
	HopSpeed       float64 `yaml:"hopSpeed,omitempty"`
	ChargeRange    float64 `yaml:"chargeRange,omitempty"`
	Windup         float64 `yaml:"windup,omitempty"`
	ChargeSpeed    float64 `yaml:"chargeSpeed,omitempty"`
	ChargeSeconds  float64 `yaml:"chargeSeconds,omitempty"`
	ChargeCooldown float64 `yaml:"chargeCooldown,omitempty"`
	Wobble         float64 `yaml:"wobble,omitempty"`
	WobbleSpeed    float64 `yaml:"wobbleSpeed,omitempty"`
	// SplitInto and SplitCount make the monster split into SplitCount monsters of kind SplitInto as it falls or, when SplitAt is set, each time its health first drops to one of SplitAt's shares of its most, in falling order, and not as it falls.
	SplitInto  string    `yaml:"splitInto,omitempty"`
	SplitCount int       `yaml:"splitCount,omitempty"`
	SplitAt    []float64 `yaml:"splitAt,omitempty,flow"`
	// Summon, when set, makes the monster call monsters to its side as it lives.
	Summon *SummonData `yaml:"summon,omitempty"`
}

// SummonData is a monster's summoning: every Every seconds of its life, Count monsters of kind Kind on a ring Radius around it, as a star altar's wave comes, on top of the live cap.
type SummonData struct {
	Kind   string  `yaml:"kind"`
	Count  int     `yaml:"count"`
	Every  float64 `yaml:"every"`
	Radius float64 `yaml:"radius"`
}

type summonDataYAML SummonData

// MarshalYAML writes a summoning on one line.
func (s SummonData) MarshalYAML() (any, error) {
	var n yaml.Node
	if err := n.Encode(summonDataYAML(s)); err != nil {
		return nil, err
	}
	n.Style = yaml.FlowStyle
	return &n, nil
}

// Timeline event kinds.
const (
	// EventHorde surrounds the human with Count monsters at once, evenly spaced on a ring just outside its camera.
	EventHorde = "horde"
	// EventElite sends Count elite variants of the monster from just outside the camera.
	EventElite = "elite"
	// EventBoss warns of a boss WarnSeconds ahead, then the boss arrives where the warning showed.
	EventBoss = "boss"
	// EventClimax starts the run's climax: from then on the live cap may rise to spawning.climax.capMax and every monster spawned is tougher by spawning.climax's scales. It names no monster.
	EventClimax = "climax"
	// EventArmory offers every live player who holds fewer than Count weapon kinds a chest of new weapon kinds only, so a run whose first chests and drops brought no second weapon still gets one. It names no monster.
	EventArmory = "armory"
)

// EventsData tunes the events of a chapter's timeline (ChapterData.Timeline), the peaks around the human: hordes, elites and bosses, each at a fixed match time, so a run has the same rhythm every time.
type EventsData struct {
	// WarnSeconds is how long before a boss arrives its warning shows.
	WarnSeconds float64 `yaml:"warnSeconds"`
	// RingMargin is how far beyond the human's camera the events' monsters appear (and the final boss).
	RingMargin float64   `yaml:"ringMargin"`
	Elite      EliteData `yaml:"elite"`
}

// EliteData tunes every elite variant against its monster: its health, size (radius and mass) and damage multipliers, and the loot table it drops on top of its monster's, which should hold a chest.
type EliteData struct {
	HPScale     float64 `yaml:"hpScale"`
	SizeScale   float64 `yaml:"sizeScale"`
	DamageScale float64 `yaml:"damageScale"`
	Loot        string  `yaml:"loot"`
}

// TimedEvent is one entry of the timeline: at At seconds of match time, Kind (EventHorde, EventElite, EventBoss, EventClimax or EventArmory) of Monster; Count is how many for a horde or elites, unset for a boss, and for an armory the weapon kinds a player must hold to be passed over; a climax and an armory name no monster. HPScale multiplies a boss's health on top of its scaling, so the mid-run bosses keep up with the builds they meet; MassScale multiplies an elite's mass, so a hunter elite shrugs off the orbit's knockback and breaks through it. Events from the run's length on never come: every spawn has stopped by then.
type TimedEvent struct {
	At        float64 `yaml:"at"`
	Kind      string  `yaml:"kind"`
	Monster   string  `yaml:"monster,omitempty"`
	Count     int     `yaml:"count,omitempty"`
	HPScale   float64 `yaml:"hpScale,omitempty"`
	MassScale float64 `yaml:"massScale,omitempty"`
}

type timedEventYAML TimedEvent

// MarshalYAML writes a timeline entry in flow style so the timeline reads as one line per event.
func (e TimedEvent) MarshalYAML() (any, error) {
	var n yaml.Node
	if err := n.Encode(timedEventYAML(e)); err != nil {
		return nil, err
	}
	n.Style = yaml.FlowStyle
	return &n, nil
}

// RunData sets the run's goal: after LengthSeconds of match time every spawn stops and the chapter's final boss (ChapterData.FinalBoss) appears near the human; defeating it wins the run.
type RunData struct {
	LengthSeconds float64 `yaml:"lengthSeconds"`
	// CountdownSeconds is how long before the final boss the HUD counts down to it, beside the hero's power and starlight and RecommendedPower and RecommendedStarlight, the power (the sum of weapon levels) and the starlight (altars lit) a hero should hold to face it.
	CountdownSeconds     float64 `yaml:"countdownSeconds"`
	RecommendedPower     int     `yaml:"recommendedPower"`
	RecommendedStarlight int     `yaml:"recommendedStarlight"`
}

// Objective kinds in data.
const (
	// ObjectiveReach is reached when the human stands in danger tier Tier or further.
	ObjectiveReach = "reach"
	// ObjectiveAltar is lighting a star altar of danger tier Tier or further.
	ObjectiveAltar = "altar"
	// ObjectiveVault is opening a sealed vault of danger tier Tier or further.
	ObjectiveVault = "vault"
	// ObjectiveElite is defeating an elite (a vault's guard included).
	ObjectiveElite = "elite"
)

// LandmarkData tunes the landmarks chunk generation places: the world is cut into cells of CellChunks x CellChunks chunks, and each cell beyond ClearRadius of the origin holds one landmark, a star altar or a sealed vault by their weights, at least Margin units inside its chunk.
type LandmarkData struct {
	CellChunks  int       `yaml:"cellChunks"`
	ClearRadius float64   `yaml:"clearRadius"`
	Margin      float64   `yaml:"margin"`
	Altar       AltarData `yaml:"altar"`
	Vault       VaultData `yaml:"vault"`
}

// AltarData tunes the star altar: a player who steps into its circle holds it; while they stand in it alone for HoldSeconds (stepping out for at most GraceSeconds at a time), a burst of WaveCount monsters of the tier's local kinds comes at them from WaveRadius away every WaveSeconds, and holding it to the end gives them an offer and a starlight. Another player in the circle stops the hold while they stay.
type AltarData struct {
	Weight       float64 `yaml:"weight"`
	Radius       float64 `yaml:"radius"`
	HoldSeconds  float64 `yaml:"holdSeconds"`
	GraceSeconds float64 `yaml:"graceSeconds"`
	WaveSeconds  float64 `yaml:"waveSeconds"`
	WaveCount    int     `yaml:"waveCount"`
	WaveRadius   float64 `yaml:"waveRadius"`
	// Starlight is what lighting it leaves on the player: each altar lit adds Step to the damage they deal to the final boss, for up to Max altars.
	Starlight BoostData `yaml:"starlight"`
}

// VaultData tunes the sealed vault: a player coming within WakeRadius wakes its guard, an elite Guard with HPScale times an elite's health; defeating the guard opens the vault, which drops loot table Loot.
type VaultData struct {
	Weight     float64 `yaml:"weight"`
	WakeRadius float64 `yaml:"wakeRadius"`
	Guard      string  `yaml:"guard"`
	HPScale    float64 `yaml:"hpScale"`
	Loot       string  `yaml:"loot"`
}

// ObjectiveData is one of the run's objectives, which the human completes in order: Kind (reach, altar, vault or elite), the least danger tier it counts in, and the loot table dropped at the human's feet as a reward. It is given no sooner than At seconds into the run, which paces a run outward however quickly the ones before it went.
type ObjectiveData struct {
	At     float64 `yaml:"at"`
	Kind   string  `yaml:"kind"`
	Tier   int     `yaml:"tier,omitempty"`
	Reward string  `yaml:"reward"`
}

type objectiveDataYAML ObjectiveData

// MarshalYAML writes an objective on one line, as the timeline's entries are.
func (o ObjectiveData) MarshalYAML() (any, error) {
	var n yaml.Node
	if err := n.Encode(objectiveDataYAML(o)); err != nil {
		return nil, err
	}
	n.Style = yaml.FlowStyle
	return &n, nil
}

// SpawnData tunes the live monster cap, growth over time and the light local spawns around far bots.
type SpawnData struct {
	CapStart     int     `yaml:"capStart"`
	CapMax       int     `yaml:"capMax"`
	CapPerMinute float64 `yaml:"capPerMinute"`
	// MaxPerTick is the most monsters the tier director may add in one tick, so a cap that opens up all at once refills over several ticks.
	MaxPerTick      int     `yaml:"maxPerTick"`
	HPPerMinute     float64 `yaml:"hpPerMinute"`
	DamagePerMinute float64 `yaml:"damagePerMinute"`
	// PaceAfterSeconds and Pace set the clock the cap, health and damage grow by (capPerMinute, hpPerMinute, damagePerMinute): match time through PaceAfterSeconds, then Pace times as fast, so the opening keeps its feel while the rest of a shorter run grows the swarm as far as a longer one did.
	PaceAfterSeconds float64 `yaml:"paceAfterSeconds"`
	Pace             float64 `yaml:"pace"`
	// Climax is what the timeline's climax event switches on for the rest of the run.
	Climax            ClimaxData `yaml:"climax"`
	Local             LocalData  `yaml:"local"`
	SplitScatter      float64    `yaml:"splitScatter"`
	DespawnCheckTicks int        `yaml:"despawnCheckTicks"`
}

// ClimaxData tunes the run's climax (EventClimax): the live cap's ceiling rises from capMax to CapMax, and every monster spawned from then on, the final boss aside, has HPScale times the health and DamageScale times the damage, each raised by EvolvedHPScale and EvolvedDamageScale for every weapon the human holds evolved as it spawns (the climax is tuned for builds that evolve, and a hero who has not evolved meets it as it was before the evolutions); the swarm is scaled as if it spawned in tier MinTier at least, and the elites (the timeline's and the hunters) as if in tier EliteMinTier at least, while the bosses keep their own tier. World.maxMonsters still bounds everything. The floors lift the safe inner tiers without making the outer ones, already the hardest, harder still; the elites' is lower, so the climax's elites strain a hero without ending most runs before its last minute.
type ClimaxData struct {
	CapMax       int     `yaml:"capMax"`
	HPScale      float64 `yaml:"hpScale"`
	DamageScale  float64 `yaml:"damageScale"`
	MinTier      int     `yaml:"minTier"`
	EliteMinTier int     `yaml:"eliteMinTier"`
	// The additions to HPScale and DamageScale for each weapon the human holds evolved.
	EvolvedHPScale     float64 `yaml:"evolvedHPScale"`
	EvolvedDamageScale float64 `yaml:"evolvedDamageScale"`
}

type climaxDataYAML ClimaxData

// MarshalYAML writes the climax on one line.
func (c ClimaxData) MarshalYAML() (any, error) {
	var n yaml.Node
	if err := n.Encode(climaxDataYAML(c)); err != nil {
		return nil, err
	}
	n.Style = yaml.FlowStyle
	return &n, nil
}

// HazardData tunes the hazards (Data.Hazards).
type HazardData struct {
	Sigils SigilData  `yaml:"sigils"`
	Linger LingerData `yaml:"linger"`
}

// SigilData tunes the sigil bombardment: from StartSeconds every live player gets, every interval of the curve's current step, a volley of up to three sigils on the ground: the first on the player, the second where the player's velocity takes it in LeadSeconds, the third at a seeded spot within Scatter of the player. A sigil shows for WarnSeconds, then bursts once, dealing Damage (raised by DamagePerMinute for every minute past StartSeconds) to every player within Radius of its centre, whoever it fell for, and knocking them Knockback away from it. It never hurts monsters. Once the run's length has passed no sigil falls, and those on the ground fade.
type SigilData struct {
	StartSeconds    float64     `yaml:"startSeconds"`
	Radius          float64     `yaml:"radius"`
	WarnSeconds     float64     `yaml:"warnSeconds"`
	LeadSeconds     float64     `yaml:"leadSeconds"`
	Scatter         float64     `yaml:"scatter"`
	Damage          float64     `yaml:"damage"`
	DamagePerMinute float64     `yaml:"damagePerMinute"`
	Knockback       float64     `yaml:"knockback"`
	Curve           []SigilStep `yaml:"curve"`
}

// SigilStep is one step of the sigils' curve: from At seconds of match time, a volley of Count sigils (1 to MaxVolley) every Interval seconds.
type SigilStep struct {
	At       float64 `yaml:"at"`
	Interval float64 `yaml:"interval"`
	Count    int     `yaml:"count"`
}

type sigilStepYAML SigilStep

// MarshalYAML writes a step of the curve on one line.
func (s SigilStep) MarshalYAML() (any, error) {
	var n yaml.Node
	if err := n.Encode(sigilStepYAML(s)); err != nil {
		return nil, err
	}
	n.Style = yaml.FlowStyle
	return &n, nil
}

// MaxVolley is the most sigils one volley holds: on the player, ahead of it and scattered.
const MaxVolley = 3

// MaxTrail is the most seconds of the human's trail the linger keeps (LingerData.TrailSeconds).
const MaxTrail = 60

// LingerData tunes the pressure on a human who stays in one place. From StartSeconds the world keeps an anchor that drifts towards the human over AnchorSeconds, the human's trail (where it was once a second over the last TrailSeconds) and a linger time: it grows while the human stays within Radius of the anchor (stepping to and fro inside it does not reset it) or comes back within Radius of where its trail was at least ReturnSeconds ago (walking round in a loop of up to TrailSeconds, however wide, does not escape it), and drains Decay times as fast otherwise, as a hero on the move leaves the anchor and its trail behind; holding a star altar neither grows nor drains it. Its fraction f rises from 0 at GraceSeconds to 1 at FullSeconds. While f is above 0 the monsters spawned for the human have 1 + HPScale·f times the health and 1 + DamageScale·f times the damage, the spawn ring is pulled in by RingPull·f, and the sigils hurt the human 1 + SigilDamageScale·f times as much. From HunterStartSeconds, once f has been 1 for HunterAfter seconds, a hunter comes every HunterEvery seconds until the human moves on: an elite HunterKind with HunterMassScale times its mass, which the orbit's knockback barely moves and which drops no elite chest. Each weapon the human holds evolved adds EvolvedHPScale, EvolvedDamageScale and EvolvedSigilDamageScale to those scales and divides the hunters' interval by 1 + EvolvedHunterRate·n for n evolved weapons: an evolved form reaches out of the orbit and clears a loop's ground before it fills, so the pressure grows with the evolutions it meets, while a hero who has not evolved lingers against the pressure of the build-up (DESIGN.md, Evolutions).
type LingerData struct {
	StartSeconds       float64 `yaml:"startSeconds"`
	Radius             float64 `yaml:"radius"`
	AnchorSeconds      float64 `yaml:"anchorSeconds"`
	TrailSeconds       float64 `yaml:"trailSeconds"`
	ReturnSeconds      float64 `yaml:"returnSeconds"`
	GraceSeconds       float64 `yaml:"graceSeconds"`
	FullSeconds        float64 `yaml:"fullSeconds"`
	Decay              float64 `yaml:"decay"`
	HPScale            float64 `yaml:"hpScale"`
	DamageScale        float64 `yaml:"damageScale"`
	RingPull           float64 `yaml:"ringPull"`
	SigilDamageScale   float64 `yaml:"sigilDamageScale"`
	HunterStartSeconds float64 `yaml:"hunterStartSeconds"`
	HunterAfter        float64 `yaml:"hunterAfter"`
	HunterEvery        float64 `yaml:"hunterEvery"`
	HunterKind         string  `yaml:"hunterKind"`
	HunterMassScale    float64 `yaml:"hunterMassScale"`
	// The additions for each weapon the human holds evolved.
	EvolvedHPScale          float64 `yaml:"evolvedHPScale"`
	EvolvedDamageScale      float64 `yaml:"evolvedDamageScale"`
	EvolvedSigilDamageScale float64 `yaml:"evolvedSigilDamageScale"`
	EvolvedHunterRate       float64 `yaml:"evolvedHunterRate"`
}

// LocalData is the light spawn that keeps the world around a far bot alive.
type LocalData struct {
	Distance        float64 `yaml:"distance"`
	IntervalSeconds float64 `yaml:"intervalSeconds"`
	Radius          float64 `yaml:"radius"`
	Cap             int     `yaml:"cap"`
	RingMargin      float64 `yaml:"ringMargin"`
}

// PickupData tunes pickups lying on the ground and their effects.
type PickupData struct {
	Radius         float64 `yaml:"radius"`
	ReadySeconds   float64 `yaml:"readySeconds"`
	DropLifetime   float64 `yaml:"dropLifetime"`
	DropScatter    float64 `yaml:"dropScatter"`
	DropPopSpeed   float64 `yaml:"dropPopSpeed"`
	DropFriction   float64 `yaml:"dropFriction"`
	MagnetSpeed    float64 `yaml:"magnetSpeed"`
	CandyHeal      float64 `yaml:"candyHeal"`
	HeartHeal      float64 `yaml:"heartHeal"`
	WeaponDropDown int     `yaml:"weaponDropDown"`
	PlayerWeapon   string  `yaml:"playerWeapon"`
	PlayerCandy    string  `yaml:"playerCandy"`
	// ShardStart and ShardStep set how the rune shard's level-ups grow dearer (Data.ShardCost): a level-up costs one rune shard while the player's power is at most ShardStart, and one more for every ShardStep levels of power, or part of them, past it.
	ShardStart int `yaml:"shardStart"`
	ShardStep  int `yaml:"shardStep"`
	// Boosts tunes the boost pickups (might, haste, reach, multi).
	Boosts BoostTable `yaml:"boosts"`
	// Passives tunes the passive item pickups (vigor, swift, guard, regen).
	Passives PassiveTable `yaml:"passives"`
	// Offers tunes the choice of three a chest offers.
	Offers OfferData `yaml:"offers"`
}

// OfferData tunes the offers chests make (World.Step rolls them, Input.Choice takes a card): how likely each kind of card is, and what the heal card gives, which fills an offer only when nothing else is left to offer. Catalyst weighs one more kind beside the four of Weights: the boosts and passive items that are the catalyst a weapon of the player at CatalystLevel or above still lacks (Data.CatalystFor), so that a weapon near its most finds its catalyst on the way to evolving; those cards stay in their own kinds as well. Evolutions come in the run's second half (DESIGN.md, Evolutions): before EvolveSeconds into the run, offers hold no evolution card, and a weapon that may evolve waits for the first chest after it.
type OfferData struct {
	Weights       OfferWeights `yaml:"weights"`
	Heal          float64      `yaml:"heal"`
	Catalyst      float64      `yaml:"catalyst"`
	CatalystLevel int          `yaml:"catalystLevel"`
	EvolveSeconds float64      `yaml:"evolveSeconds"`
}

// OfferWeights weigh the four kinds of card: a new weapon kind, a level for an owned weapon, a boost and a passive item. An offer draws each card's kind by these weights among the kinds that still have something to offer, then a uniform choice within the kind; bots weigh the cards they choose from the same way (Personality.Picks).
type OfferWeights struct {
	Weapon  float64 `yaml:"weapon"`
	Level   float64 `yaml:"level"`
	Boost   float64 `yaml:"boost"`
	Passive float64 `yaml:"passive"`
}

// Of returns the weight of cards of kind k, 0 for the heal card.
func (o OfferWeights) Of(k OfferKind) float64 {
	switch k {
	case OfferWeapon:
		return o.Weapon
	case OfferLevel:
		return o.Level
	case OfferBoost:
		return o.Boost
	case OfferPassive:
		return o.Passive
	}
	return 0
}

// valid reports whether every weight is finite and not negative, and one is positive.
func (o OfferWeights) valid() bool {
	return nonNegative(o.Weapon, o.Level, o.Boost, o.Passive) && o.Weapon+o.Level+o.Boost+o.Passive > 0
}

// PassiveTable tunes each passive item: what one stack adds and how many stacks a player can hold. Vigor's step is a fraction of player.maxHP, swift's of player.speed, guard's the fraction of damage taken it takes away, regen's the health healed a second.
type PassiveTable struct {
	Vigor BoostData `yaml:"vigor"`
	Swift BoostData `yaml:"swift"`
	Guard BoostData `yaml:"guard"`
	Regen BoostData `yaml:"regen"`
}

// Passive returns the tuning of passive k.
func (t *PassiveTable) Passive(k PassiveKind) BoostData {
	switch k {
	case PassiveVigor:
		return t.Vigor
	case PassiveSwift:
		return t.Swift
	case PassiveGuard:
		return t.Guard
	}
	return t.Regen
}

// PassiveTotal returns what n stacks of passive k add, kept to its most stacks: the fraction of max health, of speed or of damage taken away, or the health healed a second.
func (d *Data) PassiveTotal(k PassiveKind, n int) float64 {
	b := d.Pickups.Passives.Passive(k)
	return b.Step * float64(min(max(n, 0), b.Max))
}

// ShardCost returns how many rune shards the next rune-shard level-up costs a player of the given power (the sum of its weapon levels), before its character's trait (ShardCostFor).
func (d *Data) ShardCost(power int) int {
	pk := &d.Pickups
	return 1 + (max(power-pk.ShardStart, 0)+pk.ShardStep-1)/pk.ShardStep
}

// ShardCostFor returns how many rune shards the next rune-shard level-up costs player p: ShardCost of its power times its character's trait's shardScale, rounded down and at least 1.
func (d *Data) ShardCostFor(p *PlayerState) int {
	cost := d.ShardCost(p.Power)
	if c, ok := d.Character(p.Skin); ok && c.Trait.ShardScale != 0 {
		cost = max(1, int(math.Floor(float64(float64(cost)*c.Trait.ShardScale))))
	}
	return cost
}

// BoostTable tunes each boost: what one stack adds and how many stacks a player can hold.
type BoostTable struct {
	Damage BoostData `yaml:"damage"`
	Speed  BoostData `yaml:"speed"`
	Reach  BoostData `yaml:"reach"`
	Count  BoostData `yaml:"count"`
}

// BoostData is one boost: Step is the fraction one stack adds to the stat (damage, spin speed, orbit radius), or the items it adds (count); Max is the most stacks.
type BoostData struct {
	Step float64 `yaml:"step"`
	Max  int     `yaml:"max"`
}

// Boost returns the tuning of boost k.
func (t *BoostTable) Boost(k BoostKind) BoostData {
	switch k {
	case BoostDamage:
		return t.Damage
	case BoostSpeed:
		return t.Speed
	case BoostReach:
		return t.Reach
	}
	return t.Count
}

// ChunkData tunes chunk generation.
type ChunkData struct {
	Decorations  RangeInt         `yaml:"decorations"`
	Margin       float64          `yaml:"margin"`
	Kinds        []DecorationKind `yaml:"kinds"`
	PickupMargin float64          `yaml:"pickupMargin"`
}

// RangeInt is an inclusive integer range.
type RangeInt struct {
	Min int `yaml:"min"`
	Max int `yaml:"max"`
}

// DecorationKind is one visual-only decoration kind; how often it comes is each chapter's (ChapterData.Decorations).
type DecorationKind struct {
	ID       string  `yaml:"id"`
	ScaleMin float64 `yaml:"scaleMin"`
	ScaleMax float64 `yaml:"scaleMax"`
}

// TierData is one danger tier of a chapter: ground tint, monster scaling, chunk pickups and the spawn document the director plays while the human stands in it.
type TierData struct {
	Tint        string         `yaml:"tint"`
	HPScale     float64        `yaml:"hpScale"`
	DamageScale float64        `yaml:"damageScale"`
	SpeedScale  float64        `yaml:"speedScale"`
	ChunkLoot   string         `yaml:"chunkLoot"`
	Local       []string       `yaml:"local,flow"`
	Spawn       spawn.Document `yaml:"spawn"`
}

// BotData tunes how bots are kept around the human, how they are generated and how they perceive the world.
type BotData struct {
	Target          int     `yaml:"target"`
	KeepRadius      float64 `yaml:"keepRadius"`
	SpawnMin        float64 `yaml:"spawnMin"`
	SpawnMax        float64 `yaml:"spawnMax"`
	ReplaceSeconds  float64 `yaml:"replaceSeconds"`
	InitialSeconds  float64 `yaml:"initialSeconds"`
	StaggerSeconds  float64 `yaml:"staggerSeconds"`
	PowerJitter     float64 `yaml:"powerJitter"`
	TierPower       int     `yaml:"tierPower"`
	PowerPerWeapon  int     `yaml:"powerPerWeapon"`
	VisionRadius    float64 `yaml:"visionRadius"`
	ReactionSeconds float64 `yaml:"reactionSeconds"`
	Noise           float64 `yaml:"noise"`
	// CommitSeconds is how long a bot sticks with a chosen target unless a much better one appears.
	CommitSeconds float64 `yaml:"commitSeconds"`
	// Smoothing is the per-tick blend from a bot's current steering towards its wanted direction, in (0, 1].
	Smoothing float64 `yaml:"smoothing"`
	// LowHP is the HP fraction below which a bot stops hunting and flees threats and crowds.
	LowHP float64 `yaml:"lowHP"`
	// HuntRatio is how much stronger than a player a bot must be to hunt it; FleeRatio is how much stronger a player must be for a bot to keep away from it.
	HuntRatio float64 `yaml:"huntRatio"`
	FleeRatio float64 `yaml:"fleeRatio"`
	// HuntStartSeconds and HuntFullSeconds ramp the hunter drive from zero to full over match time, so bots are beatable early.
	HuntStartSeconds float64 `yaml:"huntStartSeconds"`
	HuntFullSeconds  float64 `yaml:"huntFullSeconds"`
	// Names are the IDs of the bots' names, and Syllables the IDs of syllables whose doubles are names too ("lu" gives "lulu"): a bot carries the ID as its name, which the view says in the player's language.
	Names         []string      `yaml:"names,flow"`
	Syllables     []string      `yaml:"syllables,flow"`
	Skins         []string      `yaml:"skins,flow"`
	Tints         int           `yaml:"tints"`
	Personalities []Personality `yaml:"personalities"`
}

// Personality mixes the three bot drives.
type Personality struct {
	ID     string  `yaml:"id"`
	Farmer float64 `yaml:"farmer"`
	Hunter float64 `yaml:"hunter"`
	Coward float64 `yaml:"coward"`
	// Picks is how much the bot likes each kind of card when it chooses from an offer.
	Picks OfferWeights `yaml:"picks"`
}

// compiled holds lookups derived from Data once it validates.
type compiled struct {
	monsterIndex map[string]MonsterKind
	behaviors    []behavior
	pickupItems  map[string]pickupItem
	names        []string
	// final marks the monster kinds that are some chapter's final boss; chapters are the chapters' lookups, in the order of Data.Chapters.
	final    []bool
	chapters []chapterCompiled
	// vaultGuard is the kind of the sealed vaults' guards.
	vaultGuard MonsterKind
	// hunterKind is the kind of the linger's hunters.
	hunterKind MonsterKind
	// hazardCap is how many sigils the world stores, sized from the curve (compileHazards).
	hazardCap  int
	splitKinds []int
	// summonKinds is the kind each monster summons, -1 for none.
	summonKinds []int
	maxMonsterR float64
	// maxRingMargin is the widest margin any spawn ring adds beyond the camera.
	maxRingMargin float64
	// evolutions is each weapon kind's evolution, in ticks where Data has seconds.
	evolutions [NumWeaponKinds]evolution
	// dashSpeeds is the dash's speed on each of its steps, easing out from its fastest to the walking speed; dashCooldown is the steps after it before the next.
	dashSpeeds   []float64
	dashCooldown int
	dashBreak    int
	// characters indexes Data.Characters by skin.
	characters map[string]int
}

// timedEvent is a timeline entry with its monster looked up.
type timedEvent struct {
	kind    string
	monster MonsterKind
	count   int
	// hpScale and massScale are the entry's HPScale and MassScale, 1 when unset.
	hpScale, massScale float64
	// fire is when the entry fires, in seconds: a boss's warning comes WarnSeconds before it.
	fire float64
}

type behavior uint8

const (
	behaviorChase behavior = iota
	behaviorHop
	behaviorCharge
	behaviorDrift
)

// pickupItem is what a loot item name means.
type pickupItem struct {
	kind   PickupKind
	weapon WeaponKind
	drop   bool
}

// Encode validates d and writes its sim/data.yaml as canonical YAML, without the chapters (EncodeChapter): parsing the output and encoding again gives the same bytes.
func (d *Data) Encode() ([]byte, error) {
	if err := d.Validate(); err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(d); err != nil {
		return nil, fmt.Errorf("sim: data: encode: %w", err)
	}
	if err := enc.Close(); err != nil {
		return nil, fmt.Errorf("sim: data: encode: %w", err)
	}
	return buf.Bytes(), nil
}

// Validate checks every value and rebuilds the derived lookups. Call it again after changing a parsed Data.
func (d *Data) Validate() error {
	c, err := d.compile()
	if err != nil {
		return fmt.Errorf("sim: data: %w", err)
	}
	d.c = c
	return nil
}

func positive(vals ...float64) bool {
	for _, v := range vals {
		if !(v > 0) || math.IsInf(v, 0) {
			return false
		}
	}
	return true
}

func nonNegative(vals ...float64) bool {
	for _, v := range vals {
		if !(v >= 0) || math.IsInf(v, 0) {
			return false
		}
	}
	return true
}

func (d *Data) compile() (*compiled, error) {
	if d.Version != DataVersion {
		return nil, fmt.Errorf("version must be %d, got %d", DataVersion, d.Version)
	}
	w := d.World
	if w.TickRate < 10 || w.TickRate > 240 {
		return nil, errors.New("world.tickRate must be in [10, 240]")
	}
	if !positive(w.ChunkSize, w.TierDistance, w.CameraWidth, w.CameraHeight) {
		return nil, errors.New("world sizes must be positive")
	}
	if w.LoadRadius < 0 || w.KeepRadius < w.LoadRadius {
		return nil, errors.New("world.keepRadius must be >= loadRadius >= 0")
	}
	if w.MaxPlayers < 1 || w.MaxMonsters < 1 || w.MaxPickups < 1 {
		return nil, errors.New("world capacities must be positive")
	}
	p := d.Player
	if !positive(p.Radius, p.MaxHP, p.Speed, p.Accel, p.Friction, p.PickupRadius, p.MagnetRadius, p.MagnetSeconds) || !nonNegative(p.InvulnSeconds, p.HitFlashSeconds, p.BodyPush) {
		return nil, errors.New("player values must be positive")
	}
	if p.MaxWeapons < 1 || p.MaxWeapons > MaxWeapons {
		return nil, fmt.Errorf("player.maxWeapons must be in [1, %d]", MaxWeapons)
	}
	if p.StartLevel < 1 || p.StartLevel > MaxLevel {
		return nil, fmt.Errorf("player.startLevel must be in [1, %d]", MaxLevel)
	}
	if _, ok := WeaponKindByID(p.StartWeapon); !ok {
		return nil, fmt.Errorf("player.startWeapon %q is not a weapon", p.StartWeapon)
	}
	cb := d.Combat
	if !positive(cb.HitCooldown, cb.ClashReverseSeconds, cb.ShatterRegrowSeconds, cb.ContactCooldown, cb.MonsterAccel, cb.MonsterFriction, cb.ChaseRadius, cb.DespawnDistance) || !nonNegative(cb.PvPDamageScale, cb.PvPKnockbackScale, cb.ClashKnockback, cb.ContactKnockback, cb.WanderSpeed, cb.Separation) {
		return nil, errors.New("combat values must be positive")
	}
	if cb.MaxNeighbours < 1 {
		return nil, errors.New("combat.maxNeighbours must be positive")
	}
	if ec := cb.EarlyContact; ec.Scale < 0 || ec.Scale > 1 || !nonNegative(ec.HoldSeconds, ec.RampSeconds) {
		return nil, errors.New("combat.earlyContact.scale must be in [0, 1] and its seconds not negative")
	}
	if len(d.Weapons) != int(NumWeaponKinds) {
		return nil, fmt.Errorf("weapons must list exactly %d kinds", NumWeaponKinds)
	}
	for i, wd := range d.Weapons {
		if wd.ID != weaponIDs[i] {
			return nil, fmt.Errorf("weapons[%d] must be %q, got %q", i, weaponIDs[i], wd.ID)
		}
		if len(wd.Levels) != MaxLevel {
			return nil, fmt.Errorf("weapon %s must have %d levels", wd.ID, MaxLevel)
		}
		for li, l := range wd.Levels {
			if l.Count < 1 || l.Count > MaxItems {
				return nil, fmt.Errorf("weapon %s level %d: count must be in [1, %d]", wd.ID, li+1, MaxItems)
			}
			if !positive(l.Damage, l.Radius, l.Speed, l.Size) || !nonNegative(l.Knockback, l.Pulse, l.PulseSpeed, l.ZapInterval, l.ZapRange, l.ZapDamage, l.ChainRange) {
				return nil, fmt.Errorf("weapon %s level %d: values must be positive", wd.ID, li+1)
			}
			if l.ZapChain < 0 || l.ZapChain >= MaxZapTargets {
				return nil, fmt.Errorf("weapon %s level %d: zapChain must be in [0, %d]", wd.ID, li+1, MaxZapTargets-1)
			}
			if l.ZapInterval > 0 && !positive(l.ZapRange, l.ZapDamage) {
				return nil, fmt.Errorf("weapon %s level %d: a zapping weapon needs zapRange and zapDamage", wd.ID, li+1)
			}
		}
	}
	lib, err := loot.New(&d.Loot)
	if err != nil {
		return nil, err
	}
	c := &compiled{monsterIndex: map[string]MonsterKind{}, pickupItems: map[string]pickupItem{}, final: make([]bool, len(d.Monsters))}
	if err := c.compileEvolutions(d, float64(w.TickRate)); err != nil {
		return nil, err
	}
	if err := c.compileDash(p, float64(w.TickRate)); err != nil {
		return nil, err
	}
	if len(d.Monsters) == 0 || len(d.Monsters) > 255 {
		return nil, errors.New("monsters must list 1 to 255 kinds")
	}
	for i, m := range d.Monsters {
		if m.ID == "" {
			return nil, fmt.Errorf("monsters[%d] needs an id", i)
		}
		if _, dup := c.monsterIndex[m.ID]; dup {
			return nil, fmt.Errorf("monster %s is listed twice", m.ID)
		}
		c.monsterIndex[m.ID] = MonsterKind(i)
		if !positive(m.Radius, m.HP, m.Speed, m.Mass) || !nonNegative(m.Damage) {
			return nil, fmt.Errorf("monster %s: values must be positive", m.ID)
		}
		if !lib.Has(m.Loot) {
			return nil, fmt.Errorf("monster %s: loot table %q does not exist", m.ID, m.Loot)
		}
		var b behavior
		switch m.Behavior {
		case BehaviorChase:
			b = behaviorChase
		case BehaviorHop:
			b = behaviorHop
			if !positive(m.HopInterval, m.HopSpeed) {
				return nil, fmt.Errorf("monster %s: hop needs hopInterval and hopSpeed", m.ID)
			}
		case BehaviorCharge:
			b = behaviorCharge
			if !positive(m.ChargeRange, m.Windup, m.ChargeSpeed, m.ChargeSeconds, m.ChargeCooldown) {
				return nil, fmt.Errorf("monster %s: charge needs chargeRange, windup, chargeSpeed, chargeSeconds and chargeCooldown", m.ID)
			}
		case BehaviorDrift:
			b = behaviorDrift
		default:
			return nil, fmt.Errorf("monster %s: unknown behavior %q", m.ID, m.Behavior)
		}
		c.behaviors = append(c.behaviors, b)
		if m.Radius > c.maxMonsterR {
			c.maxMonsterR = m.Radius
		}
	}
	if err := c.compileSplits(d); err != nil {
		return nil, err
	}
	if len(d.ChapterIDs) == 0 || len(d.Chapters) != len(d.ChapterIDs) {
		return nil, errors.New("chapters must name at least one chapter, each read into Data.Chapters")
	}
	for i, id := range d.ChapterIDs {
		if d.Chapters[i].ID != id || slices.Index(d.ChapterIDs, id) != i {
			return nil, fmt.Errorf("chapters[%d]: chapter %q is listed twice or not read from its file (got %q)", i, id, d.Chapters[i].ID)
		}
		k, ok := c.monsterIndex[d.Chapters[i].FinalBoss]
		if !ok {
			return nil, fmt.Errorf("chapter %s: finalBoss %q is not a monster", id, d.Chapters[i].FinalBoss)
		}
		c.final[k] = true
	}
	for k, m := range d.Monsters {
		if c.final[k] && m.SplitInto != "" && len(m.SplitAt) == 0 {
			return nil, fmt.Errorf("monster %s is a final boss and must not split as it falls (use splitAt)", m.ID)
		}
		if sk := c.summonKinds[k]; sk >= 0 && c.final[sk] || c.splitKinds[k] >= 0 && c.final[c.splitKinds[k]] {
			return nil, fmt.Errorf("monster %s: a final boss is never summoned or split into", m.ID)
		}
	}
	if !positive(d.Run.LengthSeconds) {
		return nil, errors.New("run needs a positive lengthSeconds")
	}
	if d.Run.RecommendedPower < 1 || d.Run.RecommendedPower > d.maxPower() || d.Run.RecommendedStarlight < 0 || !nonNegative(d.Run.CountdownSeconds) {
		return nil, fmt.Errorf("run: recommendedPower must be in [1, %d], recommendedStarlight and countdownSeconds not negative", d.maxPower())
	}
	if err := c.compileEvents(d, lib); err != nil {
		return nil, err
	}
	if err := c.compileLandmarks(d, lib); err != nil {
		return nil, err
	}
	s := d.Spawning
	if s.CapStart < 0 || s.CapMax < s.CapStart || s.CapMax > w.MaxMonsters || !nonNegative(s.CapPerMinute, s.HPPerMinute, s.DamagePerMinute, s.SplitScatter) {
		return nil, errors.New("spawning: need 0 <= capStart <= capMax <= world.maxMonsters and non-negative growth")
	}
	if s.MaxPerTick < 1 {
		return nil, errors.New("spawning.maxPerTick must be positive")
	}
	if !nonNegative(s.PaceAfterSeconds) || !positive(s.Pace) {
		return nil, errors.New("spawning: paceAfterSeconds must not be negative and pace must be positive")
	}
	if cl := s.Climax; cl.CapMax < s.CapMax || cl.CapMax > w.MaxMonsters || !positive(cl.HPScale, cl.DamageScale) || !nonNegative(cl.EvolvedHPScale, cl.EvolvedDamageScale) || cl.MinTier < 0 || cl.EliteMinTier < 0 {
		return nil, errors.New("spawning.climax: need capMax <= climax.capMax <= world.maxMonsters, positive scales, and minTier and eliteMinTier not negative")
	}
	if err := c.compileHazards(d); err != nil {
		return nil, err
	}
	c.maxRingMargin = max(d.Events.RingMargin, s.Local.RingMargin)
	if s.DespawnCheckTicks < 1 {
		return nil, errors.New("spawning.despawnCheckTicks must be positive")
	}
	if !positive(s.Local.Distance, s.Local.IntervalSeconds, s.Local.Radius) || s.Local.Cap < 0 || !nonNegative(s.Local.RingMargin) {
		return nil, errors.New("spawning.local values must be positive")
	}
	pk := d.Pickups
	if !positive(pk.Radius, pk.DropLifetime, pk.MagnetSpeed, pk.DropFriction) || !nonNegative(pk.ReadySeconds, pk.DropScatter, pk.DropPopSpeed, pk.CandyHeal, pk.HeartHeal) || pk.WeaponDropDown < 0 {
		return nil, errors.New("pickups values must be positive")
	}
	for k := BoostKind(0); k < NumBoostKinds; k++ {
		if b := pk.Boosts.Boost(k); b.Step <= 0 || b.Max < 1 || k == BoostCount && b.Step != math.Trunc(b.Step) {
			return nil, fmt.Errorf("pickups.boosts: every boost needs a positive step and max, and count a whole step")
		}
	}
	for k := PassiveKind(0); k < NumPassiveKinds; k++ {
		if b := pk.Passives.Passive(k); !positive(b.Step) || b.Max < 1 || k == PassiveGuard && b.Step*float64(b.Max) >= 1 {
			return nil, fmt.Errorf("pickups.passives: every passive needs a positive step and max, and guard must take away less than all damage")
		}
	}
	if pk.ShardStart < 0 || pk.ShardStep < 1 {
		return nil, errors.New("pickups.shardStart must not be negative, and pickups.shardStep positive")
	}
	if !pk.Offers.Weights.valid() || !positive(pk.Offers.Heal) {
		return nil, errors.New("pickups.offers: the weights must not be negative and one must be positive, and heal must be positive")
	}
	if !nonNegative(pk.Offers.Catalyst, pk.Offers.EvolveSeconds) || pk.Offers.CatalystLevel < 1 || pk.Offers.CatalystLevel > MaxLevel {
		return nil, fmt.Errorf("pickups.offers: catalyst and evolveSeconds must not be negative, and catalystLevel must be 1 to %d", MaxLevel)
	}
	if !lib.Has(pk.PlayerWeapon) || !lib.Has(pk.PlayerCandy) {
		return nil, errors.New("pickups.playerWeapon and pickups.playerCandy must name loot tables")
	}
	for _, name := range []string{"candy", "box", "heart", "magnet", "might", "haste", "reach", "multi", "vigor", "swift", "guard", "regen"} {
		k, _ := PickupKindByID(name)
		c.pickupItems[name] = pickupItem{kind: k}
	}
	c.pickupItems["drop"] = pickupItem{kind: PickupWeapon, drop: true}
	for k := WeaponKind(0); k < NumWeaponKinds; k++ {
		c.pickupItems["weapon:"+k.String()] = pickupItem{kind: PickupWeapon, weapon: k}
	}
	for _, t := range d.Loot.Tables {
		for _, e := range append(append([]loot.Entry(nil), t.Guaranteed...), t.Entries...) {
			if e.Item == "" {
				continue
			}
			it, ok := c.pickupItems[e.Item]
			if !ok {
				return nil, fmt.Errorf("loot table %s: unknown item %q (use candy, box, heart, magnet, a boost, a passive, drop or weapon:<id>)", t.Name, e.Item)
			}
			if it.drop && t.Name != pk.PlayerWeapon {
				return nil, fmt.Errorf("loot table %s: item drop only belongs in %s", t.Name, pk.PlayerWeapon)
			}
		}
	}
	ch := d.Chunks
	if ch.Decorations.Min < 0 || ch.Decorations.Max < ch.Decorations.Min || ch.Decorations.Max > MaxDecorations {
		return nil, fmt.Errorf("chunks.decorations must satisfy 0 <= min <= max <= %d", MaxDecorations)
	}
	if len(ch.Kinds) == 0 || !nonNegative(ch.Margin, ch.PickupMargin) || 2*ch.Margin >= w.ChunkSize || 2*ch.PickupMargin >= w.ChunkSize {
		return nil, errors.New("chunks need decoration kinds and margins below half a chunk")
	}
	seenKind := map[string]bool{}
	for _, k := range ch.Kinds {
		if k.ID == "" || seenKind[k.ID] || !positive(k.ScaleMin) || k.ScaleMax < k.ScaleMin {
			return nil, fmt.Errorf("chunks: decoration %q needs a positive scale range and an id of its own", k.ID)
		}
		seenKind[k.ID] = true
	}
	for i := range d.Chapters {
		cc, err := c.compileChapter(d, &d.Chapters[i], lib)
		if err != nil {
			return nil, fmt.Errorf("chapter %s: %w", d.Chapters[i].ID, err)
		}
		c.chapters = append(c.chapters, cc)
	}
	b := d.Bots
	if b.Target < 0 || b.Target >= w.MaxPlayers || !positive(b.KeepRadius, b.SpawnMin, b.VisionRadius) || b.SpawnMax < b.SpawnMin || !nonNegative(b.ReplaceSeconds, b.InitialSeconds, b.StaggerSeconds, b.PowerJitter, b.ReactionSeconds, b.Noise) || b.PowerJitter >= 1 || b.TierPower < 0 || b.PowerPerWeapon < 1 {
		return nil, errors.New("bots values must be positive and target below world.maxPlayers")
	}
	if !positive(b.CommitSeconds, b.Smoothing, b.LowHP, b.HuntRatio, b.FleeRatio) || b.Smoothing > 1 || b.LowHP >= 1 || b.HuntRatio < 1 || b.FleeRatio < 1 || !nonNegative(b.HuntStartSeconds) || b.HuntFullSeconds < b.HuntStartSeconds {
		return nil, errors.New("bots: commitSeconds, smoothing (at most 1), lowHP (below 1), huntRatio and fleeRatio (at least 1) must be positive and huntFullSeconds must not precede huntStartSeconds")
	}
	if len(b.Skins) == 0 || b.Tints < 1 || len(b.Personalities) == 0 {
		return nil, errors.New("bots need skins, tints and personalities")
	}
	for _, pe := range b.Personalities {
		if pe.ID == "" || !nonNegative(pe.Farmer, pe.Hunter, pe.Coward) || pe.Farmer+pe.Hunter+pe.Coward <= 0 {
			return nil, fmt.Errorf("bots: personality %q needs non-negative drives with a positive sum", pe.ID)
		}
		if !pe.Picks.valid() {
			return nil, fmt.Errorf("bots: personality %q needs non-negative picks with a positive sum", pe.ID)
		}
	}
	seen := map[string]bool{}
	for _, n := range b.Names {
		if n = strings.TrimSpace(n); n != "" && !seen[n] {
			seen[n] = true
			c.names = append(c.names, n)
		}
	}
	for _, sy := range b.Syllables {
		if n := strings.TrimSpace(sy) + strings.TrimSpace(sy); sy != "" && !seen[n] {
			seen[n] = true
			c.names = append(c.names, n)
		}
	}
	if len(c.names) < w.MaxPlayers {
		return nil, fmt.Errorf("bots: names and syllables must give at least %d distinct names", w.MaxPlayers)
	}
	if d.Score.PointsPerSecond < 1 {
		return nil, errors.New("score: need a positive pointsPerSecond")
	}
	if err := c.compileMeta(d); err != nil {
		return nil, err
	}
	return c, nil
}

// RunScore returns the score of a run in chapter ch: the whole seconds survived, at most the run's length (Run.LengthSeconds), times Score.PointsPerSecond, times the chapter's multiplier for the furthest danger tier reached (ChapterData.ScoreMultipliers, clamped to the tiers there are, and ch to the chapters there are). A clear's time past the run's length, spent on the final boss, adds nothing, so clears differ by the tier they reached.
func (d *Data) RunScore(ch int, survivalTicks int64, furthestTier int) int {
	mul := d.Chapters[min(max(ch, 0), len(d.Chapters)-1)].ScoreMultipliers
	secs := min(max(survivalTicks, 0)/int64(d.World.TickRate), int64(d.Run.LengthSeconds))
	m := mul[min(max(furthestTier, 0), len(mul)-1)]
	return int(math.Round(float64(float64(secs*int64(d.Score.PointsPerSecond)) * m)))
}

// MaxRunScore returns the highest score a run can make in any chapter: the whole run survived in the furthest tier of the chapter that pays the most.
func (d *Data) MaxRunScore() int {
	best := 0
	for ch := range d.Chapters {
		best = max(best, d.RunScore(ch, int64(d.Run.LengthSeconds)*int64(d.World.TickRate), MaxTiers))
	}
	return best
}

// compileEvents checks the events' shared tuning; each chapter's timeline is compileTimeline's.
func (c *compiled) compileEvents(d *Data, lib *loot.Library) error {
	ev := &d.Events
	el := &ev.Elite
	if !positive(ev.WarnSeconds, el.HPScale, el.SizeScale, el.DamageScale) || !nonNegative(ev.RingMargin) {
		return errors.New("events: warnSeconds and the elite scales must be positive, ringMargin not negative")
	}
	if !lib.Has(el.Loot) {
		return fmt.Errorf("events.elite: loot table %q does not exist", el.Loot)
	}
	return nil
}

// compileTimeline checks a chapter's timeline and looks up its monsters into cc.
func (c *compiled) compileTimeline(d *Data, ch *ChapterData, cc *chapterCompiled) error {
	ev := &d.Events
	el := &ev.Elite
	last := 0.0
	for i, e := range ch.Timeline {
		if !nonNegative(e.At) || e.At < last {
			return fmt.Errorf("timeline[%d]: at must not be negative and the timeline must be in order", i)
		}
		last = e.At
		if !nonNegative(e.HPScale, e.MassScale) || e.HPScale != 0 && e.Kind != EventBoss || e.MassScale != 0 && e.Kind != EventElite {
			return fmt.Errorf("timeline[%d]: hpScale belongs to a boss and massScale to an elite, neither negative", i)
		}
		te := timedEvent{kind: e.Kind, count: e.Count, fire: e.At, hpScale: 1, massScale: 1}
		if e.HPScale > 0 {
			te.hpScale = e.HPScale
		}
		if e.MassScale > 0 {
			te.massScale = e.MassScale
		}
		if e.Kind == EventClimax {
			if e.Monster != "" || e.Count != 0 {
				return fmt.Errorf("timeline[%d]: a climax names no monster and takes no count", i)
			}
			cc.timeline = append(cc.timeline, te)
			cc.schedule = append(cc.schedule, i)
			continue
		}
		if e.Kind == EventArmory {
			if e.Monster != "" || e.Count < 2 || e.Count > d.Player.MaxWeapons {
				return fmt.Errorf("timeline[%d]: an armory names no monster and takes a count from 2 to player.maxWeapons", i)
			}
			cc.timeline = append(cc.timeline, te)
			cc.schedule = append(cc.schedule, i)
			continue
		}
		k, ok := c.monsterIndex[e.Monster]
		if !ok || c.final[k] {
			return fmt.Errorf("timeline[%d]: monster %q does not exist or is a final boss", i, e.Monster)
		}
		te.monster = k
		switch e.Kind {
		case EventHorde, EventElite:
			if e.Count < 1 {
				return fmt.Errorf("timeline[%d]: a %s needs a positive count", i, e.Kind)
			}
		case EventBoss:
			if e.Count != 0 || e.At < ev.WarnSeconds {
				return fmt.Errorf("timeline[%d]: a boss takes no count and comes no sooner than events.warnSeconds", i)
			}
			te.fire = e.At - ev.WarnSeconds
		default:
			return fmt.Errorf("timeline[%d]: unknown kind %q (use horde, elite, boss, climax or armory)", i, e.Kind)
		}
		if e.Kind == EventElite {
			c.maxMonsterR = max(c.maxMonsterR, d.Monsters[k].Radius*el.SizeScale)
		}
		cc.timeline = append(cc.timeline, te)
		cc.schedule = append(cc.schedule, i)
	}
	// A boss fires at its warning, so the order of firing can differ from the timeline's; keep the timeline's among ties.
	slices.SortStableFunc(cc.schedule, func(a, b int) int { return cmp.Compare(cc.timeline[a].fire, cc.timeline[b].fire) })
	return nil
}

// compileHazards checks the sigils and the linger pressure.
func (c *compiled) compileHazards(d *Data) error {
	sg := &d.Hazards.Sigils
	if !positive(sg.Radius, sg.WarnSeconds) || !nonNegative(sg.StartSeconds, sg.LeadSeconds, sg.Scatter, sg.Damage, sg.DamagePerMinute, sg.Knockback) {
		return errors.New("hazards.sigils: radius and warnSeconds must be positive, the rest not negative")
	}
	last := sg.StartSeconds
	rate := float64(d.World.TickRate)
	warn := max(1, int(math.Round(sg.WarnSeconds*rate)))
	volleys := 0
	for i, st := range sg.Curve {
		if st.At < last || !positive(st.Interval) || st.Count < 1 || st.Count > MaxVolley {
			return fmt.Errorf("hazards.sigils.curve[%d]: steps must be in order from startSeconds, with a positive interval and a count in [1, %d]", i, MaxVolley)
		}
		last = st.At
		// A volley's sigils lie on the ground for warnSeconds, so a player has at most this many volleys of the step down at once.
		every := max(1, int(math.Round(st.Interval*rate)))
		volleys = max(volleys, st.Count*((warn+every-1)/every))
	}
	// The storage holds every player's volleys at once, and as many again for those of players who fell or left while theirs still lay, so no sigil is ever turned away.
	c.hazardCap = 2 * d.World.MaxPlayers * volleys
	l := &d.Hazards.Linger
	if !positive(l.Radius, l.AnchorSeconds, l.HunterEvery, l.HunterMassScale) || !nonNegative(l.StartSeconds, l.GraceSeconds, l.Decay, l.HPScale, l.DamageScale, l.SigilDamageScale, l.HunterStartSeconds, l.HunterAfter, l.EvolvedHPScale, l.EvolvedDamageScale, l.EvolvedSigilDamageScale, l.EvolvedHunterRate) || l.FullSeconds <= l.GraceSeconds || l.RingPull < 0 || l.RingPull >= 1 {
		return errors.New("hazards.linger: radius, anchorSeconds, hunterEvery and hunterMassScale must be positive, fullSeconds past graceSeconds, ringPull in [0, 1) and the rest not negative")
	}
	if l.ReturnSeconds < 1 || l.TrailSeconds <= l.ReturnSeconds || l.TrailSeconds > MaxTrail || l.ReturnSeconds != math.Round(l.ReturnSeconds) || l.TrailSeconds != math.Round(l.TrailSeconds) {
		return fmt.Errorf("hazards.linger: returnSeconds and trailSeconds must be whole seconds, returnSeconds at least 1 and trailSeconds past it and at most %d", MaxTrail)
	}
	hk, ok := c.monsterIndex[l.HunterKind]
	if !ok || c.final[hk] {
		return fmt.Errorf("hazards.linger: hunterKind %q does not exist or is a final boss", l.HunterKind)
	}
	c.hunterKind = hk
	c.maxMonsterR = max(c.maxMonsterR, d.Monsters[hk].Radius*d.Events.Elite.SizeScale)
	return nil
}

// compileLandmarks checks the landmarks; each chapter's objectives are compileObjectives'.
func (c *compiled) compileLandmarks(d *Data, lib *loot.Library) error {
	l := &d.Landmarks
	if l.CellChunks < 1 || !nonNegative(l.ClearRadius, l.Margin) || 2*l.Margin >= d.World.ChunkSize {
		return errors.New("landmarks: cellChunks must be positive, clearRadius and margin not negative and margin below half a chunk")
	}
	a := &l.Altar
	if !nonNegative(a.Weight) || !positive(a.Radius, a.HoldSeconds, a.WaveSeconds, a.WaveRadius) || !nonNegative(a.GraceSeconds) || a.WaveCount < 0 {
		return errors.New("landmarks.altar: radius, holdSeconds, waveSeconds and waveRadius must be positive, weight, graceSeconds and waveCount not negative")
	}
	if !positive(a.Starlight.Step) || a.Starlight.Max < 0 {
		return errors.New("landmarks.altar.starlight: step must be positive and max not negative")
	}
	v := &l.Vault
	if !nonNegative(v.Weight) || a.Weight+v.Weight <= 0 || !positive(v.WakeRadius, v.HPScale) {
		return errors.New("landmarks.vault: wakeRadius and hpScale must be positive, and the altar's and vault's weights not negative with a positive sum")
	}
	gk, ok := c.monsterIndex[v.Guard]
	if !ok || c.final[gk] {
		return fmt.Errorf("landmarks.vault: guard %q does not exist or is a final boss", v.Guard)
	}
	c.vaultGuard = gk
	c.maxMonsterR = max(c.maxMonsterR, d.Monsters[gk].Radius*d.Events.Elite.SizeScale)
	if !lib.Has(v.Loot) {
		return fmt.Errorf("landmarks.vault: loot table %q does not exist", v.Loot)
	}
	return nil
}

// compileObjectives checks a chapter's objectives: in order, each of a known kind, aiming at one of the chapter's tiers, with a reward that exists.
func compileObjectives(ch *ChapterData, lib *loot.Library) error {
	last, maxTier := 0.0, ch.MaxTier()
	for i, o := range ch.Objectives {
		if !nonNegative(o.At) || o.At < last {
			return fmt.Errorf("objectives[%d]: at must not be negative and the objectives must be in order", i)
		}
		last = o.At
		switch o.Kind {
		case ObjectiveReach:
			if o.Tier < 1 || o.Tier > maxTier {
				return fmt.Errorf("objectives[%d]: reach needs a tier in [1, %d]", i, maxTier)
			}
		case ObjectiveAltar, ObjectiveVault, ObjectiveElite:
			if o.Tier < 0 || o.Tier > maxTier {
				return fmt.Errorf("objectives[%d]: tier must be in [0, %d]", i, maxTier)
			}
		default:
			return fmt.Errorf("objectives[%d]: unknown kind %q (use reach, altar, vault or elite)", i, o.Kind)
		}
		if !lib.Has(o.Reward) {
			return fmt.Errorf("objectives[%d]: reward loot table %q does not exist", i, o.Reward)
		}
	}
	return nil
}

// compileDash checks player.dash and works out the dash's speed on each step: falling in a straight line from its fastest to the walking speed, so the dash starts as a burst, hands over to walking without a slide, and its steps add up to its distance.
func (c *compiled) compileDash(p PlayerData, rate float64) error {
	ds := p.Dash
	if !positive(ds.Distance, ds.Seconds) || !nonNegative(ds.Cooldown, ds.GuardBreak) {
		return errors.New("player.dash: distance and seconds must be positive, cooldown and guardBreak not negative")
	}
	n := int(math.Round(float64(ds.Seconds * rate)))
	if n < 1 {
		return errors.New("player.dash.seconds must last at least one step")
	}
	// The mean speed over the dash's steps; the first step runs at about twice it less the walking speed, the last at about the walking speed.
	mean := ds.Distance / (float64(n) / rate)
	if mean <= p.Speed {
		return fmt.Errorf("player.dash must be faster than walking: %.0f units in %.2f s is %.0f units a second, player.speed is %.0f", ds.Distance, ds.Seconds, mean, p.Speed)
	}
	first := float64(2*mean) - p.Speed
	c.dashSpeeds = make([]float64, n)
	for i := range n {
		k := (float64(i) + 0.5) / float64(n)
		c.dashSpeeds[i] = first + float64((p.Speed-first)*k)
	}
	c.dashCooldown = int(math.Round(float64(ds.Cooldown * rate)))
	c.dashBreak = int(math.Round(float64(ds.GuardBreak * rate)))
	if c.dashBreak > n+c.dashCooldown {
		return errors.New("player.dash.guardBreak must end before the next dash can start")
	}
	return nil
}

// DashTicks returns how many steps a dash lasts and how many steps after it ends before the player can dash again.
func (d *Data) DashTicks() (dash, cooldown int) { return len(d.c.dashSpeeds), d.c.dashCooldown }

// BreaksGuard reports whether p's weapons cut through other players' weapons now: for Player.Dash.GuardBreak seconds from the start of its last dash.
func (d *Data) BreaksGuard(p *PlayerState) bool {
	return p.DashCooldown > 0 && len(d.c.dashSpeeds)+d.DashCooldown(p.Skin)-p.DashCooldown < d.c.dashBreak
}

// MonsterKindByID returns the monster kind with the given id.
func (d *Data) MonsterKindByID(id string) (MonsterKind, bool) {
	k, ok := d.c.monsterIndex[id]
	return k, ok
}

// StarlightScale returns what the damage a player holding n starlight (PlayerState.Starlight) deals to the final boss is multiplied by.
func (d *Data) StarlightScale(n int) float64 {
	sl := d.Landmarks.Altar.Starlight
	return 1 + sl.Step*float64(min(max(n, 0), sl.Max))
}

// Monster returns the data of a monster kind.
func (d *Data) Monster(k MonsterKind) *MonsterData { return &d.Monsters[k] }

// Weapon returns the data of a weapon kind.
func (d *Data) Weapon(k WeaponKind) *WeaponData { return &d.Weapons[k] }

// Level returns the level row of a weapon kind at level (1-based, clamped to [1, MaxLevel]).
func (d *Data) Level(k WeaponKind, level int) *WeaponLevel {
	if level < 1 {
		level = 1
	}
	if level > MaxLevel {
		level = MaxLevel
	}
	return &d.Weapons[k].Levels[level-1]
}

// Stats returns what weapon ws does for a player holding boosts b: its level's stats, or its evolution's base once evolved, with damage (orbit and zap), spin speed, orbit radius (with the yoyo's pulse and the zap's range) and item count raised by the stacks.
func (d *Data) Stats(ws WeaponState, b Boosts) WeaponLevel {
	lv := *d.Level(ws.Kind, ws.Level)
	if e, ok := d.Evolution(ws.Kind); ok && ws.Evolved {
		lv = e.Base
	}
	t := &d.Pickups.Boosts
	scale := func(k BoostKind) float64 { return 1 + t.Boost(k).Step*float64(min(b[k], t.Boost(k).Max)) }
	dmg, spd, reach := scale(BoostDamage), scale(BoostSpeed), scale(BoostReach)
	lv.Damage *= dmg
	lv.ZapDamage *= dmg
	lv.Speed *= spd
	lv.PulseSpeed *= spd
	lv.Radius *= reach
	lv.Pulse *= reach
	lv.ZapRange *= reach
	lv.ChainRange *= reach
	lv.Count = min(lv.Count+int(t.Count.Step)*min(b[BoostCount], t.Count.Max), MaxItems)
	return lv
}
