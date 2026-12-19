package view

import (
	"bytes"
	"fmt"
	"image"
	"image/draw"
	_ "image/png"
	"io/fs"
	"log"
	"maps"
	"math"
	"slices"
	"time"

	"github.com/nsgo-dev/nsgo-game/pkg/sprite"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/orbit-academy-game/sim"
)

// imageRef is one image in resources/ with its size in pixels.
type imageRef struct {
	src  core.ImageSource
	w, h float32
}

// staticSizes are the pixel sizes of the single-image sprites, ground tiles and key art DESIGN.md lists, keyed by their path under resources/. TestStaticSizesMatchFiles checks them against the files.
var staticSizes = map[string][2]float32{
	"sprites/weapons/star.png":             {189, 192},
	"sprites/weapons/bubble.png":           {163, 192},
	"sprites/weapons/yoyo.png":             {191, 192},
	"sprites/weapons/lolly.png":            {192, 157},
	"sprites/weapons/zap.png":              {106, 192},
	"sprites/weapons/comet.png":            {186, 192},
	"sprites/weapons/tide.png":             {168, 192},
	"sprites/weapons/vortex.png":           {191, 192},
	"sprites/weapons/meteor.png":           {192, 175},
	"sprites/weapons/tempest.png":          {114, 192},
	"sprites/pickups/candy.png":            {97, 160},
	"sprites/pickups/box.png":              {160, 132},
	"sprites/pickups/heart.png":            {121, 160},
	"sprites/pickups/magnet.png":           {121, 160},
	"sprites/pickups/might.png":            {103, 160},
	"sprites/pickups/haste.png":            {137, 160},
	"sprites/pickups/reach.png":            {160, 132},
	"sprites/pickups/multi.png":            {102, 160},
	"sprites/pickups/vigor.png":            {122, 160},
	"sprites/pickups/swift.png":            {146, 160},
	"sprites/pickups/guard.png":            {148, 160},
	"sprites/pickups/regen.png":            {113, 160},
	"sprites/fx/spark.png":                 {81, 96},
	"sprites/fx/mote.png":                  {61, 64},
	"sprites/fx/ring.png":                  {128, 128},
	"sprites/landmarks/altar.png":          {256, 384},
	"sprites/landmarks/vault.png":          {384, 355},
	"sprites/landmarks/vault_open.png":     {384, 351},
	"sprites/decor/flowers_courtyard.png":  {384, 331},
	"sprites/decor/flowers_forest.png":     {384, 207},
	"sprites/decor/flowers_ruins.png":      {384, 230},
	"sprites/decor/rock_courtyard.png":     {375, 384},
	"sprites/decor/rock_forest.png":        {384, 319},
	"sprites/decor/rock_ruins.png":         {315, 384},
	"sprites/decor/mushroom_courtyard.png": {109, 384},
	"sprites/decor/mushroom_forest.png":    {384, 352},
	"sprites/decor/mushroom_ruins.png":     {178, 384},
	"sprites/decor/puddle_courtyard.png":   {384, 364},
	"sprites/decor/puddle_forest.png":      {384, 264},
	"sprites/decor/puddle_ruins.png":       {383, 384},
	"sprites/decor/tree_courtyard.png":     {325, 384},
	"sprites/decor/tree_forest.png":        {344, 384},
	"sprites/decor/tree_ruins.png":         {283, 384},
	"ground/courtyard.jpg":                 {512, 512},
	"sprites/chars/hero_portrait.png":      {256, 256},
	"sprites/chars/bot_frog_portrait.png":  {256, 256},
	"sprites/chars/bot_bear_portrait.png":  {256, 256},
	"sprites/chars/bot_cat_portrait.png":   {256, 256},
	"sprites/chars/bot_bunny_portrait.png": {256, 256},
	"ground/forest.jpg":                    {512, 512},
	"ground/ruins.jpg":                     {512, 512},
	"ui/title.jpg":                         {1920, 1080},
}

// decorKinds are the decoration ids of sim/data.yaml's chunk kinds that have art, each with its height in world units at scale 1 and whether it lies flat on the ground.
var decorKinds = map[string]struct {
	height float32
	flat   bool
}{
	"flowers":  {58, false},
	"rock":     {78, false},
	"mushroom": {96, false},
	"puddle":   {96, true},
	"tree":     {190, false},
}

// clip is one looping animation: its frames, all of one size, and how long each shows.
type clip struct {
	frames []sprite.Frame
	step   time.Duration
}

// at returns the frame the clip shows t into its loop.
func (c *clip) at(t time.Duration) sprite.Frame {
	if len(c.frames) == 0 {
		return sprite.Frame{}
	}
	return c.frames[int(t/c.step)%len(c.frames)]
}

// animated is an atlas with the clips the game plays from it.
type animated struct {
	src core.ImageSource
	// uri is the atlas image's "asset:" URI, which bake reads the pixels from.
	uri string
	// white is the atlas as a white silhouette, silhouetteDiv times smaller, for the hit flash; empty until bake has made it.
	white      core.ImageSource
	walk, idle clip
	// height is how tall the art is drawn, in world units, at the size the data gives the body.
	height float32
	// facing is which way the source frames face, from artFacing.
	facing facing
	// tint multiplies the art's colours and light is then added over them as the art multiplied by it, when tinted is set (monsterTints).
	tint, light core.Color
	tinted      bool
}

// facing is which way an atlas's source frames face on screen.
type facing uint8

const (
	// faceFront faces the camera, so mirroring would change nothing but the art's small asymmetries: it is never mirrored.
	faceFront facing = iota
	faceRight
	faceLeft
)

// artFacing is which way each atlas's frames face, by character skin or monster id, as the frames show them: every student walks in a three-quarter turn to the screen's right (hair, scarves and cloaks trail to the left, the feet step right), the winged imp turns its head and eyes to the right, and the slimes, the golem and the wraith face the camera. loadArt refuses an atlas missing here.
var artFacing = map[string]facing{
	"hero":       faceRight,
	"frog":       faceRight,
	"bear":       faceRight,
	"cat":        faceRight,
	"bunny":      faceRight,
	"blob":       faceFront,
	"jelly":      faceRight,
	"shroom":     faceFront,
	"puff":       faceFront,
	"bigblob":    faceFront,
	"phantom":    faceFront,
	"colossus":   faceFront,
	"blobking":   faceFront,
	"sporequeen": faceFront,
}

// mirrored reports whether the atlas is drawn mirrored for a body that faces right, or left when right is false, so the art faces where the body goes.
func (a *animated) mirrored(right bool) bool {
	switch a.facing {
	case faceRight:
		return !right
	case faceLeft:
		return right
	}
	return false
}

// art is every picture the game draws.
type art struct {
	chars    map[string]*animated
	monsters map[string]*animated
	weapons  [sim.NumWeaponKinds]imageRef
	// evolved are the weapons' evolved forms by the kind they evolve from, named by their evolution's id; empty for a kind with no evolution.
	evolved [sim.NumWeaponKinds]imageRef
	pickups [sim.NumPickupKinds]imageRef
	// spark, mote and ring are white effect images, drawn tinted in each effect's colour.
	spark imageRef
	mote  imageRef
	ring  imageRef
	// decor are the decorations' images by chunk kind id, one for each chapter, by chapter index, in the chapter's decor style.
	decor map[string][]imageRef
	// altar, vault and vaultOpen are the landmarks: the star altar, and the sealed vault closed and opened.
	altar, vault, vaultOpen imageRef
	ground                  *ground
	title                   imageRef
	portrait                imageRef
	// portraits are every student's head-and-shoulders portrait by skin, the hero's included, for the killer on the result screen.
	portraits map[string]imageRef
	// portraitFaded is the portrait of character fadedSkin fading out towards its left and bottom edges, where the picture cuts through the hair and coat; empty until bakePortrait has made it. fadeWanted is the skin whose portrait bakePortrait was last asked for.
	portraitFaded         core.ImageSource
	fadedSkin, fadeWanted string
	// titleSmall is the embedded, blurred thumbnail of the title art, shown until the art has loaded.
	titleSmall *image.RGBA
	// baked is every atlas, by its "asset:" URI, whose silhouette bake has made or is making. baking counts the images bake and bakePortrait are still making; bakeErr is the first one that failed.
	baked   map[string]bool
	baking  int
	bakeErr error
}

// Frame pacing. The source videos play at their own speeds, and two walks (bot_frog and bot_bunny) step every 81 ms, which reads as frantic next to the others; every clip plays at a pace inside these bounds.
const (
	minWalkStep = 110 * time.Millisecond
	maxWalkStep = 150 * time.Millisecond
	minIdleStep = 110 * time.Millisecond
	maxIdleStep = 160 * time.Millisecond
	minMoveStep = 100 * time.Millisecond
	maxMoveStep = 170 * time.Millisecond
)

// charHeight is how tall a student is drawn, in world units: about two and a half body diameters, so a hero reads at phone zoom and the blades orbit close around them.
const charHeight = 74

// monsterHeights are how tall each monster is drawn, in world units, at its data radius.
var monsterHeights = map[string]float32{
	"blob":     58,
	"jelly":    54,
	"shroom":   68,
	"puff":     62,
	"bigblob":  170,
	"phantom":  150,
	"colossus": 206,
	// The slime king is the giant slime at 1.6 times its size, the spore matriarch the rune golem at the colossus's.
	"blobking":   272,
	"sporequeen": 198,
}

// monsterAtlases names the atlas of a monster drawn with another monster's art, by monster id; the others use their own (sprites/monsters/<id>). The final bosses are other monsters grown to boss size, recoloured by their monsterTints entries and wrapped in an aura drawn in code (drawFinalAura), so each reads as a different, final threat without art of its own: the ruins' eclipse colossus is the rune golem in violet, the courtyard's slime king the giant slime in gold and the forest's spore matriarch the rune golem in moss green. The mid-run phantom lord is the wraith grown to boss size and turned violet the same way.
var monsterAtlases = map[string]string{
	"phantom":    "puff",
	"colossus":   "shroom",
	"blobking":   "bigblob",
	"sporequeen": "shroom",
}

// monsterTint recolours a monster's art in the view: its colours are multiplied by mul, then the art multiplied by light is added over them. A multiply alone can only darken, and it turns the golem's grey-brown stone and the wraith's ash grey a dark charcoal; the added light lifts them into the bosses' clear violet while the dark outlines stay dark.
type monsterTint struct {
	mul, light core.Color
}

// monsterTints are how a monster's art is recoloured, by monster id, for the monsters that borrow another's atlas.
var monsterTints = map[string]monsterTint{
	"phantom":  {mul: core.RGB(0x9a78ff), light: core.RGB(0x5a2aa8)},
	"colossus": {mul: core.RGB(0x8a70ff), light: core.RGB(0x6a30b0)},
	// The courtyard's slime king in gold and the forest's spore matriarch in moss green, each its chapter's final boss.
	"blobking":   {mul: core.RGB(0xffd65a), light: core.RGB(0x7a5200)},
	"sporequeen": {mul: core.RGB(0x86d860), light: core.RGB(0x24561a)},
}

// loadImage returns the image at path under resources/ with its size from staticSizes.
func loadImage(path string) imageRef {
	size, ok := staticSizes[path]
	if !ok {
		panic(fmt.Sprintf("art: no size for %s", path))
	}
	return imageRef{src: core.Src("asset:" + path), w: size[0], h: size[1]}
}

// weaponImage returns the picture of a weapon of kind k: its evolved form's once evolved is set, else its own.
func (a *art) weaponImage(k sim.WeaponKind, evolved bool) imageRef {
	if evolved && a.evolved[k].src.URI != "" {
		return a.evolved[k]
	}
	return a.weapons[k]
}

// loadClip reads the frames of tag from an atlas and paces them between lo and hi.
func loadClip(a *sprite.Atlas, tag string, lo, hi time.Duration) (clip, error) {
	anim, ok := a.Animations[tag]
	if !ok || len(anim.Frames) == 0 {
		return clip{}, fmt.Errorf("no %q clip", tag)
	}
	c := clip{frames: make([]sprite.Frame, len(anim.Frames))}
	var total time.Duration
	for i, f := range anim.Frames {
		c.frames[i] = f.Frame
		total += f.Duration
	}
	c.step = min(max(total/time.Duration(len(anim.Frames)), lo), hi)
	return c, nil
}

// loadAnimated reads the atlas at path (under resources/, without its extension) from files, which hold its Aseprite JSON; the image itself loads as an "asset:" URI.
func loadAnimated(files fs.FS, path string) (*sprite.Atlas, core.ImageSource, error) {
	data, err := fs.ReadFile(files, "resources/"+path+".json")
	if err != nil {
		return nil, core.ImageSource{}, err
	}
	src := core.Src("asset:" + path + ".png")
	a, err := sprite.LoadAtlas(src, data)
	if err != nil {
		return nil, core.ImageSource{}, fmt.Errorf("%s: %w", path, err)
	}
	return a, src, nil
}

// loadArt loads every atlas and names every image the game draws, checking that each monster and decoration the data defines has art.
func loadArt(files fs.FS, d *sim.Data) (*art, error) {
	a := &art{chars: map[string]*animated{}, monsters: map[string]*animated{}, decor: map[string][]imageRef{}}
	skins := append([]string{"hero"}, d.Bots.Skins...)
	for _, skin := range skins {
		file := "sprites/chars/" + skin
		if skin != "hero" {
			file = "sprites/chars/bot_" + skin
		}
		atlas, src, err := loadAnimated(files, file)
		if err != nil {
			return nil, err
		}
		walk, err := loadClip(atlas, "walk", minWalkStep, maxWalkStep)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", file, err)
		}
		idle, err := loadClip(atlas, "idle", minIdleStep, maxIdleStep)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", file, err)
		}
		face, ok := artFacing[skin]
		if !ok {
			return nil, fmt.Errorf("%s has no facing", file)
		}
		a.chars[skin] = &animated{src: src, uri: "asset:" + file + ".png", walk: walk, idle: idle, height: charHeight, facing: face}
	}
	for _, m := range d.Monsters {
		file := m.ID
		if other, ok := monsterAtlases[m.ID]; ok {
			file = other
		}
		atlas, src, err := loadAnimated(files, "sprites/monsters/"+file)
		if err != nil {
			return nil, err
		}
		move, err := loadClip(atlas, "move", minMoveStep, maxMoveStep)
		if err != nil {
			return nil, fmt.Errorf("monster %s: %w", m.ID, err)
		}
		h, ok := monsterHeights[m.ID]
		if !ok {
			return nil, fmt.Errorf("monster %s has no drawn height", m.ID)
		}
		face, ok := artFacing[m.ID]
		if !ok {
			return nil, fmt.Errorf("monster %s has no facing", m.ID)
		}
		an := &animated{src: src, uri: "asset:sprites/monsters/" + file + ".png", walk: move, idle: move, height: h, facing: face}
		if t, ok := monsterTints[m.ID]; ok {
			an.tint, an.light, an.tinted = t.mul, t.light, true
		}
		a.monsters[m.ID] = an
	}
	for k := range sim.NumWeaponKinds {
		a.weapons[k] = loadImage("sprites/weapons/" + k.String() + ".png")
		if e, ok := d.Evolution(k); ok {
			file := "sprites/weapons/" + e.ID + ".png"
			if _, ok := staticSizes[file]; !ok {
				return nil, fmt.Errorf("evolution %s has no art", e.ID)
			}
			a.evolved[k] = loadImage(file)
		}
	}
	for k := range sim.NumPickupKinds {
		if k == sim.PickupWeapon {
			continue
		}
		a.pickups[k] = loadImage("sprites/pickups/" + k.String() + ".png")
	}
	a.spark = loadImage("sprites/fx/spark.png")
	a.mote = loadImage("sprites/fx/mote.png")
	a.ring = loadImage("sprites/fx/ring.png")
	a.altar = loadImage("sprites/landmarks/altar.png")
	a.vault = loadImage("sprites/landmarks/vault.png")
	a.vaultOpen = loadImage("sprites/landmarks/vault_open.png")
	for _, k := range d.Chunks.Kinds {
		if _, ok := decorKinds[k.ID]; !ok {
			return nil, fmt.Errorf("decoration %s has no art", k.ID)
		}
		var set []imageRef
		for _, ch := range d.Chapters {
			set = append(set, loadImage("sprites/decor/"+k.ID+"_"+ch.Decor+".png"))
		}
		a.decor[k.ID] = set
	}
	a.ground = newGround(d)
	a.title = loadImage("ui/title.jpg")
	var err error
	if a.titleSmall, err = loadTitleSmall(files); err != nil {
		return nil, err
	}
	a.portrait = loadImage("sprites/chars/hero_portrait.png")
	a.portraits = map[string]imageRef{"hero": a.portrait}
	for _, c := range d.Characters {
		if _, ok := a.portraits[c.Skin]; !ok {
			a.portraits[c.Skin] = loadImage("sprites/chars/bot_" + c.Skin + "_portrait.png")
		}
	}
	for _, skin := range d.Bots.Skins {
		if _, ok := a.portraits[skin]; !ok {
			a.portraits[skin] = loadImage("sprites/chars/bot_" + skin + "_portrait.png")
		}
	}
	return a, nil
}

// silhouetteDiv is how many times smaller than its atlas a hit-flash silhouette is baked: a flash shows for a tenth of a second, where half the resolution reads the same and holds a quarter of the memory (about 6 MB for every atlas).
const silhouetteDiv = 2

// bake reads the atlases among loaded, the "asset:" URIs of an asset set's files that have loaded, which have no hit-flash silhouette yet and, off the engine's goroutine, makes their silhouettes from their pixels. A tint multiplies an image's colours and so cannot turn a dark sprite white, and adding copies of a sprite over itself turns a dark crimson monster pink rather than white. Until an atlas is baked it is drawn without: a hit in the first moments after its set loads shows no flash.
func (a *art) bake(cx *core.Scope, loaded map[string]bool) {
	if a.baked == nil {
		a.baked = map[string]bool{}
	}
	// An atlas two monsters share is baked once.
	byURI := map[string][]*animated{}
	var uris []string
	for _, set := range [...]map[string]*animated{a.chars, a.monsters} {
		for _, id := range slices.Sorted(maps.Keys(set)) {
			an := set[id]
			if !loaded[an.uri] || a.baked[an.uri] {
				continue
			}
			if byURI[an.uri] == nil {
				uris = append(uris, an.uri)
			}
			byURI[an.uri] = append(byURI[an.uri], an)
		}
	}
	for _, uri := range uris {
		a.baked[uri] = true
		users := byURI[uri]
		a.bakeAsset(cx, uri, silhouette, func(img *image.RGBA) {
			// An atlas released before its silhouette came keeps none.
			if !a.baked[uri] {
				return
			}
			for _, an := range users {
				an.white = core.ImageSource{Pixels: img}
			}
		})
	}
}

// unbake drops the hit-flash silhouettes of the atlases among uris, as their asset set is released.
func (a *art) unbake(uris []string) {
	for _, uri := range uris {
		delete(a.baked, uri)
	}
	for _, set := range [...]map[string]*animated{a.chars, a.monsters} {
		for _, an := range set {
			if !a.baked[an.uri] {
				an.white = core.ImageSource{}
			}
		}
	}
}

// bakePortrait reads the portrait of character skin, the one the player picked, and, off the engine's goroutine, fades it for the result screen; asking again for the one already asked for does nothing. A fade that comes after another skin was asked for is dropped.
func (a *art) bakePortrait(cx *core.Scope, skin string) {
	img, ok := a.portraits[skin]
	if !ok || a.fadeWanted == skin {
		return
	}
	a.fadeWanted = skin
	a.bakeAsset(cx, img.src.URI, fadePortrait, func(px *image.RGBA) {
		if a.fadeWanted == skin {
			a.portraitFaded, a.fadedSkin = core.ImageSource{Pixels: px}, skin
		}
	})
}

// bakeAsset reads the image at uri, turns it into pixels with bake on another goroutine, and hands them to done on the engine's. A failure is logged and kept in bakeErr: the files baked are ones already loaded.
func (a *art) bakeAsset(cx *core.Scope, uri string, bake func(*image.RGBA) *image.RGBA, done func(*image.RGBA)) {
	a.baking++
	decodeAsset(cx, uri, func(img *image.RGBA) (*image.RGBA, error) { return bake(img), nil }, func(img *image.RGBA, err error) {
		a.baking--
		if err == nil {
			done(img)
			return
		}
		if a.bakeErr == nil {
			// Only the first failure is logged: a missing image would otherwise be reported once per atlas.
			a.bakeErr = fmt.Errorf("%s: %w", uri, err)
			log.Printf("orbitacademy: baking the hit flashes and portrait: %v", a.bakeErr)
		}
	})
}

// decodeAsset reads the image at uri and, on another goroutine, decodes it to RGBA pixels and turns them into others with convert; it hands the result, or the first error, to done on the engine's goroutine.
func decodeAsset(cx *core.Scope, uri string, convert func(*image.RGBA) (*image.RGBA, error), done func(*image.RGBA, error)) {
	cx.ReadAsset(uri, func(data []byte, err error) {
		if err != nil {
			done(nil, err)
			return
		}
		go func() {
			img, _, err := image.Decode(bytes.NewReader(data))
			if err != nil {
				cx.Post(func() { done(nil, fmt.Errorf("%s: %w", uri, err)) })
				return
			}
			b := img.Bounds()
			rgba := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
			draw.Draw(rgba, rgba.Bounds(), img, b.Min, draw.Src)
			out, err := convert(rgba)
			cx.Post(func() { done(out, err) })
		}()
	})
}

// silhouette returns img as a white silhouette silhouetteDiv times smaller: each pixel is white at the mean coverage of the block of img it stands for.
func silhouette(img *image.RGBA) *image.RGBA {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	out := image.NewRGBA(image.Rect(0, 0, (w+silhouetteDiv-1)/silhouetteDiv, (h+silhouetteDiv-1)/silhouetteDiv))
	for y := range out.Rect.Dy() {
		for x := range out.Rect.Dx() {
			sum, n := 0, 0
			for sy := y * silhouetteDiv; sy < min(h, (y+1)*silhouetteDiv); sy++ {
				for sx := x * silhouetteDiv; sx < min(w, (x+1)*silhouetteDiv); sx++ {
					sum += int(img.Pix[sy*img.Stride+sx*4+3])
					n++
				}
			}
			// Premultiplied white: every channel is the coverage.
			c := uint8((sum + n/2) / n)
			i := y*out.Stride + x*4
			out.Pix[i], out.Pix[i+1], out.Pix[i+2], out.Pix[i+3] = c, c, c, c
		}
	}
	return out
}

// Portrait fades, as shares of the portrait's side: how far in from the left edge and up from the bottom edge the picture fades in.
const (
	portraitFadeLeft   = 0.38
	portraitFadeBottom = 0.22
)

// fadePortrait fades img out towards its left and bottom edges with a smooth ramp, so the hair and coat the square picture cuts through end softly beside the result panel.
func fadePortrait(img *image.RGBA) *image.RGBA {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	ramp := func(t float64) float64 {
		t = min(max(t, 0), 1)
		return t * t * (3 - 2*t)
	}
	for y := range h {
		fy := ramp((float64(h-y) - 0.5) / (portraitFadeBottom * float64(h)))
		for x := range w {
			f := fy * ramp((float64(x)+0.5)/(portraitFadeLeft*float64(w)))
			i := y*img.Stride + x*4
			// The pixels are premultiplied, so every channel fades with the alpha.
			for c := range 4 {
				img.Pix[i+c] = uint8(math.Round(float64(img.Pix[i+c]) * f))
			}
		}
	}
	return img
}
