package main

import (
	"testing"
	"time"
)

func settle(a *App, ms int) {
	for i := 0; i < ms/8; i++ {
		a.Step(8)
		time.Sleep(8 * time.Millisecond)
	}
}

func TestLiftAndReposition(t *testing.T) {
	a := NewApp(t.TempDir())
	a.Calib = nil
	a.cfg.Smooth = 0
	lx, _ := a.rd.Limits()
	moved := []float64{}
	for swipe := 0; swipe < 4; swipe++ {
		start := a.rx
		for i := 0; i < 60; i++ { // a hard swipe left
			a.Move(-60, 0)
			a.Step(2)
		}
		moved = append(moved, start-a.rx)
		settle(a, 450) // mouse in the air, sensor silent
	}
	t.Logf("limit %.0f px, visual travel per swipe: %.0f", lx, moved)
	for i, m := range moved {
		if m < 150 {
			t.Fatalf("swipe %d only moved %.0f px — stuck at edge", i, m)
		}
	}
}

func TestDPIFaster(t *testing.T) {
	a := NewApp(t.TempDir())
	a.Calib = nil
	a.Exec("/dpi 800")
	a.Move(100, 0)
	d800 := a.tx
	a.tx = 0
	a.Exec("/dpi 1200")
	a.Move(100, 0)
	t.Logf("800: %.1f px  1200: %.1f px  (%s)", d800, a.tx, a.Log[len(a.Log)-1])
	if a.tx <= d800*1.4 {
		t.Fatal("1200 DPI should be faster")
	}
}
