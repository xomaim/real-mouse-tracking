package main

import (
	"image"
	"image/png"
	"os"
	"testing"
)

func TestPreview(t *testing.T) {
	data, _ := os.ReadFile("builtin/mice/aerox3.png")
	for _, bg := range []string{"black", "green"} {
		cfg := defaultConfig()
		cfg.BG = bg
		cfg.PadPx = 700
		r := NewRenderer(cfg, loadMouseImage(data))
		buf := make([]byte, r.W*r.H*4)
		r.Frame(buf, 120, -40, [5]bool{true, false, false, false, false}, 0, 0)
		img := image.NewNRGBA(image.Rect(0, 0, r.W, r.H))
		for i := 0; i < r.W*r.H; i++ {
			a := buf[i*4+3]
			if a > 0 {
				img.Pix[i*4] = uint8(int(buf[i*4+2]) * 255 / int(a))
				img.Pix[i*4+1] = uint8(int(buf[i*4+1]) * 255 / int(a))
				img.Pix[i*4+2] = uint8(int(buf[i*4]) * 255 / int(a))
			}
			img.Pix[i*4+3] = a
		}
		f, _ := os.Create("/tmp/preview_" + bg + ".png")
		png.Encode(f, img)
		f.Close()
	}
}
