package view

import (
	"testing"

	"github.com/nsgo-dev/nsgo-game/pkg/gameui"
	"github.com/nsgo-dev/nsgo/core"
)

// TestCameraFitsTheShorterSide holds a phone both ways: upright, as a mobile browser leaves it outside full screen, the camera must not zoom in past the landscape view, or the hero and its orbit fill the screen.
func TestCameraFitsTheShorterSide(t *testing.T) {
	c := camera{Height: heightFor(gameui.DevicePhone)}
	landscape := core.Size{Width: 844, Height: 390}
	portrait := core.Size{Width: 390, Height: 844}
	if zl, zp := c.zoom(landscape), c.zoom(portrait); zl != zp {
		t.Fatalf("a phone zooms %.3f points per unit in landscape but %.3f upright", zl, zp)
	}
	r := c.rect(portrait)
	if w := r.Max.X - r.Min.X; w < phoneCameraHeight-0.001 {
		t.Errorf("an upright phone shows %.0f units across, under the %d-unit span", w, phoneCameraHeight)
	}
	if hero := charHeight * c.zoom(portrait) / float64(portrait.Width); hero > 0.2 {
		t.Errorf("a student is %.0f%% of an upright phone's width", hero*100)
	}
}
