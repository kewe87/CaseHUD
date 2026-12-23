package app

import (
	"image"
	"sync"

	"github.com/kewe87/casehud/internal/media"
)

// shownFake is a layerFake that keeps the last plain picture it was sent.
type shownFake struct {
	*layerFake
	shownMu sync.Mutex
	last    string
}

func (f *shownFake) ShowImage(img image.Image) error {
	b := img.Bounds()
	f.shownMu.Lock()
	f.last = colorName(img.At(b.Dx()/2, b.Dy()/2))
	f.shownMu.Unlock()
	return f.layerFake.ShowImage(img)
}

// color is the colour in the middle of the last plain picture.
func (f *shownFake) color() string {
	f.shownMu.Lock()
	defer f.shownMu.Unlock()
	return f.last
}

// mediaSpec is how a video is encoded for the fake bar at strength dim.
func mediaSpec(dim float64) media.DeviceVideoSpec {
	return media.DeviceVideoSpec{W: 1920, H: 480, Turn: 1, Dim: dim}
}
