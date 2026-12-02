package main

import (
	"testing"
	"time"
)

// Slow continuous tracking to the left: the visual must only ever go left,
// with zero pull to centre while the sensor is moving.
func TestTrackingNeverPulledBack(t *testing.T) {
	a := NewApp(t.TempDir())
	a.Calib = nil
	a.cfg.Smooth = 0
	a.cfg.FixedPad = true // this test is about the fixed-pad edge cushion
	prev := 0.0
	for i := 0; i < 300; i++ { // 3 s of slow, steady tracking
		a.Move(-3, 0)
		a.Step(10)
		if a.rx > prev+1e-9 {
			t.Fatalf("pulled right at step %d", i)
		}
		prev = a.rx
		time.Sleep(10 * time.Millisecond)
	}
	// pure 1:1 in the middle: compare with the exact expected offset
	want := soft(-3*300*a.rd.pxPerCount, func() float64 { l, _ := a.rd.Limits(); return l }())
	if d := a.rx - want; d > 0.5 || d < -0.5 {
		t.Fatalf("not 1:1: got %.2f want %.2f", a.rx, want)
	}
	held := a.rx
	a.Exec("/return 600") // off by default; turn on to test it
	// lift (sensor silent): after the idle time it glides back
	for i := 0; i < 150; i++ {
		a.Step(10)
		time.Sleep(10 * time.Millisecond)
	}
	t.Logf("tracked to %.0f px, 1.5 s after lifting: %.0f px", held, a.rx)
	if -a.rx > -held*0.3 {
		t.Fatal("did not recentre after lift")
	}
}

func TestDPIFaster(t *testing.T) {
	a := NewApp(t.TempDir())
	a.Calib = nil
	a.Exec("/dpi 800")
	a.Move(100, 0)
	d := a.tx
	a.tx = 0
	a.Exec("/dpi 1200")
	a.Move(100, 0)
	if a.tx <= d*1.4 {
		t.Fatal("1200 should be faster")
	}
}

func TestNoRecentreByDefault(t *testing.T) {
	a := NewApp(t.TempDir())
	a.Calib = nil
	a.cfg.Smooth = 0
	a.Move(-200, 0)
	a.Step(10)
	x := a.rx
	for i := 0; i < 100; i++ {
		a.Step(10)
		time.Sleep(10 * time.Millisecond)
	}
	if a.rx != x {
		t.Fatalf("moved on its own: %.2f -> %.2f", x, a.rx)
	}
}
