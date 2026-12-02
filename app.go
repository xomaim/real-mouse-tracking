package main

// Platform-independent app state: tracking, calibration, skins and the F8 console.

import (
	"encoding/json"
	"fmt"
	"image"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

type Calib struct {
	start, until time.Time
	x, y         float64
	xs, ys       []float64
}

type App struct {
	cfg    Config
	dir    string
	rd     *Renderer
	tx, ty float64 // target offset from pad centre (px)
	rx, ry float64 // rendered offset

	Console bool
	Input   string
	Log     []string
	hist    []string
	histI   int

	lastMove time.Time
	// endless pad: wx/wy = where the mouse really is, camX/camY = where the view is
	wx, wy, swx, swy, camX, camY float64

	Toast      string
	ToastUntil time.Time
	Calib      *Calib

	// platform hooks
	Relayout   func()
	Quit       func()
	OpenFolder func(string)
	SetTop     func(bool)
}

var knownLengths = map[string]float64{"aerox3": 120.6, "wallhack-m001": 121, "g305": 116.6, "basic": 120}

// per-mouse click areas (see regions in render.go for the order)
var knownRegions = map[string][5][4]float64{
	"g305": {
		{0.08, 0.02, 0.48, 0.42},
		{0.42, 0.04, 0.58, 0.24},
		{0.52, 0.02, 0.92, 0.42},
		{0.00, 0.40, 0.10, 0.52},
		{0.00, 0.27, 0.10, 0.39},
	},
	"wallhack-m001": {
		{0.10, 0.00, 0.495, 0.47},
		{0.40, 0.08, 0.60, 0.30},
		{0.505, 0.00, 0.90, 0.47},
		{0.00, 0.45, 0.09, 0.60},
		{0.00, 0.30, 0.09, 0.44},
	},
}

func builtinList(kind string) []string {
	var out []string
	es, _ := builtinFS.ReadDir("builtin/" + kind)
	for _, e := range es {
		n := strings.ToLower(e.Name())
		out = append(out, strings.TrimSuffix(n, filepath.Ext(n)))
	}
	return out
}

func builtinFile(kind, name string) []byte {
	b, err := builtinFS.ReadFile("builtin/" + kind + "/" + name + ".png")
	if err != nil {
		return nil
	}
	return b
}

var padColors = map[string][3]float64{
	"orange": {253, 134, 15}, "black": {24, 24, 27}, "white": {232, 232, 228},
	"red": {205, 32, 38}, "blue": {32, 92, 220}, "purple": {118, 62, 200},
	"pink": {255, 112, 170}, "grey": {104, 106, 112}, "cyan": {20, 186, 208},
	"yellow": {250, 204, 24}, "green": {40, 170, 80},
}

func NewApp(dir string) *App {
	a := &App{dir: dir, cfg: defaultConfig()}
	if b, err := os.ReadFile(a.cfgPath()); err == nil {
		json.Unmarshal(b, &a.cfg)
	}
	c := &a.cfg
	if c.DPI < 50 {
		c.DPI = 800
	}
	if c.PadW < 100 || c.PadH < 100 {
		c.PadW, c.PadH = 490, 420
	}
	if c.PadPx < 300 {
		c.PadPx = 760
	}
	if c.MScale <= 0 {
		c.MScale = 1
	}
	// never auto-centre unless the user turns it on with /return <ms>
	if c.ReturnMs == 0 || c.ReturnMs == 2500 || c.ReturnMs == 600 {
		c.ReturnMs = -1
	}
	if c.IdleMs <= 0 {
		c.IdleMs = 300
	}
	if c.MouseLens == nil {
		c.MouseLens = map[string]float64{}
	}
	os.MkdirAll(filepath.Join(dir, "skins", "mice"), 0755)
	os.MkdirAll(filepath.Join(dir, "skins", "pads"), 0755)
	img, l := a.loadMouse(c.Mouse)
	c.MouseL = l
	a.rd = NewRenderer(*c, img)
	a.rd.SetRegions(c.Mouse)
	a.loadHand()
	a.applyPad()
	a.rd.Layout(*c)
	a.Log = []string{"Console ready. Type /help for commands. F8 or Esc closes."}
	if !c.Calibrated {
		a.StartCalib(15)
	}
	return a
}

func (a *App) cfgPath() string { return filepath.Join(a.dir, "config.json") }

func (a *App) Save() {
	b, _ := json.MarshalIndent(a.cfg, "", "  ")
	os.WriteFile(a.cfgPath(), b, 0644)
}

func (a *App) say(f string, v ...any) { a.Log = append(a.Log, fmt.Sprintf(f, v...)) }

func (a *App) toast(f string, v ...any) {
	a.Toast = fmt.Sprintf(f, v...)
	a.ToastUntil = time.Now().Add(5 * time.Second)
}

// ---------- skins
func listFiles(dir string) []string {
	var out []string
	es, _ := os.ReadDir(dir)
	for _, e := range es {
		n := strings.ToLower(e.Name())
		if ext := filepath.Ext(n); ext == ".png" || ext == ".jpg" || ext == ".jpeg" {
			out = append(out, strings.TrimSuffix(n, ext))
		}
	}
	return out
}

func findFile(dir, name string) string {
	es, _ := os.ReadDir(dir)
	for _, e := range es {
		n := strings.ToLower(e.Name())
		if strings.TrimSuffix(n, filepath.Ext(n)) == name {
			return filepath.Join(dir, e.Name())
		}
	}
	return ""
}

func (a *App) mice() []string {
	l := append(builtinList("mice"), "basic")
	for _, f := range listFiles(filepath.Join(a.dir, "skins", "mice")) {
		if !contains(l, f) {
			l = append(l, f)
		}
	}
	return l
}

func (a *App) pads() []string {
	l := []string{}
	for k := range padColors {
		l = append(l, k)
	}
	sort.Strings(l)
	l = append(l, builtinList("pads")...)
	for _, f := range listFiles(filepath.Join(a.dir, "skins", "pads")) {
		if !contains(l, f) {
			l = append(l, f)
		}
	}
	return l
}

func (a *App) loadMouse(name string) (*image.NRGBA, float64) {
	length := 120.0
	if v, ok := knownLengths[name]; ok {
		length = v
	}
	if v, ok := a.cfg.MouseLens[name]; ok && v > 0 {
		length = v
	}
	if p := findFile(filepath.Join(a.dir, "skins", "mice"), name); p != "" {
		if b, err := os.ReadFile(p); err == nil {
			return loadMouseImage(b), length
		}
	}
	if b := builtinFile("mice", name); b != nil {
		return loadMouseImage(b), length
	}
	return fallbackMouse(), length
}

func (a *App) applyPad() {
	name := a.cfg.Pad
	if c, ok := padColors[name]; ok {
		a.rd.SetPad(c, nil)
		return
	}
	if strings.HasPrefix(name, "#") && len(name) == 7 {
		v, err := strconv.ParseUint(name[1:], 16, 32)
		if err == nil {
			a.rd.SetPad([3]float64{float64(v >> 16 & 255), float64(v >> 8 & 255), float64(v & 255)}, nil)
			return
		}
	}
	if p := findFile(filepath.Join(a.dir, "skins", "pads"), name); p != "" {
		if b, err := os.ReadFile(p); err == nil {
			a.rd.SetPad(padColors["orange"], loadMouseImage(b))
			return
		}
	}
	if b := builtinFile("pads", name); b != nil {
		a.rd.SetPad(padColors["orange"], loadMouseImage(b))
		return
	}
	a.rd.SetPad(padColors["orange"], nil)
}

func (a *App) relayout() {
	a.rd.Layout(a.cfg)
	a.clamp()
	a.rx, a.ry = a.tx, a.ty
	a.Save()
	if a.Relayout != nil {
		a.Relayout()
	}
}

// ---------- tracking
func (a *App) clamp() {
	lx, ly := a.rd.Limits()
	a.tx = math.Max(-lx, math.Min(lx, a.tx))
	a.ty = math.Max(-ly, math.Min(ly, a.ty))
}

func (a *App) Move(dx, dy int32) {
	if c := a.Calib; c != nil {
		c.x += float64(dx)
		c.y += float64(dy)
		c.xs = append(c.xs, c.x)
		c.ys = append(c.ys, c.y)
	}
	a.lastMove = time.Now()
	k := a.rd.pxPerCount * float64(a.cfg.DPI) / refDPI // higher /dpi = faster
	a.wx += float64(dx) * k
	a.wy += float64(dy) * k
	a.tx += float64(dx) * k
	a.ty += float64(dy) * k
	// no wall: tx/ty can go past the pad; the display squeezes it softly (see soft)
	lx, ly := a.rd.Limits()
	a.tx = math.Max(-1.6*lx, math.Min(1.6*lx, a.tx))
	a.ty = math.Max(-1.6*ly, math.Min(1.6*ly, a.ty))
}

// soft maps an unbounded offset onto the pad: 1:1 in the middle, then a
// cushion that keeps moving (slower and slower) instead of a hard stop.
func soft(v, lim float64) float64 {
	if lim <= 0 {
		return 0
	}
	knee := 0.7 * lim
	av := math.Abs(v)
	if av <= knee {
		return v
	}
	rest := lim - knee
	return math.Copysign(knee+rest*math.Tanh((av-knee)/rest), v)
}

func (a *App) Lift() float64 { return 0 }

// Step advances smoothing; returns true if the picture changed.
func (a *App) Step(dtMs float64) bool {
	// Pure 1:1 while the sensor reports movement. Only once it goes silent
	// (mouse lifted, or you stopped) does it glide back to centre, so the
	// next flick has room.
	if a.cfg.ReturnMs > 0 && time.Since(a.lastMove) > time.Duration(a.cfg.IdleMs)*time.Millisecond {
		f := math.Exp(-dtMs / float64(a.cfg.ReturnMs))
		a.tx *= f
		a.ty *= f
	}
	lx, ly := a.rd.Limits()
	k := 1.0
	if a.cfg.Smooth > 0 {
		k = 1 - math.Pow(a.cfg.Smooth, dtMs/16.7*1.6)
	}
	if !a.cfg.FixedPad {
		// Endless pad: the mouse moves freely in the middle; past that, the pad
		// scrolls the other way instead. Mouse + pad movement = your real movement.
		a.swx += (a.wx - a.swx) * k
		a.swy += (a.wy - a.swy) * k
		dzx, dzy := lx*a.cfg.zone(), ly*a.cfg.zone()
		if a.swx-a.camX > dzx {
			a.camX = a.swx - dzx
		} else if a.swx-a.camX < -dzx {
			a.camX = a.swx + dzx
		}
		if a.swy-a.camY > dzy {
			a.camY = a.swy - dzy
		} else if a.swy-a.camY < -dzy {
			a.camY = a.swy + dzy
		}
		nx, ny := a.swx-a.camX, a.swy-a.camY
		ch := math.Abs(nx-a.rx) > 0.01 || math.Abs(ny-a.ry) > 0.01 || math.Abs(a.rd.ScrollX-a.camX) > 0.01 || math.Abs(a.rd.ScrollY-a.camY) > 0.01
		a.rx, a.ry = nx, ny
		a.rd.ScrollX, a.rd.ScrollY = a.camX, a.camY
		a.tx, a.ty = nx, ny
		if a.Calib != nil && time.Now().After(a.Calib.until) {
			a.finishCalib()
			ch = true
		}
		return ch
	}
	gx, gy := soft(a.tx, lx), soft(a.ty, ly)
	nx, ny := a.rx+(gx-a.rx)*k, a.ry+(gy-a.ry)*k
	ch := math.Abs(nx-a.rx) > 0.01 || math.Abs(ny-a.ry) > 0.01
	a.rx, a.ry = nx, ny
	if a.Calib != nil && time.Now().After(a.Calib.until) {
		a.finishCalib()
		ch = true
	}
	return ch
}

// ---------- calibration
func (a *App) StartCalib(sec int) {
	now := time.Now()
	a.Calib = &Calib{start: now, until: now.Add(time.Duration(sec) * time.Second)}
}

func pct(v []float64, p float64) float64 {
	s := append([]float64(nil), v...)
	sort.Float64s(s)
	return s[int(p*float64(len(s)-1))]
}

func (a *App) finishCalib() {
	c := a.Calib
	a.Calib = nil
	if len(c.xs) < 50 {
		a.toast("No movement seen. Press F8 and type /calibrate to try again.")
		return
	}
	rx := pct(c.xs, 0.98) - pct(c.xs, 0.02)
	ry := pct(c.ys, 0.98) - pct(c.ys, 0.02)
	min := refDPI / 2.54 * 1.5 // need at least a little movement
	if rx < min && ry < min {
		a.toast("Too little movement. Press F8 and type /calibrate to try again.")
		return
	}
	a.cfg.RangeX = math.Max(rx, min)
	a.cfg.RangeY = math.Max(ry, min)
	a.cfg.Calibrated = true
	a.tx, a.ty = 0, 0
	a.relayout()
	a.toast("Calibrated to your play area. /dpi changes speed.")
}

// CalibText is shown on screen while calibrating.
func (a *App) CalibText() []string {
	if a.Calib == nil {
		return nil
	}
	left := time.Until(a.Calib.until).Seconds()
	return []string{
		"CALIBRATING  " + strconv.Itoa(int(math.Ceil(math.Max(0, left)))) + "s",
		"Move your mouse the way you do in game:",
		"full flicks left/right and up/down.",
		"Esc = skip    F8 = console (/dpi if not 800)",
	}
}

func (a *App) SkipCalib() {
	a.Calib = nil
	if !a.cfg.Calibrated {
		a.toast("Skipped. Press F8 and type /calibrate any time.")
	}
}

// ---------- console
func (a *App) Key(r rune) {
	switch r {
	case '\r':
		line := strings.TrimSpace(a.Input)
		a.Input = ""
		if line != "" {
			a.hist = append(a.hist, line)
			a.histI = len(a.hist)
			a.say("> %s", line)
			a.Exec(line)
		}
	case 8:
		if n := len([]rune(a.Input)); n > 0 {
			a.Input = string([]rune(a.Input)[:n-1])
		}
	default:
		if r >= 32 && len(a.Input) < 80 {
			a.Input += string(r)
		}
	}
	if len(a.Log) > 200 {
		a.Log = a.Log[len(a.Log)-200:]
	}
}

func (a *App) History(dir int) {
	if len(a.hist) == 0 {
		return
	}
	a.histI = max(0, min(len(a.hist), a.histI+dir))
	if a.histI == len(a.hist) {
		a.Input = ""
	} else {
		a.Input = a.hist[a.histI]
	}
}

var sizes = map[string]int{"small": 560, "medium": 760, "large": 960, "huge": 1240}

func (a *App) Exec(line string) {
	f := strings.Fields(strings.TrimPrefix(line, "/"))
	if len(f) == 0 {
		return
	}
	cmd, args := strings.ToLower(f[0]), f[1:]
	arg := strings.ToLower(strings.Join(args, " "))
	switch cmd {
	case "help", "?":
		for _, l := range []string{
			"/mouse [name]       list or pick a mouse skin",
			"/pad [name|#hex]    list or pick a mousepad",
			"/calibrate [sec]    learn how much pad room you use",
			"/dpi <n>            speed: 1600 = 2x faster than 800",
			"/return off|<ms>    auto-recentre when still (off by default)",
			"/idle <ms>          how long still before it recentres",
			"/mouselen <mm>      length of the current mouse",
			"/size mouse <x>     mouse bigger/smaller: 1.5, +, -, reset",
			"/size small|medium|large|huge|<px>   window size",
			"/endless on|off|<0.1-1>  endless scrolling pad (on by default)",
			"/keyboard tkl|60|off  show a live keyboard",
			"/bungee on|off      mouse bungee + cable",
			"/bg transparent|green|black",
			"/smooth <0-0.9>     0 = instant",
			"/top on|off         always on top",
			"/center  /reset  /skins  /exit",
		} {
			a.say("%s", l)
		}
	case "mouse", "mice":
		if arg == "" || arg == "list" {
			a.say("Mice: %s   (current: %s)", strings.Join(a.mice(), ", "), a.cfg.Mouse)
			a.say("Add your own: put name.png in the skins/mice folder (/skins).")
			return
		}
		if !contains(a.mice(), arg) {
			a.say("No mouse called %q. Type /mouse to list.", arg)
			return
		}
		a.cfg.Mouse = arg
		img, l := a.loadMouse(arg)
		a.rd.src, a.cfg.MouseL = img, l
		a.rd.SetRegions(arg)
		a.relayout()
		a.say("Mouse: %s (%.0f mm)", arg, l)
	case "pad", "pads", "mousepad":
		if arg == "" || arg == "list" {
			a.say("Pads: %s   (current: %s)", strings.Join(a.pads(), ", "), a.cfg.Pad)
			a.say("Custom colour: /pad #ff8800. Images: skins/pads folder.")
			return
		}
		if !strings.HasPrefix(arg, "#") && !contains(a.pads(), arg) {
			a.say("No pad called %q. Type /pad to list.", arg)
			return
		}
		a.cfg.Pad = arg
		a.applyPad()
		a.relayout()
		a.say("Pad: %s", arg)
	case "calibrate", "cal":
		sec := 15
		if n, err := strconv.Atoi(arg); err == nil && n >= 5 && n <= 120 {
			sec = n
		}
		a.StartCalib(sec)
		a.Console = false
	case "reset":
		a.cfg.Calibrated, a.cfg.RangeX, a.cfg.RangeY = false, 0, 0
		a.relayout()
		a.say("Calibration cleared. Using real pad size in mm.")
	case "dpi":
		n, err := strconv.Atoi(arg)
		if err != nil || n < 50 || n > 32000 {
			a.say("Current DPI: %d. Usage: /dpi 800", a.cfg.DPI)
			return
		}
		a.cfg.DPI = n
		a.Save()
		a.say("DPI %d: mouse moves %.2fx as fast as at 800.", n, float64(n)/refDPI)
	case "keyboard", "kb":
		switch arg {
		case "off", "60", "tkl":
		case "on", "":
			arg = "tkl"
		default:
			a.say("Usage: /keyboard tkl|60|off")
			return
		}
		a.cfg.Keyboard = arg
		a.relayout()
		if arg == "off" {
			a.say("Keyboard hidden.")
		} else {
			a.say("Keyboard: %s. Heads up: it shows every key you press, so hide it (/keyboard off) before typing passwords on stream.", arg)
		}
	case "bungee", "cable", "wired":
		a.cfg.Bungee = arg != "off"
		a.relayout()
		if a.cfg.Bungee {
			a.say("Bungee + cable on.")
		} else {
			a.say("Bungee off (wireless look).")
		}
	case "hand":
		sub := ""
		if len(args) > 0 {
			sub = strings.ToLower(args[0])
		}
		num := func(k int) (float64, bool) {
			if len(args) <= k {
				return 0, false
			}
			v, err := strconv.ParseFloat(args[k], 64)
			return v, err == nil
		}
		switch {
		case sub == "list" || (sub == "" && false):
			a.say("Hands: %s   (current: %s)", strings.Join(append(append(builtinList("hands"), listFiles(filepath.Join(a.dir, "skins", "hands"))...), "drawn"), ", "), a.cfg.HandTone)
			a.say("Add a photo: put name.png (top-down, transparent, fingers pointing up) in skins/hands (/skins).")
			return
		case sub == "off":
			a.cfg.HandOff = true
		case sub == "on" || sub == "":
			a.cfg.HandOff = false
		case sub == "size":
			v, ok := num(1)
			if !ok || v < .5 || v > 5 {
				a.say("Usage: /hand size 1.8  (width in mouse-widths)")
				return
			}
			a.cfg.HandScale = v
		case sub == "move":
			x, ok1 := num(1)
			y, ok2 := num(2)
			if !ok1 || !ok2 {
				a.say("Usage: /hand move <x> <y>  e.g. /hand move 0 -0.2 (in mouse-widths; +y = down)")
				return
			}
			a.cfg.HandX += x
			a.cfg.HandY += y
		case sub == "reset":
			a.cfg.HandScale, a.cfg.HandX, a.cfg.HandY = 0, 0, 0
		default:
			if _, ok := handTones[sub]; ok || (strings.HasPrefix(sub, "#") && len(sub) == 7) || sub == "drawn" {
				a.cfg.HandTone = sub
			} else if findFile(filepath.Join(a.dir, "skins", "hands"), sub) != "" || builtinFile("hands", sub) != nil {
				if sub != a.cfg.HandTone {
					a.cfg.HandScale, a.cfg.HandX, a.cfg.HandY = 0, 0, 0
				}
				a.cfg.HandTone = sub
			} else {
				a.say("No hand called %q. Type /hand list.", sub)
				return
			}
			a.cfg.HandOff = false
		}
		a.loadHand()
		a.relayout()
		if a.cfg.HandOff {
			a.say("Hand hidden.")
		} else if a.rd.HandImg != nil {
			a.say("Hand: %s photo. Adjust with /hand size and /hand move.", a.cfg.HandTone)
		} else {
			a.say("Hand: drawn claw grip.")
		}
	case "endless":
		switch arg {
		case "off":
			a.cfg.FixedPad = true
		case "on", "":
			a.cfg.FixedPad = false
		default:
			v, err := strconv.ParseFloat(arg, 64)
			if err != nil || v < 0.1 || v > 1 {
				a.say("Usage: /endless on|off|<0.1-1>  (how far the mouse moves before the pad scrolls)")
				return
			}
			a.cfg.FixedPad, a.cfg.Zone = false, v
		}
		a.wx, a.wy, a.swx, a.swy = a.rx, a.ry, a.rx, a.ry
		a.camX, a.camY = 0, 0
		a.Save()
		if a.cfg.FixedPad {
			a.say("Fixed pad: the mouse stops at the edges.")
		} else {
			a.say("Endless pad: the pad scrolls once the mouse is %.0f%% of the way to the edge.", a.cfg.zone()*100)
		}
	case "idle":
		ms, err := strconv.Atoi(arg)
		if err != nil || ms < 50 || ms > 5000 {
			a.say("Current: %d ms. Usage: /idle 300", a.cfg.IdleMs)
			return
		}
		a.cfg.IdleMs = ms
		a.Save()
		a.say("Recentres after %d ms without movement.", ms)
	case "return":
		if arg == "off" {
			a.cfg.ReturnMs = -1
		} else if ms, err := strconv.Atoi(arg); err == nil && ms >= 300 && ms <= 30000 {
			a.cfg.ReturnMs = ms
		} else {
			a.say("Current: %d ms. Usage: /return 600 (lower = snaps back sooner) or /return off", a.cfg.ReturnMs)
			return
		}
		a.Save()
		a.say("Return to centre: %d ms", a.cfg.ReturnMs)
	case "mouselen":
		v, err := strconv.ParseFloat(arg, 64)
		if err != nil || v < 50 || v > 200 {
			a.say("Current: %.1f mm. Usage: /mouselen 120", a.cfg.MouseL)
			return
		}
		a.cfg.MouseL = v
		a.cfg.MouseLens[a.cfg.Mouse] = v
		a.relayout()
		a.say("%s length set to %.1f mm.", a.cfg.Mouse, v)
	case "mousesize", "scale":
		v, err := strconv.ParseFloat(arg, 64)
		if err != nil || v < 0.5 || v > 3 {
			a.say("Current: %.2fx. Usage: /mousesize 1.2", a.cfg.MScale)
			return
		}
		a.cfg.MScale = v
		a.relayout()
	case "size":
		if len(args) > 0 && strings.ToLower(args[0]) == "mouse" {
			v := a.cfg.MScale
			if len(args) < 2 {
				a.say("Mouse size: %.2fx. Usage: /size mouse 1.5  (or + / -)", v)
				return
			}
			switch args[1] {
			case "+", "bigger", "up":
				v *= 1.1
			case "-", "smaller", "down":
				v /= 1.1
			case "reset", "real":
				v = 1
			default:
				n, err := strconv.ParseFloat(strings.TrimSuffix(args[1], "x"), 64)
				if err != nil {
					a.say("Usage: /size mouse 1.5  (or + / - / reset)")
					return
				}
				v = n
			}
			a.cfg.MScale = math.Max(0.5, math.Min(3, v))
			a.relayout()
			a.say("Mouse size: %.2fx", a.cfg.MScale)
			return
		}
		px, ok := sizes[arg]
		if !ok {
			n, err := strconv.Atoi(arg)
			if err != nil || n < 300 || n > 4000 {
				a.say("Usage: /size small|medium|large|huge|<pixels>")
				return
			}
			px = n
		}
		a.cfg.PadPx = px
		a.relayout()
	case "bg", "background":
		if arg != "transparent" && arg != "green" && arg != "black" {
			a.say("Usage: /bg transparent|green|black")
			return
		}
		a.cfg.BG = arg
		a.relayout()
	case "smooth":
		v, err := strconv.ParseFloat(arg, 64)
		if err != nil || v < 0 || v > 0.9 {
			a.say("Current: %.2f. Usage: /smooth 0.2  (0 = instant)", a.cfg.Smooth)
			return
		}
		a.cfg.Smooth = v
		a.Save()
	case "top":
		a.cfg.Topmost = arg == "on" || arg == "true" || arg == "1"
		if a.SetTop != nil {
			a.SetTop(a.cfg.Topmost)
		}
		a.Save()
	case "center", "centre", "recenter", "recentre":
		a.tx, a.ty = 0, 0
		a.camX, a.camY = a.swx, a.swy // endless: the pad slides so the mouse is centred
	case "skins", "folder":
		if a.OpenFolder != nil {
			a.OpenFolder(filepath.Join(a.dir, "skins"))
		}
		a.say("Skins folder: %s", filepath.Join(a.dir, "skins"))
	case "exit", "quit":
		if a.Quit != nil {
			a.Quit()
		}
	default:
		a.say("Unknown command /%s. Type /help.", cmd)
	}
}

func contains(l []string, s string) bool {
	for _, v := range l {
		if v == s {
			return true
		}
	}
	return false
}

// KeyEvent lights keys on the on-screen keyboard (vk = Windows virtual-key code).
func (a *App) KeyEvent(vk int, down bool) bool {
	if vk < 0 || vk > 255 || a.cfg.Keyboard == "" || a.cfg.Keyboard == "off" || a.rd.KeyDown[vk] == down {
		return false
	}
	a.rd.KeyDown[vk] = down
	return true
}

// loadHand picks up a photo hand from skins/hands if HandTone names one.
func (a *App) loadHand() {
	a.rd.HandImg = nil
	a.rd.hand = nil
	if a.cfg.HandTone == "" {
		return
	}
	if p := findFile(filepath.Join(a.dir, "skins", "hands"), a.cfg.HandTone); p != "" {
		if b, err := os.ReadFile(p); err == nil {
			a.rd.HandImg = loadMouseImage(b)
		}
	} else if b := builtinFile("hands", a.cfg.HandTone); b != nil {
		a.rd.HandImg = loadMouseImage(b)
	}
	if a.cfg.HandScale == 0 {
		if v, ok := handDefaults[a.cfg.HandTone]; ok {
			a.cfg.HandScale = v
		}
	}
}

// default width (in mouse-widths) for built-in hand photos
var handDefaults = map[string]float64{"myhand": 1.4}

func (c Config) zone() float64 {
	if c.Zone <= 0 {
		return 0.55
	}
	return c.Zone
}
