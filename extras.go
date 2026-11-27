package main

// Optional extras: a live keyboard beside the pad and a mouse bungee + cable.

import "math"

type KeyRect struct {
	X, Y, W, H float64 // px
	Label      string
	VK         int
}

type keyDef struct {
	x, y, w, h float64 // key units (1u = one alpha key)
	label      string
	vk         int
}

// row helper: lays keys left to right from x0, skipping gaps given as vk -1
func row(y, x0 float64, keys ...any) []keyDef {
	var out []keyDef
	x := x0
	for i := 0; i+2 < len(keys); i += 3 {
		l, w := keys[i].(string), keys[i+1].(float64)
		var vk int
		switch v := keys[i+2].(type) {
		case int:
			vk = v
		case rune:
			vk = int(v)
		}
		if vk >= 0 {
			out = append(out, keyDef{x, y, w, 1, l, vk})
		}
		x += w
	}
	return out
}

func mainBlock(y0 float64, escInRow0 bool) []keyDef {
	first, fvk := "`", 0xC0
	if escInRow0 {
		first, fvk = "Esc", 0x1B
	}
	var k []keyDef
	k = append(k, row(y0, 0, first, 1.0, fvk, "1", 1.0, '1', "2", 1.0, '2', "3", 1.0, '3', "4", 1.0, '4', "5", 1.0, '5', "6", 1.0, '6',
		"7", 1.0, '7', "8", 1.0, '8', "9", 1.0, '9', "0", 1.0, '0', "-", 1.0, 0xBD, "=", 1.0, 0xBB, "Back", 2.0, 0x08)...)
	k = append(k, row(y0+1, 0, "Tab", 1.5, 0x09, "Q", 1.0, 'Q', "W", 1.0, 'W', "E", 1.0, 'E', "R", 1.0, 'R', "T", 1.0, 'T', "Y", 1.0, 'Y',
		"U", 1.0, 'U', "I", 1.0, 'I', "O", 1.0, 'O', "P", 1.0, 'P', "[", 1.0, 0xDB, "]", 1.0, 0xDD, "\\", 1.5, 0xDC)...)
	k = append(k, row(y0+2, 0, "Caps", 1.75, 0x14, "A", 1.0, 'A', "S", 1.0, 'S', "D", 1.0, 'D', "F", 1.0, 'F', "G", 1.0, 'G', "H", 1.0, 'H',
		"J", 1.0, 'J', "K", 1.0, 'K', "L", 1.0, 'L', ";", 1.0, 0xBA, "'", 1.0, 0xDE, "Enter", 2.25, 0x0D)...)
	k = append(k, row(y0+3, 0, "Shift", 2.25, 0xA0, "Z", 1.0, 'Z', "X", 1.0, 'X', "C", 1.0, 'C', "V", 1.0, 'V', "B", 1.0, 'B', "N", 1.0, 'N',
		"M", 1.0, 'M', ",", 1.0, 0xBC, ".", 1.0, 0xBE, "/", 1.0, 0xBF, "Shift", 2.75, 0xA1)...)
	k = append(k, row(y0+4, 0, "Ctrl", 1.25, 0xA2, "Win", 1.25, 0x5B, "Alt", 1.25, 0xA4, "", 6.25, 0x20,
		"Alt", 1.25, 0xA5, "Win", 1.25, 0x5C, "Menu", 1.25, 0x5D, "Ctrl", 1.25, 0xA3)...)
	return k
}

// returns keys and the layout size in units
func keyboardLayout(name string) ([]keyDef, float64, float64) {
	switch name {
	case "60":
		return mainBlock(0, true), 15, 5
	case "tkl":
		k := row(0, 0, "Esc", 1.0, 0x1B, "", 1.0, -1, "F1", 1.0, 0x70, "F2", 1.0, 0x71, "F3", 1.0, 0x72, "F4", 1.0, 0x73, "", 0.5, -1,
			"F5", 1.0, 0x74, "F6", 1.0, 0x75, "F7", 1.0, 0x76, "F8", 1.0, 0x77, "", 0.5, -1,
			"F9", 1.0, 0x78, "F10", 1.0, 0x79, "F11", 1.0, 0x7A, "F12", 1.0, 0x7B, "", 0.25, -1,
			"PrtSc", 1.0, 0x2C, "ScrLk", 1.0, 0x91, "Pause", 1.0, 0x13)
		k = append(k, mainBlock(1.5, false)...)
		nx := 15.25
		k = append(k, row(1.5, nx, "Ins", 1.0, 0x2D, "Home", 1.0, 0x24, "PgUp", 1.0, 0x21)...)
		k = append(k, row(2.5, nx, "Del", 1.0, 0x2E, "End", 1.0, 0x23, "PgDn", 1.0, 0x22)...)
		k = append(k, keyDef{nx + 1, 4.5, 1, 1, "↑", 0x26})
		k = append(k, row(5.5, nx, "←", 1.0, 0x25, "↓", 1.0, 0x28, "→", 1.0, 0x27)...)
		return k, 18.25, 6.5
	}
	return nil, 0, 0
}

// ---------- drawing helpers (premultiplied BGRA "over")
func blendPx(dst []byte, i int, R, G, B, A float64) {
	inv := 1 - A
	dst[i] = clamp8(B*A + float64(dst[i])*inv)
	dst[i+1] = clamp8(G*A + float64(dst[i+1])*inv)
	dst[i+2] = clamp8(R*A + float64(dst[i+2])*inv)
	dst[i+3] = clamp8(255*A + float64(dst[i+3])*inv)
}

// fillRR fills an anti-aliased rounded rect; col gets (u,v) in 0..1 and returns colour
func fillRR(dst []byte, W, H int, x, y, w, h, rad float64, col func(u, v float64) (float64, float64, float64, float64)) {
	for py := int(math.Floor(y)); py < int(math.Ceil(y+h)); py++ {
		if py < 0 || py >= H {
			continue
		}
		for px := int(math.Floor(x)); px < int(math.Ceil(x+w)); px++ {
			if px < 0 || px >= W {
				continue
			}
			d := rrDist(float64(px)+0.5, float64(py)+0.5, x, y, w, h, rad)
			c := math.Max(0, math.Min(1, 0.5-d))
			if c <= 0 {
				continue
			}
			R, G, B, A := col((float64(px)-x)/w, (float64(py)-y)/h)
			blendPx(dst, (py*W+px)*4, R, G, B, A*c)
		}
	}
}

// ---------- keyboard
func (r *Renderer) layoutKeyboard() (kbW, kbH int) {
	r.Keys = nil
	defs, uw, uh := keyboardLayout(r.cfg.Keyboard)
	if defs == nil {
		return 0, 0
	}
	u := float64(r.padW) / 20
	r.kbU = u
	pad := u * 0.45
	kbW, kbH = int(uw*u+2*pad), int(uh*u+2*pad)
	for _, d := range defs {
		r.Keys = append(r.Keys, KeyRect{d.x*u + pad, d.y*u + pad, d.w * u, d.h * u, d.label, d.vk})
	}
	return
}

// called after the pad position is known: moves key rects into window space
func (r *Renderer) placeKeyboard() {
	for i := range r.Keys {
		r.Keys[i].X += float64(r.kbX)
		r.Keys[i].Y += float64(r.kbY)
	}
}

func (r *Renderer) drawKeyboardBase(b []byte) {
	if len(r.Keys) == 0 {
		return
	}
	u := r.kbU
	x, y, w, h := float64(r.kbX), float64(r.kbY), float64(r.kbW), float64(r.kbH)
	// drop shadow
	if r.cfg.BG != "green" {
		fillRR(b, r.W, r.H, x+2, y+u*0.25, w, h, u*0.35, func(_, v float64) (float64, float64, float64, float64) { return 0, 0, 0, 0.35 })
	}
	// case
	fillRR(b, r.W, r.H, x, y, w, h, u*0.3, func(_, v float64) (float64, float64, float64, float64) {
		l := 30 - 10*v
		return l, l, l + 3, 1
	})
	fillRR(b, r.W, r.H, x+u*0.12, y+u*0.12, w-u*0.24, h-u*0.24, u*0.2, func(_, _ float64) (float64, float64, float64, float64) { return 12, 12, 14, 1 })
	for _, k := range r.Keys {
		r.drawKey(b, k, false)
	}
}

func (r *Renderer) drawKey(b []byte, k KeyRect, down bool) {
	u := r.kbU
	g := u * 0.05
	x, y, w, h := k.X+g, k.Y+g, k.W-2*g, k.H-2*g
	// skirt
	fillRR(b, r.W, r.H, x, y, w, h, u*0.12, func(_, _ float64) (float64, float64, float64, float64) {
		if down {
			return 170, 70, 10, 1
		}
		return 22, 23, 26, 1
	})
	// top surface, slightly toward the back (top-down camera sees the dish offset)
	in := u * 0.1
	fillRR(b, r.W, r.H, x+in, y+in*0.6, w-2*in, h-in*1.9, u*0.09, func(uu, vv float64) (float64, float64, float64, float64) {
		if down {
			return 255 - 20*vv, 132 - 20*vv, 30, 1
		}
		l := 50 - 12*vv
		return l, l + 1, l + 5, 1
	})
}

// ---------- bungee + cable
func (r *Renderer) bungeePos() (bx, by, s float64) {
	s = float64(r.sw) // scale from mouse width
	bx = float64(r.padX) + float64(r.padW)*0.5
	by = float64(r.padY) + s*0.42
	return
}

func (r *Renderer) drawCable(dst []byte, mx, my float64) {
	bx, by, s := r.bungeePos()
	// arm tip where the cable leaves the bungee
	sx, sy := bx, by+s*0.95
	ex, ey := mx, my-float64(r.sh)/2+float64(r.sh)*0.01
	L := math.Hypot(ex-sx, ey-sy)
	p1x, p1y := sx, sy+L*0.45
	p2x, p2y := ex, ey-L*0.45
	width := math.Max(2.2, s*0.045)
	const n = 48
	px, py := sx, sy
	if cap(r.cov) < r.W*r.H {
		r.cov = make([]float32, r.W*r.H)
	}
	cov := r.cov[:r.W*r.H]
	minX, minY, maxX, maxY := r.W, r.H, 0, 0
	for i := 1; i <= n; i++ {
		t := float64(i) / n
		it := 1 - t
		qx := it*it*it*sx + 3*it*it*t*p1x + 3*it*t*t*p2x + t*t*t*ex
		qy := it*it*it*sy + 3*it*it*t*p1y + 3*it*t*t*p2y + t*t*t*ey
		x0 := max(0, int(math.Min(px, qx)-width-1))
		x1 := min(r.W-1, int(math.Max(px, qx)+width+1))
		y0 := max(0, int(math.Min(py, qy)-width-1))
		y1 := min(r.H-1, int(math.Max(py, qy)+width+1))
		minX, minY, maxX, maxY = min(minX, x0), min(minY, y0), max(maxX, x1), max(maxY, y1)
		dx, dy := qx-px, qy-py
		ll := dx*dx + dy*dy
		for yy := y0; yy <= y1; yy++ {
			for xx := x0; xx <= x1; xx++ {
				fx, fy := float64(xx)+0.5, float64(yy)+0.5
				tt := 0.0
				if ll > 0 {
					tt = math.Max(0, math.Min(1, ((fx-px)*dx+(fy-py)*dy)/ll))
				}
				d := math.Hypot(fx-(px+tt*dx), fy-(py+tt*dy))
				c := float32(math.Max(0, math.Min(1, width/2+0.5-d)))
				if j := yy*r.W + xx; c > cov[j] {
					cov[j] = c
				}
			}
		}
		px, py = qx, qy
	}
	for yy := minY; yy <= maxY && minX <= maxX; yy++ {
		for xx := minX; xx <= maxX; xx++ {
			j := yy*r.W + xx
			c := float64(cov[j])
			if c == 0 {
				continue
			}
			cov[j] = 0
			// soft shadow first, then the braided cable
			blendPx(dst, j*4, 18, 18, 20, c)
		}
	}
}

func (r *Renderer) drawBungee(dst []byte) {
	bx, by, s := r.bungeePos()
	W, H := r.W, r.H
	// weighted base
	fillRR(dst, W, H, bx-s*0.42+3, by-s*0.32+5, s*0.84, s*0.64, s*0.2, func(_, _ float64) (float64, float64, float64, float64) { return 0, 0, 0, 0.35 })
	fillRR(dst, W, H, bx-s*0.42, by-s*0.32, s*0.84, s*0.64, s*0.2, func(u, v float64) (float64, float64, float64, float64) {
		l := 44 - 22*math.Hypot(u-0.35, v-0.3)
		return l, l, l + 4, 1
	})
	// rubber foot ring
	fillRR(dst, W, H, bx-s*0.36, by-s*0.26, s*0.72, s*0.52, s*0.16, func(_, _ float64) (float64, float64, float64, float64) { return 26, 26, 29, 1 })
	// spring arm toward the mouse
	fillRR(dst, W, H, bx-s*0.05, by, s*0.1, s*0.88, s*0.05, func(u, _ float64) (float64, float64, float64, float64) {
		l := 70 - 40*math.Abs(u-0.4)
		return l, l, l + 4, 1
	})
	// clip at the tip
	fillRR(dst, W, H, bx-s*0.09, by+s*0.82, s*0.18, s*0.16, s*0.06, func(_, v float64) (float64, float64, float64, float64) {
		l := 60 - 20*v
		return l, l, l + 3, 1
	})
	// accent dot
	fillRR(dst, W, H, bx-s*0.04, by-s*0.04, s*0.08, s*0.08, s*0.04, func(_, _ float64) (float64, float64, float64, float64) { return 255, 122, 26, 1 })
}

// pressed keys + legends (legends are white on idle keys, dark on pressed keys)
func (r *Renderer) drawKeysLive(dst []byte) {
	for _, k := range r.Keys {
		down := k.VK >= 0 && k.VK < 256 && r.KeyDown[k.VK]
		if down {
			r.drawKey(dst, k, true)
		}
		if r.LabelMask == nil {
			continue
		}
		cR, cG, cB := 200.0, 202.0, 208.0
		if down {
			cR, cG, cB = 30, 14, 4
		}
		for y := int(k.Y); y < int(k.Y+k.H) && y < r.H; y++ {
			for x := int(k.X); x < int(k.X+k.W) && x < r.W; x++ {
				if x < 0 || y < 0 {
					continue
				}
				c := float64(r.LabelMask[y*r.W+x]) / 255
				if c > 0 {
					blendPx(dst, (y*r.W+x)*4, cR, cG, cB, c)
				}
			}
		}
	}
}
