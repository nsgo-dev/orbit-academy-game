package view

import (
	"math"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/orbit-academy-game/sim"
)

// Effect colours. The player side is blue, white and gold; pickups are gold or cyan. Each monster kind has its own body colour, but the enemy side's effects keep one colour for every kind, as part of the cue all monsters share: a monster's bite flashes crimson and a kill pops a violet ring and motes, never blue or cyan.
var (
	colorGold      = core.RGB(0xffd76a)
	colorGoldDeep  = core.RGB(0xf2a93b)
	colorCyan      = core.RGB(0x6ee7ff)
	colorWhite     = core.RGB(0xffffff)
	colorNavy      = core.RGB(0x101a33)
	colorNavyPanel = core.RGBA(0x101a33, 0.9)
	colorCrimson   = core.RGB(0xe0386b)
	colorViolet    = core.RGB(0x8b3fd9)
	colorShadow    = core.RGBA(0x1b1530, 0.28)
	colorHeal      = core.RGB(0x7cf2a6)
)

// weaponColors are the light each weapon kind trails and sparks with.
var weaponColors = [sim.NumWeaponKinds]core.Color{
	sim.WeaponStar:   core.RGB(0x6ee7ff),
	sim.WeaponBubble: core.RGB(0xb58cff),
	sim.WeaponYoyo:   core.RGB(0xffd76a),
	sim.WeaponLolly:  core.RGB(0xffb36b),
	sim.WeaponZap:    core.RGB(0x8fd3ff),
}

// confettiColors are the colours a defeated student bursts into.
var confettiColors = []core.Color{core.RGB(0xffd76a), core.RGB(0x6ee7ff), core.RGB(0xffffff), core.RGB(0x9db8ff), core.RGB(0xff9ecf)}

// particleKind is which picture a particle draws.
type particleKind uint8

const (
	particleSpark particleKind = iota
	particleMote
	particleConfetti
	// particleShard is a splinter of a shattered weapon: a spinning sliver in the weapon's colour with a white edge.
	particleShard
)

// particle is one short-lived speck of light, in world units and seconds.
type particle struct {
	kind         particleKind
	x, y, vx, vy float64
	age, life    float64
	size         float64
	rot, spin    float64
	color        core.Color
	additive     bool
	// drag slows it by this fraction a second.
	drag float64
	// rise lifts it this many units a second as it fades.
	rise float64
}

// popup is a floating number or label: damage, healing or a pickup's "+1".
type popup struct {
	x, y      float64
	text      string
	age, life float64
	size      float32
	color     core.Color
	// icon, when set, is drawn left of the text.
	icon *imageRef
	// vx and vy drift it, in units a second, slowing as it fades.
	vx, vy float64
	// pop makes it a damage number: it springs in with a scale bounce and flies off along (vx, vy), away from the weapon that hit.
	pop bool
}

// ghost is a defeated monster dissolving where it fell.
type ghost struct {
	monster string
	x, y    float64
	scale   float64
	flip    bool
	age     float64
	t       float64
}

// ring is a level-up rune circle and glow under a player.
type ring struct {
	player sim.PlayerID
	x, y   float64
	age    float64
	color  core.Color
}

// bolt is a zap's lightning chain.
type bolt struct {
	points []sim.Vec
	age    float64
	seed   uint64
}

// burst is a flash of light at a point: a hit's impact, a clash or a kill.
type burst struct {
	x, y   float64
	age    float64
	life   float64
	radius float64
	color  core.Color
}

// impact is a hit's directional burst at the contact point: streaks of light thrown along the weapon's motion, a flash and a ring.
type impact struct {
	x, y float64
	// dx, dy is the weapon's direction of motion, a unit vector.
	dx, dy    float64
	age, life float64
	size      float64
	color     core.Color
	// streaks is how many lines it throws; seed lays them out.
	streaks int
	seed    uint32
	// kill makes it a defeat's white pop: a fuller flash and ring.
	kill bool
}

// Lifetimes in seconds.
const (
	popupLife = 0.75
	ghostLife = 0.45
	ringLife  = 0.9
	boltLife  = 0.22
	// popupDrag slows a damage number's flight by this fraction a second.
	popupDrag = 4
)

// Impact streak counts: a light hit, a heavy hit and a defeat.
const (
	lightStreaks = 4
	heavyStreaks = 6
	killStreaks  = 8
)

// fxState holds every effect in flight.
type fxState struct {
	particles []particle
	popups    []popup
	ghosts    []ghost
	rings     []ring
	bolts     []bolt
	bursts    []burst
	impacts   []impact
	rng       uint64
}

// Caps keep a 160-monster fight from piling up effects.
const (
	maxParticles = 700
	maxPopups    = 48
	maxGhosts    = 60
	// maxImpacts keeps a swarm's hits from covering the screen in streaks: past it a light hit adds none, and a heavy hit or a defeat takes the oldest one's place.
	maxImpacts = 40
)

// rand returns a number in [0, 1) from the effects' own xorshift stream, which leaves the simulation's streams alone.
func (f *fxState) rand() float64 {
	if f.rng == 0 {
		f.rng = 0x9e3779b97f4a7c15
	}
	f.rng ^= f.rng << 13
	f.rng ^= f.rng >> 7
	f.rng ^= f.rng << 17
	return float64(f.rng>>11) / (1 << 53)
}

// spread returns a number in [-1, 1).
func (f *fxState) spread() float64 { return f.rand()*2 - 1 }

func (f *fxState) add(p particle) {
	if len(f.particles) >= maxParticles {
		return
	}
	f.particles = append(f.particles, p)
}

// sparks throws n sparks of colour c out from (x, y) at about speed units a second.
func (f *fxState) sparks(x, y float64, n int, c core.Color, speed, size float64) {
	for range n {
		a := f.rand() * 2 * math.Pi
		v := speed * (0.5 + f.rand())
		// Sparks blend normally: added light vanishes on the pale ground.
		f.add(particle{kind: particleSpark, x: x, y: y, vx: math.Cos(a) * v, vy: math.Sin(a) * v,
			life: 0.22 + 0.18*f.rand(), size: size * (0.7 + 0.6*f.rand()), rot: a, spin: f.spread() * 8,
			color: c, drag: 5})
	}
}

// sparksAlong throws n sparks of colour c from (x, y) within spread radians either side of the direction (dx, dy), at about speed units a second.
func (f *fxState) sparksAlong(x, y, dx, dy float64, n int, c core.Color, speed, size, spread float64) {
	base := math.Atan2(dy, dx)
	for range n {
		a := base + f.spread()*spread
		v := speed * (0.6 + 0.8*f.rand())
		f.add(particle{kind: particleSpark, x: x, y: y, vx: math.Cos(a) * v, vy: math.Sin(a) * v,
			life: 0.18 + 0.16*f.rand(), size: size * (0.7 + 0.6*f.rand()), rot: a, spin: f.spread() * 6,
			color: c, drag: 6})
	}
}

// impact adds a directional hit burst, unless the cap is reached by a light one.
func (f *fxState) impact(im impact) {
	if len(f.impacts) >= maxImpacts {
		if !im.kill && im.streaks < heavyStreaks {
			return
		}
		copy(f.impacts, f.impacts[1:])
		f.impacts = f.impacts[:len(f.impacts)-1]
	}
	im.seed = uint32(f.rand() * (1 << 32))
	f.impacts = append(f.impacts, im)
}

// motes lifts n soft motes of colour c from around (x, y).
func (f *fxState) motes(x, y float64, n int, c core.Color, radius, size float64, additive bool) {
	for range n {
		a := f.rand() * 2 * math.Pi
		r := radius * f.rand()
		f.add(particle{kind: particleMote, x: x + math.Cos(a)*r, y: y + math.Sin(a)*r*0.6,
			vx: math.Cos(a) * 25 * f.rand(), vy: -10 - 30*f.rand(), life: 0.5 + 0.5*f.rand(),
			size: size * (0.6 + 0.8*f.rand()), color: c, additive: additive, drag: 1.5, rise: 20})
	}
}

// confetti bursts n paper bits in the student palette from (x, y).
func (f *fxState) confetti(x, y float64, n int) {
	for i := range n {
		a := f.rand() * 2 * math.Pi
		v := 80 + 140*f.rand()
		f.add(particle{kind: particleConfetti, x: x, y: y - 20, vx: math.Cos(a) * v, vy: math.Sin(a)*v - 90,
			life: 0.9 + 0.5*f.rand(), size: 3 + 2*f.rand(), rot: a, spin: f.spread() * 12,
			color: confettiColors[i%len(confettiColors)], drag: 2.2, rise: -160})
	}
}

// shards throws n splinters of colour c out from (x, y), fast and spinning, falling a little as they slow.
func (f *fxState) shards(x, y float64, n int, c core.Color) {
	for range n {
		a := f.rand() * 2 * math.Pi
		v := 120 + 200*f.rand()
		f.add(particle{kind: particleShard, x: x, y: y, vx: math.Cos(a) * v, vy: math.Sin(a)*v - 40,
			life: 0.45 + 0.3*f.rand(), size: 6 + 5*f.rand(), rot: a, spin: f.spread() * 16,
			color: c, drag: 3, rise: -120})
	}
}

// popup adds a floating label.
func (f *fxState) popup(p popup) {
	if len(f.popups) >= maxPopups {
		f.popups = f.popups[1:]
	}
	if p.life == 0 {
		p.life = popupLife
	}
	if !p.pop {
		p.vx = f.spread() * 14
	}
	f.popups = append(f.popups, p)
}

func (f *fxState) ghost(g ghost) {
	if len(f.ghosts) >= maxGhosts {
		return
	}
	f.ghosts = append(f.ghosts, g)
}

func (f *fxState) burst(x, y, radius, life float64, c core.Color) {
	f.bursts = append(f.bursts, burst{x: x, y: y, radius: radius, life: life, color: c})
}

// update ages every effect by dt seconds and drops the finished ones.
func (f *fxState) update(dt float64) {
	ps := f.particles[:0]
	for _, p := range f.particles {
		p.age += dt
		if p.age >= p.life {
			continue
		}
		k := math.Max(0, 1-p.drag*dt)
		p.vx *= k
		p.vy = p.vy*k - p.rise*dt
		p.x += p.vx * dt
		p.y += p.vy * dt
		p.rot += p.spin * dt
		ps = append(ps, p)
	}
	f.particles = ps
	pops := f.popups[:0]
	for _, p := range f.popups {
		p.age += dt
		if p.age < p.life {
			p.x += p.vx * dt
			p.y += p.vy * dt
			if p.pop {
				k := math.Max(0, 1-popupDrag*dt)
				p.vx, p.vy = p.vx*k, p.vy*k
			}
			pops = append(pops, p)
		}
	}
	f.popups = pops
	gs := f.ghosts[:0]
	for _, g := range f.ghosts {
		g.age += dt
		if g.age < ghostLife {
			gs = append(gs, g)
		}
	}
	f.ghosts = gs
	rs := f.rings[:0]
	for _, r := range f.rings {
		r.age += dt
		if r.age < ringLife {
			rs = append(rs, r)
		}
	}
	f.rings = rs
	bs := f.bolts[:0]
	for _, b := range f.bolts {
		b.age += dt
		if b.age < boltLife {
			bs = append(bs, b)
		}
	}
	f.bolts = bs
	us := f.bursts[:0]
	for _, b := range f.bursts {
		b.age += dt
		if b.age < b.life {
			us = append(us, b)
		}
	}
	f.bursts = us
	ims := f.impacts[:0]
	for _, im := range f.impacts {
		im.age += dt
		if im.age < im.life {
			ims = append(ims, im)
		}
	}
	f.impacts = ims
}

// clear drops every effect, as a new run starts.
func (f *fxState) clear() {
	f.particles = f.particles[:0]
	f.popups = f.popups[:0]
	f.ghosts = f.ghosts[:0]
	f.rings = f.rings[:0]
	f.bolts = f.bolts[:0]
	f.bursts = f.bursts[:0]
	f.impacts = f.impacts[:0]
}
