//go:build windows

// Real Mouse Tracker — native Windows mouse cam.
// Reads Raw Input system-wide (keeps working while a game has focus and locks
// the cursor) and draws the pad + mouse into a per-pixel-alpha layered window.
package main

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"time"
	"unsafe"
)

var (
	cfg      Config
	cfgPath  string
	rd       *Renderer
	hwnd     uintptr
	memDC    uintptr
	dib      uintptr
	bits     []byte
	tx, ty   float64 // target offset (px from pad centre)
	rx, ry   float64 // rendered offset
	pressed  [5]bool
	wheelT   time.Time
	dirty    = true
	quitting bool
)

var dpiPresets = []int{400, 800, 1000, 1200, 1600, 2400, 3200, 6400}

var padPresets = []struct {
	name string
	w, h float64
}{
	{"XL Square  490 × 420 mm", 490, 420},
	{"Large  450 × 400 mm", 450, 400},
	{"Medium  360 × 300 mm", 360, 300},
	{"XXL desk mat  900 × 400 mm", 900, 400},
}

var winPresets = []struct {
	name string
	px   int
}{{"Small", 560}, {"Medium", 760}, {"Large", 960}, {"Huge", 1240}}

var scalePresets = []struct {
	name string
	v    float64
}{{"Real size", 1}, {"1.25×", 1.25}, {"1.5×", 1.5}, {"2×", 2}}

var smoothPresets = []struct {
	name string
	v    float64
}{{"Off (instant)", 0}, {"Low", 0.25}, {"Medium", 0.5}, {"High", 0.75}}

var bgPresets = []struct{ name, v string }{
	{"Transparent (overlay on desktop)", "transparent"},
	{"Green screen (OBS chroma key)", "green"},
	{"Black", "black"},
}

func loadConfig() {
	cfg = defaultConfig()
	exe, err := os.Executable()
	dir := "."
	if err == nil {
		dir = filepath.Dir(exe)
	}
	cfgPath = filepath.Join(dir, "config.json")
	if b, err := os.ReadFile(cfgPath); err == nil {
		json.Unmarshal(b, &cfg)
	}
	if cfg.DPI < 50 {
		cfg.DPI = 800
	}
	if cfg.PadW < 100 || cfg.PadH < 100 {
		cfg.PadW, cfg.PadH = 490, 420
	}
	if cfg.PadPx < 300 {
		cfg.PadPx = 760
	}
	if cfg.MScale <= 0 {
		cfg.MScale = 1.25
	}
	// skin: mouse.png next to the exe beats the built-in one
	var img []byte
	if b, err := os.ReadFile(filepath.Join(dir, "mouse.png")); err == nil {
		img = b
	} else {
		img = embeddedMouse
	}
	rd = NewRenderer(cfg, loadMouseImage(img))
}

func saveConfig() {
	b, _ := json.MarshalIndent(cfg, "", "  ")
	os.WriteFile(cfgPath, b, 0644)
}

// ---------- surface
func makeSurface() {
	if dib != 0 {
		pDeleteObject.Call(dib)
	}
	bi := bitmapInfo{Width: int32(rd.W), Height: -int32(rd.H), Planes: 1, Bits: 32}
	bi.Size = uint32(unsafe.Sizeof(bi)) - 4
	var p unsafe.Pointer
	dib, _, _ = pCreateDIBSection.Call(memDC, ptr(&bi), 0, ptr(&p), 0, 0)
	pSelectObject.Call(memDC, dib)
	bits = unsafe.Slice((*byte)(p), rd.W*rd.H*4)
}

func relayout() {
	rd.Layout(cfg)
	makeSurface()
	clampTarget()
	rx, ry = tx, ty
	pSetWindowPos.Call(hwnd, 0, 0, 0, uintptr(rd.W), uintptr(rd.H), swpNoMove|swpNoZOrder|swpNoActivate)
	dirty = true
	saveConfig()
}

func present() {
	sz := size{int32(rd.W), int32(rd.H)}
	src := point{}
	bf := blendFunc{0, 0, 255, 1}
	screen, _, _ := pGetDC.Call(0)
	pUpdateLayeredWindow.Call(hwnd, screen, 0, ptr(&sz), memDC, ptr(&src), 0, ptr(&bf), ulwAlpha)
	pReleaseDC.Call(0, screen)
}

func clampTarget() {
	lx, ly := rd.Limits()
	tx = math.Max(-lx, math.Min(lx, tx))
	ty = math.Max(-ly, math.Min(ly, ty))
}

// counts → mm → px, so the visual moves exactly as far as your hand did
func move(dx, dy int32) {
	k := 25.4 / float64(cfg.DPI) * rd.pxPerMM
	tx += float64(dx) * k
	ty += float64(dy) * k
	clampTarget()
}

// ---------- menu
func showMenu() {
	m, _, _ := pCreatePopupMenu.Call()
	add := func(h uintptr, id int, text string, checked bool) {
		f := uintptr(mfString)
		if checked {
			f |= mfChecked
		}
		pAppendMenuW.Call(h, f, uintptr(id), uintptr(unsafe.Pointer(u16(text))))
	}
	sub := func(text string) uintptr {
		s, _, _ := pCreatePopupMenu.Call()
		pAppendMenuW.Call(m, mfPopup, s, uintptr(unsafe.Pointer(u16(text))))
		return s
	}
	sep := func(h uintptr) { pAppendMenuW.Call(h, mfSeparator, 0, 0) }

	d := sub("Mouse DPI  (" + itoa(cfg.DPI) + ")")
	for i, v := range dpiPresets {
		add(d, 100+i, itoa(v)+" DPI", cfg.DPI == v)
	}
	sep(d)
	pAppendMenuW.Call(d, mfString|mfGrayed, 0, uintptr(unsafe.Pointer(u16("Fine-tune: [ and ] keys (±50)"))))

	p := sub("Mousepad size")
	for i, v := range padPresets {
		add(p, 200+i, v.name, cfg.PadW == v.w && cfg.PadH == v.h)
	}
	w := sub("Window size")
	for i, v := range winPresets {
		add(w, 300+i, v.name, cfg.PadPx == v.px)
	}
	ms := sub("Mouse size")
	for i, v := range scalePresets {
		add(ms, 350+i, v.name, cfg.MScale == v.v)
	}
	b := sub("Background")
	for i, v := range bgPresets {
		add(b, 400+i, v.name, cfg.BG == v.v)
	}
	s := sub("Smoothing")
	for i, v := range smoothPresets {
		add(s, 600+i, v.name, cfg.Smooth == v.v)
	}
	sep(m)
	add(m, 500, "Show DPI badge", cfg.ShowDPI)
	add(m, 700, "Always on top", cfg.Topmost)
	add(m, 800, "Recentre mouse   (R)", false)
	sep(m)
	add(m, 900, "Exit", false)

	var pt point
	pGetCursorPos.Call(ptr(&pt))
	pSetForegroundWindow.Call(hwnd)
	id, _, _ := pTrackPopupMenu.Call(m, tpmReturnCmd|tpmRightButton, uintptr(pt.X), uintptr(pt.Y), 0, hwnd, 0)
	pDestroyMenu.Call(m)

	switch n := int(id); {
	case n >= 100 && n < 100+len(dpiPresets):
		cfg.DPI = dpiPresets[n-100]
		relayout()
	case n >= 200 && n < 200+len(padPresets):
		cfg.PadW, cfg.PadH = padPresets[n-200].w, padPresets[n-200].h
		relayout()
	case n >= 300 && n < 300+len(winPresets):
		cfg.PadPx = winPresets[n-300].px
		relayout()
	case n >= 350 && n < 350+len(scalePresets):
		cfg.MScale = scalePresets[n-350].v
		relayout()
	case n >= 400 && n < 400+len(bgPresets):
		cfg.BG = bgPresets[n-400].v
		relayout()
	case n >= 600 && n < 600+len(smoothPresets):
		cfg.Smooth = smoothPresets[n-600].v
		saveConfig()
	case n == 500:
		cfg.ShowDPI = !cfg.ShowDPI
		relayout()
	case n == 700:
		cfg.Topmost = !cfg.Topmost
		applyTopmost()
		saveConfig()
	case n == 800:
		tx, ty = 0, 0
	case n == 900:
		pDestroyWindow.Call(hwnd)
	}
}

func applyTopmost() {
	z := ^uintptr(1) // HWND_NOTOPMOST (-2)
	if cfg.Topmost {
		z = ^uintptr(0) // HWND_TOPMOST (-1)
	}
	pSetWindowPos.Call(hwnd, z, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoActivate)
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	s := ""
	for n > 0 {
		s = string(rune('0'+n%10)) + s
		n /= 10
	}
	return s
}

// ---------- window proc
var btnMap = []struct {
	flag uint16
	b    int
	down bool
}{
	{0x0001, 0, true}, {0x0002, 0, false},
	{0x0004, 2, true}, {0x0008, 2, false},
	{0x0010, 1, true}, {0x0020, 1, false},
	{0x0040, 3, true}, {0x0080, 3, false},
	{0x0100, 4, true}, {0x0200, 4, false},
}

func wndProc(h uintptr, m uint32, wp, lp uintptr) uintptr {
	switch m {
	case wmInput:
		var ri rawInput
		sz := uint32(unsafe.Sizeof(ri))
		pGetRawInputData.Call(lp, ridInput, ptr(&ri), ptr(&sz), unsafe.Sizeof(ri.Header))
		if ri.Header.Type == rimTypeMouse {
			mm := ri.Mouse
			if mm.Flags&1 == 0 && (mm.LastX != 0 || mm.LastY != 0) {
				move(mm.LastX, mm.LastY)
			}
			for _, b := range btnMap {
				if mm.ButtonFlags&b.flag != 0 {
					pressed[b.b] = b.down
					dirty = true
				}
			}
			if mm.ButtonFlags&0x0400 != 0 {
				wheelT = time.Now()
				dirty = true
			}
		}
	case wmNcHitTest:
		return htCaption // drag anywhere to move the window
	case wmContextMenu:
		showMenu()
		return 0
	case wmKeyDown:
		switch wp {
		case 0xDB: // [
			cfg.DPI = max(50, cfg.DPI-50)
			relayout()
		case 0xDD: // ]
			cfg.DPI = min(32000, cfg.DPI+50)
			relayout()
		case 'R':
			tx, ty = 0, 0
		case 0x1B:
			pDestroyWindow.Call(h)
		}
		return 0
	case wmExitSizeMove:
		var rc rect
		pGetWindowRect.Call(h, ptr(&rc))
		cfg.X, cfg.Y, cfg.Placed = int(rc.L), int(rc.T), true
		saveConfig()
	case wmDestroy:
		quitting = true
		pPostQuitMessage.Call(0)
		return 0
	}
	r, _, _ := pDefWindowProcW.Call(h, uintptr(m), wp, lp)
	return r
}

func main() {
	runtime.LockOSThread()
	pSetProcessDPIAware.Call()
	pTimeBeginPeriod.Call(1)
	loadConfig()

	inst, _, _ := pGetModuleHandleW.Call(0)
	cls := u16("RealMouseTracker")
	cur, _, _ := pLoadCursorW.Call(0, 32646) // size-all: hints "drag me"
	wc := wndClassEx{WndProc: syscallCallback(wndProc), Instance: inst, ClassName: cls, Cursor: cur}
	wc.Size = uint32(unsafe.Sizeof(wc))
	pRegisterClassExW.Call(ptr(&wc))

	x, y := cfg.X, cfg.Y
	if !cfg.Placed {
		sw, _, _ := pGetSystemMetrics.Call(0)
		sh, _, _ := pGetSystemMetrics.Call(1)
		x, y = (int(sw)-rd.W)/2, (int(sh)-rd.H)/2
	}
	hwnd, _, _ = pCreateWindowExW.Call(wsExLayered|wsExAppWindow, uintptr(unsafe.Pointer(cls)),
		uintptr(unsafe.Pointer(u16("Real Mouse Tracker"))), wsPopup|wsMinimizeBox|wsSysMenu,
		uintptr(x), uintptr(y), uintptr(rd.W), uintptr(rd.H), 0, 0, inst, 0)

	memDC, _, _ = pCreateCompatibleDC.Call(0)
	makeSurface()

	dev := rawInputDevice{UsagePage: 1, Usage: 2, Flags: ridevInputSink, Target: hwnd}
	pRegisterRawInputDevices.Call(ptr(&dev), 1, unsafe.Sizeof(dev))

	rd.Frame(bits, 0, 0, pressed, 0)
	present()
	pShowWindow.Call(hwnd, 5)
	applyTopmost()

	var msg winMsg
	last := time.Now()
	const frame = time.Second / 144
	for !quitting {
		for {
			r, _, _ := pPeekMessageW.Call(ptr(&msg), 0, 0, 0, pmRemove)
			if r == 0 {
				break
			}
			if msg.Message == wmQuit {
				return
			}
			pTranslateMessage.Call(ptr(&msg))
			pDispatchMessageW.Call(ptr(&msg))
		}
		now := time.Now()
		if now.Sub(last) >= frame {
			dt := float64(now.Sub(last)) / float64(time.Millisecond)
			last = now
			k := 1.0
			if cfg.Smooth > 0 {
				k = 1 - math.Pow(cfg.Smooth, dt/16.7*1.6)
			}
			nx, ny := rx+(tx-rx)*k, ry+(ty-ry)*k
			glow := math.Max(0, 1-float64(now.Sub(wheelT))/float64(180*time.Millisecond))
			if math.Abs(nx-rx) > 0.01 || math.Abs(ny-ry) > 0.01 || dirty || glow > 0 {
				rx, ry = nx, ny
				if ic, _, _ := pIsIconic.Call(hwnd); ic == 0 {
					rd.Frame(bits, rx, ry, pressed, glow)
					present()
				}
				dirty = glow > 0
			}
		}
		pMsgWaitForMultipleObj.Call(0, 0, 0, 2, qsAllInput)
	}
}
