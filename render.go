package main

// Software renderer: everything is drawn into a premultiplied BGRA buffer
// that the Windows layer hands to UpdateLayeredWindow (per-pixel alpha).

import (
	"bytes"
	"image"
	"image/draw"
	_ "image/png"
	"math"
	"strconv"
)

type Config struct {
	DPI     int     `json:"dpi"`
	PadW    float64 `json:"pad_w_mm"`
	PadH    float64 `json:"pad_h_mm"`
	MouseL  float64 `json:"mouse_length_mm"`
	PadPx   int     `json:"pad_px"`
	BG      string  `json:"background"` // transparent | green | black
	ShowDPI bool    `json:"show_dpi"`
	Topmost bool    `json:"topmost"`
	Smooth  float64 `json:"smoothing"`
	MScale  float64 `json:"mouse_scale"`
	X       int     `json:"x"`
	Y       int     `json:"y"`
	Placed  bool    `json:"placed"`
}

func defaultConfig() Config {
	return Config{DPI: 800, PadW: 490, PadH: 420, MouseL: 120.6, PadPx: 900, BG: "transparent", ShowDPI: true, Smooth: 0.25, MScale: 1.25}
}

const margin = 26

type Renderer struct {
	W, H                   int
	padX, padY, padW, padH int
	pxPerMM                float64
	base                   []byte
	src                    *image.NRGBA
	sprite                 []byte // premultiplied BGRA
	shadow                 []byte // alpha only
	sw, sh                 int
	cfg                    Config
}

// button highlight regions in normalised sprite coords: x0,y0,x1,y1
// 0=left 1=wheel 2=right 3=back(side) 4=forward(side)
var regions = [5][4]float64{
	{0.07, 0.03, 0.49, 0.40},
	{0.42, 0.09, 0.58, 0.26},
	{0.51, 0.03, 0.93, 0.40},
	{0.00, 0.40, 0.12, 0.52},
	{0.00, 0.28, 0.12, 0.40},
}

func loadMouseImage(data []byte) *image.NRGBA {
	if len(data) == 0 {
		return fallbackMouse()
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return fallbackMouse()
	}
	n := image.NewNRGBA(img.Bounds())
	draw.Draw(n, n.Bounds(), img, img.Bounds().Min, draw.Src)
	return n
}

// plain dark mouse silhouette used when no mouse.png is supplied
func fallbackMouse() *image.NRGBA {
	w, h := 200, 350
	m := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			fx := (float64(x) - 100) / 96
			fy := float64(y) / float64(h)
			// egg-ish outline: narrower at front
			half := 0.82 + 0.18*math.Sin(math.Pi*math.Min(1, fy*1.4))
			edge := math.Abs(fx) / half
			top := math.Hypot(fx/half, (fy-0.28)/0.28)
			bot := math.Hypot(fx/half, (fy-0.75)/0.25)
			in := edge < 1 && (fy > 0.28 || top < 1) && (fy < 0.75 || bot < 1)
			if !in {
				continue
			}
			c := 24 + int(30*(1-math.Abs(fx))*(1-fy))
			if (x == 99 || x == 100) && fy < 0.33 {
				c = 6
			}
			if fy > 0.326 && fy < 0.334 && math.Abs(fx) > 0.1 {
				c = 8
			}
			i := m.PixOffset(x, y)
			m.Pix[i], m.Pix[i+1], m.Pix[i+2], m.Pix[i+3] = uint8(c), uint8(c), uint8(c+3), 255
		}
	}
	return m
}

func NewRenderer(cfg Config, src *image.NRGBA) *Renderer {
	r := &Renderer{src: src}
	r.Layout(cfg)
	return r
}

func (r *Renderer) Layout(cfg Config) {
	r.cfg = cfg
	r.padW = cfg.PadPx
	r.padH = int(math.Round(float64(cfg.PadPx) * cfg.PadH / cfg.PadW))
	r.padX, r.padY = margin, margin
	r.W, r.H = r.padW+2*margin, r.padH+2*margin
	r.pxPerMM = float64(r.padW) / cfg.PadW
	r.buildBase()
	r.buildSprite()
}

func hash(x, y int) float64 {
	h := uint32(x)*374761393 + uint32(y)*668265263
	h = (h ^ (h >> 13)) * 1274126177
	return float64(h&0xffff)/65535*2 - 1
}

// signed distance to rounded rect (negative inside)
func rrDist(px, py, x, y, w, h, rad float64) float64 {
	cx, cy := x+w/2, y+h/2
	qx := math.Abs(px-cx) - (w/2 - rad)
	qy := math.Abs(py-cy) - (h/2 - rad)
	ox, oy := math.Max(qx, 0), math.Max(qy, 0)
	return math.Hypot(ox, oy) + math.Min(math.Max(qx, qy), 0) - rad
}

func clamp8(v float64) uint8 {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return uint8(v)
}

func (r *Renderer) buildBase() {
	W, H := r.W, r.H
	b := make([]byte, W*H*4)
	var bgR, bgG, bgB, bgA float64
	switch r.cfg.BG {
	case "green":
		bgR, bgG, bgB, bgA = 0, 255, 0, 255
	case "black":
		bgR, bgG, bgB, bgA = 10, 11, 13, 255
	}
	rad := math.Max(8, float64(r.padW)*0.018)
	px, py, pw, ph := float64(r.padX), float64(r.padY), float64(r.padW), float64(r.padH)
	for y := 0; y < H; y++ {
		for x := 0; x < W; x++ {
			fx, fy := float64(x)+0.5, float64(y)+0.5
			d := rrDist(fx, fy, px, py, pw, ph, rad)
			// background + soft drop shadow (not on green, keeps keying clean)
			R, G, B, A := bgR, bgG, bgB, bgA
			if r.cfg.BG != "green" && d > -1 {
				sd := rrDist(fx, fy-8, px, py, pw, ph, rad)
				s := math.Max(0, 1-math.Max(0, sd)/22) * 0.55
				s *= s
				// composite black shadow over bg
				R, G, B = R*(1-s), G*(1-s), B*(1-s)
				A = A + s*255*(1-A/255)
			}
			cov := math.Max(0, math.Min(1, 0.5-d))
			if cov > 0 {
				u, v := (fx-px)/pw, (fy-py)/ph
				// orange cloth: base colour from the reference pad, light falloff, weave + noise
				l := 1.0 + 0.06*(1-math.Hypot(u-0.45, v-0.4)*1.6)
				n := hash(x, y)*5 + hash(x/2, y/2)*3
				weave := 0.0
				if (x+y)%3 == 0 {
					weave -= 3
				}
				if (x-y+3000)%3 == 0 {
					weave += 2
				}
				pr, pg, pb := 253*l+n+weave, 134*l+n*0.7+weave, 15*l+n*0.3
				// stitched edge
				if d > -4 {
					e := (d + 4) / 4
					pr, pg, pb = pr*(1-0.22*e), pg*(1-0.3*e), pb*(1-0.4*e)
				}
				R = pr*cov + R*(1-cov)
				G = pg*cov + G*(1-cov)
				B = pb*cov + B*(1-cov)
				A = 255*cov + A*(1-cov)
			}
			i := (y*W + x) * 4
			a := A / 255
			// store premultiplied
			b[i], b[i+1], b[i+2], b[i+3] = clamp8(B*a), clamp8(G*a), clamp8(R*a), clamp8(A)
			if r.cfg.BG == "transparent" && cov == 0 {
				// shadow-only pixels: colour already black, premultiply gives 0 rgb
				b[i], b[i+1], b[i+2] = 0, 0, 0
			}
		}
	}
	r.base = b
}

func (r *Renderer) buildSprite() {
	src := r.src
	sb := src.Bounds()
	ms := r.cfg.MScale
	if ms <= 0 {
		ms = 1
	}
	sh := int(math.Round(r.cfg.MouseL * r.pxPerMM * ms))
	if sh < 20 {
		sh = 20
	}
	sw := int(math.Round(float64(sh) * float64(sb.Dx()) / float64(sb.Dy())))
	r.sw, r.sh = sw, sh
	sp := make([]byte, sw*sh*4)
	sx := float64(sb.Dx()) / float64(sw)
	sy := float64(sb.Dy()) / float64(sh)
	for y := 0; y < sh; y++ {
		for x := 0; x < sw; x++ {
			// box-filtered bilinear: average a few taps so downscales stay crisp, not aliased
			var ar, ag, ab, aa float64
			taps := 0
			for ty := 0; ty < 2; ty++ {
				for tx := 0; tx < 2; tx++ {
					fx := (float64(x)+0.25+0.5*float64(tx))*sx - 0.5
					fy := (float64(y)+0.25+0.5*float64(ty))*sy - 0.5
					cr, cg, cb, ca := bilinear(src, fx, fy)
					ar, ag, ab, aa = ar+cr, ag+cg, ab+cb, aa+ca
					taps++
				}
			}
			t := float64(taps)
			i := (y*sw + x) * 4
			sp[i], sp[i+1], sp[i+2], sp[i+3] = clamp8(ab/t), clamp8(ag/t), clamp8(ar/t), clamp8(aa/t)
		}
	}
	r.sprite = sp
	// shadow = blurred alpha
	a := make([]float64, sw*sh)
	for i := range a {
		a[i] = float64(sp[i*4+3])
	}
	rad := int(math.Max(3, float64(sh)*0.035))
	a = boxBlur(a, sw, sh, rad)
	a = boxBlur(a, sw, sh, rad)
	r.shadow = make([]byte, sw*sh)
	for i := range a {
		r.shadow[i] = clamp8(a[i] * 0.6)
	}
}

// returns premultiplied r,g,b,a
func bilinear(m *image.NRGBA, fx, fy float64) (float64, float64, float64, float64) {
	b := m.Bounds()
	x0, y0 := int(math.Floor(fx)), int(math.Floor(fy))
	tx, ty := fx-float64(x0), fy-float64(y0)
	var R, G, B, A float64
	for j := 0; j < 2; j++ {
		for i := 0; i < 2; i++ {
			x, y := x0+i, y0+j
			w := (1 - math.Abs(float64(i)-tx)) * (1 - math.Abs(float64(j)-ty))
			if x < b.Min.X || y < b.Min.Y || x >= b.Max.X || y >= b.Max.Y || w == 0 {
				continue
			}
			o := m.PixOffset(x, y)
			a := float64(m.Pix[o+3]) / 255
			R += float64(m.Pix[o]) * a * w
			G += float64(m.Pix[o+1]) * a * w
			B += float64(m.Pix[o+2]) * a * w
			A += a * 255 * w
		}
	}
	return R, G, B, A
}

func boxBlur(a []float64, w, h, r int) []float64 {
	tmp := make([]float64, len(a))
	out := make([]float64, len(a))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			s, n := 0.0, 0
			for k := -r; k <= r; k++ {
				if xx := x + k; xx >= 0 && xx < w {
					s += a[y*w+xx]
				}
				n++
			}
			tmp[y*w+x] = s / float64(n)
		}
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			s, n := 0.0, 0
			for k := -r; k <= r; k++ {
				if yy := y + k; yy >= 0 && yy < h {
					s += tmp[yy*w+x]
				}
				n++
			}
			out[y*w+x] = s / float64(n)
		}
	}
	return out
}

// Bounds for the mouse centre offset (px, relative to pad centre).
func (r *Renderer) Limits() (float64, float64) {
	return math.Max(0, float64(r.padW-r.sw)/2-6), math.Max(0, float64(r.padH-r.sh)/2-6)
}

// Frame draws everything into dst (len W*H*4).
func (r *Renderer) Frame(dst []byte, mx, my float64, pressed [5]bool, wheelGlow float64) {
	copy(dst, r.base)
	cx := float64(r.padX) + float64(r.padW)/2 + mx
	cy := float64(r.padY) + float64(r.padH)/2 + my
	ox := int(math.Round(cx - float64(r.sw)/2))
	oy := int(math.Round(cy - float64(r.sh)/2))
	W := r.W
	// shadow, offset down-right a touch (light from top-left)
	soff := int(math.Max(3, float64(r.sh)*0.035))
	for y := 0; y < r.sh; y++ {
		dy := oy + y + soff
		if dy < 0 || dy >= r.H {
			continue
		}
		for x := 0; x < r.sw; x++ {
			dx := ox + x + soff/2
			if dx < 0 || dx >= W {
				continue
			}
			s := uint32(r.shadow[y*r.sw+x])
			if s == 0 {
				continue
			}
			i := (dy*W + dx) * 4
			inv := 255 - s
			dst[i] = uint8(uint32(dst[i]) * inv / 255)
			dst[i+1] = uint8(uint32(dst[i+1]) * inv / 255)
			dst[i+2] = uint8(uint32(dst[i+2]) * inv / 255)
			dst[i+3] = uint8(s + uint32(dst[i+3])*inv/255)
		}
	}
	// highlight boxes in sprite px
	type box struct {
		x0, y0, x1, y1 int
		amt            float64
	}
	var hl []box
	for b := 0; b < 5; b++ {
		amt := 0.0
		if pressed[b] {
			amt = 0.28
		}
		if b == 1 && wheelGlow > amt {
			amt = wheelGlow * 0.45
		}
		if amt > 0 {
			g := regions[b]
			hl = append(hl, box{int(g[0] * float64(r.sw)), int(g[1] * float64(r.sh)), int(g[2] * float64(r.sw)), int(g[3] * float64(r.sh)), amt})
		}
	}
	for y := 0; y < r.sh; y++ {
		dy := oy + y
		if dy < 0 || dy >= r.H {
			continue
		}
		for x := 0; x < r.sw; x++ {
			dx := ox + x
			if dx < 0 || dx >= W {
				continue
			}
			si := (y*r.sw + x) * 4
			a := uint32(r.sprite[si+3])
			if a == 0 {
				continue
			}
			sb, sg, sr := float64(r.sprite[si]), float64(r.sprite[si+1]), float64(r.sprite[si+2])
			for _, h := range hl {
				// feathered box: fades out over f px at the edges
				f := 4.0
				e := math.Min(math.Min(float64(x-h.x0), float64(h.x1-1-x)), math.Min(float64(y-h.y0), float64(h.y1-1-y)))
				if e > -f {
					w := h.amt * math.Min(1, (e+f)/(2*f))
					af := float64(a)
					sb += (af - sb) * w
					sg += (af - sg) * w
					sr += (af - sr) * w
				}
			}
			i := (dy*W + dx) * 4
			inv := 255 - a
			dst[i] = clamp8(sb + float64(uint32(dst[i])*inv)/255)
			dst[i+1] = clamp8(sg + float64(uint32(dst[i+1])*inv)/255)
			dst[i+2] = clamp8(sr + float64(uint32(dst[i+2])*inv)/255)
			dst[i+3] = uint8(a + uint32(dst[i+3])*inv/255)
		}
	}
	if r.cfg.ShowDPI {
		r.badge(dst, strconv.Itoa(r.cfg.DPI)+" DPI")
	}
}

var font = map[rune][7]string{
	'0': {"01110", "10001", "10011", "10101", "11001", "10001", "01110"},
	'1': {"00100", "01100", "00100", "00100", "00100", "00100", "01110"},
	'2': {"01110", "10001", "00001", "00010", "00100", "01000", "11111"},
	'3': {"11110", "00001", "00001", "01110", "00001", "00001", "11110"},
	'4': {"00010", "00110", "01010", "10010", "11111", "00010", "00010"},
	'5': {"11111", "10000", "11110", "00001", "00001", "10001", "01110"},
	'6': {"00110", "01000", "10000", "11110", "10001", "10001", "01110"},
	'7': {"11111", "00001", "00010", "00100", "01000", "01000", "01000"},
	'8': {"01110", "10001", "10001", "01110", "10001", "10001", "01110"},
	'9': {"01110", "10001", "10001", "01111", "00001", "00010", "01100"},
	'D': {"11100", "10010", "10001", "10001", "10001", "10010", "11100"},
	'P': {"11110", "10001", "10001", "11110", "10000", "10000", "10000"},
	'I': {"01110", "00100", "00100", "00100", "00100", "00100", "01110"},
}

func (r *Renderer) badge(dst []byte, text string) {
	s := int(math.Max(2, math.Round(float64(r.padW)/320)))
	tw := len(text)*6*s - s
	th := 7 * s
	pad := 3 * s
	bx := r.padX + 4*s + 8
	by := r.padY + r.padH - th - 2*pad - 4*s - 8
	bw, bh := tw+2*pad, th+2*pad
	W := r.W
	put := func(x, y int, R, G, B, A float64) {
		if x < 0 || y < 0 || x >= W || y >= r.H {
			return
		}
		i := (y*W + x) * 4
		inv := 1 - A
		dst[i] = clamp8(B*A + float64(dst[i])*inv)
		dst[i+1] = clamp8(G*A + float64(dst[i+1])*inv)
		dst[i+2] = clamp8(R*A + float64(dst[i+2])*inv)
		dst[i+3] = clamp8(255*A + float64(dst[i+3])*inv)
	}
	rad := float64(bh) / 2
	for y := 0; y < bh; y++ {
		for x := 0; x < bw; x++ {
			d := rrDist(float64(x)+0.5, float64(y)+0.5, 0, 0, float64(bw), float64(bh), rad)
			c := math.Max(0, math.Min(1, 0.5-d))
			if c > 0 {
				put(bx+x, by+y, 12, 12, 14, 0.78*c)
			}
		}
	}
	cx := bx + pad
	for _, ch := range text {
		g, ok := font[ch]
		if ok {
			for gy := 0; gy < 7; gy++ {
				for gx := 0; gx < 5; gx++ {
					if g[gy][gx] == '1' {
						for yy := 0; yy < s; yy++ {
							for xx := 0; xx < s; xx++ {
								put(cx+gx*s+xx, by+pad+gy*s+yy, 255, 255, 255, 1)
							}
						}
					}
				}
			}
		}
		cx += 6 * s
	}
}
