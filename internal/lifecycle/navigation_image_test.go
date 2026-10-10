package lifecycle

import (
	"bytes"
	"image"
	"image/draw"
	"image/png"
	"os"
	"testing"
)

func TestRecognizesDiscoveryAndChannelsInSuppliedLayout(t *testing.T) {
	f, err := os.Open("testdata/discovery-navigation.png")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		kind string
		want image.Point
	}{{"channels", image.Pt(130, 105)}, {"discover", image.Pt(46, 261)}} {
		match, err := matchNavigationGlyph(img, tc.kind, img.Bounds())
		if err != nil {
			t.Fatal(err)
		}
		if absInt(match.Point.X-tc.want.X) > 5 || absInt(match.Point.Y-tc.want.Y) > 5 {
			t.Fatalf("%s matched wrong entry: %+v", tc.kind, match)
		}
	}
}
func TestRejectsBlankNavigation(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 130, 130))
	draw.Draw(img, img.Bounds(), image.White, image.Point{}, draw.Src)
	if _, err := matchNavigationGlyph(img, "channels", img.Bounds()); err == nil {
		t.Fatal("blank matched")
	}
}

func TestRecognizesMovedAndScaledEntry(t *testing.T) {
	data, err := navigationAssets.ReadFile("navigation_assets/channels.png")
	if err != nil {
		t.Fatal(err)
	}
	icon, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	for _, size := range []int{22, 32, 48} {
		img := image.NewRGBA(image.Rect(0, 0, 180, 150))
		draw.Draw(img, img.Bounds(), image.White, image.Point{}, draw.Src)
		for y := 0; y < size; y++ {
			for x := 0; x < size; x++ {
				img.Set(54+x, 66+y, icon.At(x*icon.Bounds().Dx()/size, y*icon.Bounds().Dy()/size))
			}
		}
		match, err := matchNavigationGlyph(img, "channels", img.Bounds())
		if err != nil {
			t.Fatalf("size %d: %v", size, err)
		}
		if absInt(match.Point.X-(54+size/2)) > 3 || absInt(match.Point.Y-(66+size/2)) > 3 {
			t.Fatalf("size %d wrong match: %+v", size, match)
		}
	}
}

func TestRejectsAmbiguousEntries(t *testing.T) {
	data, _ := navigationAssets.ReadFile("navigation_assets/channels.png")
	icon, _ := png.Decode(bytes.NewReader(data))
	img := image.NewRGBA(image.Rect(0, 0, 180, 120))
	draw.Draw(img, img.Bounds(), image.White, image.Point{}, draw.Src)
	for _, x := range []int{20, 110} {
		draw.Draw(img, image.Rect(x, 40, x+32, 72), icon, image.Point{}, draw.Src)
	}
	if _, err := matchNavigationGlyph(img, "channels", img.Bounds()); err == nil {
		t.Fatal("two matching entries must not produce a guessed click")
	}
}
