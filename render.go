package main

// Software renderer: everything is drawn into a premultiplied BGRA buffer
// that the Windows layer hands to UpdateLayeredWindow (per-pixel alpha).

import (
	"bytes"
	"image"
	"image/draw"
	_ "image/png"
	"math"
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
	// calibration: the range (in raw counts) your mouse actually travels while playing
	RangeX     float64            `json:"range_x_counts"`
	RangeY     float64            `json:"range_y_counts"`
	Calibrated bool               `json:"calibrated"`
	Mouse      string             `json:"mouse"`
	Pad        string             `json:"pad"`
	MouseLens  map[string]float64 `json:"mouse_lengths_mm"`
	Keyboard   string             `json:"keyboard"` // off | 60 | tkl
	Bungee     bool               `json:"bungee"`
	HandOff    bool               `json:"hand_off"`
	FixedPad   bool               `json:"fixed_pad"` // false = endless scrolling pad
	Zone       float64            `json:"endless_zone"`
	HandTone   string             `json:"hand_tone"`
	HandScale  float64            `json:"hand_scale"`
	HandX      float64            `json:"hand_x"`
	HandY      float64            `json:"hand_y"`
	ReturnMs   int                `json:"return_to_centre_ms"`
	IdleMs     int                `json:"idle_before_return_ms"`
	X          int                `json:"x"`
	Y          int                `json:"y"`
	Placed     bool               `json:"placed"`
}

func defaultConfig() Config {
	return Config{DPI: 800, PadW: 490, PadH: 420, MouseL: 120.6, PadPx: 900, BG: "transparent", Smooth: 0.2, MScale: 1, Mouse: "aerox3", Pad: "orange"}
}

const margin = 26

// counts are read as if from an 800 DPI sensor; /dpi then scales speed from there
const refDPI = 800.0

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
	padImg                 *image.NRGBA
	padRGB                 [3]float64
	pxPerCount             float64
	sp                     int // shadow padding
	regions                [5][4]float64
	Keys                   []KeyRect
	KeyDown                [256]bool
	LabelMask              []byte // keycap legends, baked by the platform layer (GDI)
	kbU                    float64
	kbX, kbY, kbW, kbH     int
	cov                    []float32
	hand                   *handLayer
	// endless pad: a tileable texture scrolled under the mouse
	padTex           []byte // padW*padH BGRA, opaque
	rowA, rowB       []int  // per pad row: interior x-range that scrolls (inside the stitched edge)
	ScrollX, ScrollY float64
	HandImg          *image.NRGBA // photo hand skin (nil = drawn hand)
}

// button highlight regions in normalised sprite coords: x0,y0,x1,y1
// 0=left 1=wheel 2=right 3=back(side) 4=forward(side)
var defaultRegions = [5][4]float64{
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
	r := &Renderer{src: src, padRGB: [3]float64{253, 134, 15}, regions: defaultRegions}
	r.Layout(cfg)
	return r
}

func (r *Renderer) Layout(cfg Config) {
	r.cfg = cfg
	aspect := cfg.PadW / cfg.PadH
	if r.padImg != nil {
		aspect = float64(r.padImg.Bounds().Dx()) / float64(r.padImg.Bounds().Dy())
	}
	r.padW = cfg.PadPx
	r.padH = int(math.Round(float64(cfg.PadPx) / aspect))
	r.kbW, r.kbH = r.layoutKeyboard()
	gap := 0
	if r.kbW > 0 {
		gap = int(r.kbU * 1.2)
	}
	inner := max(r.padH, r.kbH)
	r.padX, r.padY = margin+r.kbW+gap, margin+(inner-r.padH)/2
	r.kbX, r.kbY = margin, margin+(inner-r.kbH)*6/10
	r.placeKeyboard()
	r.W, r.H = r.padX+r.padW+margin, inner+2*margin
	r.LabelMask = nil
	r.pxPerMM = float64(r.padW) / cfg.PadW
	r.pxPerCount = r.pxPerMM * 25.4 / refDPI
	if cfg.Calibrated && cfg.RangeX > 0 && cfg.RangeY > 0 {
		// Your play area = the range your mouse centre travels + the mouse itself.
		// Fit that area to the pad, so the mouse is drawn at the size it really
		// is compared with how much room you use.
		lenC := cfg.MouseL / 25.4 * refDPI
		sb := r.src.Bounds()
		widC := lenC * float64(sb.Dx()) / float64(sb.Dy())
		inner := 0.94
		kx := float64(r.padW) * inner / (cfg.RangeX + widC)
		ky := float64(r.padH) * inner / (cfg.RangeY + lenC)
		r.pxPerCount = math.Min(kx, ky)
		r.pxPerMM = r.pxPerCount * refDPI / 25.4
	}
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
				var pr, pg, pb float64
				if r.padImg != nil {
					ib := r.padImg.Bounds()
					ir, ig, ibb, ia := bilinear(r.padImg, u*float64(ib.Dx())-0.5, v*float64(ib.Dy())-0.5)
					if ia > 0 {
						pr, pg, pb = ir*255/ia, ig*255/ia, ibb*255/ia
					}
					if d > -3 {
						e := (d + 3) / 3
						pr, pg, pb = pr*(1-0.25*e), pg*(1-0.25*e), pb*(1-0.25*e)
					}
				} else {
					// cloth: base colour from the reference pad, light falloff, weave + noise
					l := 1.0 + 0.06*(1-math.Hypot(u-0.45, v-0.4)*1.6)
					n := hash(x, y)*5 + hash(x/2, y/2)*3
					weave := 0.0
					if (x+y)%3 == 0 {
						weave -= 3
					}
					if (x-y+3000)%3 == 0 {
						weave += 2
					}
					c := r.padRGB
					pr, pg, pb = c[0]*l+n+weave, c[1]*l+n*0.7+weave, c[2]*l+n*0.3
					// stitched edge
					if d > -4 {
						e := (d + 4) / 4
						pr, pg, pb = pr*(1-0.22*e), pg*(1-0.3*e), pb*(1-0.4*e)
					}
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
	r.drawKeyboardBase(b)
	r.base = b
	r.buildPadTex(rad)
}

// buildPadTex makes a seamless pad texture plus, per row, the span inside the stitched edge.
func (r *Renderer) buildPadTex(rad float64) {
	w, h := r.padW, r.padH
	t := make([]byte, w*h*4)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var pr, pg, pb float64
			if r.padImg != nil {
				ib := r.padImg.Bounds()
				ir, ig, ibb, ia := bilinear(r.padImg, (float64(x)+.5)/float64(w)*float64(ib.Dx())-0.5, (float64(y)+.5)/float64(h)*float64(ib.Dy())-0.5)
				if ia > 0 {
					pr, pg, pb = ir*255/ia, ig*255/ia, ibb*255/ia
				}
			} else {
				n := hash(x, y)*5 + hash(x/2, y/2)*3
				weave := 0.0
				if (x+y)%3 == 0 {
					weave -= 3
				}
				if (x-y+3000)%3 == 0 {
					weave += 2
				}
				c := r.padRGB
				pr, pg, pb = c[0]+n+weave, c[1]+n*0.7+weave, c[2]+n*0.3
			}
			i := (y*w + x) * 4
			t[i], t[i+1], t[i+2], t[i+3] = clamp8(pb), clamp8(pg), clamp8(pr), 255
		}
	}
	r.padTex = t
	r.rowA, r.rowB = make([]int, h), make([]int, h)
	inset := 4.5
	for y := 0; y < h; y++ {
		a, b := w, 0
		for x := 0; x < w; x++ {
			if rrDist(float64(x)+.5, float64(y)+.5, 0, 0, float64(w), float64(h), rad) < -inset {
				a = min(a, x)
				b = x + 1
			}
		}
		r.rowA[y], r.rowB[y] = a, b
	}
}

// blitPad copies the scrolled texture into the pad's interior (edges and corners stay put).
func (r *Renderer) blitPad(dst []byte) {
	w, h := r.padW, r.padH
	sx := ((int(math.Round(r.ScrollX)) % w) + w) % w
	sy := ((int(math.Round(r.ScrollY)) % h) + h) % h
	for y := 0; y < h; y++ {
		a, b := r.rowA[y], r.rowB[y]
		if a >= b {
			continue
		}
		ty := (y + sy) % h
		drow := ((r.padY+y)*r.W + r.padX) * 4
		trow := ty * w * 4
		x := a
		for x < b {
			tx := (x + sx) % w
			n := min(b-x, w-tx) // copy until the texture wraps
			copy(dst[drow+x*4:drow+(x+n)*4], r.padTex[trow+tx*4:trow+(tx+n)*4])
			x += n
		}
	}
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
	r.hand = nil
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
	rad := int(math.Max(3, float64(sh)*0.035))
	p := 2 * rad
	r.sp = p
	W2, H2 := sw+2*p, sh+2*p
	a := make([]float64, W2*H2)
	for y := 0; y < sh; y++ {
		for x := 0; x < sw; x++ {
			a[(y+p)*W2+x+p] = float64(sp[(y*sw+x)*4+3])
		}
	}
	a = boxBlur(a, W2, H2, rad)
	a = boxBlur(a, W2, H2, rad)
	r.shadow = make([]byte, W2*H2)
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
// lift (0-1) raises the mouse off the pad: the shadow grows, softens and drifts.
func (r *Renderer) Frame(dst []byte, mx, my float64, pressed [5]bool, wheelGlow, lift float64) {
	copy(dst, r.base)
	if !r.cfg.FixedPad && r.padTex != nil {
		r.blitPad(dst)
	}
	cx := float64(r.padX) + float64(r.padW)/2 + mx
	cy := float64(r.padY) + float64(r.padH)/2 + my
	r.drawKeysLive(dst)
	if r.cfg.Bungee {
		r.drawCable(dst, cx, cy)
		r.drawBungee(dst)
	}
	ox := int(math.Round(cx - float64(r.sw)/2))
	oy := int(math.Round(cy - float64(r.sh)/2))
	W := r.W
	// shadow, offset down-right a touch (light from top-left)
	soff := int(math.Max(3, float64(r.sh)*0.035) * (1 + 2.2*lift))
	sfade := uint32(255 * (1 - 0.45*lift))
	W2 := r.sw + 2*r.sp
	for y := 0; y < r.sh+2*r.sp; y++ {
		dy := oy + y + soff - r.sp
		if dy < 0 || dy >= r.H {
			continue
		}
		for x := 0; x < W2; x++ {
			dx := ox + x + soff/2 - r.sp
			if dx < 0 || dx >= W {
				continue
			}
			s := uint32(r.shadow[y*W2+x]) * sfade / 255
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
			g := r.regions[b]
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
	// hand: a photo from skins/hands, or the drawn one only if picked on purpose
	if !r.cfg.HandOff && (r.HandImg != nil || r.cfg.HandTone == "drawn" || handTones[r.cfg.HandTone] != [3]float64{}) {
		r.drawHand(dst, ox, oy, pressed)
	}
}

// SetPad picks a generated cloth colour or an image skin.
func (r *Renderer) SetPad(rgb [3]float64, img *image.NRGBA) { r.padRGB, r.padImg = rgb, img }

// Panel draws a translucent dark rounded panel (for the console / overlays).
func (r *Renderer) Panel(dst []byte, x, y, w, h int, alpha float64) {
	rad := 10.0
	for yy := 0; yy < h; yy++ {
		for xx := 0; xx < w; xx++ {
			d := rrDist(float64(xx)+0.5, float64(yy)+0.5, 0, 0, float64(w), float64(h), rad)
			c := math.Max(0, math.Min(1, 0.5-d)) * alpha
			px, py := x+xx, y+yy
			if c <= 0 || px < 0 || py < 0 || px >= r.W || py >= r.H {
				continue
			}
			i := (py*r.W + px) * 4
			inv := 1 - c
			dst[i] = clamp8(14*c + float64(dst[i])*inv)
			dst[i+1] = clamp8(12*c + float64(dst[i+1])*inv)
			dst[i+2] = clamp8(12*c + float64(dst[i+2])*inv)
			dst[i+3] = clamp8(255*c + float64(dst[i+3])*inv)
		}
	}
}

// Ink composites a BGRA text mask (white-on-black, window-sized) in a colour.
func (r *Renderer) Ink(dst, mask []byte, x0, y0, w, h int, R, G, B float64) {
	for y := y0; y < y0+h && y < r.H; y++ {
		for x := x0; x < x0+w && x < r.W; x++ {
			if x < 0 || y < 0 {
				continue
			}
			c := float64(mask[(y*r.W+x)*4+1]) / 255
			if c == 0 {
				continue
			}
			i := (y*r.W + x) * 4
			inv := 1 - c
			dst[i] = clamp8(B*c + float64(dst[i])*inv)
			dst[i+1] = clamp8(G*c + float64(dst[i+1])*inv)
			dst[i+2] = clamp8(R*c + float64(dst[i+2])*inv)
			dst[i+3] = clamp8(255*c + float64(dst[i+3])*inv)
		}
	}
}

// SetRegions picks the click-highlight areas for a mouse skin.
func (r *Renderer) SetRegions(name string) {
	if g, ok := knownRegions[name]; ok {
		r.regions = g
	} else {
		r.regions = defaultRegions
	}
}
