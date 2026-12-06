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
