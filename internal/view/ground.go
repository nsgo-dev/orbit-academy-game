package view

import (
	"image"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/orbit-academy-game/sim"
)

// groundTexels is the side of a ground texture, in pixels.
const groundTexels = 512

// groundTile is the side of a ground texture tile in world units. A texture spread over a whole 512-unit chunk drew flagstones taller than a student; at this size a stone, a grass tuft or a ruin brick sits at a believable scale beside a 74-unit character.
const groundTile = 256

// groundAverage is the average colour of each chapter's ground texture, by chapter id, as 0xRRGGBB: the ground draws a chapter's tiles in it until the texture has loaded with the chapter's asset set. TestGroundAveragesMatchFiles checks them against the files.
var groundAverage = map[string]uint32{"courtyard": 0xf3eae3, "forest": 0xabc679, "ruins": 0xc0c7df}

// ground is the tiled ground of each chapter: one texture over a chapter's whole map.
type ground struct {
	// asset is each chapter's texture, which its asset set loads; in is whether it has loaded; plain is a pixel of its average colour, which its tiles show until then.
	asset []core.ImageSource
	in    []bool
	plain []core.ImageSource
}

// newGround makes the ground of every chapter of d, each drawn in its average colour until its texture has loaded.
func newGround(d *sim.Data) *ground {
	gr := &ground{}
	for _, ch := range d.Chapters {
		gr.asset = append(gr.asset, core.Src("asset:"+ch.Ground))
		gr.in = append(gr.in, false)
		gr.plain = append(gr.plain, core.ImageSource{Pixels: solidPixel(groundAverage[ch.ID])})
	}
	return gr
}

// solidPixel returns a one-pixel opaque image of the colour rgb, 0xRRGGBB.
func solidPixel(rgb uint32) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, 1, 1))
	img.Pix[0], img.Pix[1], img.Pix[2], img.Pix[3] = uint8(rgb>>16), uint8(rgb>>8), uint8(rgb), 0xff
	return img
}

// chapter returns the chapter whose texture the file at uri is, or -1.
func (gr *ground) chapter(uri string) int {
	for i, src := range gr.asset {
		if src.URI == uri {
			return i
		}
	}
	return -1
}

// loaded makes chapter ch draw its texture, and unload its average colour again.
func (gr *ground) loaded(ch int) { gr.in[ch] = true }
func (gr *ground) unload(ch int) { gr.in[ch] = false }

// tile returns what a tile of chapter ch's ground draws: its texture once loaded, else its average colour.
func (gr *ground) tile(ch int) core.ImageSource {
	if gr.in[ch] {
		return gr.asset[ch]
	}
	return gr.plain[ch]
}
