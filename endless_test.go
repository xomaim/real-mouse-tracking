package main

import (
	"math"
	"testing"
)

func TestEndlessPad(t *testing.T) {
	a := NewApp(t.TempDir())
	a.Calib = nil
	a.cfg.Smooth = 0
	lx, _ := a.rd.Limits()
	k := a.rd.pxPerCount * float64(a.cfg.DPI) / refDPI
	prevWorld := 0.0
	for i := 0; i < 2000; i++ { // a very long push left: far past the pad
		a.Move(-10, 0)
		a.Step(4)
		world := a.rx + a.rd.ScrollX // what the viewer sees: mouse offset + pad scroll
		want := -10 * float64(i+1) * k
		if math.Abs(world-want) > 0.01 {
			t.Fatalf("step %d: shown %.2f, real %.2f", i, world, want)
		}
		if world > prevWorld+1e-9 {
			t.Fatalf("went backwards at step %d", i)
		}
		if math.Abs(a.rx) > lx+0.01 {
			t.Fatalf("mouse left the pad: %.1f > %.1f", a.rx, lx)
		}
		prevWorld = world
	}
	t.Logf("moved %.0f px for real; mouse sits at %.0f (limit %.0f), pad scrolled %.0f", prevWorld, a.rx, lx, a.rd.ScrollX)
	// back the other way: mouse moves first (no scroll) until it reaches the other side of the zone
	s0 := a.rd.ScrollX
	a.Move(100, 0)
	a.Step(4)
	if a.rd.ScrollX != s0 {
		t.Fatal("pad should not scroll while the mouse is inside the zone")
	}
	// render with scroll to make sure the blit is safe at odd offsets
	b := make([]byte, a.rd.W*a.rd.H*4)
	for _, s := range []float64{-12345.6, 0, 7, 99999} {
		a.rd.ScrollX, a.rd.ScrollY = s, -s/3
		a.rd.Frame(b, a.rx, a.ry, [5]bool{}, 0, 0)
	}
}
