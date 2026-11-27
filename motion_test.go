package main

import "testing"

// Keep moving left past the pad edge: the visual must keep moving left (never stop, never go right).
func TestNoWall(t *testing.T) {
	a := NewApp(t.TempDir())
	a.Calib = nil
	a.cfg.Smooth = 0
	prev := 0.0
	lx, _ := a.rd.Limits()
	for i := 0; i < 400; i++ {
		a.Move(-40, 0)
		a.Step(4)
		if a.rx > prev+1e-6 {
			t.Fatalf("step %d: went right (%.2f -> %.2f) while moving left", i, prev, a.rx)
		}
		prev = a.rx
	}
	if -prev > lx {
		t.Fatal("left the pad")
	}
	t.Logf("after a long push left: %.0f of %.0f px", -prev, lx)
	// stop: it should ease back towards the centre
	for i := 0; i < 500; i++ {
		a.Step(8)
	}
	t.Logf("4 s later: %.0f px", -a.rx)
	if -a.rx > lx*0.3 {
		t.Fatal("did not return")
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
