package main

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func TestPhotoHand(t *testing.T) {
	dir := t.TempDir()
	a := NewApp(dir)
	a.Calib = nil
	b := make([]byte, a.rd.W*a.rd.H*4)
	a.rd.Frame(b, 0, 0, [5]bool{}, 0, 0)
	if a.rd.hand != nil {
		t.Fatal("no hand should show by default")
	}
	// fake hand photo: a translucent blob, saved as skins/hands/test.png
	img := image.NewNRGBA(image.Rect(0, 0, 200, 300))
	for y := 0; y < 300; y++ {
		for x := 0; x < 200; x++ {
			if (x-100)*(x-100)+(y-170)*(y-170) < 80*80 {
				img.Set(x, y, color.NRGBA{220, 170, 130, 255})
			}
		}
	}
	f, _ := os.Create(filepath.Join(dir, "skins", "hands", "test.png"))
	png.Encode(f, img)
	f.Close()
	for _, c := range []string{"/hand list", "/hand test", "/hand size 2", "/hand move 0 -0.1", "/hand nope"} {
		a.Exec(c)
	}
	a.rd.Frame(b, 0, 0, [5]bool{}, 0, 0)
	if a.rd.hand == nil || a.rd.HandImg == nil {
		t.Fatal("photo hand not drawn")
	}
	t.Log(a.Log[len(a.Log)-6:])
}
