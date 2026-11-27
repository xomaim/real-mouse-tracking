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

	// lift detection: a sensor sends nothing while the mouse is in the air, so
	// "pushed into an edge, then went quiet" = you lifted and repositioned.
	lastMove   time.Time
	edgeX      float64
	edgeY      float64
	glideStart time.Time

	Toast      string
	ToastUntil time.Time
	Calib      *Calib

	// platform hooks
	Relayout   func()
	Quit       func()
	OpenFolder func(string)
	SetTop     func(bool)
}

var knownLengths = map[string]float64{"aerox3": 120.6, "wallhack-m001": 121, "basic": 120}

// per-mouse click areas (see regions in render.go for the order)
var knownRegions = map[string][5][4]float64{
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
	if c.LiftMs <= 0 {
		c.LiftMs = 110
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
	k := a.rd.pxPerCount * float64(a.cfg.DPI) / refDPI // higher /dpi = faster
	a.tx += float64(dx) * k
	a.ty += float64(dy) * k
	lx, ly := a.rd.Limits()
	a.clamp()
	a.lastMove = time.Now()
	// remember which edge you're pushing into (and forget it when you move away)
	if dx != 0 {
		if math.Abs(a.tx) >= 0.88*lx && sign(float64(dx)) == sign(a.tx) {
			a.edgeX = sign(a.tx)
		} else if sign(float64(dx)) != a.edgeX {
			a.edgeX = 0
		}
	}
	if dy != 0 {
		if math.Abs(a.ty) >= 0.88*ly && sign(float64(dy)) == sign(a.ty) {
			a.edgeY = sign(a.ty)
		} else if sign(float64(dy)) != a.edgeY {
			a.edgeY = 0
		}
	}
}

func sign(v float64) float64 {
	if v > 0 {
		return 1
	}
	if v < 0 {
		return -1
	}
	return 0
}

const liftDur = 320 * time.Millisecond

// Lift is 0..1 while the mouse is "in the air" being repositioned.
func (a *App) Lift() float64 {
	t := float64(time.Since(a.glideStart)) / float64(liftDur)
	if t <= 0 || t >= 1 {
		return 0
	}
	return math.Sin(t * math.Pi)
}

// Step advances smoothing; returns true if the picture changed.
func (a *App) Step(dtMs float64) bool {
	now := time.Now()
	if !a.cfg.NoLift && (a.edgeX != 0 || a.edgeY != 0) && now.Sub(a.lastMove) > time.Duration(a.cfg.LiftMs)*time.Millisecond {
		// you lifted: put the mouse back where your hand went, the other side of centre
		lx, ly := a.rd.Limits()
		if a.edgeX != 0 {
			a.tx = -a.edgeX * lx * 0.35
		}
		if a.edgeY != 0 {
			a.ty = -a.edgeY * ly * 0.35
		}
		a.edgeX, a.edgeY = 0, 0
		a.glideStart = now
	}
	k := 1.0
	if a.cfg.Smooth > 0 {
		k = 1 - math.Pow(a.cfg.Smooth, dtMs/16.7*1.6)
	}
	if now.Sub(a.glideStart) < liftDur {
		k = math.Min(k, 1-math.Pow(0.82, dtMs/16.7)) // glide, don't teleport
	}
	nx, ny := a.rx+(a.tx-a.rx)*k, a.ry+(a.ty-a.ry)*k
	ch := math.Abs(nx-a.rx) > 0.01 || math.Abs(ny-a.ry) > 0.01 || a.Lift() > 0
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
	a.toast("Calibrated to your play area. Lifts are auto-detected. /dpi changes speed.")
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
			"/lift on|off|<ms>   auto-recentre when you lift at an edge",
			"/mouselen <mm>      length of the current mouse",
			"/size mouse <x>     mouse bigger/smaller: 1.5, +, -, reset",
			"/size small|medium|large|huge|<px>   window size",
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
	case "lift":
		switch arg {
		case "off":
			a.cfg.NoLift = true
		case "on", "":
			a.cfg.NoLift = false
		default:
			ms, err := strconv.Atoi(arg)
			if err != nil || ms < 40 || ms > 1000 {
				a.say("Usage: /lift on|off|<ms pause that counts as a lift, e.g. 120>")
				return
			}
			a.cfg.NoLift, a.cfg.LiftMs = false, ms
		}
		a.Save()
		a.say("Lift detection: %v (pause %d ms)", !a.cfg.NoLift, a.cfg.LiftMs)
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
