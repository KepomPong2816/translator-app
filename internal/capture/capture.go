package capture

import (
	"errors"
	"hash/fnv"
	"image"

	"github.com/kbinani/screenshot"
)

// Region defines a rectangular screen area in physical pixels.
type Region struct {
	X      int `json:"x"`
	Y      int `json:"y"`
	Width  int `json:"width"`
	Height int `json:"height"`
}

// Validate checks that the capture region has positive dimensions.
func (r Region) Validate() error {
	if r.Width <= 0 || r.Height <= 0 {
		return errors.New("capture region width and height must be greater than zero")
	}
	return nil
}

// ToRect converts the region to an image.Rectangle.
func (r Region) ToRect() image.Rectangle {
	return image.Rect(r.X, r.Y, r.X+r.Width, r.Y+r.Height)
}

// DisplayInfo describes an active monitor's bounds.
type DisplayInfo struct {
	Index  int `json:"index"`
	X      int `json:"x"`
	Y      int `json:"y"`
	Width  int `json:"width"`
	Height int `json:"height"`
}

// ActiveDisplays returns bounds for all active displays.
func ActiveDisplays() []DisplayInfo {
	count := screenshot.NumActiveDisplays()
	displays := make([]DisplayInfo, 0, count)
	for i := 0; i < count; i++ {
		b := screenshot.GetDisplayBounds(i)
		displays = append(displays, DisplayInfo{
			Index:  i,
			X:      b.Min.X,
			Y:      b.Min.Y,
			Width:  b.Dx(),
			Height: b.Dy(),
		})
	}
	return displays
}

// ScreenCapturer captures screen regions using kbinani/screenshot.
type ScreenCapturer struct{}

// NewScreenCapturer returns a new ScreenCapturer.
func NewScreenCapturer() *ScreenCapturer {
	return &ScreenCapturer{}
}

// Capture grabs the pixels inside the given region.
func (c *ScreenCapturer) Capture(region Region) (image.Image, error) {
	if err := region.Validate(); err != nil {
		return nil, err
	}
	return screenshot.CaptureRect(region.ToRect())
}

// ImageHash computes a fast FNV-1a hash over a sampled grid of pixels and image dimensions
// so unchanged frames can be skipped before invoking OCR.
func ImageHash(img image.Image) uint64 {
	if img == nil {
		return 0
	}
	bounds := img.Bounds()
	w := bounds.Dx()
	h := bounds.Dy()
	if w <= 0 || h <= 0 {
		return 0
	}

	hasher := fnv.New64a()
	var buf [8]byte
	buf[0] = byte(w)
	buf[1] = byte(w >> 8)
	buf[2] = byte(h)
	buf[3] = byte(h >> 8)
	_, _ = hasher.Write(buf[:4])

	const maxSamples = 32
	stepX := max(1, w/maxSamples)
	stepY := max(1, h/maxSamples)

	if rgba, ok := img.(*image.RGBA); ok {
		for y := bounds.Min.Y; y < bounds.Max.Y; y += stepY {
			rowOffset := rgba.PixOffset(bounds.Min.X, y)
			for x := 0; x < w; x += stepX {
				idx := rowOffset + x*4
				_, _ = hasher.Write(rgba.Pix[idx : idx+4])
			}
		}
		return hasher.Sum64()
	}

	for y := bounds.Min.Y; y < bounds.Max.Y; y += stepY {
		for x := bounds.Min.X; x < bounds.Max.X; x += stepX {
			r, g, b, a := img.At(x, y).RGBA()
			buf[0] = byte(r >> 8)
			buf[1] = byte(g >> 8)
			buf[2] = byte(b >> 8)
			buf[3] = byte(a >> 8)
			_, _ = hasher.Write(buf[:4])
		}
	}
	return hasher.Sum64()
}
