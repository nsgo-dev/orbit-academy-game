package view

import (
	"github.com/nsgo-dev/nsgo-game/pkg/gameui"
	"github.com/nsgo-dev/nsgo-game/pkg/l10n"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/orbit-academy-game/sim"
)

// hint is one of the one-time hints a run shows as something happens for the first time on this profile.
type hint uint8

const (
	// hintMove is the first monster's spawn: how to move, and that the weapons fight on their own.
	hintMove hint = iota
	// hintRival is the first other student in view.
	hintRival
	// hintClash is the hero's first clash with another student.
	hintClash
	// hintBoss is the first boss's arrival.
	hintBoss
	// hintLowHP is the hero's health first falling into danger.
	hintLowHP
	// hintTier is the hero first crossing into another danger tier.
	hintTier
	// hintPickup is the first pickup of the first kind; the first of kind k is hintPickup + k.
	hintPickup
)

// The hints after the pickups' keep their bits in the profile's saved set, so each has a fixed value: a pickup kind added later must not move them. The pickups' hints have the bits from hintPickup up to hintObjective, which is room for 13 kinds; a new hint goes at the end, before numHints.
const (
	// hintObjective is the first objective given: follow the arrow.
	hintObjective hint = 19
	// hintAltar and hintVault are the first star altar and the first sealed vault in view.
	hintAltar hint = 20
	hintVault hint = 21
	// hintFinal is the countdown to the final boss first showing: starlight cuts through it.
	hintFinal hint = 22
	// hintShatter is the first shatter the hero takes part in, either way: a higher level breaks a lower one's items.
	hintShatter hint = 23
	// hintSigil is the first sigil to fall for the hero: step out of the circle before it bursts.
	hintSigil hint = 24
	// hintLinger is the hero first lingering in one place long enough for the swarm to grow angrier.
	hintLinger hint = 25
	// hintEvolve is the hero's first weapon at sim.MaxLevel: it evolves with its catalyst.
	hintEvolve hint = 26
	// hintChapterUnlocked is the chapter menu first showing a chapter past the first open: it can be chosen there.
	hintChapterUnlocked hint = 27
	numHints            hint = 28
)

// hintSet is a set of hints, one bit each, as the profile keeps the hints already shown.
type hintSet uint32

// has reports whether h is in the set.
func (s hintSet) has(h hint) bool { return s&(1<<h) != 0 }

// pickupHint is the hint of the first pickup of kind k.
func pickupHint(k sim.PickupKind) hint { return hintPickup + hint(k) }

// hintKeys are the strings of the hints, by hint; hintMove has a touch and a desktop text.
var hintKeys = func() [numHints]string {
	var keys [numHints]string
	keys[hintMove] = "hint.move.keys"
	keys[hintRival] = "hint.rival"
	keys[hintClash] = "hint.clash"
	keys[hintBoss] = "hint.boss"
	keys[hintLowHP] = "hint.lowhp"
	keys[hintTier] = "hint.tier"
	keys[hintObjective] = "hint.objective"
	keys[hintAltar] = "hint.altar"
	keys[hintVault] = "hint.vault"
	keys[hintFinal] = "hint.final"
	keys[hintShatter] = "hint.shatter"
	keys[hintSigil] = "hint.sigil"
	keys[hintLinger] = "hint.linger"
	keys[hintEvolve] = "hint.evolve"
	keys[hintChapterUnlocked] = "hint.chapterUnlocked"
	for k := range sim.NumPickupKinds {
		keys[pickupHint(k)] = "hint.pickup." + k.String()
	}
	return keys
}()

// Hint toast timing, in seconds of the play clock: how long one shows, and how long it takes to fade in and out.
const (
	toastTime = 4.0
	toastFade = 0.3
	// toastQueue is the most hints waiting to show; one that finds the queue full stays unseen and shows the next time it comes up.
	toastQueue = 3
)

// toast is a hint showing or waiting to.
type toast struct {
	hint hint
	text string
	icon *imageRef
}

// toasts are the hints of this run: the one showing since shownAt on the play clock, and the ones waiting after it.
type toasts struct {
	queue   []toast
	shownAt float64
}

// hintText returns hint h's text: the move hint names the controls of the device.
func (g *orbitGame) hintText(h hint) string {
	key := hintKeys[h]
	switch {
	case h == hintMove && g.touchDevice():
		key = "hint.move.touch"
	case h == hintFinal:
		return g.ui.t(key, l10n.Param("name", g.ui.monsterName(g.data, g.finalBoss())))
	}
	return g.ui.t(key)
}

// showHint queues hint h unless the profile has already shown it or it is already queued. A hint counts as shown, and the profile is saved, once its toast appears.
func (g *orbitGame) showHint(h hint) {
	if g.prof.Hints.has(h) || len(g.toasts.queue) >= toastQueue {
		return
	}
	for _, t := range g.toasts.queue {
		if t.hint == h {
			return
		}
	}
	t := toast{hint: h, text: g.hintText(h)}
	if h >= hintPickup && h < hintObjective {
		if k := sim.PickupKind(h - hintPickup); k != sim.PickupWeapon {
			icon := g.art.pickups[k]
			t.icon = &icon
		}
	}
	g.toasts.queue = append(g.toasts.queue, t)
	if len(g.toasts.queue) == 1 {
		g.beginToast()
	}
}

// beginToast starts showing the first queued hint and marks it shown in the profile.
func (g *orbitGame) beginToast() {
	g.toasts.shownAt = g.playClock.Seconds()
	g.prof.Hints |= 1 << g.toasts.queue[0].hint
	g.saveProfile()
}

// ageToasts drops the hint whose time is up and starts the next.
func (g *orbitGame) ageToasts() {
	if len(g.toasts.queue) == 0 || g.playClock.Seconds()-g.toasts.shownAt < toastTime {
		return
	}
	g.toasts.queue = g.toasts.queue[1:]
	if len(g.toasts.queue) > 0 {
		g.beginToast()
	}
}

// watchHints shows the hints that follow the hero's state rather than an event: another student in view and the health falling into danger.
func (g *orbitGame) watchHints(h sim.PlayerState) {
	if !h.Alive {
		return
	}
	if !g.prof.Hints.has(hintLowHP) && h.HP < h.MaxHP*lowHP {
		g.showHint(hintLowHP)
	}
	if g.prof.Hints.has(hintRival) {
		return
	}
	v := g.run.view
	view := g.cam.rect(g.viewSize())
	for i := range v.PlayerCount() {
		if p := v.PlayerAt(i); p.ID != g.run.human && p.Alive && contains(view, p.Pos.X, p.Pos.Y, 0) {
			g.showHint(hintRival)
			return
		}
	}
}

// drawToast draws the hint showing as a small panel in the lower middle of the view, over the world and clear of the HUD's corners and the weapon slots, fading in and out; it rises into place as it appears unless motion is reduced. Screen readers hear it as a polite live region.
func (g *orbitGame) drawToast(d *core.Drawing, w, h float32) {
	if len(g.toasts.queue) == 0 {
		return
	}
	t := g.toasts.queue[0]
	age := float32(g.playClock.Seconds() - g.toasts.shownAt)
	k := min(1, age/toastFade, (toastTime-age)/toastFade)
	if k <= 0 {
		return
	}
	size := float32(16)
	if g.class == gameui.DevicePhone {
		size = 14
	}
	font := core.Font{Size: core.Points(size), Weight: core.FontWeightSemibold}
	pad, iconW := size*0.9, float32(0)
	if t.icon != nil {
		iconW = size * 1.5
	}
	tw := d.MeasureText(t.text, font)
	pw, ph := tw+2*pad+iconW, size*2.3
	x, y := (w-pw)/2, h*0.7-ph/2
	if !g.reduceMotion() {
		y += (1 - min(1, age/toastFade)) * 8
	}
	d.Save()
	d.SetAlpha(k)
	drawPanel(d, core.Bounds{Origin: core.Point{X: core.Points(x), Y: core.Points(y)}, Size: core.Size{Width: core.Points(pw), Height: core.Points(ph)}}, colorNavyPanel, ph/2)
	tx := x + pad
	if t.icon != nil {
		drawImage(d, *t.icon, tx+iconW*0.4, y+ph/2, size*1.2*t.icon.w/t.icon.h, 0, false)
		tx += iconW
	}
	d.SetTextAlign(core.TextAlignStart)
	d.SetTextBaseline(core.BaselineMiddle)
	d.SetFillColor(colorWhite)
	d.FillText(t.text, tx, y+ph/2, font)
	d.Restore()
	d.Node(core.CanvasNode{ID: "hint", TestID: "hint", Role: core.RoleText, Label: t.text, Live: core.LiveRegionPolite,
		Bounds: core.Bounds{Origin: core.Point{X: core.Points(x), Y: core.Points(y)}, Size: core.Size{Width: core.Points(pw), Height: core.Points(ph)}}})
}
