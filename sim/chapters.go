package sim

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"slices"

	"github.com/nsgo-dev/nsgo-game/pkg/loot"
	"github.com/nsgo-dev/nsgo-game/pkg/spawn"
	"go.yaml.in/yaml/v3"
)

// ChapterData is one chapter, read from sim/chapters/<id>.yaml: a map of its own (its ground, its decorations and, through the chapter's index, its own layout of chunks and landmarks), its danger tiers with the monsters they spawn, its timeline, its objectives and the final boss that ends its runs. A run plays one chapter (Config.Chapter); the chapters unlock in the order Data.ChapterIDs lists them (DESIGN.md, Chapters).
type ChapterData struct {
	Version int `yaml:"version"`
	// ID names the chapter in files and strings: area.<id> is its name.
	ID string `yaml:"id"`
	// Ground is the chapter's ground texture, under resources/, and Decor the suffix of its decorations' art, resources/sprites/decor/<kind>_<decor>.png.
	Ground string `yaml:"ground"`
	Decor  string `yaml:"decor"`
	// Decorations weigh how often each of Data.Chunks.Kinds comes in the chapter's chunks, by its id; a kind not listed never comes.
	Decorations map[string]float64 `yaml:"decorations,flow"`
	// FinalBoss is the monster that ends the chapter's runs. It is not meant for the spawn waves: its data is its strength wherever and whenever it comes, it always chases the human and never despawns.
	FinalBoss string `yaml:"finalBoss"`
	// ScoreMultipliers has one factor per danger tier, none below the one before (Data.RunScore).
	ScoreMultipliers []float64 `yaml:"scoreMultipliers,flow"`
	// ClearStarlight is the starlight beating the chapter's final boss earns (Data.Starlight).
	ClearStarlight int `yaml:"clearStarlight"`
	// Climax scales the chapter's climax on top of spawning.climax.
	Climax ChapterClimax `yaml:"climax"`
	// Timeline lists the chapter's events in order of their time.
	Timeline []TimedEvent `yaml:"timeline"`
	// Objectives are the run's path outward, in order.
	Objectives []ObjectiveData `yaml:"objectives"`
	// Tiers are the chapter's danger tiers, from the origin out, each TierDistance wide but the last, which reaches out for ever.
	Tiers []TierData `yaml:"tiers"`
}

// ChapterClimax scales the monsters a chapter's climax brings, the swarm and the elites, by HPScale and DamageScale on top of spawning.climax's scales: the climax lifts them to a floor of the chapter's own tiers (spawning.climax.minTier and eliteMinTier), and these keep its last minutes the run's hardest in a chapter whose tiers are gentle.
type ChapterClimax struct {
	HPScale     float64 `yaml:"hpScale"`
	DamageScale float64 `yaml:"damageScale"`
}

type chapterClimaxYAML ChapterClimax

// MarshalYAML writes a chapter's climax on one line.
func (c ChapterClimax) MarshalYAML() (any, error) {
	var n yaml.Node
	if err := n.Encode(chapterClimaxYAML(c)); err != nil {
		return nil, err
	}
	n.Style = yaml.FlowStyle
	return &n, nil
}

// MaxTier returns the chapter's last danger tier.
func (ch *ChapterData) MaxTier() int { return len(ch.Tiers) - 1 }

// chapterCompiled holds the lookups derived from one chapter once the data validates.
type chapterCompiled struct {
	finalKind MonsterKind
	// timeline is the chapter's timeline as monster kinds, and schedule its entries in the order they fire: a boss's at its warning, WarnSeconds early.
	timeline []timedEvent
	schedule []int
	// tierLocal are each tier's local kinds and decorWeights the weight of each of Data.Chunks.Kinds.
	tierLocal    [MaxTiers][]MonsterKind
	decorWeights []float64
	// kinds are every monster the chapter can bring, in kind order: its swarm, its timeline, its final boss, the hunters, the vaults' guards and what any of them splits into or summons.
	kinds []MonsterKind
	// roster are the kinds of the chapter's swarm, its spawn waves and local spawns, in kind order.
	roster []MonsterKind
}

// ParseData decodes a data document and the chapters it names from the embedded sim/chapters, refusing unknown fields, any version but DataVersion and invalid values.
func ParseData(b []byte) (*Data, error) {
	return ParseDataWith(b, EmbeddedChapter)
}

// ParseDataWith is ParseData reading each chapter the document names from chapter, which returns the bytes of sim/chapters/<id>.yaml.
func ParseDataWith(b []byte, chapter func(id string) ([]byte, error)) (*Data, error) {
	var d Data
	if err := decodeStrict(b, &d); err != nil {
		return nil, fmt.Errorf("sim: data: %w", err)
	}
	for _, id := range d.ChapterIDs {
		cb, err := chapter(id)
		if err != nil {
			return nil, err
		}
		ch, err := decodeChapter(cb)
		if err != nil {
			return nil, fmt.Errorf("sim: chapter %s: %w", id, err)
		}
		d.Chapters = append(d.Chapters, *ch)
	}
	if err := d.Validate(); err != nil {
		return nil, err
	}
	return &d, nil
}

// decodeStrict decodes the single YAML document b into v, refusing unknown fields.
func decodeStrict(b []byte, v any) error {
	dec := yaml.NewDecoder(bytes.NewReader(b))
	dec.KnownFields(true)
	if err := dec.Decode(v); err != nil {
		return err
	}
	var extra any
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		return errors.New("keep one YAML document")
	}
	return nil
}

// decodeChapter decodes a chapter document, refusing unknown fields and any version but DataVersion; Data.Validate checks its values.
func decodeChapter(b []byte) (*ChapterData, error) {
	var ch ChapterData
	if err := decodeStrict(b, &ch); err != nil {
		return nil, err
	}
	if ch.Version != DataVersion {
		return nil, fmt.Errorf("version must be %d, got %d", DataVersion, ch.Version)
	}
	return &ch, nil
}

// EncodeChapter validates d and writes its chapter i as canonical YAML, as sim/chapters/<id>.yaml holds it: parsing the output and encoding again gives the same bytes.
func (d *Data) EncodeChapter(i int) ([]byte, error) {
	if err := d.Validate(); err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(&d.Chapters[i]); err != nil {
		return nil, fmt.Errorf("sim: chapter %s: encode: %w", d.Chapters[i].ID, err)
	}
	if err := enc.Close(); err != nil {
		return nil, fmt.Errorf("sim: chapter %s: encode: %w", d.Chapters[i].ID, err)
	}
	return buf.Bytes(), nil
}

// compileSplits checks the monsters' splits and summons and looks up their kinds.
func (c *compiled) compileSplits(d *Data) error {
	c.splitKinds = make([]int, len(d.Monsters))
	c.summonKinds = make([]int, len(d.Monsters))
	for i, m := range d.Monsters {
		c.splitKinds[i], c.summonKinds[i] = -1, -1
		if m.SplitInto != "" {
			k, ok := c.monsterIndex[m.SplitInto]
			if !ok || m.SplitCount < 1 {
				return fmt.Errorf("monster %s: splitInto needs a known monster and a positive splitCount", m.ID)
			}
			if sub := &d.Monsters[k]; sub.SplitInto != "" || sub.Summon != nil {
				return fmt.Errorf("monster %s: splits into %s, which splits or summons in turn", m.ID, m.SplitInto)
			}
			c.splitKinds[i] = int(k)
		}
		if len(m.SplitAt) > 0 {
			if m.SplitInto == "" {
				return fmt.Errorf("monster %s: splitAt needs splitInto", m.ID)
			}
			for j, f := range m.SplitAt {
				if !(f > 0 && f < 1) || j > 0 && f >= m.SplitAt[j-1] {
					return fmt.Errorf("monster %s: splitAt must hold falling shares of its health between 0 and 1", m.ID)
				}
			}
		}
		if s := m.Summon; s != nil {
			k, ok := c.monsterIndex[s.Kind]
			if !ok || s.Count < 1 || !positive(s.Every) || !nonNegative(s.Radius) {
				return fmt.Errorf("monster %s: summon needs a known kind, a positive count and every, and a radius not negative", m.ID)
			}
			if sub := &d.Monsters[k]; sub.SplitInto != "" || sub.Summon != nil {
				return fmt.Errorf("monster %s: summons %s, which splits or summons in turn", m.ID, s.Kind)
			}
			c.summonKinds[i] = int(k)
		}
	}
	return nil
}

// compileChapter checks chapter ch against the shared data and builds its lookups: its tiers, their local kinds and spawn documents, its timeline, its objectives, its final boss, its decorations and its score.
func (c *compiled) compileChapter(d *Data, ch *ChapterData, lib *loot.Library) (chapterCompiled, error) {
	var cc chapterCompiled
	if ch.Ground == "" || ch.Decor == "" {
		return cc, errors.New("needs a ground and a decor")
	}
	cc.finalKind = c.monsterIndex[ch.FinalBoss]
	if !positive(ch.Climax.HPScale, ch.Climax.DamageScale) {
		return cc, errors.New("climax: hpScale and damageScale must be positive")
	}
	if len(ch.Tiers) == 0 || len(ch.Tiers) > MaxTiers {
		return cc, fmt.Errorf("tiers must list 1 to %d entries", MaxTiers)
	}
	cl := d.Spawning.Climax
	if cl.MinTier > ch.MaxTier() || cl.EliteMinTier > ch.MaxTier() {
		return cc, errors.New("spawning.climax.minTier and eliteMinTier must be danger tiers of every chapter")
	}
	cc.decorWeights = make([]float64, len(d.Chunks.Kinds))
	sum := 0.0
	for id, wt := range ch.Decorations {
		i := slices.IndexFunc(d.Chunks.Kinds, func(k DecorationKind) bool { return k.ID == id })
		if i < 0 || !nonNegative(wt) {
			return cc, fmt.Errorf("decorations: %q is not a chunk kind or weighs less than nothing", id)
		}
		cc.decorWeights[i] = wt
		sum += wt
	}
	if !positive(sum) {
		return cc, errors.New("decorations must weigh more than nothing")
	}
	if len(ch.ScoreMultipliers) != len(ch.Tiers) {
		return cc, fmt.Errorf("scoreMultipliers needs %d factors, one per danger tier", len(ch.Tiers))
	}
	for i, m := range ch.ScoreMultipliers {
		if !positive(m) || i > 0 && m < ch.ScoreMultipliers[i-1] {
			return cc, errors.New("scoreMultipliers must be positive and never fall from one tier to the next")
		}
	}
	in := make([]bool, len(d.Monsters))
	roster := make([]bool, len(d.Monsters))
	swarm := func(id, where string) (MonsterKind, error) {
		k, ok := c.monsterIndex[id]
		if !ok || c.final[k] {
			return 0, fmt.Errorf("%s: monster %q does not exist or is a final boss", where, id)
		}
		in[k], roster[k] = true, true
		return k, nil
	}
	for ti := range ch.Tiers {
		t := &ch.Tiers[ti]
		if !positive(t.HPScale, t.DamageScale, t.SpeedScale) {
			return cc, fmt.Errorf("tier %d: scales must be positive", ti)
		}
		if !lib.Has(t.ChunkLoot) {
			return cc, fmt.Errorf("tier %d: chunk loot table %q does not exist", ti, t.ChunkLoot)
		}
		for _, tb := range d.Loot.Tables {
			if tb.Name == t.ChunkLoot && len(tb.Pity) > 0 {
				return cc, fmt.Errorf("tier %d: chunk loot table %q must not use pity, chunks regenerate", ti, t.ChunkLoot)
			}
		}
		if len(t.Local) == 0 {
			return cc, fmt.Errorf("tier %d: local must list monsters", ti)
		}
		for _, id := range t.Local {
			k, err := swarm(id, fmt.Sprintf("tier %d: local", ti))
			if err != nil {
				return cc, err
			}
			cc.tierLocal[ti] = append(cc.tierLocal[ti], k)
		}
		if err := spawn.Validate(&t.Spawn); err != nil {
			return cc, fmt.Errorf("tier %d: %w", ti, err)
		}
		if t.Spawn.MaxLive < cl.CapMax {
			return cc, fmt.Errorf("tier %d: spawn.maxLive must be at least spawning.climax.capMax", ti)
		}
		for _, wv := range t.Spawn.Waves {
			for _, g := range wv.Groups {
				if _, err := swarm(g.Enemy, fmt.Sprintf("tier %d: spawn", ti)); err != nil {
					return cc, err
				}
				c.maxRingMargin = max(c.maxRingMargin, g.RingRadius)
			}
		}
	}
	if err := c.compileTimeline(d, ch, &cc); err != nil {
		return cc, err
	}
	if err := compileObjectives(ch, lib); err != nil {
		return cc, err
	}
	for _, te := range cc.timeline {
		if te.kind != EventClimax && te.kind != EventArmory {
			in[te.monster] = true
		}
	}
	in[cc.finalKind], in[c.hunterKind], in[c.vaultGuard] = true, true, true
	for k := range in {
		if !in[k] {
			continue
		}
		if sk := c.splitKinds[k]; sk >= 0 {
			in[sk] = true
		}
		if sk := c.summonKinds[k]; sk >= 0 {
			in[sk] = true
		}
	}
	for k := range in {
		if in[k] {
			cc.kinds = append(cc.kinds, MonsterKind(k))
		}
		if roster[k] {
			cc.roster = append(cc.roster, MonsterKind(k))
		}
	}
	return cc, nil
}

// Chapter returns chapter i, kept to the chapters there are.
func (d *Data) Chapter(i int) *ChapterData { return &d.Chapters[d.chapterIndex(i)] }

// chapterIndex keeps i to the chapters there are.
func (d *Data) chapterIndex(i int) int { return min(max(i, 0), len(d.Chapters)-1) }

// ChapterIndex returns the index of the chapter with the given id.
func (d *Data) ChapterIndex(id string) (int, bool) {
	i := slices.Index(d.ChapterIDs, id)
	return i, i >= 0
}

// FinalBoss returns the kind of the monster that ends chapter ch's runs (ChapterData.FinalBoss).
func (d *Data) FinalBoss(ch int) MonsterKind { return d.c.chapters[d.chapterIndex(ch)].finalKind }

// IsFinalBoss reports whether monster kind k is some chapter's final boss.
func (d *Data) IsFinalBoss(k MonsterKind) bool { return int(k) < len(d.c.final) && d.c.final[k] }

// ChapterKinds returns every monster kind chapter ch can bring, in kind order: its swarm, its timeline, its final boss, the hunters, the vaults' guards and what any of them splits into or summons. The slice is shared; do not change it.
func (d *Data) ChapterKinds(ch int) []MonsterKind { return d.c.chapters[d.chapterIndex(ch)].kinds }

// ChapterRoster returns the kinds of chapter ch's swarm, its tiers' spawn waves and local spawns, in kind order. The slice is shared; do not change it.
func (d *Data) ChapterRoster(ch int) []MonsterKind { return d.c.chapters[d.chapterIndex(ch)].roster }

// chapterSalt mixes a chapter into the hashes that lay out the map (chunkSeed, landmarkOfCell), so each chapter has its own layout for one seed; the first chapter's is 0, its layout the one a world had before there were chapters.
func chapterSalt(ch int) uint64 {
	if ch == 0 {
		return 0
	}
	return mix64(0x6368617074657200 + uint64(ch))
}
