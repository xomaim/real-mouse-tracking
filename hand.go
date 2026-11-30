package main

// Claw-grip hand drawn over the mouse, seen from above. Built once per
// (size, tone, pressed fingers) into a small layer, then stamped each frame.

import (
	"math"
	"strconv"
	"strings"
)

var handTones = map[string][3]float64{
	"light": {243, 205, 176}, "medium": {224, 172, 131}, "tan": {198, 138, 94},
	"brown": {141, 90, 59}, "dark": {92, 58, 38}, "glove": {31, 32, 36},
}

func toneRGB(t string) [3]float64 {
	if c, ok := handTones[t]; ok {
		return c
	}
	if strings.HasPrefix(t, "#") && len(t) == 7 {
		if v, err := strconv.ParseUint(t[1:], 16, 32); err == nil {
			return [3]float64{float64(v >> 16 & 255), float64(v >> 8 & 255), float64(v & 255)}
		}
	}
	return handTones["medium"]
}

type handLayer struct {
	key    string
	buf    []byte // premultiplied BGRA
	w, h   int
	ox, oy int // layer origin relative to the sprite's top-left
}

type pt struct{ x, y float64 }

// hand units: x 0..170 (mouse spans 35..135), y 0..330 (mouse spans 0..180)
// photo hand: scaled once, placed relative to the mouse (HandScale = width in mouse-widths)
func (r *Renderer) photoHandLayer() *handLayer {
	sc := r.cfg.HandScale
	if sc <= 0 {
		sc = 1.8
	}
	key := "img" + strconv.Itoa(r.sw) + strconv.FormatFloat(sc, 'f', 3, 64) + strconv.FormatFloat(r.cfg.HandX, 'f', 3, 64) + strconv.FormatFloat(r.cfg.HandY, 'f', 3, 64) + r.cfg.HandTone
	if r.hand != nil && r.hand.key == key {
		return r.hand
	}
	src := r.HandImg
	b := src.Bounds()
	w := int(float64(r.sw) * sc)
	h := int(float64(w) * float64(b.Dy()) / float64(b.Dx()))
	l := &handLayer{key: key, w: w, h: h, buf: make([]byte, w*h*4)}
	l.ox = (r.sw-w)/2 + int(r.cfg.HandX*float64(r.sw))
	l.oy = int(float64(r.sh)*0.12 + r.cfg.HandY*float64(r.sw))
	sx, sy := float64(b.Dx())/float64(w), float64(b.Dy())/float64(h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			cr, cg, cb, ca := bilinear(src, (float64(x)+.5)*sx-.5+float64(b.Min.X), (float64(y)+.5)*sy-.5+float64(b.Min.Y))
			i := (y*w + x) * 4
			l.buf[i], l.buf[i+1], l.buf[i+2], l.buf[i+3] = clamp8(cb), clamp8(cg), clamp8(cr), clamp8(ca)
		}
	}
	r.hand = l
	return l
}

func (r *Renderer) handLayer(pressed [5]bool) *handLayer {
	if r.HandImg != nil {
		return r.photoHandLayer()
	}
	key := strconv.Itoa(r.sw) + "x" + strconv.Itoa(r.sh) + r.cfg.HandTone
	for _, b := range []int{0, 2, 3, 4} {
		if pressed[b] {
			key += strconv.Itoa(b)
		}
	}
	if r.hand != nil && r.hand.key == key {
		return r.hand
	}
	ux, uy := float64(r.sw)/100, float64(r.sh)/180
	pad := 6
	l := &handLayer{key: key, w: int(170*ux) + 2*pad, h: int(330*uy) + 2*pad}
	l.ox, l.oy = -int(35*ux)-pad, -pad
	l.buf = make([]byte, l.w*l.h*4)
	P := func(x, y float64) pt { return pt{x*ux + float64(pad), y*uy + float64(pad)} }
	U := (ux + uy) / 2
	sk := toneRGB(r.cfg.HandTone)
	dark := [3]float64{sk[0] * .7, sk[1] * .7, sk[2] * .7}
	lite := [3]float64{sk[0] + (255-sk[0])*.35, sk[1] + (255-sk[1])*.35, sk[2] + (255-sk[2])*.35}
	cov := make([]float32, l.w*l.h)

	stroke := func(ps []pt, width float64, c [3]float64, a float64) {
		strokeInto(l.buf, cov, l.w, l.h, ps, width, c, a)
	}
	finger := func(ps []pt, w float64, down bool) {
		if down { // pressing: fingertip pushes forward a touch and darkens
			for i := range ps {
				ps[i].y += 2.5 * uy
			}
		}
		c := sk
		if down {
			c = [3]float64{sk[0] * .9, sk[1] * .9, sk[2] * .9}
		}
		stroke(ps, w*U+2.5, dark, 1)
		stroke(ps, w*U, c, 1)
		hl := make([]pt, len(ps))
		for i, p := range ps {
			hl[i] = pt{p.x - 2.5*ux, p.y}
		}
		stroke(hl, w*U*.28, lite, .45)
		// joint creases across the finger
		for k := 1; k < len(ps); k++ {
			a, b := ps[k-1], ps[k]
			t := 0.18
			if k == len(ps)-1 {
				t = 0.55
			}
			mx, my := a.x+(b.x-a.x)*t, a.y+(b.y-a.y)*t
			ang := math.Atan2(b.y-a.y, b.x-a.x) + math.Pi/2
			h := w * U * .28
			stroke([]pt{{mx - math.Cos(ang)*h, my - math.Sin(ang)*h}, {mx + math.Cos(ang)*h, my + math.Sin(ang)*h}}, 1.3*U, dark, .4)
		}
		// nail
		a, b := ps[len(ps)-2], ps[len(ps)-1]
		ang := math.Atan2(b.y-a.y, b.x-a.x)
		nx, ny := b.x-math.Cos(ang)*w*U*.12, b.y-math.Sin(ang)*w*U*.12
		ellipseInto(l.buf, l.w, l.h, nx, ny, w*U*.3, w*U*.36, ang+math.Pi/2, lite, .9)
	}
	poly := func(xy ...float64) []pt {
		var o []pt
		for i := 0; i+1 < len(xy); i += 2 {
			o = append(o, P(xy[i], xy[i+1]))
		}
		return o
	}

	// forearm + wrist (under the palm)
	stroke(poly(98, 175, 99, 345), 70*U+2.5, dark, 1)
	stroke(poly(98, 175, 99, 345), 70*U, sk, 1)
	// thumb along the left side
	finger(poly(68, 170, 44, 143, 35, 112), 22, pressed[3] || pressed[4])
	// palm: wide, resting on the back of the mouse
	pc := P(99, 150)
	ellipseInto(l.buf, l.w, l.h, pc.x, pc.y, 52*ux+1.3, 47*uy+1.3, 0, dark, 1)
	ellipseShaded(l.buf, l.w, l.h, pc.x, pc.y, 52*ux, 47*uy, sk)
	// fingers side by side: pinky + ring curl on the right, middle + index arched onto the buttons
	finger(poly(136, 124, 143, 111, 145, 99), 17, false)
	finger(poly(119, 112, 129, 92, 133, 76), 21, false)
	finger(poly(97, 108, 101, 74, 104, 45), 23, pressed[2])
	finger(poly(74, 112, 67, 79, 62, 48), 23, pressed[0])
	r.hand = l
	return l
}

func (r *Renderer) drawHand(dst []byte, ox, oy int, pressed [5]bool) {
	l := r.handLayer(pressed)
	x0, y0 := ox+l.ox, oy+l.oy
	so := int(math.Max(4, float64(r.sh)*0.05))
	// shadow (offset alpha), then the hand
	for pass := 0; pass < 2; pass++ {
		dx0, dy0 := x0, y0
		if pass == 0 {
			dx0, dy0 = x0+so/2, y0+so
		}
		for y := 0; y < l.h; y++ {
			dy := dy0 + y
			if dy < 0 || dy >= r.H {
				continue
			}
			for x := 0; x < l.w; x++ {
				dx := dx0 + x
				if dx < 0 || dx >= r.W {
					continue
				}
				si := (y*l.w + x) * 4
				a := float64(l.buf[si+3]) / 255
				if a == 0 {
					continue
				}
				i := (dy*r.W + dx) * 4
				if pass == 0 {
					blendPx(dst, i, 0, 0, 0, a*0.3)
					continue
				}
				inv := 1 - a
				dst[i] = clamp8(float64(l.buf[si]) + float64(dst[i])*inv)
				dst[i+1] = clamp8(float64(l.buf[si+1]) + float64(dst[i+1])*inv)
				dst[i+2] = clamp8(float64(l.buf[si+2]) + float64(dst[i+2])*inv)
				dst[i+3] = clamp8(255*a + float64(dst[i+3])*inv)
			}
		}
	}
}

// strokeInto draws an anti-aliased round-capped polyline (one coverage pass, so joints don't double up)
func strokeInto(buf []byte, cov []float32, W, H int, ps []pt, width float64, c [3]float64, alpha float64) {
	if len(ps) < 2 {
		return
	}
	hw := width / 2
	minX, minY, maxX, maxY := W, H, -1, -1
	for i := 1; i < len(ps); i++ {
		a, b := ps[i-1], ps[i]
		x0 := max(0, int(math.Min(a.x, b.x)-hw-1))
		x1 := min(W-1, int(math.Max(a.x, b.x)+hw+1))
		y0 := max(0, int(math.Min(a.y, b.y)-hw-1))
		y1 := min(H-1, int(math.Max(a.y, b.y)+hw+1))
		minX, minY, maxX, maxY = min(minX, x0), min(minY, y0), max(maxX, x1), max(maxY, y1)
		dx, dy := b.x-a.x, b.y-a.y
		ll := dx*dx + dy*dy
		for y := y0; y <= y1; y++ {
			for x := x0; x <= x1; x++ {
				fx, fy := float64(x)+.5, float64(y)+.5
				t := 0.0
				if ll > 0 {
					t = math.Max(0, math.Min(1, ((fx-a.x)*dx+(fy-a.y)*dy)/ll))
				}
				d := math.Hypot(fx-(a.x+t*dx), fy-(a.y+t*dy))
				v := float32(math.Max(0, math.Min(1, hw+.5-d)))
				if j := y*W + x; v > cov[j] {
					cov[j] = v
				}
			}
		}
	}
	for y := minY; y <= maxY; y++ {
		for x := minX; x <= maxX; x++ {
			j := y*W + x
			if v := float64(cov[j]); v > 0 {
				blendPx(buf, j*4, c[0], c[1], c[2], v*alpha)
				cov[j] = 0
			}
		}
	}
}

func ellipseInto(buf []byte, W, H int, cx, cy, rx, ry, ang float64, c [3]float64, alpha float64) {
	ca, sa := math.Cos(ang), math.Sin(ang)
	R := math.Max(rx, ry) + 1
	for y := max(0, int(cy-R)); y <= min(H-1, int(cy+R)); y++ {
		for x := max(0, int(cx-R)); x <= min(W-1, int(cx+R)); x++ {
			fx, fy := float64(x)+.5-cx, float64(y)+.5-cy
			u, v := fx*ca+fy*sa, -fx*sa+fy*ca
			k := math.Hypot(u/rx, v/ry)
			d := (k - 1) * math.Min(rx, ry) // approx signed distance in px
			if c2 := math.Max(0, math.Min(1, .5-d)); c2 > 0 {
				blendPx(buf, (y*W+x)*4, c[0], c[1], c[2], c2*alpha)
			}
		}
	}
}

// palm: skin with a soft darker rim for roundness
func ellipseShaded(buf []byte, W, H int, cx, cy, rx, ry float64, c [3]float64) {
	R := math.Max(rx, ry) + 1
	for y := max(0, int(cy-R)); y <= min(H-1, int(cy+R)); y++ {
		for x := max(0, int(cx-R)); x <= min(W-1, int(cx+R)); x++ {
			u, v := (float64(x)+.5-cx)/rx, (float64(y)+.5-cy)/ry
			k := math.Hypot(u, v)
			cv := math.Max(0, math.Min(1, .5-(k-1)*math.Min(rx, ry)))
			if cv == 0 {
				continue
			}
			sh := 1.04 - 0.3*math.Pow(math.Min(1, math.Hypot(u+.05, v+.15)), 2.5)
			blendPx(buf, (y*W+x)*4, c[0]*sh, c[1]*sh, c[2]*sh, cv)
		}
	}
}
