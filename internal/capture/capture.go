package capture

import (
	"errors"
	"hash/fnv"
	"image"
	"math"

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

// ImageHash computes a fast luminance-quantized FNV-1a hash over a sampled grid of pixels
// so minor background noise/particles (1-3 RGB levels) do not re-trigger OCR while real
// dialog updates produce a distinct hash.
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
	var buf [4]byte
	buf[0] = byte(w)
	buf[1] = byte(w >> 8)
	buf[2] = byte(h)
	buf[3] = byte(h >> 8)
	_, _ = hasher.Write(buf[:4])

	const maxSamples = 32
	stepX := max(1, w/maxSamples)
	stepY := max(1, h/maxSamples)

	var b [1]byte
	if rgba, ok := img.(*image.RGBA); ok {
		for y := bounds.Min.Y; y < bounds.Max.Y; y += stepY {
			rowOffset := rgba.PixOffset(bounds.Min.X, y)
			for x := 0; x < w; x += stepX {
				idx := rowOffset + x*4
				r := uint32(rgba.Pix[idx])
				g := uint32(rgba.Pix[idx+1])
				bl := uint32(rgba.Pix[idx+2])
				luma := (299*r + 587*g + 114*bl) / 1000
				b[0] = byte(luma >> 4)
				_, _ = hasher.Write(b[:])
			}
		}
		return hasher.Sum64()
	}

	for y := bounds.Min.Y; y < bounds.Max.Y; y += stepY {
		for x := bounds.Min.X; x < bounds.Max.X; x += stepX {
			r, g, bl, _ := img.At(x, y).RGBA()
			luma := (299*(r>>8) + 587*(g>>8) + 114*(bl>>8)) / 1000
			b[0] = byte(luma >> 4)
			_, _ = hasher.Write(b[:])
		}
	}
	return hasher.Sum64()
}

// PreprocessForOCR converts img to high-contrast grayscale (stretching dynamic range)
// and upscales small regions (height < 200 and width <= 2000) by 2x using bilinear
// interpolation to improve recognition of small game/visual-novel fonts.
func PreprocessForOCR(img image.Image) *image.RGBA {
	if img == nil {
		return nil
	}
	bounds := img.Bounds()
	w := bounds.Dx()
	h := bounds.Dy()
	if w <= 0 || h <= 0 {
		return nil
	}

	gray := make([]uint8, w*h)
	minY := uint8(255)
	maxY := uint8(0)

	if rgba, ok := img.(*image.RGBA); ok {
		for y := 0; y < h; y++ {
			rowOffset := rgba.PixOffset(bounds.Min.X, bounds.Min.Y+y)
			dstRow := y * w
			for x := 0; x < w; x++ {
				idx := rowOffset + x*4
				luma := uint8((299*uint32(rgba.Pix[idx]) + 587*uint32(rgba.Pix[idx+1]) + 114*uint32(rgba.Pix[idx+2])) / 1000)
				gray[dstRow+x] = luma
				if luma < minY {
					minY = luma
				}
				if luma > maxY {
					maxY = luma
				}
			}
		}
	} else {
		for y := 0; y < h; y++ {
			dstRow := y * w
			for x := 0; x < w; x++ {
				r, g, bl, _ := img.At(bounds.Min.X+x, bounds.Min.Y+y).RGBA()
				luma := uint8((299*(r>>8) + 587*(g>>8) + 114*(bl>>8)) / 1000)
				gray[dstRow+x] = luma
				if luma < minY {
					minY = luma
				}
				if luma > maxY {
					maxY = luma
				}
			}
		}
	}

	if maxY > minY && (maxY-minY) >= 8 {
		span := uint32(maxY - minY)
		for i, v := range gray {
			gray[i] = uint8((uint32(v-minY) * 255) / span)
		}
	}

	scale := 1
	if h < 200 && w <= 2000 {
		scale = 2
	}

	outW := w * scale
	outH := h * scale
	out := image.NewRGBA(image.Rect(0, 0, outW, outH))

	if scale == 1 {
		for i, v := range gray {
			idx := i * 4
			out.Pix[idx] = v
			out.Pix[idx+1] = v
			out.Pix[idx+2] = v
			out.Pix[idx+3] = 255
		}
		return out
	}

	// 2x bilinear upscale.
	for oy := 0; oy < outH; oy++ {
		sy := (float64(oy)+0.5)/2.0 - 0.5
		if sy < 0 {
			sy = 0
		}
		y0 := int(math.Floor(sy))
		y1 := y0 + 1
		if y1 >= h {
			y1 = h - 1
		}
		fy := sy - float64(y0)
		row0 := y0 * w
		row1 := y1 * w

		for ox := 0; ox < outW; ox++ {
			sx := (float64(ox)+0.5)/2.0 - 0.5
			if sx < 0 {
				sx = 0
			}
			x0 := int(math.Floor(sx))
			x1 := x0 + 1
			if x1 >= w {
				x1 = w - 1
			}
			fx := sx - float64(x0)

			p00 := float64(gray[row0+x0])
			p10 := float64(gray[row0+x1])
			p01 := float64(gray[row1+x0])
			p11 := float64(gray[row1+x1])

			top := p00*(1-fx) + p10*fx
			bot := p01*(1-fx) + p11*fx
			val := uint8(math.Round(top*(1-fy) + bot*fy))

			idx := (oy*outW + ox) * 4
			out.Pix[idx] = val
			out.Pix[idx+1] = val
			out.Pix[idx+2] = val
			out.Pix[idx+3] = 255
		}
	}
	return out
}
