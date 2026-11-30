package main

import (
	"image"
	"image/png"
	"math"
	"os"
	"testing"
	"time"
)

func TestCalibrationAndConsole(t *testing.T) {
	dir := t.TempDir()
	a := NewApp(dir)
	if a.Calib == nil {
		t.Fatal("first run should start calibration")
	}
	// simulate 15 s of play: ±8 cm horizontally, ±4 cm vertically at 800 DPI
	for i := 0; i < 4000; i++ {
		ph := float64(i) / 4000 * 2 * math.Pi * 6
		dx := int32(math.Round(math.Cos(ph) * 30))
		dy := int32(math.Round(math.Sin(ph*1.3) * 12))
		a.Move(dx, dy)
	}
	a.Calib.until = time.Now().Add(-time.Second)
	a.Step(16)
	if !a.cfg.Calibrated {
		t.Fatalf("not calibrated: %s", a.Toast)
	}
	t.Log(a.Toast, "rangeX", a.cfg.RangeX, "rangeY", a.cfg.RangeY, "sprite", a.rd.sw, a.rd.sh, "pxPerCount", a.rd.pxPerCount)
	for _, c := range []string{"/help", "/mouse", "/pad", "/pad blue", "/pad #ff00aa", "/dpi 1600", "/mouse nope", "/size large", "/bg green", "/smooth 0", "/wat"} {
		a.Exec(c)
	}
	for _, l := range a.Log {
		t.Log(l)
	}
	if a.cfg.Pad != "#ff00aa" || a.cfg.DPI != 1600 || a.cfg.BG != "green" {
		t.Fatal("commands not applied")
	}
	// snapshot with console overlay panel
	a.Exec("/pad orange")
	buf := make([]byte, a.rd.W*a.rd.H*4)
	a.rd.Frame(buf, 0, 0, [5]bool{}, 0, 0)
	a.rd.Panel(buf, a.rd.padX+10, a.rd.padY+10, a.rd.padW-20, 200, 0.9)
	img := image.NewNRGBA(image.Rect(0, 0, a.rd.W, a.rd.H))
	for i := 0; i < a.rd.W*a.rd.H; i++ {
		al := buf[i*4+3]
		if al > 0 {
			img.Pix[i*4] = uint8(int(buf[i*4+2]) * 255 / int(al))
			img.Pix[i*4+1] = uint8(int(buf[i*4+1]) * 255 / int(al))
			img.Pix[i*4+2] = uint8(int(buf[i*4]) * 255 / int(al))
		}
		img.Pix[i*4+3] = al
	}
	f, _ := os.Create("/tmp/preview_calibrated.png")
	png.Encode(f, img)
	f.Close()
}

func TestNoHandByDefault(t *testing.T) {
	a := NewApp(t.TempDir())
	a.Calib = nil
	b := make([]byte, a.rd.W*a.rd.H*4)
	a.rd.Frame(b, 0, 0, [5]bool{}, 0, 0)
	if a.rd.hand != nil || a.rd.HandImg != nil {
		t.Fatal("hand must stay hidden")
	}
}
