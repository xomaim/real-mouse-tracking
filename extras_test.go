package main

import (
	"image"
	"image/png"
	"os"
	"testing"
)

func TestExtrasPreview(t *testing.T) {
	a := NewApp(t.TempDir())
	a.Calib = nil
	a.Exec("/bg black")
	a.Exec("/keyboard tkl")
	a.Exec("/bungee on")
	for _, k := range []int{'W', 'A', 0xA0, 0x20} {
		a.KeyEvent(k, true)
	}
	if len(a.rd.Keys) < 80 {
		t.Fatalf("tkl has %d keys", len(a.rd.Keys))
	}
	b := make([]byte, a.rd.W*a.rd.H*4)
	a.rd.Frame(b, 140, 90, [5]bool{}, 0, 0)
	img := image.NewNRGBA(image.Rect(0, 0, a.rd.W, a.rd.H))
	for i := 0; i < a.rd.W*a.rd.H; i++ {
		al := b[i*4+3]
		if al > 0 {
			img.Pix[i*4] = uint8(int(b[i*4+2]) * 255 / int(al))
			img.Pix[i*4+1] = uint8(int(b[i*4+1]) * 255 / int(al))
			img.Pix[i*4+2] = uint8(int(b[i*4]) * 255 / int(al))
		}
		img.Pix[i*4+3] = al
	}
	f, _ := os.Create("/tmp/extras.png")
	png.Encode(f, img)
	f.Close()
	a.Exec("/keyboard 60")
	if len(a.rd.Keys) != 61 {
		t.Fatalf("60%% has %d keys", len(a.rd.Keys))
	}
}
