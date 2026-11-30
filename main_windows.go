//go:build windows

// Real Mouse Tracker — native Windows mouse cam.
// Reads Raw Input system-wide (keeps working while a game has focus and locks
// the cursor) and draws the pad + mouse into a per-pixel-alpha layered window.
package main

import (
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"time"
	"unsafe"
)

var (
	app      *App
	hwnd     uintptr
	memDC    uintptr
	dib      uintptr
	bits     []byte
	textDC   uintptr
	textDIB  uintptr
	tbits    []byte
	font     uintptr
	lineH    int
	pressed  [5]bool
	wheelT   time.Time
	dirty    = true
	quitting bool
)

func newDIB(dc uintptr, old uintptr, w, h int) (uintptr, []byte) {
	if old != 0 {
		pDeleteObject.Call(old)
	}
	bi := bitmapInfo{Width: int32(w), Height: -int32(h), Planes: 1, Bits: 32}
	bi.Size = uint32(unsafe.Sizeof(bi)) - 4
	var p unsafe.Pointer
	d, _, _ := pCreateDIBSection.Call(dc, ptr(&bi), 0, ptr(&p), 0, 0)
	pSelectObject.Call(dc, d)
	return d, unsafe.Slice((*byte)(p), w*h*4)
}

func makeSurface() {
	rd := app.rd
	dib, bits = newDIB(memDC, dib, rd.W, rd.H)
	textDIB, tbits = newDIB(textDC, textDIB, rd.W, rd.H)
	lineH = max(16, rd.padW/44)
	if font != 0 {
		pDeleteObject.Call(font)
	}
	// height, w, esc, orient, weight, italic, underline, strike, charset, outPrec, clipPrec, ANTIALIASED_QUALITY, pitch, face
	font, _, _ = pCreateFontW.Call(uintptr(-int32(lineH*3/4)), 0, 0, 0, 600, 0, 0, 0, 1, 0, 0, 4, 0, uintptr(unsafe.Pointer(u16("Consolas"))))
	pSelectObject.Call(textDC, font)
	pSetTextColor.Call(textDC, 0xFFFFFF)
	pSetBkMode.Call(textDC, 1)
	bakeKeyLabels()
}

// keycap legends: drawn once with GDI into a coverage mask the renderer reuses
func bakeKeyLabels() {
	rd := app.rd
	if len(rd.Keys) == 0 {
		rd.LabelMask = nil
		return
	}
	u := rd.kbU
	f, _, _ := pCreateFontW.Call(uintptr(-int32(u*0.3)), 0, 0, 0, 600, 0, 0, 0, 1, 0, 0, 4, 0, uintptr(unsafe.Pointer(u16("Segoe UI"))))
	old, _, _ := pSelectObject.Call(textDC, f)
	clear(tbits)
	for _, k := range rd.Keys {
		if k.Label != "" {
			text(int(k.X+u*0.2), int(k.Y+u*0.14), k.Label)
		}
	}
	pGdiFlush.Call()
	m := make([]byte, rd.W*rd.H)
	for i := range m {
		m[i] = tbits[i*4+1]
	}
	rd.LabelMask = m
	clear(tbits)
	pSelectObject.Call(textDC, old)
	pDeleteObject.Call(f)
}

func relayoutWindow() {
	makeSurface()
	pSetWindowPos.Call(hwnd, 0, 0, 0, uintptr(app.rd.W), uintptr(app.rd.H), swpNoMove|swpNoZOrder|swpNoActivate)
	dirty = true
}

func present() {
	sz := size{int32(app.rd.W), int32(app.rd.H)}
	src := point{}
	bf := blendFunc{0, 0, 255, 1}
	screen, _, _ := pGetDC.Call(0)
	pUpdateLayeredWindow.Call(hwnd, screen, 0, ptr(&sz), memDC, ptr(&src), 0, ptr(&bf), ulwAlpha)
	pReleaseDC.Call(0, screen)
}

func setTop(on bool) {
	z := ^uintptr(1) // HWND_NOTOPMOST (-2)
	if on {
		z = ^uintptr(0) // HWND_TOPMOST (-1)
	}
	pSetWindowPos.Call(hwnd, z, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoActivate)
}

// ---------- text overlays (GDI draws grayscale text into a mask, we composite it)
func clearMask(x, y, w, h int) {
	W := app.rd.W
	for yy := max(0, y); yy < min(app.rd.H, y+h); yy++ {
		a := (yy*W + max(0, x)) * 4
		b := (yy*W + min(W, x+w)) * 4
		clear(tbits[a:b])
	}
}

func text(x, y int, s string) {
	u, _ := syscall.UTF16FromString(s)
	pTextOutW.Call(textDC, uintptr(x), uintptr(y), uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)-1))
}

func lines(x, y int, ls []string, R, G, B float64, w int) {
	h := len(ls) * lineH
	clearMask(x, y, w, h)
	for i, l := range ls {
		text(x, y+i*lineH, l)
	}
	pGdiFlush.Call()
	app.rd.Ink(bits, tbits, x, y, w, h, R, G, B)
}

func overlays() {
	rd := app.rd
	px, py, pw, ph := rd.padX, rd.padY, rd.padW, rd.padH
	pad := lineH / 2
	if cl := app.CalibText(); cl != nil {
		w := min(pw-2*pad, lineH*24)
		h := len(cl)*lineH + 2*pad
		x, y := px+(pw-w)/2, py+(ph-h)/2
		rd.Panel(bits, x, y, w, h, 0.85)
		lines(x+pad, y+pad, cl[:1], 255, 150, 40, w-2*pad)
		lines(x+pad, y+pad+lineH, cl[1:], 235, 235, 235, w-2*pad)
	}
	if app.Toast != "" && time.Now().Before(app.ToastUntil) && !app.Console {
		w := pw - 2*pad
		x, y := px+pad, py+ph-lineH-3*pad
		rd.Panel(bits, x, y, w, lineH+2*pad, 0.85)
		lines(x+pad, y+pad, []string{app.Toast}, 240, 240, 240, w-2*pad)
	}
	if app.Console {
		n := max(2, min(12, ph/lineH/2))
		log := app.Log
		if len(log) > n {
			log = log[len(log)-n:]
		}
		w := pw - 2*pad
		h := (n+1)*lineH + 2*pad + pad/2
		x, y := px+pad, py+pad
		rd.Panel(bits, x, y, w, h, 0.9)
		lines(x+pad, y+pad+(n-len(log))*lineH, log, 225, 225, 225, w-2*pad)
		caret := " "
		if time.Now().UnixMilli()/500%2 == 0 {
			caret = "_"
		}
		lines(x+pad, y+pad+n*lineH+pad/2, []string{"/ " + app.Input + caret}, 255, 150, 40, w-2*pad)
	}
}

func paint() {
	glow := maxf(0, 1-float64(time.Since(wheelT))/float64(180*time.Millisecond))
	app.rd.Frame(bits, app.rx, app.ry, pressed, glow, app.Lift())
	overlays()
	present()
}

func maxf(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}

// ---------- right-click menu
func showMenu() {
	m, _, _ := pCreatePopupMenu.Call()
	add := func(h uintptr, id int, t string, checked bool) {
		f := uintptr(mfString)
		if checked {
			f |= mfChecked
		}
		pAppendMenuW.Call(h, f, uintptr(id), uintptr(unsafe.Pointer(u16(t))))
	}
	sub := func(t string) uintptr {
		s, _, _ := pCreatePopupMenu.Call()
		pAppendMenuW.Call(m, mfPopup, s, uintptr(unsafe.Pointer(u16(t))))
		return s
	}
	sep := func() { pAppendMenuW.Call(m, mfSeparator, 0, 0) }
	mice, pads := app.mice(), app.pads()
	ms := sub("Mouse")
	for i, v := range mice {
		add(ms, 1000+i, v, app.cfg.Mouse == v)
	}
	ps := sub("Mousepad")
	for i, v := range pads {
		add(ps, 2000+i, v, app.cfg.Pad == v)
	}
	ws := sub("Window size")
	for i, v := range []string{"small", "medium", "large", "huge"} {
		add(ws, 300+i, v, app.cfg.PadPx == sizes[v])
	}
	bs := sub("Background")
	for i, v := range []string{"transparent", "green", "black"} {
		add(bs, 400+i, v, app.cfg.BG == v)
	}
	ks := sub("Keyboard")
	for i, v := range []string{"off", "60", "tkl"} {
		add(ks, 450+i, v, app.cfg.Keyboard == v || (v == "off" && app.cfg.Keyboard == ""))
	}
	add(m, 460, "Bungee + cable", app.cfg.Bungee)
	add(m, 470, "Hand (claw grip)", !app.cfg.HandOff)
	sep()
	add(m, 500, "Calibrate (learn my pad room)", false)
	add(m, 510, "Console   F8", false)
	add(m, 520, "Always on top", app.cfg.Topmost)
	add(m, 530, "Open skins folder", false)
	sep()
	add(m, 900, "Exit", false)

	var pt point
	pGetCursorPos.Call(ptr(&pt))
	pSetForegroundWindow.Call(hwnd)
	id, _, _ := pTrackPopupMenu.Call(m, tpmReturnCmd|tpmRightButton, uintptr(pt.X), uintptr(pt.Y), 0, hwnd, 0)
	pDestroyMenu.Call(m)
	n := int(id)
	switch {
	case n >= 1000 && n < 1000+len(mice):
		app.Exec("/mouse " + mice[n-1000])
	case n >= 2000 && n < 2000+len(pads):
		app.Exec("/pad " + pads[n-2000])
	case n >= 300 && n < 304:
		app.Exec("/size " + []string{"small", "medium", "large", "huge"}[n-300])
	case n >= 400 && n < 403:
		app.Exec("/bg " + []string{"transparent", "green", "black"}[n-400])
	case n >= 450 && n < 453:
		app.Exec("/keyboard " + []string{"off", "60", "tkl"}[n-450])
	case n == 460:
		if app.cfg.Bungee {
			app.Exec("/bungee off")
		} else {
			app.Exec("/bungee on")
		}
	case n == 470:
		if app.cfg.HandOff {
			app.Exec("/hand on")
		} else {
			app.Exec("/hand off")
		}
	case n == 500:
		app.Exec("/calibrate")
	case n == 510:
		app.Console = true
	case n == 520:
		if app.cfg.Topmost {
			app.Exec("/top off")
		} else {
			app.Exec("/top on")
		}
	case n == 530:
		app.Exec("/skins")
	case n == 900:
		pDestroyWindow.Call(hwnd)
	}
	dirty = true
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
		if ri.Header.Type == rimTypeKeyboard {
			kb := (*rawKeyboard)(unsafe.Pointer(&ri.Mouse))
			vk := int(kb.VKey)
			e0 := kb.Flags&2 != 0
			switch vk { // split generic modifiers into left/right
			case 0x10:
				vk = 0xA0
				if kb.MakeCode == 0x36 {
					vk = 0xA1
				}
			case 0x11:
				vk = 0xA2
				if e0 {
					vk = 0xA3
				}
			case 0x12:
				vk = 0xA4
				if e0 {
					vk = 0xA5
				}
			}
			if app.KeyEvent(vk, kb.Flags&1 == 0) {
				dirty = true
			}
		}
		if ri.Header.Type == rimTypeMouse {
			mm := ri.Mouse
			if mm.Flags&1 == 0 && (mm.LastX != 0 || mm.LastY != 0) {
				app.Move(mm.LastX, mm.LastY)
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
	case wmNcLDblClk:
		return 0
	case wmContextMenu:
		showMenu()
		return 0
	case wmKeyDown:
		dirty = true
		switch wp {
		case 0x77: // F8
			app.Console = !app.Console
		case 0x1B: // Esc
			if app.Console {
				app.Console = false
			} else if app.Calib != nil {
				app.SkipCalib()
			}
		case 0x26:
			if app.Console {
				app.History(-1)
			}
		case 0x28:
			if app.Console {
				app.History(1)
			}
		case 'R':
			if !app.Console {
				app.Exec("/center")
			}
		}
		return 0
	case wmChar:
		if app.Console && wp != 0x1B {
			app.Key(rune(wp))
			dirty = true
		}
		return 0
	case wmExitSizeMove:
		var rc rect
		pGetWindowRect.Call(h, ptr(&rc))
		app.cfg.X, app.cfg.Y, app.cfg.Placed = int(rc.L), int(rc.T), true
		app.Save()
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

	dir := "."
	if exe, err := os.Executable(); err == nil {
		dir = filepath.Dir(exe)
	}
	app = NewApp(dir)
	app.Relayout = relayoutWindow
	app.SetTop = setTop
	app.Quit = func() { pDestroyWindow.Call(hwnd) }
	app.OpenFolder = func(p string) {
		pShellExecuteW.Call(0, uintptr(unsafe.Pointer(u16("open"))), uintptr(unsafe.Pointer(u16(p))), 0, 0, 1)
	}

	inst, _, _ := pGetModuleHandleW.Call(0)
	cls := u16("RealMouseTracker")
	cur, _, _ := pLoadCursorW.Call(0, 32646)
	wc := wndClassEx{WndProc: syscallCallback(wndProc), Instance: inst, ClassName: cls, Cursor: cur}
	wc.Size = uint32(unsafe.Sizeof(wc))
	pRegisterClassExW.Call(ptr(&wc))

	x, y := app.cfg.X, app.cfg.Y
	if !app.cfg.Placed {
		sw, _, _ := pGetSystemMetrics.Call(0)
		sh, _, _ := pGetSystemMetrics.Call(1)
		x, y = (int(sw)-app.rd.W)/2, (int(sh)-app.rd.H)/2
	}
	hwnd, _, _ = pCreateWindowExW.Call(wsExLayered|wsExAppWindow, uintptr(unsafe.Pointer(cls)),
		uintptr(unsafe.Pointer(u16("Real Mouse Tracker"))), wsPopup|wsMinimizeBox|wsSysMenu,
		uintptr(x), uintptr(y), uintptr(app.rd.W), uintptr(app.rd.H), 0, 0, inst, 0)

	memDC, _, _ = pCreateCompatibleDC.Call(0)
	textDC, _, _ = pCreateCompatibleDC.Call(0)
	makeSurface()

	devs := [2]rawInputDevice{
		{UsagePage: 1, Usage: 2, Flags: ridevInputSink, Target: hwnd}, // mouse
		{UsagePage: 1, Usage: 6, Flags: ridevInputSink, Target: hwnd}, // keyboard (only drawn if enabled)
	}
	pRegisterRawInputDevices.Call(ptr(&devs[0]), 2, unsafe.Sizeof(devs[0]))

	paint()
	pShowWindow.Call(hwnd, 5)
	pSetForegroundWindow.Call(hwnd)
	setTop(app.cfg.Topmost)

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
			moved := app.Step(dt)
			busy := app.Lift() > 0 || app.Console || app.Calib != nil || now.Before(app.ToastUntil) || now.Sub(wheelT) < 200*time.Millisecond
			if moved || dirty || busy {
				dirty = false
				if ic, _, _ := pIsIconic.Call(hwnd); ic == 0 {
					paint()
				}
			}
		}
		pMsgWaitForMultipleObj.Call(0, 0, 0, 2, qsAllInput)
	}
}
