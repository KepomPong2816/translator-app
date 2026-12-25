package capture

import (
	"image"
	"image/color"
	"testing"
)

func TestRegionValidate(t *testing.T) {
	if err := (Region{X: 0, Y: 0, Width: 100, Height: 50}).Validate(); err != nil {
		t.Fatalf("expected valid region, got %v", err)
	}
	for _, invalid := range []Region{
		{Width: 0, Height: 10},
		{Width: 10, Height: 0},
		{Width: -5, Height: 10},
	} {
		if err := invalid.Validate(); err == nil {
			t.Fatalf("expected error for invalid region %+v", invalid)
		}
	}
}

func TestImageHashDetectsChanges(t *testing.T) {
	imgA := image.NewRGBA(image.Rect(0, 0, 64, 64))
	imgB := image.NewRGBA(image.Rect(0, 0, 64, 64))

	if ImageHash(imgA) != ImageHash(imgB) {
		t.Fatal("expected identical blank images to have equal hashes")
	}

	imgB.Set(10, 10, color.RGBA{R: 255, G: 255, B: 255, A: 255})
	if ImageHash(imgA) == ImageHash(imgB) {
		t.Fatal("expected modified image to have a different hash")
	}
}

func fillRGBA(img *image.RGBA, c color.RGBA) {
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			img.SetRGBA(x, y, c)
		}
	}
}

func TestImageHashIgnoresMinorNoise(t *testing.T) {
	imgA := image.NewRGBA(image.Rect(0, 0, 64, 64))
	imgB := image.NewRGBA(image.Rect(0, 0, 64, 64))
	// Both map to luminance 120-121, inside the same >>4 bucket (7).
	fillRGBA(imgA, color.RGBA{R: 120, G: 120, B: 120, A: 255})
	fillRGBA(imgB, color.RGBA{R: 123, G: 121, B: 119, A: 255})

	if ImageHash(imgA) != ImageHash(imgB) {
		t.Fatal("expected minor +/-3 RGB noise to produce the same quantized hash")
	}

	imgB.SetRGBA(10, 10, color.RGBA{R: 220, G: 220, B: 220, A: 255})
	if ImageHash(imgA) == ImageHash(imgB) {
		t.Fatal("expected significant visual change to produce a different quantized hash")
	}
}

func TestPreprocessForOCR(t *testing.T) {
	small := image.NewRGBA(image.Rect(0, 0, 100, 40))
	fillRGBA(small, color.RGBA{R: 80, G: 80, B: 80, A: 255})
	small.SetRGBA(50, 20, color.RGBA{R: 140, G: 140, B: 140, A: 255})
	small.SetRGBA(51, 20, color.RGBA{R: 140, G: 140, B: 140, A: 255})
	small.SetRGBA(50, 21, color.RGBA{R: 140, G: 140, B: 140, A: 255})
	small.SetRGBA(51, 21, color.RGBA{R: 140, G: 140, B: 140, A: 255})

	outSmall := PreprocessForOCR(small)
	if outSmall == nil {
		t.Fatal("expected non-nil output for small image")
	}
	if outSmall.Bounds().Dx() != 200 || outSmall.Bounds().Dy() != 80 {
		t.Fatalf("expected 200x80 upscaled image, got %dx%d", outSmall.Bounds().Dx(), outSmall.Bounds().Dy())
	}

	var minVal uint8 = 255
	var maxVal uint8 = 0
	for i := 0; i < len(outSmall.Pix); i += 4 {
		v := outSmall.Pix[i]
		if v < minVal {
			minVal = v
		}
		if v > maxVal {
			maxVal = v
		}
	}
	if minVal != 0 || maxVal < 240 {
		t.Fatalf("expected contrast stretch near [0..255], got [%d..%d]", minVal, maxVal)
	}

	large := image.NewRGBA(image.Rect(0, 0, 300, 240))
	fillRGBA(large, color.RGBA{R: 100, G: 100, B: 100, A: 255})
	outLarge := PreprocessForOCR(large)
	if outLarge.Bounds().Dx() != 300 || outLarge.Bounds().Dy() != 240 {
		t.Fatalf("expected large image size preserved (300x240), got %dx%d", outLarge.Bounds().Dx(), outLarge.Bounds().Dy())
	}
}
